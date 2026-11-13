package handler

import (
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *OrganizationHandler) toolShareMember(c *gin.Context) (*types.OrganizationTenantMember, bool) {
	tenant := c.GetUint64(types.TenantIDContextKey.String())
	if h.db == nil || tenant == 0 {
		c.AbortWithStatus(http.StatusForbidden)
		return nil, false
	}
	var org types.Organization
	if h.db.WithContext(c.Request.Context()).First(&org, "id = ?", c.Param("id")).Error != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return nil, false
	}
	member, err := h.orgService.GetTenantMember(c.Request.Context(), org.ID, tenant)
	if err != nil || member == nil {
		c.AbortWithStatus(http.StatusForbidden)
		return nil, false
	}
	return member, true
}

func toolShareManager(c *gin.Context) bool {
	role := types.TenantRoleFromContext(c.Request.Context())
	return role.HasPermission(types.TenantRoleAdmin) || types.IsSystemAdminFromContext(c.Request.Context())
}

// ListOrgToolShares lists only safe resource metadata, after membership checks.
// @Summary 查看共享空间中的技能和 MCP
// @Tags 组织管理
// @Produce json
// @Param id path string true "共享空间 ID"
// @Success 200 {object} map[string]interface{}
// @Security Bearer
// @Security ApiKeyAuth
// @Router /organizations/{id}/tool-shares [get]
func (h *OrganizationHandler) ListOrgToolShares(c *gin.Context) {
	member, ok := h.toolShareMember(c)
	if !ok {
		return
	}
	tenant := c.GetUint64(types.TenantIDContextKey.String())
	views := []types.ToolShareView{}
	for _, kind := range []string{types.ToolShareSkill, types.ToolShareMCP} {
		rows, err := repository.ListAccessibleToolShares(c.Request.Context(), h.db, tenant, kind)
		if err != nil {
			_ = c.Error(err)
			return
		}
		for _, row := range rows {
			if row.OrganizationID != c.Param("id") {
				continue
			}
			view := types.ToolShareView{ToolShare: row, CanRemove: toolShareManager(c) && (row.SourceTenantID == tenant || member.Role == types.OrgRoleAdmin)}
			var source types.Tenant
			if h.db.First(&source, row.SourceTenantID).Error == nil {
				view.SourceTenantName = source.Name
			}
			if kind == types.ToolShareMCP {
				var resource types.MCPService
				if h.db.First(&resource, "id = ? AND tenant_id = ?", row.ResourceID, row.SourceTenantID).Error != nil {
					continue
				}
				view.Name, view.Description, view.Available = resource.Name, resource.EffectiveUsageInstructions(), resource.Enabled
			} else {
				var resource types.TenantSkillCatalogEntity
				if h.db.First(&resource, "id = ? AND tenant_id = ?", row.ResourceID, row.SourceTenantID).Error != nil {
					continue
				}
				view.Name, view.Description = resource.Name, resource.Description
				var installs []*types.TenantSkillEntity
				if err := h.db.WithContext(c.Request.Context()).Where("tenant_id = ? AND catalog_id = ?", row.SourceTenantID, row.ResourceID).Find(&installs).Error; err != nil {
					_ = c.Error(err)
					return
				}
				for _, install := range installs {
					if !install.Enabled || install.ServedView() == nil {
						continue
					}
					cfg, err := repository.NewTenantSandboxConfigRepository(h.db).GetByID(c.Request.Context(), tenant, install.SandboxConfigID)
					if err != nil {
						_ = c.Error(err)
						return
					}
					if cfg != nil && sandbox.SkillImageActive(cfg.Config) {
						view.Available = true
						break
					}
				}
			}
			views = append(views, view)
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": views})
}

// CreateToolShare shares an owned definition with organization members.
// @Summary 共享技能或 MCP
// @Tags 组织管理
// @Accept json
// @Produce json
// @Param id path string true "共享空间 ID"
// @Param request body map[string]interface{} true "resource_type: skill/mcp, resource_id"
// @Success 200 {object} map[string]interface{}
// @Security Bearer
// @Router /organizations/{id}/tool-shares [post]
func (h *OrganizationHandler) CreateToolShare(c *gin.Context) {
	member, ok := h.toolShareMember(c)
	if !ok {
		return
	}
	if !toolShareManager(c) || !member.Role.HasPermission(types.OrgRoleEditor) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	user, present := types.UserIDFromContext(c.Request.Context())
	principal, _ := types.PrincipalFromContext(c.Request.Context())
	if !present || principal.Type != types.PrincipalWebUser {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	var req struct {
		ResourceType string `json:"resource_type"`
		ResourceID   string `json:"resource_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	tenant := c.GetUint64(types.TenantIDContextKey.String())
	var count int64
	query := h.db.WithContext(c.Request.Context()).Where("id = ? AND tenant_id = ?", req.ResourceID, tenant)
	switch req.ResourceType {
	case types.ToolShareMCP:
		query = query.Model(&types.MCPService{}).Where("is_builtin = ?", false)
	case types.ToolShareSkill:
		query = query.Model(&types.TenantSkillCatalogEntity{})
	default:
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if err := query.Count(&count).Error; err != nil {
		_ = c.Error(err)
		return
	}
	if count != 1 {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	row := types.ToolShare{ID: uuid.NewString(), OrganizationID: c.Param("id"), ResourceType: req.ResourceType, ResourceID: req.ResourceID, SourceTenantID: tenant, SharedByUserID: user, CreatedAt: time.Now().UTC()}
	err := h.db.WithContext(c.Request.Context()).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// RemoveToolShare withdraws use without deleting the source.
// @Summary 取消技能或 MCP 共享
// @Tags 组织管理
// @Param id path string true "共享空间 ID"
// @Param share_id path string true "共享记录 ID"
// @Success 200 {object} map[string]interface{}
// @Security Bearer
// @Router /organizations/{id}/tool-shares/{share_id} [delete]
func (h *OrganizationHandler) RemoveToolShare(c *gin.Context) {
	principal, _ := types.PrincipalFromContext(c.Request.Context())
	if principal.Type != types.PrincipalWebUser {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	member, ok := h.toolShareMember(c)
	if !ok {
		return
	}
	var row types.ToolShare
	if err := h.db.WithContext(c.Request.Context()).First(&row, "id = ? AND organization_id = ?", c.Param("share_id"), c.Param("id")).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.AbortWithStatus(http.StatusNotFound)
		} else {
			_ = c.Error(err)
		}
		return
	}
	if !toolShareManager(c) || (row.SourceTenantID != c.GetUint64(types.TenantIDContextKey.String()) && member.Role != types.OrgRoleAdmin) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if err := h.db.WithContext(c.Request.Context()).Delete(&row).Error; err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
