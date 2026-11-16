package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// AccessibleToolShares checks live recipient membership on every read. Only
// pinned platform defaults may be used without source membership.
func AccessibleToolShares(ctx context.Context, db *gorm.DB, tenant uint64, kind string) *gorm.DB {
	q := db.WithContext(ctx).Model(&types.ToolShare{}).
		Joins("JOIN organizations org ON org.id = tool_shares.organization_id AND org.deleted_at IS NULL").
		Joins("LEFT JOIN organization_tenant_members src ON src.organization_id = org.id AND src.tenant_id = tool_shares.source_tenant_id").
		Joins("JOIN organization_tenant_members dst ON dst.organization_id = org.id AND dst.tenant_id = ?", tenant).
		Joins("JOIN tenants source ON source.id = tool_shares.source_tenant_id AND source.deleted_at IS NULL").
		Where("tool_shares.resource_type = ?", kind)
	if !db.Migrator().HasTable(&PlatformToolSource{}) {
		return q.Where("src.tenant_id IS NOT NULL")
	}
	return q.Where("src.tenant_id IS NOT NULL OR (tool_shares.is_platform_default = ? AND EXISTS (SELECT 1 FROM platform_tool_sources p WHERE p.id = 1 AND p.tenant_id = tool_shares.source_tenant_id))", true)
}

func ListAccessibleToolShares(ctx context.Context, db *gorm.DB, tenant uint64, kind string) ([]types.ToolShare, error) {
	rows := []types.ToolShare{}
	if !db.Migrator().HasTable(&types.ToolShare{}) {
		return rows, nil
	}
	err := AccessibleToolShares(ctx, db, tenant, kind).Select("tool_shares.*").Order("tool_shares.created_at, tool_shares.id").Find(&rows).Error
	return rows, err
}

// ListAvailableSkillsByConfig includes only granted installations on the exact
// image selected for execution. It never borrows another session's sandbox.
func (r *tenantSkillRepository) ListAvailableSkillsByConfig(ctx context.Context, tenant uint64, config string) ([]*types.TenantSkillEntity, error) {
	owned, err := r.ListSkillsByConfig(ctx, tenant, config)
	if err != nil {
		return nil, err
	}
	shares, err := ListAccessibleToolShares(ctx, r.db, tenant, types.ToolShareSkill)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, row := range owned {
		seen[row.Name] = true
	}
	for _, share := range shares {
		if share.SourceTenantID == tenant {
			continue
		}
		var rows []*types.TenantSkillEntity
		err = r.db.WithContext(ctx).Where("tenant_id = ? AND catalog_id = ? AND sandbox_config_id = ?", share.SourceTenantID, share.ResourceID, config).Order("created_at, id").Find(&rows).Error
		if err != nil {
			return nil, err
		}
		var catalog types.TenantSkillCatalogEntity
		if err := r.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", share.ResourceID, share.SourceTenantID).First(&catalog).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				continue
			}
			return nil, err
		}
		for _, row := range rows {
			if !row.Enabled || row.ServedView() == nil || seen[row.Name] {
				continue
			}
			seen[row.Name] = true
			owned = append(owned, row)
		}
	}
	return owned, nil
}
