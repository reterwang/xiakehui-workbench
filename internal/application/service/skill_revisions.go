package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func skillRevision(cat *types.TenantSkillCatalogEntity, actor, operation string, now time.Time) *types.TenantSkillRevision {
	return &types.TenantSkillRevision{
		ID: uuid.NewString(), TenantID: cat.TenantID, CatalogID: cat.ID,
		Revision: cat.Revision, Name: cat.Name, Version: cat.Version, Description: cat.Description,
		Instructions: cat.Instructions, BundleRef: cat.BundleRef, BundleSHA256: cat.BundleSHA256,
		CreatedBy: actor, Operation: operation, CreatedAt: now, PublishedAt: &now,
	}
}

func (s *TenantSkillService) revisionDB(ctx context.Context) (*gorm.DB, error) {
	db := repository.GormDB(s.skills)
	if db == nil || repository.ToolUserID(ctx) == "" {
		return nil, apperrors.NewForbiddenError("技能版本管理需要已登录的用户身份")
	}
	return db.WithContext(ctx), nil
}

// Existing same-name uploads use the same ledger as explicit ID updates.
func (s *TenantSkillService) registerVersionedSkill(ctx context.Context, tenant uint64, bundle *SkillBundle, archive []byte) (*types.TenantSkillCatalogEntity, error) {
	if _, err := s.revisionDB(ctx); err != nil {
		return nil, err
	}
	existing, err := s.skills.GetCatalogByName(ctx, tenant, bundle.Name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		preview, err := s.prepareSkillRevision(ctx, tenant, existing, bundle, archive)
		if err != nil {
			return nil, err
		}
		return s.PublishSkillRevision(ctx, tenant, existing.ID, preview.ID)
	}
	now := s.now()
	cat := &types.TenantSkillCatalogEntity{
		ID: uuid.NewString(), TenantID: tenant, Name: bundle.Name,
		Revision: 1, Version: bundle.Version, Description: bundle.Description, Instructions: bundle.Instructions,
		BundleSHA256: bundle.SHA256, CreatedBy: repository.ToolUserID(ctx), Enabled: true,
		CreatedAt: now, UpdatedAt: now,
	}
	cat.PlatformProvided = cat.CreatedBy != "" && types.IsSystemAdminFromContext(ctx)
	if _, _, err := s.storeCatalogBundle(ctx, tenant, cat, archive, true); err != nil {
		return nil, err
	}
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(cat).Error; err != nil {
			return err
		}
		return tx.Create(skillRevision(cat, cat.CreatedBy, "initial", now)).Error
	})
	return cat, err
}

func (s *TenantSkillService) PrepareSkillRevision(ctx context.Context, tenant uint64, id string, archive []byte, source string) (*types.TenantSkillRevision, error) {
	if _, err := s.revisionDB(ctx); err != nil {
		return nil, err
	}
	cat, err := s.resolveServerCatalog(ctx, tenant, id, true)
	if err != nil {
		return nil, err
	}
	var bundle *SkillBundle
	if strings.TrimSpace(source) != "" {
		bundle, archive, err = fetchNormalizedSkillBundle(ctx, source, s.sourceHTTP)
	} else {
		bundle, err = ParseSkillBundle(archive)
	}
	if err != nil {
		return nil, err
	}
	return s.prepareSkillRevision(ctx, tenant, cat, bundle, archive)
}

func (s *TenantSkillService) prepareSkillRevision(ctx context.Context, tenant uint64, cat *types.TenantSkillCatalogEntity, bundle *SkillBundle, archive []byte) (*types.TenantSkillRevision, error) {
	return s.prepareSkillRevisionWithID(ctx, tenant, cat, bundle, archive, uuid.NewString())
}

