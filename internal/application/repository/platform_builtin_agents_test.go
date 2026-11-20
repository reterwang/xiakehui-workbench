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

func TestPlatformBuiltinRepositoryUsesFixedSourceAndProjectsCaller(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformInfrastructure{}, &types.CustomAgent{}, &types.Model{}, &types.PlatformModelDefaults{}))
	require.NoError(t, db.Create(&PlatformInfrastructure{ID: 1, TenantID: 10}).Error)
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1, Settings: types.DefaultSettings{ChatModelID: "chat"}}).Error)
	require.NoError(t, db.Create(&types.Model{ID: "chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive}).Error)
	legacy := types.GetBuiltinAgent(types.BuiltinQuickAnswerID, 20)
	legacy.Config.ModelID = "legacy-model"
	require.NoError(t, db.Create(legacy).Error)
	repo := NewCustomAgentRepository(db)
	ctx := context.Background()
	// Both existing and brand-new workspaces ignore the legacy local override.
	for _, tenantID := range []uint64{20, 30} {
		a, err := repo.GetAgentByID(ctx, legacy.ID, tenantID)
		require.NoError(t, err)
		require.Equal(t, tenantID, a.TenantID)
		require.Equal(t, "chat", a.Config.ModelID)
	}
	a, err := repo.GetAgentByID(ctx, legacy.ID, 20)
	require.NoError(t, err)
	a.Config.SystemPrompt = "platform-v1"
	require.NoError(t, repo.UpdateAgent(ctx, a)) // saves the virtual default on first edit
	a, err = repo.GetAgentByID(ctx, legacy.ID, 30)
	require.NoError(t, err)
	require.EqualValues(t, 30, a.TenantID)
	require.Equal(t, "platform-v1", a.Config.SystemPrompt)
	a.Config.SystemPrompt = "platform-v2"
	require.NoError(t, repo.UpdateAgent(ctx, a))
	var stored types.CustomAgent
	require.NoError(t, db.First(&stored, "id = ? AND tenant_id = ?", a.ID, 10).Error)
	require.Equal(t, "platform-v2", stored.Config.SystemPrompt)
	stored = types.CustomAgent{}
	require.NoError(t, db.First(&stored, "id = ? AND tenant_id = ?", a.ID, 20).Error)
	require.Equal(t, "legacy-model", stored.Config.ModelID, "旧数据保留但不再参与有效配置")
	var count int64
	require.NoError(t, db.Model(&types.CustomAgent{}).Where("tenant_id = 30").Count(&count).Error)
	require.Zero(t, count, "读取和全局保存均不复制配置到新空间")
}

func TestPlatformBuiltinDisableAndRestoreWithoutChangingStoredConfig(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformInfrastructure{}, &types.CustomAgent{}, &types.Model{}, &types.PlatformModelDefaults{}))
	require.NoError(t, db.Create(&PlatformInfrastructure{ID: 1, TenantID: 10}).Error)
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1}).Error)
	repo := NewCustomAgentRepository(db)
	ctx := t.Context()
	agent, err := repo.GetAgentByID(ctx, types.BuiltinSmartReasoningID, 20)
	require.NoError(t, err)
	require.NoError(t, repo.SetPlatformAgentDisabled(ctx, agent, true))
	agent, err = repo.GetAgentByID(ctx, agent.ID, 30)
	require.NoError(t, err)
	require.True(t, agent.IsPlatformAgentDisabled())
	agent.Config.SystemPrompt = "saved while paused"
	agent.PlatformDisabled = false
	require.NoError(t, repo.UpdateAgent(ctx, agent))
	agent, err = repo.GetAgentByID(ctx, agent.ID, 20)
	require.NoError(t, err)
	require.True(t, agent.IsPlatformAgentDisabled())
	require.NoError(t, repo.SetPlatformAgentDisabled(ctx, agent, false))
	agent, err = repo.GetAgentByID(ctx, agent.ID, 40)
	require.NoError(t, err)
	require.False(t, agent.IsPlatformAgentDisabled())
	require.Equal(t, "saved while paused", agent.Config.SystemPrompt)
}
