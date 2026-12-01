package service

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const personalSkillMaxBytes = 64 * 1024

// CreatePersonalSkill deliberately bypasses the upload upsert and administrator
// platform defaults. Validation, storage and the initial revision reuse the catalog pipeline.
func (s *TenantSkillService) CreatePersonalSkill(
	ctx context.Context, manifest, callKey string,
) (*types.TenantSkillCatalogEntity, error) {
	caller, err := personalSkillCaller(ctx)
	if err != nil {
		return nil, err
	}
	if len(manifest) > personalSkillMaxBytes || !utf8.ValidString(manifest) ||
		strings.ContainsRune(manifest, '\x00') || strings.TrimSpace(manifest) == "" {
		return nil, apperrors.NewBadRequestError("SKILL.md 必须是非空 UTF-8 文本，且不超过 64 KiB")
	}
	if callKey == "" || len(callKey) > 1024 {
		return nil, apperrors.NewBadRequestError("缺少有效的创建请求标识")
	}
	archive, err := zipSkillFiles(map[string][]byte{"SKILL.md": []byte(manifest)})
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
	identity, _ := json.Marshal([]any{"personal-skill", caller.TenantID, caller.UserID, callKey})
	id := uuid.NewSHA1(uuid.NameSpaceOID, identity).String()
	cat, _, err := s.savePersonalSkill(ctx, caller, id, nil, bundle, archive)
	if err == nil {
		stored, readErr := s.catalogBundleArchive(ctx, cat.TenantID, cat)
		if readErr != nil {
			return nil, readErr
		}
		if !archiveMatchesSHA(stored, cat.BundleSHA256) {
			return nil, apperrors.NewConflictError("技能已保存，但回读摘要不一致，请先核对当前版本")
		}
	}
	return cat, err
}

func personalSkillCaller(ctx context.Context) (types.Caller, error) {
	caller := types.CallerFromContext(ctx)
	principal, ok := types.PrincipalFromContext(ctx)
	if !ok || principal.Type != types.PrincipalWebUser || principal.ActingVia != "" ||
		repository.ToolUserID(ctx) == "" || caller.TenantID == 0 {
		return types.Caller{}, apperrors.NewForbiddenError("仅当前登录的网页用户可以创建个人技能")
	}
	return caller, nil
}

func (s *TenantSkillService) savePersonalSkill(
	ctx context.Context, caller types.Caller, id string, origin *string, bundle *SkillBundle, archive []byte,
) (*types.TenantSkillCatalogEntity, bool, error) {
	db, err := s.revisionDB(ctx)
	if err != nil {
		return nil, false, err
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	// A shared agent may execute in its owner's tenant. Creation always uses the caller's workspace.
	ctx = types.WithExecutionTenant(ctx, caller.TenantID)
	var tenant types.Tenant
	if err := db.First(&tenant, caller.TenantID).Error; err != nil {
		return nil, false, apperrors.NewForbiddenError("当前工作空间不可用，无法保存个人技能")
	}
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &tenant)
	findExisting := func(tx *gorm.DB, existing *types.TenantSkillCatalogEntity) error {
		query := tx.Where("tenant_id = ? AND created_by = ? AND platform_provided = ?",
			caller.TenantID, caller.UserID, false)
		if origin != nil {
			return query.Where("zloop_origin = ?", *origin).Take(existing).Error
		}
		return query.Where("id = ?", id).Take(existing).Error
	}
	var existing types.TenantSkillCatalogEntity
	if err := findExisting(db, &existing); err == nil {
		if origin != nil || existing.BundleSHA256 == bundle.SHA256 {
			return &existing, false, nil
		}
		return nil, false, apperrors.NewConflictError("本次请求已经保存过其他内容，请重新发起创建")
	} else if err != gorm.ErrRecordNotFound {
		return nil, false, err
	}
	if existing, err := s.skills.GetCatalogByName(ctx, caller.TenantID, bundle.Name); err != nil {
		return nil, false, err
	} else if existing != nil {
		if origin != nil && !existing.PlatformProvided && existing.ZloopOrigin != nil &&
			*existing.ZloopOrigin == *origin {
			return existing, false, nil
		}
		return nil, false, apperrors.NewConflictError("你已创建同名技能，请修改名称后再创建；原技能未修改")
	}
	now := s.now()
	cat := &types.TenantSkillCatalogEntity{
		ID: id, TenantID: caller.TenantID, CreatedBy: caller.UserID,
		Name: bundle.Name, Description: bundle.Description, Instructions: bundle.Instructions, Version: bundle.Version,
		BundleSHA256: bundle.SHA256, Revision: 1, Enabled: true,
		PlatformProvided: false, ZloopOrigin: origin, CreatedAt: now, UpdatedAt: now,
	}
	if _, _, err := s.storeCatalogBundle(ctx, caller.TenantID, cat, archive, true); err != nil {
		return nil, false, err
	}
	created := false
	err = db.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(cat)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var saved types.TenantSkillCatalogEntity
			if err := findExisting(tx, &saved); err != nil && err != gorm.ErrRecordNotFound {
				return err
			} else if err != nil || (origin == nil && saved.BundleSHA256 != bundle.SHA256) {
				return apperrors.NewConflictError("同名技能或本次请求已被保存，请刷新后核对；原技能未修改")
			}
			*cat = saved
			return nil
		}
		created = true
		return tx.Create(skillRevision(cat, caller.UserID, "initial", now)).Error
	})
	if err != nil {
		return nil, false, err
	}
	return cat, created, nil
}