func (s *TenantSkillService) prepareSkillRevisionWithID(
	ctx context.Context, _ uint64, cat *types.TenantSkillCatalogEntity,
	bundle *SkillBundle, archive []byte, id string,
) (*types.TenantSkillRevision, error) {
	if !repository.CanManageTool(ctx, cat.CreatedBy, cat.PlatformProvided) {
		return nil, apperrors.NewForbiddenError("无权更新此技能")
	}
	if bundle.Name != cat.Name {
		return nil, apperrors.NewBadRequestError("新版技能名称必须与当前技能一致")
	}
	next := *cat
	if _, _, err := s.storeCatalogBundle(ctx, cat.TenantID, &next, archive, true); err != nil {
		return nil, err
	}
	next.Version, next.Description, next.Instructions, next.BundleSHA256 = bundle.Version, bundle.Description, bundle.Instructions, bundle.SHA256
	row := skillRevision(&next, repository.ToolUserID(ctx), "update", s.now())
	row.ID = id
	row.Revision, row.BaseRevision, row.PublishedAt = 0, cat.Revision, nil
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

func (s *TenantSkillService) PublishSkillRevision(ctx context.Context, tenant uint64, id, previewID string) (*types.TenantSkillCatalogEntity, error) {
	cat, row, err := s.resolveSkillRevision(ctx, tenant, id, previewID, true, true)
	if err != nil {
		return nil, err
	}
	if row.Revision > 0 {
		// A retry after a successful publish is safe and must not republish it.
		return cat, nil
	}
	if row.CreatedBy != repository.ToolUserID(ctx) || s.now().Sub(row.CreatedAt) > 24*time.Hour {
		return nil, apperrors.NewConflictError("更新预览已失效，请重新上传并确认")
	}
	return s.commitSkillRevision(ctx, tenant, cat, row)
}

func (s *TenantSkillService) RollbackSkillRevision(ctx context.Context, tenant uint64, id, versionID string, expected int64) (*types.TenantSkillCatalogEntity, error) {
	cat, original, err := s.resolveSkillRevision(ctx, tenant, id, versionID, true, false)
	if err != nil {
		return nil, err
	}
	row := *original
	row.ID, row.Revision, row.BaseRevision = uuid.NewString(), 0, expected
	row.Operation, row.SourceRevisionID = "rollback", original.ID
	row.CreatedBy, row.CreatedAt, row.PublishedAt = repository.ToolUserID(ctx), s.now(), nil
	return s.commitSkillRevision(ctx, tenant, cat, &row)
}

func (s *TenantSkillService) commitSkillRevision(ctx context.Context, tenant uint64, before *types.TenantSkillCatalogEntity, row *types.TenantSkillRevision) (*types.TenantSkillCatalogEntity, error) {
	// Validate stored bytes before touching the current pointer, including rollback.
	if _, err := s.revisionArchive(ctx, before, row); err != nil {
		return nil, err
	}
	if _, err := s.pinInstallsToReplacedBundle(ctx, before.TenantID, before, before.BundleRef, before.BundleSHA256); err != nil {
		return nil, err
	}
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, err
	}
	var current types.TenantSkillCatalogEntity
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := repository.ToolReadScope(ctx, tx, tenant, "tenant_skill_catalog", types.ToolShareSkill).
			Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", before.ID).First(&current).Error; err != nil {
			return apperrors.NewNotFoundError("技能不存在或无权访问")
		}
		if !repository.CanManageTool(ctx, current.CreatedBy, current.PlatformProvided) {
			return apperrors.NewForbiddenError("无权更新此技能")
		}
		if current.Revision != row.BaseRevision {
			return apperrors.NewConflictError("技能已被更新，请刷新后重新确认")
		}
		if current.BundleSHA256 == row.BundleSHA256 {
			return nil
		}
		now := s.now()
		initial := skillRevision(&current, current.CreatedBy, "initial", current.UpdatedAt)
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(initial).Error; err != nil {
			return err
		}
		next := current.Revision + 1
		row.Revision, row.PublishedAt = next, &now
		if row.Operation == "rollback" {
			if err := tx.Create(row).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&types.TenantSkillRevision{}).Where("id = ? AND revision = 0", row.ID).
				Updates(map[string]any{"revision": next, "published_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return apperrors.NewConflictError("更新已被处理，请刷新后重试")
			}
		}
		result := tx.Model(&current).Where("revision = ?", current.Revision).Updates(map[string]any{
			"version": row.Version, "description": row.Description, "instructions": row.Instructions,
			"bundle_ref": row.BundleRef, "bundle_sha256": row.BundleSHA256, "revision": next, "updated_at": now,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return apperrors.NewConflictError("技能已被更新，请重新确认")
		}
		current.Revision, current.Version, current.Description, current.Instructions = next, row.Version, row.Description, row.Instructions
		current.BundleRef, current.BundleSHA256, current.UpdatedAt = row.BundleRef, row.BundleSHA256, now
		return nil
	})
	return &current, err
}

