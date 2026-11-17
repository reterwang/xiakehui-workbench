package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ToolAccessActive distinguishes authenticated requests/runs from internal
// maintenance calls. API keys never inherit a human creator's private tools.
func ToolAccessActive(ctx context.Context) bool {
	_, user := types.UserIDFromContext(ctx)
	_, principal := types.PrincipalFromContext(ctx)
	_, api := types.TenantAPIKeyScopeFromContext(ctx)
	return user || principal || api
}

// ToolUserID never treats a channel, API key or synthetic principal as a human.
func ToolUserID(ctx context.Context) string {
	p, ok := types.PrincipalFromContext(ctx)
	if !ok || p.Type != types.PrincipalWebUser {
		return ""
	}
	u := types.CallerFromContext(ctx).UserID
	if u != p.ID {
		return ""
	}
	return u
}

// RuntimeSkillName gives each server resource a stable, unambiguous name.
func RuntimeSkillName(cat *types.TenantSkillCatalogEntity) string {
	name := cat.Name
	for len([]byte(name)) > 200 {
		name = string([]rune(name)[:len([]rune(name))-1])
	}
	return name + "--" + strings.ReplaceAll(cat.ID, "-", "")
}

func CanManageTool(ctx context.Context, creator string, platform bool) bool {
	if !ToolAccessActive(ctx) {
		return true
	}
	if platform {
		return ToolUserID(ctx) != "" && types.IsSystemAdminFromContext(ctx)
	}
	return creator != "" && ToolUserID(ctx) == creator
}

// ToolReadScope is applied to metadata as well as named operations. Tenant
// membership alone does not grant access to another user's private tool.
func ToolReadScope(ctx context.Context, db *gorm.DB, tenant uint64, table, kind string) *gorm.DB {
	q := db.WithContext(ctx)
	if !ToolAccessActive(ctx) {
		return q.Where(table+".tenant_id = ?", tenant)
	}
	user := ToolUserID(ctx)
	if caller := types.CallerFromContext(ctx); caller.TenantID != 0 {
		tenant = caller.TenantID
	}
	condition := fmt.Sprintf("(%s.platform_provided = ? OR (%s.tenant_id = ? AND %s.created_by <> '' AND %s.created_by = ?)", table, table, table, table)
	if kind == types.ToolShareMCP {
		condition += " OR " + table + ".is_builtin = true"
	}
	args := []any{true, tenant, user}
	if db.Migrator().HasTable(&types.ToolShare{}) {
		shares := AccessibleToolShares(ctx, db, tenant, kind).Select("tool_shares.resource_id")
		condition += " OR " + table + ".id IN (?)"
		args = append(args, shares)
	}
	return q.Where(condition+")", args...)
}

func ToolGroup(ctx context.Context, db *gorm.DB, kind, id string, platform bool) string {
	if platform {
		return "builtin"
	}
	if db.Migrator().HasTable(&types.ToolShare{}) {
		var count int64
		// Classification never grants access; reads have already passed ToolReadScope.
		if db.WithContext(ctx).Model(&types.ToolShare{}).
			Joins("JOIN organizations o ON o.id = tool_shares.organization_id AND o.deleted_at IS NULL").
			Joins("JOIN organization_tenant_members m ON m.organization_id = o.id AND m.tenant_id = tool_shares.source_tenant_id").
			Where("resource_type = ? AND resource_id = ?", kind, id).Count(&count).Error == nil && count > 0 {
			return "shared"
		}
	}
	return "mine"
}

func (r *tenantSkillRepository) ListAccessibleCatalogs(ctx context.Context, tenant uint64) ([]*types.TenantSkillCatalogEntity, error) {
	var rows []*types.TenantSkillCatalogEntity
	err := ToolReadScope(ctx, r.db, tenant, "tenant_skill_catalog", types.ToolShareSkill).Order("created_at, id").Find(&rows).Error
	return rows, err
}

func (r *tenantSkillRepository) ListServerSkills(ctx context.Context, tenant uint64) ([]*types.TenantSkillEntity, error) {
	catalogs, err := r.ListAccessibleCatalogs(ctx, tenant)
	if err != nil {
		return nil, err
	}
	rows := make([]*types.TenantSkillEntity, 0, len(catalogs))
	for _, cat := range catalogs {
		if !cat.Enabled || cat.BundleRef == "" {
			continue
		}
		name := RuntimeSkillName(cat)
		rows = append(rows, &types.TenantSkillEntity{ID: cat.ID, CatalogID: cat.ID, TenantID: cat.TenantID,
			Name: name, OriginalName: cat.Name, Description: cat.Description, Instructions: cat.Instructions, Version: cat.Version,
			BundleRef: cat.BundleRef, BundleSHA256: cat.BundleSHA256, Enabled: true,
			Status: types.SkillStatusReady, ServerStored: true})
	}
	return rows, nil
}
