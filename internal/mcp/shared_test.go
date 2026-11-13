package mcp

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSharedMCPOAuthUsesSharingManagersAuthorization(t *testing.T) {
	live := newLiveOAuthService(t)
	manager := types.Principal{Type: types.PrincipalWebUser, ID: "sharing-manager"}
	member := types.Principal{Type: types.PrincipalWebUser, ID: "member"}
	live.saveToken(t, manager, "manager-token")
	live.saveToken(t, member, "member-token")
	live.service.TenantID = liveTenantID
	live.service.Shared = true
	live.service.SharedOAuthUserID = manager.ID
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(99))
	ctx = types.WithPrincipal(ctx, member)
	client, err := live.manager.GetOrCreateClient(ctx, live.service)
	require.NoError(t, err)
	_, err = client.CallTool(ctx, "echo", map[string]any{})
	require.NoError(t, err)
	require.Equal(t, "Bearer manager-token", live.lastCallAuth())
	other := types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "another-member"})
	otherClient, err := live.manager.GetOrCreateClient(other, live.service)
	require.NoError(t, err)
	require.Same(t, client, otherClient)
}
