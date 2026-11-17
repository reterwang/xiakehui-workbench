package service

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// Resolve legacy display names only when one authorized resource matches.
// Stable names already persisted by the new editor are preserved verbatim.
func resolveServerSkillSelections(names []string, rows []*types.TenantSkillEntity) []string {
	out := append([]string(nil), names...)
	for i, name := range out {
		match, count, exact := "", 0, false
		for _, row := range rows {
			if row == nil {
				continue
			}
			if row.Name == name {
				exact = true
				break
			}
			if row.ServerStored && row.OriginalName == name {
				match = row.Name
				count++
			}
		}
		if !exact && count == 1 {
			out[i] = match
		}
	}
	return out
}

func (s *TenantSkillService) serverCatalog(ctx context.Context, tenant uint64) ([]SkillCatalogView, error) {
	db := repository.GormDB(s.skills)
	repo := repository.NewTenantSkillRepository(db)
	rows, err := repo.(interface {
		ListAccessibleCatalogs(context.Context, uint64) ([]*types.TenantSkillCatalogEntity, error)
	}).ListAccessibleCatalogs(ctx, tenant)
	if err != nil {
		return nil, err
	}
	out := make([]SkillCatalogView, 0, len(rows))
	for _, cat := range rows {
		group := repository.ToolGroup(ctx, db, types.ToolShareSkill, cat.ID, cat.PlatformProvided)
		view := catalogView(cat, nil, nil)
		view.RuntimeName = repository.RuntimeSkillName(cat)
		view.ResourceGroup, view.ServerStored, view.Enabled = group, true, cat.Enabled
		view.CreatedBy, view.SourceTenantID = cat.CreatedBy, cat.TenantID
		view.CanManage = repository.CanManageTool(ctx, cat.CreatedBy, cat.PlatformProvided)
		view.Shared = !cat.PlatformProvided && group == "shared"
		out = append(out, view)
	}
	return out, nil
}

func (s *TenantSkillService) resolveServerCatalog(ctx context.Context, tenant uint64, id string, manage bool) (*types.TenantSkillCatalogEntity, error) {
	db := repository.GormDB(s.skills)
	var cat types.TenantSkillCatalogEntity
	err := repository.ToolReadScope(ctx, db, tenant, "tenant_skill_catalog", types.ToolShareSkill).Where("id = ?", id).First(&cat).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.NewNotFoundError("技能不存在或无权访问")
		}
		return nil, err
	}
	if manage && !repository.CanManageTool(ctx, cat.CreatedBy, cat.PlatformProvided) {
		return nil, apperrors.NewForbiddenError("只能维护自己创建的技能；内置技能由系统管理员维护")
	}
	return &cat, nil
}

func (s *TenantSkillService) SetCatalogEnabled(ctx context.Context, tenant uint64, id string, enabled bool) error {
	cat, err := s.resolveServerCatalog(ctx, tenant, id, true)
	if err != nil {
		return err
	}
	return repository.GormDB(s.skills).WithContext(ctx).Model(cat).Update("enabled", enabled).Error
}
