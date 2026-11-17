package repository

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func toolUser(tenant uint64, user string) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenant)
	return context.WithValue(ctx, types.UserIDContextKey, user)
}

func TestServerToolsPrivateSharedPlatformAndRevocation(t *testing.T) {
	db := platformToolsDB(t)
	require.NoError(t, db.Create(&types.Organization{ID: "org", Name: "org", OwnerTenantID: 1, OwnerID: "admin"}).Error)
	for _, tenant := range []uint64{1, 2} {
		require.NoError(t, db.Create(&types.OrganizationTenantMember{ID: uuid.NewString(), OrganizationID: "org", TenantID: tenant, Role: types.OrgRoleViewer}).Error)
	}
	for _, id := range []string{"private", "shared", "platform"} {
		require.NoError(t, db.Create(&types.MCPService{ID: id, TenantID: 1, CreatedBy: "alice", Name: id, Enabled: true, PlatformProvided: id == "platform"}).Error)
		require.NoError(t, db.Create(&types.TenantSkillCatalogEntity{ID: id, TenantID: 1, CreatedBy: "alice", Name: "same", Enabled: true, PlatformProvided: id == "platform", BundleRef: "server://" + id}).Error)
	}
	repo := NewMCPServiceRepository(db)
	skills := NewTenantSkillRepository(db).(interface {
		ListServerSkills(context.Context, uint64) ([]*types.TenantSkillEntity, error)
	})
	for _, kind := range []string{types.ToolShareMCP, types.ToolShareSkill} {
		require.NoError(t, db.Create(&types.ToolShare{ID: uuid.NewString(), OrganizationID: "org", SourceTenantID: 1, ResourceType: kind, ResourceID: "shared", SharedByUserID: "alice"}).Error)
	}
	cases := []struct {
		tenant uint64
		user   string
		count  int
	}{{1, "alice", 3}, {1, "bob", 2}, {2, "carol", 2}, {3, "outsider", 1}}
	for _, tc := range cases {
		t.Run(tc.user, func(t *testing.T) {
			ctx := toolUser(tc.tenant, tc.user)
			rows, err := repo.List(ctx, tc.tenant)
			require.NoError(t, err)
			require.Len(t, rows, tc.count)
			definitions, err := skills.ListServerSkills(ctx, tc.tenant)
			require.NoError(t, err)
			require.Len(t, definitions, tc.count)
			if tc.user != "alice" {
				row, err := repo.GetByID(ctx, tc.tenant, "private")
				require.NoError(t, err)
				require.Nil(t, row)
				require.False(t, CanManageTool(ctx, "alice", false))
			}
		})
	}
	ctx := toolUser(2, "carol")
	definitions, err := skills.ListServerSkills(ctx, 2)
	require.NoError(t, err)
	require.NotEqual(t, definitions[0].Name, definitions[1].Name, "same names must never shadow")
	stable := RuntimeSkillName(&types.TenantSkillCatalogEntity{ID: "shared", Name: "same"})
	require.NoError(t, db.Where("resource_id = ?", "shared").Delete(&types.ToolShare{}).Error)
	rows, err := repo.List(ctx, 2)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	_, err = repo.GetByID(ctx, 2, "private")
	require.NoError(t, err)
	require.Equal(t, stable, RuntimeSkillName(&types.TenantSkillCatalogEntity{ID: "shared", Name: "same"}))
	require.Equal(t, "mine", ToolGroup(ctx, db, types.ToolShareSkill, "shared", false))
	// Changing execution scope for a shared agent cannot borrow the owner's grants.
	switched := types.WithExecutionTenant(toolUser(3, "outsider"), 1)
	rows, err = repo.List(switched, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	// A non-human principal cannot impersonate a human via UserID.
	api := types.WithPrincipal(toolUser(1, "alice"), types.Principal{Type: types.PrincipalAPITenant, ID: "api"})
	rows, err = repo.List(api, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.False(t, CanManageTool(api, "alice", false))
	admin := context.WithValue(toolUser(3, "admin"), types.SystemAdminContextKey, true)
	require.True(t, CanManageTool(admin, "alice", true))
	require.False(t, CanManageTool(admin, "alice", false))
}

func TestServerToolsMigrationPreservesAndIsolatesHistoricalOwnership(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	require.NoError(t, db.Exec(`CREATE TABLE users(id TEXT,tenant_id BIGINT,is_system_admin BOOLEAN,is_active BOOLEAN,deleted_at DATETIME);
 CREATE TABLE tool_shares(resource_type TEXT,resource_id TEXT,shared_by_user_id TEXT);
 CREATE TABLE platform_tool_sources(id INTEGER,tenant_id BIGINT);
 CREATE TABLE tenant_skill_catalog(id TEXT PRIMARY KEY,tenant_id BIGINT,name TEXT,deleted_at DATETIME);
 CREATE UNIQUE INDEX uq_tenant_skill_catalog_name ON tenant_skill_catalog(tenant_id,name) WHERE deleted_at IS NULL;
 CREATE TABLE mcp_services(id TEXT PRIMARY KEY,tenant_id BIGINT);
 INSERT INTO users VALUES('alice',1,false,true,NULL),('bob',2,false,true,NULL),('carol',2,false,true,NULL),('admin',3,true,true,NULL);
 INSERT INTO tenant_skill_catalog VALUES('single',1,'one',NULL),('ambiguous',2,'two',NULL),('builtin',3,'three',NULL);
 INSERT INTO mcp_services VALUES('single',1),('ambiguous',2),('builtin',3);
 INSERT INTO platform_tool_sources VALUES(1,3);`).Error)
	up, err := os.ReadFile(filepath.Join("../../../migrations/sqlite/000064_server_tool_access.up.sql"))
	require.NoError(t, err)
	down, err := os.ReadFile(filepath.Join("../../../migrations/sqlite/000064_server_tool_access.down.sql"))
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Exec(string(up)).Error)
		var rows []struct {
			ID               string
			CreatedBy        string
			PlatformProvided bool
		}
		require.NoError(t, db.Table("tenant_skill_catalog").Order("id").Find(&rows).Error)
		require.Len(t, rows, 3)
		require.Empty(t, rows[0].CreatedBy)
		require.True(t, rows[1].PlatformProvided)
		require.Equal(t, "alice", rows[2].CreatedBy)
		require.NoError(t, db.Exec(string(down)).Error)
	}
}
