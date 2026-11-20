package tools

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

func TestZloopApprovalInvocationUsesWebPrincipalStorageID(t *testing.T) {
	actor := zloop.Actor{UserID: "pilot-user", WorkspaceID: 123}
	tool := &zloopTool{sessionID: "pilot-session"}
	owner := types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID}
	otherUser := types.Principal{Type: types.PrincipalWebUser, ID: "other-user"}
	otherPrincipal := types.Principal{Type: types.PrincipalAPIExternalUser, ID: actor.UserID}
	valid := ToolExecContext{SessionID: tool.sessionID, UserID: owner.StorageID(), Mode: types.RunModeAttended}
	require.True(t, tool.matchesInvocation(&valid, actor))

	for _, differentID := range []string{actor.UserID, otherUser.StorageID(), otherPrincipal.StorageID(), ""} {
		invalid := valid
		invalid.UserID = differentID
		require.False(t, tool.matchesInvocation(&invalid, actor))
	}
	otherSession := valid
	otherSession.SessionID = "other-session"
	require.False(t, tool.matchesInvocation(&otherSession, actor))
	unattended := valid
	unattended.Mode = types.RunModeUnattended
	require.False(t, tool.matchesInvocation(&unattended, actor))
	require.False(t, tool.matchesInvocation(nil, actor))
}

func TestZloopOptInIsAnIndependentToolChoice(t *testing.T) {
	require.NotContains(t, DefaultAllowedTools(), ToolZloop)
	choice := CheckAllowedTools(nil, []string{ToolZloop})
	require.Equal(t, []string{ToolZloop}, choice.Tools)
	require.Empty(t, choice.Rejected)
}
