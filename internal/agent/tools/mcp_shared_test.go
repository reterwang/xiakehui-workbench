package tools

import (
	"context"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSharedMCPToolRechecksAccessBeforeConnection(t *testing.T) {
	service := &types.MCPService{ID: "shared", TenantID: 1, Name: "shared", Enabled: true, Shared: true}
	tool := NewMCPTool(service, &types.MCPTool{Name: "read"}, nil, nil, 0)
	tool.lookup = func(context.Context, uint64, string) (*types.MCPService, error) { return nil, nil }
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(2))
	result, err := tool.Execute(ctx, []byte(`{}`))
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Contains(t, result.Error, "来源管理者")
}

func TestSharedMCPUnknownOutcomeDoesNotSuggestRetryOrExposeConnection(t *testing.T) {
	service := &types.MCPService{Shared: true}
	err := fmt.Errorf("https://private.example?token=secret: %w", mcp.ErrToolCallOutcomeUnknown)
	message := oauthAwareConnectError(service, err)
	require.Contains(t, message, "结果未知")
	require.Contains(t, message, "勿自动重试")
	require.NotContains(t, message, "private.example")
	require.NotContains(t, message, "secret")
}