func (s *TenantSkillService) ListSkillRevisions(ctx context.Context, tenant uint64, id string, before int64) ([]types.TenantSkillRevision, error) {
	if _, err := s.resolveServerCatalog(ctx, tenant, id, true); err != nil {
		return nil, err
	}
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, err
	}
	q := db.Where("catalog_id = ? AND revision > 0", id)
	if before > 0 {
		q = q.Where("revision < ?", before)
	}
	rows := []types.TenantSkillRevision{}
	err = q.Order("revision DESC").Limit(100).Find(&rows).Error
	return rows, err
}

func (s *TenantSkillService) resolveSkillRevision(ctx context.Context, tenant uint64, id, revisionID string, manage, draft bool) (*types.TenantSkillCatalogEntity, *types.TenantSkillRevision, error) {
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, nil, err
	}
	cat, err := s.resolveServerCatalog(ctx, tenant, id, manage)
	if err != nil {
		return nil, nil, err
	}
	var row types.TenantSkillRevision
	q := db.Where("catalog_id = ? AND tenant_id = ? AND id = ?", id, cat.TenantID, revisionID)
	if !draft {
		q = q.Where("revision > 0")
	}
	if err := q.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, apperrors.NewNotFoundError("技能版本不存在")
		}
		return nil, nil, err
	}
	return cat, &row, nil
}

func (s *TenantSkillService) revisionArchive(ctx context.Context, cat *types.TenantSkillCatalogEntity, row *types.TenantSkillRevision) ([]byte, error) {
	snapshot := *cat
	snapshot.Name, snapshot.BundleRef, snapshot.BundleSHA256 = row.Name, row.BundleRef, row.BundleSHA256
	return s.catalogBundleArchive(ctx, cat.TenantID, &snapshot)
}

func (s *TenantSkillService) ListSkillRevisionFiles(ctx context.Context, tenant uint64, id, revisionID string) ([]SkillFileEntry, error) {
	cat, row, err := s.resolveSkillRevision(ctx, tenant, id, revisionID, true, false)
	if err != nil {
		return nil, err
	}
	archive, err := s.revisionArchive(ctx, cat, row)
	if err != nil {
		return nil, err
	}
	return listSkillZipFiles(archive)
}

func (s *TenantSkillService) ReadSkillRevisionFile(ctx context.Context, tenant uint64, id, revisionID, filePath string) (*SkillFileContent, error) {
	clean, err := safeSkillFilePath(filePath)
	if err != nil {
		return nil, apperrors.NewBadRequestError(err.Error())
	}
	cat, row, err := s.resolveSkillRevision(ctx, tenant, id, revisionID, true, false)
	if err != nil {
		return nil, err
	}
	archive, err := s.revisionArchive(ctx, cat, row)
	if err != nil {
		return nil, err
	}
	body, err := readSkillZipFile(archive, clean)
	if errors.Is(err, errSkillFileMissing) {
		return nil, apperrors.NewNotFoundError("skill file not found")
	}
	if err != nil {
		return nil, err
	}
	return projectSkillFileContent(clean, body), nil
}
