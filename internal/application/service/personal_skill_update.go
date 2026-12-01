package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ManagePersonalSkill reuses platform catalog authorization and its revision
// ledger. It never publishes to an external Skill Forge or executes a script.
func (s *TenantSkillService) ManagePersonalSkill(
	ctx context.Context, req types.PersonalSkillRequest, callKey string,
) (*types.PersonalSkillResult, error) {
	caller, err := personalSkillCaller(ctx)
	if err != nil {
		return nil, err
	}
	if req.Action == "list" {
		return s.listManageableSkills(ctx, caller.TenantID, req.Keyword)
	}
	cat, err := s.resolveServerCatalog(ctx, caller.TenantID, req.SkillID, true)
	if err != nil {
		return nil, err
	}
	switch req.Action {
	case "read":
		archive, err := s.catalogBundleArchive(ctx, cat.TenantID, cat)
		if err != nil {
			return nil, err
		}
		if req.Path == "" {
			req.Path = "SKILL.md"
		}
		path, err := safeSkillFilePath(req.Path)
		if err != nil {
			return nil, err
		}
		body, err := readSkillZipFile(archive, path)
		if err != nil {
			return nil, err
		}
		if len(body) > skillFileTextLimit || !utf8.Valid(body) || strings.ContainsRune(string(body), '\x00') {
			return nil, apperrors.NewBadRequestError("该文件不是可读取的 UTF-8 文本，或超过 1 MiB")
		}
		files, err := listSkillZipFiles(archive)
		if err != nil {
			return nil, err
		}
		result := platformSkillResult(cat, "read", true)
		result.Data = map[string]any{"path": path, "content": string(body), "files": files}
		return result, nil
	case "preview_update":
		if req.BaseRevision < 1 || req.BaseRevision != cat.Revision {
			return nil, apperrors.NewConflictError("技能版本已变化，请先读取当前技能后重新准备更新")
		}
		archive, err := s.mergePersonalSkillFiles(ctx, cat, req)
		if err != nil {
			return nil, err
		}
		bundle, err := ParseSkillBundle(archive)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(bundle.Description) == "" || strings.TrimSpace(bundle.Instructions) == "" {
			return nil, apperrors.NewBadRequestError("技能需要用途说明和正文步骤")
		}
		if callKey == "" || len(callKey) > 1024 {
			return nil, apperrors.NewBadRequestError("缺少有效的技能更新请求标识")
		}
		identity, _ := json.Marshal([]any{"personal-skill-update", caller.UserID, cat.ID, callKey})
		id := uuid.NewSHA1(uuid.NameSpaceOID, identity).String()
		var draft types.TenantSkillRevision
		db, err := s.revisionDB(ctx)
		if err != nil {
			return nil, err
		}
		if err := db.Where("id = ?", id).Take(&draft).Error; err == nil {
			if draft.CatalogID != cat.ID || draft.CreatedBy != caller.UserID ||
				draft.BaseRevision != req.BaseRevision || draft.BundleSHA256 != bundle.SHA256 {
				return nil, apperrors.NewConflictError("本次请求已保存其他更新内容，请重新发起")
			}
		} else if err != gorm.ErrRecordNotFound {
			return nil, err
		} else {
			row, err := s.prepareSkillRevisionWithID(ctx, caller.TenantID, cat, bundle, archive, id)
			if err != nil {
				return nil, err
			}
			draft = *row
		}
		result := platformSkillResult(cat, "draft_saved", false)
		result.PreviewID, result.BaseRevision, result.Version = draft.ID, draft.BaseRevision, draft.Version
		changed := make([]string, 0, len(req.Files)+1)
		for name := range personalSkillChangedFiles(req) {
			changed = append(changed, name)
		}
		sort.Strings(changed)
		result.Data = map[string]any{"changed_files": changed, "next_action": "publish_update"}
		return result, nil
	case "publish_update":
		_, draft, err := s.resolveSkillRevision(ctx, caller.TenantID, cat.ID, req.PreviewID, true, true)
		if err != nil {
			return nil, err
		}
		published, err := s.PublishSkillRevision(ctx, caller.TenantID, cat.ID, draft.ID)
		if err != nil {
			return nil, err
		}
		// Read both the current pointer and its stored bytes after publication.
		current, err := s.resolveServerCatalog(ctx, caller.TenantID, published.ID, true)
		if err != nil {
			return nil, err
		}
		if current.BundleSHA256 != draft.BundleSHA256 || current.Version != draft.Version {
			return nil, apperrors.NewConflictError("当前技能版本与此次发布内容不同，请重新读取后核对")
		}
		archive, err := s.catalogBundleArchive(ctx, current.TenantID, current)
		if err != nil {
			return nil, fmt.Errorf("发布已提交，但回读验证失败，请先核对当前版本：%w", err)
		}
		if !archiveMatchesSHA(archive, draft.BundleSHA256) {
			return nil, fmt.Errorf("发布已提交，但技能包摘要验证失败，请先核对当前版本")
		}
		return platformSkillResult(current, "published", true), nil
	default:
		return nil, apperrors.NewBadRequestError("不支持的 Skill 操作")
	}
}

