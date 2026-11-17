package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type rootCopyChunksKey struct{}

type rootCopyChunkState struct{ urls map[string]string }

func rootCopyChunkID(targetKnowledge, sourceChunk string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("workspace-root-copy:"+targetKnowledge+":"+sourceChunk)).String()
}

// This entry point is private to the persisted platform job. It deliberately
// bypasses neither ordinary clone admission nor the source/target grants.
func (s *knowledgeService) copyWorkspaceKnowledgeBase(ctx context.Context, db *gorm.DB, source, target *types.KnowledgeBase, taskID string) error {
	sourceTenant, err := s.tenantRepo.GetTenantByID(ctx, source.TenantID)
	if err != nil {
		return err
	}
	targetTenant, err := s.tenantRepo.GetTenantByID(ctx, target.TenantID)
	if err != nil {
		return err
	}
	if sourceTenant == nil || targetTenant == nil || sourceTenant.ID != source.TenantID || targetTenant.ID != target.TenantID {
		return access.ErrForbidden
	}
	ctx, err = access.WithWorkspaceRootCopyTask(ctx, source, target, source.TenantID, target.TenantID, taskID)
	if err != nil {
		return err
	}
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, targetTenant)
	copyState := &rootCopyChunkState{urls: map[string]string{}}
	ctx = context.WithValue(ctx, rootCopyChunksKey{}, copyState)
	source.EnsureDefaults()
	target.EnsureDefaults()
	// Preserve the concrete physical store. Private stores/models are never
	// silently rebound to a different instance with incompatible embeddings.
	if source.VectorStoreID == nil || *source.VectorStoreID == "" {
		if !reflect.DeepEqual(sourceTenant.GetEffectiveEngines(), targetTenant.GetEffectiveEngines()) {
			return errors.New("源空间与 root 使用不同的默认索引，请先统一索引配置")
		}
	}
	if _, err := retriever.CreateRetrieveEngineForKB(ctx, s.retrieveEngine, s.ownership, target.TenantID, target.VectorStoreID); err != nil {
		return errors.New("root 无法访问源知识库的索引实例，请先配置平台共享索引")
	}
	if target.EmbeddingModelID != "" {
		if _, err := s.modelService.GetEmbeddingModel(ctx, target.EmbeddingModelID); err != nil {
			return errors.New("root 无法使用源知识库的嵌入模型，请先配置平台共享模型")
		}
	}
	if s.storageResolver != nil {
		sourceBackendID := ""
		if source.StorageBackendID != nil {
			sourceBackendID = *source.StorageBackendID
		}
		backend, err := s.storageResolver.ResolveBackend(ctx, sourceTenant, sourceBackendID, source.GetStorageProvider())
		if err != nil || backend == nil {
			return errors.New("无法解析源知识库的文件存储")
		}
		if _, err := s.storageResolver.ResolveBackend(ctx, targetTenant, backend.ID, source.GetStorageProvider()); err != nil {
			return errors.New("root 无法访问源文件存储，请先配置平台共享存储")
		}
		target.StorageBackendID = &backend.ID
	} else if !reflect.DeepEqual(sourceTenant.StorageEngineConfig, targetTenant.StorageEngineConfig) {
		return errors.New("源空间与 root 的文件存储配置不同，无法安全复制")
	}
	rows, err := s.repo.ListKnowledgeByKnowledgeBaseID(ctx, source.TenantID, source.ID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := validateTransferKnowledge(row, source); err != nil {
			return err
		}
		if isInFlightParseStatus(row.ParseStatus) || row.ParseStatus == types.ParseStatusDeleting {
			return fmt.Errorf("文档「%s」正在处理，请待处理结束后重试", row.Title)
		}
		if _, err := s.transferChunks(ctx, row, source.ID); err != nil {
			return err
		}
	}
	repo := repository.NewKnowledgeBaseRepository(db)
	existing, err := repo.GetKnowledgeBaseByID(ctx, target.ID)
	if errors.Is(err, repository.ErrKnowledgeBaseNotFound) {
		if err := repo.CreateKnowledgeBase(ctx, target); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		if existing.TenantID != target.TenantID || existing.CreatorID != target.CreatorID {
			return access.ErrForbidden
		}
		target = existing
	}
	destinations, err := s.repo.ListKnowledgeByKnowledgeBaseID(ctx, target.TenantID, target.ID)
	if err != nil {
		return err
	}
	bySource := map[string]*types.Knowledge{}
	for _, dst := range destinations {
		marker, err := transferState(dst)
		if err != nil || marker == nil || !matchesTransfer(ctx, marker, source, target, access.KBTransferClone, marker.SourceID, "") {
			return errors.New("复制目标资料已被修改，请检查后重试")
		}
		bySource[marker.SourceID] = dst
	}
	ids := map[string]string{source.ID: target.ID}
	var tags []types.KnowledgeTag
	if err := db.WithContext(ctx).Where("tenant_id = ? AND knowledge_base_id = ?", source.TenantID, source.ID).Find(&tags).Error; err != nil {
		return err
	}
	tagIDs := map[string]string{}
	for _, tag := range tags {
		id := s.getOrCreateTagInTarget(ctx, source.TenantID, target.TenantID, target.ID, tag.ID, tagIDs)
		if id == "" {
			return errors.New("无法复制知识库标签")
		}
		ids[tag.ID] = id
	}
	for _, src := range rows {
		if dst := bySource[src.ID]; dst != nil {
			marker, _ := transferState(dst)
			if marker.Phase != "done" {
				if err := deleteReferencedKnowledge(ctx, s, target.ID, []string{dst.ID}); err != nil {
					return err
				}
			} else {
				ids[src.ID] = dst.ID
				continue
			}
		}
		if err := s.cloneKnowledgeSnapshot(ctx, src, target, true); err != nil {
			return err
		}
	}
	// Load checkpointed IDs instead of comparing file hashes: distinct source
	// documents with the same bytes must remain distinct in root's copy.
	destinations, err = s.repo.ListKnowledgeByKnowledgeBaseID(ctx, target.TenantID, target.ID)
	if err != nil {
		return err
	}
	for _, dst := range destinations {
		marker, _ := transferState(dst)
		if marker != nil && marker.Phase == "done" && matchesTransfer(ctx, marker, source, target, access.KBTransferClone, marker.SourceID, "") {
			ids[marker.SourceID] = dst.ID
		}
	}
	for _, src := range rows {
		if ids[src.ID] == "" {
			return errors.New("文档副本尚未完整生成")
		}
		chunks, err := s.transferChunks(ctx, src, source.ID)
		if err != nil {
			return err
		}
		for _, chunk := range chunks {
			ids[chunk.ID] = rootCopyChunkID(ids[src.ID], chunk.ID)
			if chunk.ImageInfo != "" {
				dstChunk, err := s.chunkRepo.GetChunkByID(ctx, target.TenantID, ids[chunk.ID])
				if err != nil {
					return err
				}
				var before, after []types.ImageInfo
				if err := json.Unmarshal([]byte(chunk.ImageInfo), &before); err != nil {
					return err
				}
				if err := json.Unmarshal([]byte(dstChunk.ImageInfo), &after); err != nil {
					return err
				}
				if len(before) != len(after) {
					return errors.New("图片副本不完整")
				}
				for i := range before {
					if before[i].URL != "" {
						copyState.urls[before[i].URL] = after[i].URL
					}
				}
			}
		}
	}
	for from, to := range copyState.urls {
		ids[from] = to
	}
	for _, src := range rows {
		var relations []types.KnowledgeTagRelation
		if err := db.WithContext(ctx).Where("knowledge_id = ?", src.ID).Find(&relations).Error; err != nil {
			return err
		}
		for _, relation := range relations {
			if ids[relation.TagID] == "" {
				return errors.New("文档标签已变化，请检查后重试")
			}
			dst := types.KnowledgeTagRelation{KnowledgeID: ids[src.ID], TagID: ids[relation.TagID]}
			if err := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&dst).Error; err != nil {
				return err
			}
		}
	}
	return copyWorkspaceWiki(ctx, db, source, target, ids)
}

