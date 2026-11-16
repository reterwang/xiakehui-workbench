package repository

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func platformToolsDB(t *testing.T) *gorm.DB {
	t.Helper()
	var dialector gorm.Dialector = sqlite.Open("file:" + uuid.NewString() + "?mode=memory&cache=shared")
	if dsn := os.Getenv("WEKNORA_TOOL_SHARE_TEST_DSN"); dsn != "" {
		dialector = postgres.Open(dsn)
	}
	db, err := gorm.Open(dialector, &gorm.Config{IgnoreRelationshipsWhenMigrating: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if db.Name() == "postgres" {
		var database string
		require.NoError(t, db.Raw("SELECT current_database()").Scan(&database).Error)
		require.Equal(t, "weknora_tool_share_test", database, "refuse to reset any other database")
		require.NoError(t, db.Exec("DROP SCHEMA public CASCADE; CREATE SCHEMA public").Error)
	}
	require.NoError(t, db.Exec("CREATE TABLE tenants (id BIGINT PRIMARY KEY, name TEXT, deleted_at TIMESTAMP)").Error)
	require.NoError(t, db.Exec("CREATE TABLE users (id VARCHAR(36) PRIMARY KEY, username TEXT, tenant_id BIGINT, is_system_admin BOOLEAN, is_active BOOLEAN, created_at TIMESTAMP, deleted_at TIMESTAMP)").Error)
	require.NoError(t, db.Exec("INSERT INTO tenants (id,name) VALUES (1,'platform'),(2,'member'),(3,'outsider')").Error)
	require.NoError(t, db.Exec("INSERT INTO users (id,username,tenant_id,is_system_admin,is_active) VALUES ('admin','root',1,true,true),('other','other',2,true,true)").Error)
	require.NoError(t, db.AutoMigrate(&PlatformInfrastructure{}, &PlatformToolSource{}, &types.Organization{}, &types.OrganizationTenantMember{}, &types.ToolShare{}, &types.MCPService{}, &types.TenantSkillCatalogEntity{}))
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX tool_share_unique ON tool_shares(organization_id,resource_type,resource_id,source_tenant_id)").Error)
	require.NoError(t, db.Create(&PlatformInfrastructure{ID: 1, TenantID: 3}).Error)
	require.NoError(t, db.Create(&PlatformToolSource{ID: 1, TenantID: 1}).Error)
	return db
}

func createPlatformOrg(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	require.NoError(t, NewOrganizationRepository(db).Create(context.Background(), &types.Organization{ID: id, Name: id, InviteCode: id, OwnerID: "other", OwnerTenantID: 2}))
}

func accessiblePlatformCount(t *testing.T, db *gorm.DB, tenant uint64, kind string, count int) {
	t.Helper()
	rows, err := ListAccessibleToolShares(context.Background(), db, tenant, kind)
	require.NoError(t, err)
	require.Len(t, rows, count)
}

func TestPlatformToolDefaultsCoverNewSpacesAndTools(t *testing.T) {
	db := platformToolsDB(t)
	ctx := context.Background()
	mcp := NewMCPServiceRepository(db)
	skills := NewTenantSkillRepository(db)
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "early", Name: "early", TenantID: 1}))
	var count int64
	require.NoError(t, db.Model(&types.ToolShare{}).Count(&count).Error)
	require.Zero(t, count, "no shared space means no grants")
	createPlatformOrg(t, db, "a")
	createPlatformOrg(t, db, "b")
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "late", Name: "late", TenantID: 1}))
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "builtin", Name: "builtin", TenantID: 1, IsBuiltin: true}))
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "personal", Name: "personal", TenantID: 2}))
	require.NoError(t, skills.CreateCatalog(ctx, &types.TenantSkillCatalogEntity{ID: "skill", Name: "skill", TenantID: 1}))
	require.NoError(t, skills.CreateCatalog(ctx, &types.TenantSkillCatalogEntity{ID: "private", Name: "private", TenantID: 2}))
	createPlatformOrg(t, db, "c")
	var grants []types.ToolShare
	require.NoError(t, db.Find(&grants).Error)
	require.Len(t, grants, 9)
	for _, row := range grants {
		require.True(t, row.IsPlatformDefault)
		require.Equal(t, uint64(1), row.SourceTenantID)
		require.Equal(t, "admin", row.SharedByUserID)
	}
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 0)
	require.NoError(t, NewOrganizationRepository(db).AddTenantMember(ctx, &types.OrganizationTenantMember{ID: "join", OrganizationID: "a", TenantID: 2, Role: types.OrgRoleViewer}, 0))
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 2)
	accessiblePlatformCount(t, db, 2, types.ToolShareSkill, 1)
	accessiblePlatformCount(t, db, 3, types.ToolShareMCP, 0)
	require.NoError(t, db.Model(&types.OrganizationTenantMember{}).Where("tenant_id = ?", 1).Count(&count).Error)
	require.Zero(t, count, "source must not become a member")
	// Forging a default flag for another source does not grant the exception.
	require.NoError(t, db.Create(&types.ToolShare{ID: "fake", OrganizationID: "a", ResourceType: types.ToolShareMCP, ResourceID: "foreign", SourceTenantID: 3, SharedByUserID: "other", IsPlatformDefault: true}).Error)
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 2)
	require.NoError(t, NewOrganizationRepository(db).RemoveTenantMember(ctx, "a", 2))
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 0)
}

