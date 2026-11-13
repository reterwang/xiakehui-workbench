package types

import "context"

// PlatformBuiltinAgentIDs contains only the four user-facing platform agents.
// Internal assistants retain their existing configuration and authorization.
func PlatformBuiltinAgentIDs() []string {
	return []string{BuiltinSmartReasoningID, BuiltinWikiResearcherID, BuiltinQuickAnswerID, BuiltinDataAnalystID}
}

func IsPlatformBuiltinAgent(id string) bool {
	for _, candidate := range PlatformBuiltinAgentIDs() {
		if id == candidate {
			return true
		}
	}
	return false
}

// Global writes require an explicit authenticated Web principal. The legacy
// UserID-only principal fallback must not authorize platform configuration.
func CanManagePlatformBuiltinAgents(ctx context.Context) bool {
	principal, ok := ctx.Value(PrincipalContextKey).(Principal)
	return ok && principal.Valid() && principal.Normalize().Type == PrincipalWebUser && IsSystemAdminFromContext(ctx)
}
