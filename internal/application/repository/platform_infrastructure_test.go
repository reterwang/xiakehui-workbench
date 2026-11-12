package repository

import (
	"context"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPlatformInfrastructureSharedConfigPreservesResourceScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformInfrastructure{}, &types.Tenant{}, &types.User{}, &types.StorageBackend{}, &types.VectorStore{}, &types.TenantSandboxConfigEntity{}, &types.WebSearchProviderEntity{}))
	for _, tenant := range []types.Tenant{
		{ID: 1, Name: "platform", ParserEngineConfig: &types.ParserEngineConfig{MinerUAPIKey: "platform-secret"}},
		{ID: 2, Name: "personal", ParserEngineConfig: &types.ParserEngineConfig{MinerUAPIKey: "legacy-secret"}},
		{ID: 3, Name: "unrelated"},
	} {
		require.NoError(t, db.Create(&tenant).Error)
	}
	require.NoError(t, db.Create(&types.User{ID: "admin", Username: "admin", Email: "admin@example.test", TenantID: 1, IsSystemAdmin: true}).Error)
	require.NoError(t, PreparePlatformInfrastructure(db))
	ctx := context.Background()
	tenants := NewTenantRepository(db)
	tenant, err := tenants.GetTenantByID(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, uint64(2), tenant.ID)
	require.Equal(t, "platform-secret", tenant.ParserEngineConfig.MinerUAPIKey)
	tenant.Name = "renamed"
	require.NoError(t, tenants.UpdateTenant(ctx, tenant))
	var stored types.Tenant
	require.NoError(t, db.First(&stored, 2).Error)
	require.Equal(t, "legacy-secret", stored.ParserEngineConfig.MinerUAPIKey)
	require.ErrorContains(t, tenants.DeleteTenant(ctx, 1), "不能删除")
	for _, item := range []types.StorageBackend{
		{ID: "shared", TenantID: 1, Name: "shared", Provider: "local"},
		{ID: "legacy", TenantID: 2, Name: "legacy", Provider: "local"},
		{ID: "foreign", TenantID: 3, Name: "foreign", Provider: "local"},
	} {
		require.NoError(t, db.Create(&item).Error)
	}
	backends := NewStorageBackendRepository(db)
	list, err := backends.List(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "shared", list[0].ID)
	shared, err := backends.GetByID(ctx, 2, "shared")
	require.NoError(t, err)
	require.NotNil(t, shared)
	legacy, err := backends.GetByID(ctx, 2, "legacy")
	require.NoError(t, err)
	require.NotNil(t, legacy)
	foreign, err := backends.GetByID(ctx, 2, "foreign")
	require.NoError(t, err)
	require.Nil(t, foreign)
	// Switching the administrator's preferred workspace cannot change the source.
	require.NoError(t, db.Model(&types.User{}).Where("id = ?", "admin").Update("tenant_id", 3).Error)
	source, err := PlatformInfrastructureTenant(db, 3)
	require.NoError(t, err)
	require.Equal(t, uint64(1), source)
}