// Wiki content, folder placement and citations use the copied document/chunk
// IDs. Slugs containing source document IDs are rewritten at the same time.
func copyWorkspaceWiki(ctx context.Context, db *gorm.DB, source, target *types.KnowledgeBase, ids map[string]string) error {
	var folders []types.WikiFolder
	var pages []types.WikiPage
	if err := db.WithContext(ctx).Where("tenant_id = ? AND knowledge_base_id = ?", source.TenantID, source.ID).Find(&folders).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Where("tenant_id = ? AND knowledge_base_id = ?", source.TenantID, source.ID).Find(&pages).Error; err != nil {
		return err
	}
	for _, folder := range folders {
		ids[folder.ID] = uuid.NewSHA1(uuid.NameSpaceOID, []byte(target.ID+":folder:"+folder.ID)).String()
	}
	for _, page := range pages {
		ids[page.ID] = uuid.NewSHA1(uuid.NameSpaceOID, []byte(target.ID+":page:"+page.ID)).String()
	}
	replace := func(value any, out any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		var tree any
		if err := json.Unmarshal(data, &tree); err != nil {
			return err
		}
		keys := make([]string, 0, len(ids))
		for from := range ids {
			keys = append(keys, from)
		}
		slices.SortFunc(keys, func(a, b string) int { return len(b) - len(a) })
		pairs := make([]string, 0, len(ids)*2)
		for _, from := range keys {
			pairs = append(pairs, from, ids[from])
		}
		replacer := strings.NewReplacer(pairs...)
		var rewrite func(any) any
		rewrite = func(value any) any {
			switch item := value.(type) {
			case string:
				return replacer.Replace(item)
			case []any:
				for i := range item {
					item[i] = rewrite(item[i])
				}
			case map[string]any:
				for key, content := range item {
					item[key] = rewrite(content)
				}
			}
			return value
		}
		data, err = json.Marshal(rewrite(tree))
		if err != nil {
			return err
		}
		return json.Unmarshal(data, out)
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, folder := range folders {
			var dst types.WikiFolder
			if err := replace(folder, &dst); err != nil {
				return err
			}
			dst.TenantID, dst.KnowledgeBaseID = target.TenantID, target.ID
			dst.CreatedAt, dst.UpdatedAt = time.Now(), time.Now()
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&dst).Error; err != nil {
				return err
			}
		}
		for _, page := range pages {
			var dst types.WikiPage
			if err := replace(page, &dst); err != nil {
				return err
			}
			dst.TenantID, dst.KnowledgeBaseID = target.TenantID, target.ID
			dst.LastEditorID = target.CreatorID
			dst.CreatedAt, dst.UpdatedAt = time.Now(), time.Now()
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&dst).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
