package handler

import (
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// BuiltinAgents reads the complete platform configuration for human admins.
// Runtime reads still project it into the actual caller's workspace.
func (h *PlatformManagementHandler) BuiltinAgents(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, err := repository.PlatformInfrastructureTenant(h.db.WithContext(ctx), 0)
	if err != nil || tenantID == 0 {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "平台配置空间尚未就绪"})
		return
	}
	repo := repository.NewCustomAgentRepository(h.db)
	agents := make([]*types.CustomAgent, 0, 4)
	for _, id := range types.PlatformBuiltinAgentIDs() {
		agent, err := repo.GetAgentByID(ctx, id, tenantID)
		if err != nil {
			_ = c.Error(err)
			return
		}
		agent.EnsureDefaults()
		if agent.DefaultsToZloop() && !agent.Config.DisableDefaultZloop {
			agent.Config.AllowedTools = tools.AgentAllowedTools(agent)
		}
		types.ApplyBuiltinAgentLocalization(ctx, agent)
		agents = append(agents, agent)
	}
	c.JSON(http.StatusOK, gin.H{"data": agents, "config_tenant_id": tenantID})
}

func (h *PlatformManagementHandler) BuiltinAgentScope(c *gin.Context) {
	if !types.IsPlatformBuiltinAgent(c.Param("id")) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	tenantID, err := repository.PlatformInfrastructureTenant(h.db.WithContext(c.Request.Context()), 0)
	if err != nil || tenantID == 0 {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	c.Params = append(c.Params, gin.Param{Key: "tenant_id", Value: strconv.FormatUint(tenantID, 10)})
	h.Scope(c)
}