func TestPlatformToolDefaultsPinOnlyRootIndependentlyOfSandbox(t *testing.T) {
	db := platformToolsDB(t)
	require.NoError(t, db.Delete(&PlatformToolSource{}, 1).Error)
	source, err := platformToolSource(db)
	require.NoError(t, err)
	require.EqualValues(t, 1, source)
	var infrastructure PlatformInfrastructure
	require.NoError(t, db.First(&infrastructure, 1).Error)
	require.EqualValues(t, 3, infrastructure.TenantID, "global sandbox source must stay unchanged")
	require.NoError(t, db.Exec("UPDATE users SET tenant_id=2 WHERE username='root'").Error)
	source, err = platformToolSource(db)
	require.NoError(t, err)
	require.EqualValues(t, 1, source, "browsing or account changes must not silently republish a different workspace")
}

func TestPlatformToolDefaultsKeepCancellationAndManualMembership(t *testing.T) {
	db := platformToolsDB(t)
	ctx := context.Background()
	createPlatformOrg(t, db, "a")
	repo := NewOrganizationRepository(db)
	for _, tenant := range []uint64{1, 2} {
		require.NoError(t, repo.AddTenantMember(ctx, &types.OrganizationTenantMember{ID: uuid.NewString(), OrganizationID: "a", TenantID: tenant, Role: types.OrgRoleViewer}, 0))
	}
	mcp := NewMCPServiceRepository(db)
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "default", Name: "default", TenantID: 1}))
	require.NoError(t, db.Create(&types.ToolShare{ID: "manual", OrganizationID: "a", ResourceType: types.ToolShareMCP, ResourceID: "manual", SourceTenantID: 1, SharedByUserID: "admin"}).Error)
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 2)
	require.NoError(t, repo.RemoveTenantMember(ctx, "a", 1))
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 1)
	require.NoError(t, db.Where("resource_id = ?", "default").Delete(&types.ToolShare{}).Error)
	require.NoError(t, PreparePlatformInfrastructure(db))
	createPlatformOrg(t, db, "b")
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "next", Name: "next", TenantID: 1}))
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 1)
	var count int64
	require.NoError(t, db.Model(&types.ToolShare{}).Where("organization_id = ? AND resource_id = ?", "a", "default").Count(&count).Error)
	require.Zero(t, count, "unrelated creates and restarts must not restore a cancellation")
	require.NoError(t, repo.Delete(ctx, "a"))
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 0)
}

