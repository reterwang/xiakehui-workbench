package repository

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPlatformProvidedAgentsRepository(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CustomAgent{}, &types.Model{}, &types.PlatformModelDefaults{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1}).Error)
	for _, a := range []*types.CustomAgent{
		{ID: "admin-one", Name: "管理员一", TenantID: 10, CreatedBy: "admin1", PlatformProvided: true},
		{ID: "admin-two", Name: "管理员二", TenantID: 30, CreatedBy: "admin2", PlatformProvided: true},
		{ID: "private", Name: "普通用户", TenantID: 10, CreatedBy: "user"},
		{ID: "own", Name: "自己的", TenantID: 20, CreatedBy: "caller"},
	} {
		require.NoError(t, db.Create(a).Error)
	}
	repo := NewCustomAgentRepository(db)
	ctx := context.Background()
	list, err := repo.ListAgentsByTenantID(ctx, 20)
	require.NoError(t, err)
	require.Len(t, list, 3)
	for _, a := range list {
		require.EqualValues(t, 20, a.TenantID)
		require.Equal(t, a.PlatformProvided, a.IsBuiltin)
	}
	_, err = repo.GetAgentByID(ctx, "private", 20)
	require.ErrorIs(t, err, ErrCustomAgentNotFound)
	a, err := repo.GetAgentByID(ctx, "admin-one", 20)
	require.NoError(t, err)
	require.True(t, a.IsBuiltin)
	a.Name = "统一更新"
	require.NoError(t, repo.UpdateAgent(ctx, a))
	var stored types.CustomAgent
	require.NoError(t, db.First(&stored, "id = ?", "admin-one").Error)
	require.EqualValues(t, 10, stored.TenantID)
	require.Equal(t, "admin1", stored.CreatedBy)
	require.False(t, stored.IsBuiltin, "展示投影不能写回原始内置模板字段")
	require.True(t, stored.PlatformProvided)
	updated, err := repo.GetAgentByID(ctx, "admin-one", 40)
	require.NoError(t, err)
	require.Equal(t, "统一更新", updated.Name)
	require.EqualValues(t, 40, updated.TenantID)
	var count int64
	require.NoError(t, db.Model(&types.CustomAgent{}).Where("id = ?", "admin-one").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestPlatformProvidedAgentsHistoricalMigration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE users(id TEXT, is_system_admin BOOLEAN, deleted_at DATETIME);
 CREATE TABLE custom_agents(id TEXT, created_by TEXT, is_builtin BOOLEAN, deleted_at DATETIME);
 INSERT INTO users VALUES ('admin1',1,NULL),('admin2',1,NULL),('user',0,NULL),('removed',1,'2026-01-01');
 INSERT INTO custom_agents VALUES ('a','admin1',0,NULL),('b','admin2',0,NULL),('c','user',0,NULL),('d','',0,NULL),('e','removed',0,NULL),('f','admin1',1,NULL),('g','admin1',0,'2026-01-01');`).Error)
	up, err := os.ReadFile("../../../migrations/sqlite/000065_platform_agents.up.sql")
	require.NoError(t, err)
	down, err := os.ReadFile("../../../migrations/sqlite/000065_platform_agents.down.sql")
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Exec(string(up)).Error)
		var ids []string
		require.NoError(t, db.Table("custom_agents").Where("platform_provided = ?", true).Order("id").Pluck("id", &ids).Error)
		require.Equal(t, []string{"a", "b"}, ids)
		var count int64
		require.NoError(t, db.Table("custom_agents").Count(&count).Error)
		require.EqualValues(t, 7, count)
		require.NoError(t, db.Exec(string(down)).Error)
	}
}
