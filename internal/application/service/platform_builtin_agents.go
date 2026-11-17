package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
)

func canEditPlatformBuiltin(ctx context.Context) bool {
	return types.CanManagePlatformBuiltinAgents(ctx)
}

// Never treat an administrator's configured scope as a resource grant. Keep
// the selection mode even when no IDs survive, so empty never means "all".
func (s *customAgentService) filterPlatformBuiltinKnowledge(ctx context.Context, agent *types.CustomAgent) {
	if (!types.IsPlatformBuiltinAgent(agent.ID) && !agent.PlatformProvided) || canEditPlatformBuiltin(ctx) || len(agent.Config.KnowledgeBases) == 0 {
		return
	}
	selected := agent.Config.KnowledgeBases
	agent.Config.KnowledgeBases = []string{}
	if s.kbService == nil {
		return
	}
	kbs, err := s.kbService.GetKnowledgeBasesByIDsOnly(ctx, selected)
	if err != nil {
		return
	}
	permissions := access.NewKBPermissions(ctx, s.kbShareService)
	readable := make(map[string]bool, len(kbs))
	for _, kb := range kbs {
		if kb == nil {
			continue
		}
		allowed, err := permissions.Check(kb.ID, kb.TenantID, types.OrgRoleViewer)
		if err == nil && allowed {
			readable[kb.ID] = true
		}
	}
	for _, id := range selected {
		if readable[id] {
			agent.Config.KnowledgeBases = append(agent.Config.KnowledgeBases, id)
		}
	}
}
