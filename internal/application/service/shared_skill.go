package service

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

// Named skill operations recheck grants before using captured rows. The image
// itself remains a platform image; this is not filesystem isolation.
func (s *agentService) authorizeSharedSkill(ctx context.Context, tenant uint64, row *types.TenantSkillEntity) error {
	if row.ServerStored && s.db != nil {
		var cat types.TenantSkillCatalogEntity
		if err := repository.ToolReadScope(ctx, s.db, tenant, "tenant_skill_catalog", types.ToolShareSkill).Where("id = ? AND enabled = ?", row.CatalogID, true).First(&cat).Error; err != nil {
			return fmt.Errorf("技能已停用、删除或取消授权")
		}
		return nil
	}
	if row.TenantID == tenant || tenant == 0 || s.db == nil {
		return nil
	}
	repo := repository.NewTenantSkillRepository(s.db)
	rows, err := repo.(interface {
		ListAvailableSkillsByConfig(context.Context, uint64, string) ([]*types.TenantSkillEntity, error)
	}).ListAvailableSkillsByConfig(ctx, tenant, row.SandboxConfigID)
	if err != nil {
		return err
	}
	for _, current := range rows {
		served := current.ServedView()
		if current.ID == row.ID && current.Enabled && served != nil && served.BundleSHA256 == row.BundleSHA256 {
			return nil
		}
	}
	return fmt.Errorf("共享技能已停用、更新或取消共享，请重新发起对话")
}