func platformSkillResult(cat *types.TenantSkillCatalogEntity, status string, verified bool) *types.PersonalSkillResult {
	return &types.PersonalSkillResult{
		Target: "knowledge_platform", Status: status, SkillID: cat.ID, Name: cat.Name,
		Revision: cat.Revision, Version: cat.Version, Verified: verified,
	}
}

func (s *TenantSkillService) listManageableSkills(
	ctx context.Context, tenant uint64, keyword string,
) (*types.PersonalSkillResult, error) {
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, err
	}
	q := repository.ToolReadScope(ctx, db, tenant, "tenant_skill_catalog", types.ToolShareSkill)
	// Management is narrower than visibility, including for shared skills.
	if types.IsSystemAdminFromContext(ctx) {
		q = q.Where("created_by = ? OR platform_provided = ?", repository.ToolUserID(ctx), true)
	} else {
		q = q.Where("created_by = ? AND platform_provided = ?", repository.ToolUserID(ctx), false)
	}
	if keyword != "" {
		q = q.Where("name LIKE ?", "%"+keyword+"%")
	}
	var rows []*types.TenantSkillCatalogEntity
	if err := q.Order("updated_at DESC, id ASC").Limit(51).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]*types.PersonalSkillResult, 0, min(50, len(rows)))
	for _, row := range rows[:min(50, len(rows))] {
		items = append(items, platformSkillResult(row, "available", false))
	}
	return &types.PersonalSkillResult{
		Target: "knowledge_platform", Status: "listed",
		Data: map[string]any{"skills": items, "has_more": len(rows) > 50},
	}, nil
}

func personalSkillChangedFiles(req types.PersonalSkillRequest) map[string]string {
	files := make(map[string]string, len(req.Files)+1)
	for name, body := range req.Files {
		files[name] = body
	}
	if req.SkillMD != "" {
		files["SKILL.md"] = req.SkillMD
	}
	return files
}

func (s *TenantSkillService) mergePersonalSkillFiles(
	ctx context.Context, cat *types.TenantSkillCatalogEntity, req types.PersonalSkillRequest,
) ([]byte, error) {
	changes := personalSkillChangedFiles(req)
	if len(changes) == 0 || len(changes) > 64 {
		return nil, apperrors.NewBadRequestError("请提供 1 至 64 个需要修改的文本文件")
	}
	if req.SkillMD != "" && req.Files["SKILL.md"] != "" && req.SkillMD != req.Files["SKILL.md"] {
		return nil, apperrors.NewBadRequestError("SKILL.md 内容重复且不一致")
	}
	archive, err := s.catalogBundleArchive(ctx, cat.TenantID, cat)
	if err != nil {
		return nil, err
	}
	files, err := unzipSkillArchive(archive, SkillBundleParseOptions{})
	if err != nil {
		return nil, err
	}
	files, err = stripSkillRootPrefix(files, SkillBundleParseOptions{})
	if err != nil {
		return nil, err
	}
	for name, body := range changes {
		clean, err := safeSkillFilePath(name)
		if err != nil || clean != name || len(body) > skillFileTextLimit ||
			!utf8.ValidString(body) || strings.ContainsRune(body, '\x00') {
			return nil, apperrors.NewBadRequestError("更新文件必须使用技能包内的相对路径和不超过 1 MiB 的 UTF-8 文本")
		}
		if name == "SKILL.md" && (len(body) > personalSkillMaxBytes || strings.TrimSpace(body) == "") {
			return nil, apperrors.NewBadRequestError("SKILL.md 必须非空且不超过 64 KiB")
		}
		files[name] = []byte(body)
	}
	return zipSkillFiles(files)
}
