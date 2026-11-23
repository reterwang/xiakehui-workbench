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

func TestPlatformModelsGlobalVisibilityPinsAndDisabledReferences(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.PlatformModelDefaults{}, &types.Tenant{}, &types.KnowledgeBase{}, &types.CustomAgent{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1, Prepared: true, Settings: types.DefaultSettings{ChatModelID: "a"}}).Error)
	for _, m := range []types.Model{
		{ID: "a", TenantID: 1, Name: "chat-a", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
		{ID: "b", TenantID: 2, Name: "chat-b", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	} {
		require.NoError(t, db.Create(&m).Error)
	}
	ctx := context.Background()
	models, err := NewModelRepository(db).List(ctx, 99, "", "")
	require.NoError(t, err)
	require.Len(t, models, 2)
	require.Equal(t, "a", types.PickDefaultModel(models, types.ModelTypeKnowledgeQA).ID)
	agents := NewCustomAgentRepository(db)
	agent := &types.CustomAgent{ID: "agent", TenantID: 99, Name: "test"}
	require.NoError(t, agents.CreateAgent(ctx, agent))
	require.Equal(t, "a", agent.Config.ModelID)
	require.NoError(t, db.Model(&types.PlatformModelDefaults{}).Where("id = 1").Update("settings", types.DefaultSettings{ChatModelID: "b"}).Error)
	old, err := agents.GetAgentByID(ctx, "agent", 99)
	require.NoError(t, err)
	require.Equal(t, "a", old.Config.ModelID)
	require.NoError(t, db.Model(&types.Model{}).Where("id = ?", "a").Update("enabled", false).Error)
	old.Description = "保留停用模型的已有引用"
	require.NoError(t, agents.UpdateAgent(ctx, old))
	bad := &types.CustomAgent{ID: "bad", TenantID: 99, Name: "bad", Config: types.CustomAgentConfig{ModelID: "a"}}
	require.ErrorContains(t, agents.CreateAgent(ctx, bad), "停用")
	usage, err := (&modelRepository{db: db}).GlobalUsage(ctx, "a")
	require.NoError(t, err)
	require.EqualValues(t, 1, usage.AgentTotal)
	require.Error(t, NewModelRepository(db).Delete(ctx, 1, "a"))
	// Runtime ID reads keep the original active status despite selection being disabled.
	m, err := NewModelRepository(db).GetByID(ctx, 99, "a")
	require.NoError(t, err)
	require.Equal(t, types.ModelStatusActive, m.Status)
}

func TestPlatformModelsLegacyPreparationPreservesTenantDefault(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.PlatformModelDefaults{}, &types.Tenant{}, &types.KnowledgeBase{}, &types.CustomAgent{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "legacy", DefaultSettings: &types.DefaultSettings{ChatModelID: "old"}}).Error)
	require.NoError(t, db.Create(&types.Model{ID: "old", TenantID: 1, Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive}).Error)
	a := types.CustomAgent{ID: "legacy", TenantID: 1, Name: "legacy"}
	require.NoError(t, db.Create(&a).Error)
	require.NoError(t, PreparePlatformModels(db))
	var got types.CustomAgent
	require.NoError(t, db.First(&got, "id = ?", "legacy").Error)
	require.Equal(t, "old", got.Config.ModelID)
	var builtin types.CustomAgent
	require.NoError(t, db.First(&builtin, "id = ? AND tenant_id = ?", types.BuiltinQuickAnswerID, 1).Error)
	require.Equal(t, "old", builtin.Config.ModelID)
	require.NoError(t, db.Model(&types.PlatformModelDefaults{}).Where("id = 1").Update("settings", types.DefaultSettings{ChatModelID: "new"}).Error)
	require.NoError(t, PreparePlatformModels(db))
	require.NoError(t, db.First(&got, "id = ?", "legacy").Error)
	require.Equal(t, "old", got.Config.ModelID)
}

func TestPlatformModelsScheduledReferenceBlocksDeletion(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.PlatformModelDefaults{}, &types.Tenant{}, &types.KnowledgeBase{}, &types.CustomAgent{}, &types.Automation{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1, Prepared: true}).Error)
	require.NoError(t, db.Create(&types.Automation{ID: "scheduled", ModelID: "chat", TenantID: 2}).Error)
	usage, err := (&modelRepository{db: db}).GlobalUsage(context.Background(), "chat")
	require.NoError(t, err)
	require.EqualValues(t, 1, usage.OtherReferenceTotal)
	require.True(t, usage.InUse())
	require.Error(t, NewModelRepository(db).Delete(context.Background(), 1, "chat"))
}

func TestModelAccountVisibilityRetainsOnlyExistingBindings(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.PlatformModelDefaults{}, &types.CustomAgent{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1, Prepared: true}).Error)
	m := types.Model{ID: "chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
		AccountVisibility: types.ModelAccountVisibility{Mode: types.ModelAccountVisibilityAll}}
	require.NoError(t, db.Create(&m).Error)
	ctx := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	agents := NewCustomAgentRepository(db)
	agent := &types.CustomAgent{ID: "agent", TenantID: 2, Name: "Test agent", Config: types.CustomAgentConfig{ModelID: "chat"}}
	require.NoError(t, agents.CreateAgent(ctx, agent))
	require.NoError(t, db.Model(&m).Update("account_visibility", types.ModelAccountVisibility{
		Mode: types.ModelAccountVisibilityInclude,
	}).Error)
	agent.Description = "Keep the stored model"
	require.NoError(t, agents.UpdateAgent(ctx, agent))
	agent.Config.VLMModelID = "chat"
	require.ErrorContains(t, agents.UpdateAgent(ctx, agent), "未向当前账号开放")
	stored, err := agents.GetAgentByID(ctx, agent.ID, agent.TenantID)
	require.NoError(t, err)
	require.Equal(t, "chat", stored.Config.ModelID)
	require.Empty(t, stored.Config.VLMModelID)
}