func TestPlatformToolDefaultsRollBackOnGrantFailure(t *testing.T) {
	if os.Getenv("WEKNORA_TOOL_SHARE_TEST_DSN") != "" {
		t.Skip("SQLite failure injection")
	}
	db := platformToolsDB(t)
	ctx := context.Background()
	createPlatformOrg(t, db, "a")
	require.NoError(t, db.Exec("CREATE TRIGGER reject_share BEFORE INSERT ON tool_shares BEGIN SELECT RAISE(ABORT,'grant failed'); END").Error)
	mcp := NewMCPServiceRepository(db)
	require.ErrorContains(t, mcp.Create(ctx, &types.MCPService{ID: "failed", Name: "failed", TenantID: 1}), "grant failed")
	var count int64
	require.NoError(t, db.Model(&types.MCPService{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Exec("DROP TRIGGER reject_share").Error)
	require.NoError(t, mcp.Create(ctx, &types.MCPService{ID: "ok", Name: "ok", TenantID: 1}))
	require.NoError(t, db.Exec("CREATE TRIGGER reject_share BEFORE INSERT ON tool_shares BEGIN SELECT RAISE(ABORT,'grant failed'); END").Error)
	require.ErrorContains(t, NewOrganizationRepository(db).Create(ctx, &types.Organization{ID: "failed", Name: "failed", InviteCode: "failed", OwnerID: "other", OwnerTenantID: 2}), "grant failed")
	require.NoError(t, db.Model(&types.Organization{}).Where("id = ?", "failed").Count(&count).Error)
	require.Zero(t, count)
}

func TestPlatformToolDefaultsMigrationBackfillsExistingResources(t *testing.T) {
	db := platformToolsDB(t)
	ctx := context.Background()
	createPlatformOrg(t, db, "a")
	for _, row := range []types.MCPService{
		{ID: "public", Name: "public", TenantID: 1},
		{ID: "removed", Name: "removed", TenantID: 1},
		{ID: "builtin", Name: "builtin", TenantID: 1, IsBuiltin: true},
		{ID: "private", Name: "private", TenantID: 2},
	} {
		require.NoError(t, db.Create(&row).Error)
	}
	require.NoError(t, db.Delete(&types.MCPService{}, "id = ?", "removed").Error)
	require.NoError(t, db.Create(&types.TenantSkillCatalogEntity{ID: "skill", Name: "skill", TenantID: 1}).Error)
	require.NoError(t, db.Create(&types.ToolShare{ID: "existing", OrganizationID: "a", ResourceType: types.ToolShareMCP, ResourceID: "public", SourceTenantID: 1, SharedByUserID: "other"}).Error)
	dir, version := "sqlite", "000063"
	if db.Name() == "postgres" {
		dir, version = "versioned", "000146"
	}
	for _, suffix := range []string{"down", "up", "down", "up"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", dir, version+"_platform_tool_defaults."+suffix+".sql"))
		require.NoError(t, err)
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(sql)).Error }))
	}
	var rows []types.ToolShare
	require.NoError(t, db.Order("resource_type").Find(&rows).Error)
	require.Len(t, rows, 2)
	require.True(t, rows[0].IsPlatformDefault)
	require.Equal(t, "existing", rows[0].ID)
	require.Equal(t, "other", rows[0].SharedByUserID, "existing OAuth delegator must be preserved")
	require.True(t, rows[1].IsPlatformDefault)
	require.NoError(t, NewOrganizationRepository(db).AddTenantMember(ctx, &types.OrganizationTenantMember{ID: "join", OrganizationID: "a", TenantID: 2, Role: types.OrgRoleViewer}, 0))
	accessiblePlatformCount(t, db, 2, types.ToolShareMCP, 1)
}

func TestPlatformToolDefaultsConcurrentSpaceAndResource(t *testing.T) {
	if os.Getenv("WEKNORA_TOOL_SHARE_TEST_DSN") == "" {
		t.Skip("PostgreSQL row-lock regression")
	}
	db := platformToolsDB(t)
	ctx := context.Background()
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		errs <- NewOrganizationRepository(db).Create(ctx, &types.Organization{ID: "race", Name: "race", OwnerID: "other", OwnerTenantID: 2})
	}()
	go func() {
		defer wg.Done()
		<-start
		errs <- NewMCPServiceRepository(db).Create(ctx, &types.MCPService{ID: "race", Name: "race", TenantID: 1})
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var count int64
	require.NoError(t, db.Model(&types.ToolShare{}).Where("organization_id = ? AND resource_id = ?", "race", "race").Count(&count).Error)
	require.EqualValues(t, 1, count)
}
