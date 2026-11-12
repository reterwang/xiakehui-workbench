package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestPlatformModelMutationRejectsTenantRoles(t *testing.T) {
	s := &modelService{}
	for _, role := range []types.TenantRole{types.TenantRoleOwner, types.TenantRoleAdmin, types.TenantRoleContributor, types.TenantRoleViewer} {
		ctx := context.WithValue(context.Background(), types.TenantRoleContextKey, role)
		require.Error(t, s.CreateModel(ctx, &types.Model{}))
		require.Error(t, s.UpdateModel(ctx, &types.Model{}))
		require.Error(t, s.DeleteModel(ctx, "id"))
		_, err := s.CopyModel(ctx, "id", "copy")
		require.Error(t, err)
		_, err = s.UpdateModelCredentials(ctx, "id", nil, nil)
		require.Error(t, err)
		require.Error(t, s.ClearModelCredential(ctx, "id", "api_key"))
	}
}
