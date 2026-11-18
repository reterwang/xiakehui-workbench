package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	sdkmcp "github.com/mark3labs/mcp-go/mcp"
	sdkserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func sharedToolsDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{IgnoreRelationshipsWhenMigrating: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.Exec("CREATE TABLE tenants (id INTEGER PRIMARY KEY, name TEXT, deleted_at DATETIME)").Error)
	require.NoError(t, db.Exec("CREATE TABLE users (id TEXT PRIMARY KEY, is_active BOOLEAN)").Error)
	require.NoError(t, db.Exec("INSERT INTO tenants (id, name) VALUES (1, 'source'), (2, 'receiver'), (3, 'outsider')").Error)
	require.NoError(t, db.Exec("INSERT INTO users VALUES ('manager', true)").Error)
	require.NoError(t, db.AutoMigrate(&types.Organization{}, &types.OrganizationTenantMember{}, &types.ToolShare{}, &types.MCPService{}, &types.TenantSkillEntity{}, &types.TenantSkillCatalogEntity{}, &types.TenantSkillRevision{}))
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX idx_skill_revision_number ON tenant_skill_revisions(catalog_id, revision) WHERE revision > 0").Error)
	require.NoError(t, db.Create(&types.Organization{ID: "space", Name: "共享空间", OwnerID: "manager", OwnerTenantID: 1}).Error)
	for _, id := range []uint64{1, 2} {
		require.NoError(t, db.Create(&types.OrganizationTenantMember{ID: uuid.NewString(), OrganizationID: "space", TenantID: id, Role: types.OrgRoleViewer}).Error)
	}
	return db
}

func grantTool(t *testing.T, db *gorm.DB, kind, id string) *types.ToolShare {
	t.Helper()
	row := &types.ToolShare{ID: uuid.NewString(), OrganizationID: "space", ResourceType: kind, ResourceID: id, SourceTenantID: 1, SharedByUserID: "manager"}
	require.NoError(t, db.Create(row).Error)
	return row
}

func TestSharedMCPUsesSourceCredentialsAndRevokesAccess(t *testing.T) {
	db := sharedToolsDB(t)
	utils.SetSSRFWhitelistFromRaw("127.0.0.1")
	t.Cleanup(utils.ResetSSRFWhitelistForTest)
	mcpServer := sdkserver.NewMCPServer("shared", "1")
	mcpServer.AddTool(sdkmcp.NewTool("echo"), func(context.Context, sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		return sdkmcp.NewToolResultText("ok"), nil
	})
	transport := sdkserver.NewStreamableHTTPServer(mcpServer, sdkserver.WithStateLess(true))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer shared-test-token" {
			w.WriteHeader(401)
			return
		}
		transport.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	manager := mcp.NewMCPManager(nil)
	t.Cleanup(manager.Shutdown)
	repo := repository.NewMCPServiceRepository(db)
	url := server.URL
	require.NoError(t, repo.Create(context.Background(), &types.MCPService{ID: "mcp", TenantID: 1, Name: "共用服务", Enabled: true, TransportType: types.MCPTransportHTTPStreamable, URL: &url, AuthConfig: &types.MCPAuthConfig{AuthType: types.MCPAuthBearer, Token: "shared-test-token"}}))
	grant := grantTool(t, db, types.ToolShareMCP, "mcp")
	svc := NewMCPServiceService(repo, manager, nil)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(2))
	row, err := svc.GetMCPServiceByID(ctx, 2, "mcp")
	require.NoError(t, err)
	require.True(t, row.Shared)
	client, err := manager.GetOrCreateClient(ctx, row)
	require.NoError(t, err)
	_, err = client.ListTools(ctx)
	require.NoError(t, err)
	_, err = client.CallTool(ctx, "echo", map[string]any{})
	require.NoError(t, err)
	raw, err := json.Marshal(dto.NewMCPServiceResponse(ctx, row))
	require.NoError(t, err)
	for _, secret := range []string{server.URL, "shared-test-token", "auth_config", "credentials"} {
		require.NotContains(t, string(raw), secret)
	}
	listed, err := svc.ListMCPServicesByIDs(ctx, 2, []string{"mcp"})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	_, err = svc.GetMCPServiceByID(ctx, 3, "mcp")
	require.Error(t, err)
	require.Error(t, svc.DeleteMCPService(ctx, 2, "mcp"))
	_, err = svc.UpdateMCPCredentials(ctx, 2, "mcp", nil, ptrShared("replacement"), nil)
	require.Error(t, err)
	// Platform defaults keep using the same source credentials even when the
	// source workspace does not participate in the receiving shared space.
	require.NoError(t, db.AutoMigrate(&repository.PlatformToolSource{}))
	require.NoError(t, db.Create(&repository.PlatformToolSource{ID: 1, TenantID: 1}).Error)
	require.NoError(t, db.Model(grant).Update("is_platform_default", true).Error)
	require.NoError(t, repository.NewOrganizationRepository(db).RemoveTenantMember(ctx, "space", 1))
	row, err = svc.GetMCPServiceByID(ctx, 2, "mcp")
	require.NoError(t, err)
	client, err = manager.GetOrCreateClient(ctx, row)
	require.NoError(t, err)
	_, err = client.CallTool(ctx, "echo", map[string]any{})
	require.NoError(t, err)
	require.NoError(t, db.Model(&types.MCPService{}).Where("id = ?", "mcp").Update("enabled", false).Error)
	row, err = svc.GetMCPServiceByID(ctx, 2, "mcp")
	require.NoError(t, err)
	require.False(t, row.Enabled)
	require.NoError(t, db.Delete(grant).Error)
	_, err = svc.GetMCPServiceByID(ctx, 2, "mcp")
	require.Error(t, err)
	owned, err := repo.GetByID(ctx, 1, "mcp")
	require.NoError(t, err)
	require.Equal(t, "shared-test-token", owned.AuthConfig.Token)
}

func ptrShared(s string) *string { return &s }

func TestSharedSkillsRequireExactInstallationAndLiveGrant(t *testing.T) {
	db := sharedToolsDB(t)
	repo := repository.NewTenantSkillRepository(db)
	require.NoError(t, db.Create(&types.TenantSkillCatalogEntity{ID: "cat", TenantID: 1, Name: "report"}).Error)
	row := &types.TenantSkillEntity{ID: "installed", CatalogID: "cat", TenantID: 1, SandboxConfigID: "image", Name: "report", Enabled: true, Status: types.SkillStatusReady, BundleSHA256: "v1"}
	require.NoError(t, db.Create(row).Error)
	grant := grantTool(t, db, types.ToolShareSkill, "cat")
	lister := repo.(interface {
		ListAvailableSkillsByConfig(context.Context, uint64, string) ([]*types.TenantSkillEntity, error)
	})
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(2))
	rows, err := lister.ListAvailableSkillsByConfig(ctx, 2, "image")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	rows, err = lister.ListAvailableSkillsByConfig(ctx, 2, "different-image")
	require.NoError(t, err)
	require.Empty(t, rows)
	rows, err = lister.ListAvailableSkillsByConfig(ctx, 3, "image")
	require.NoError(t, err)
	require.Empty(t, rows)
	agent := &agentService{db: db}
	source := agent.tenantSkillSource(ctx, &types.AgentConfig{TenantSkills: []*types.TenantSkillEntity{row}})
	_, err = source.LoadSkillInstructions("report")
	require.NoError(t, err)
	require.NoError(t, db.Model(row).Update("enabled", false).Error)
	_, err = source.LoadSkillInstructions("report")
	require.Error(t, err)
	require.NoError(t, db.Model(row).Update("enabled", true).Error)
	require.NoError(t, db.Delete(grant).Error)
	_, err = source.LoadSkillInstructions("report")
	require.Error(t, err)
	foreign, err := repo.GetSkill(ctx, 2, "image", "installed")
	require.NoError(t, err)
	require.Nil(t, foreign)
}

func TestToolShareMembershipCleanupPreventsResurrection(t *testing.T) {
	db := sharedToolsDB(t)
	grantTool(t, db, types.ToolShareMCP, "mcp")
	repo := repository.NewOrganizationRepository(db)
	ctx := context.Background()
	shares, err := repository.ListAccessibleToolShares(ctx, db, 2, types.ToolShareMCP)
	require.NoError(t, err)
	require.Len(t, shares, 1)
	require.NoError(t, repo.RemoveTenantMember(ctx, "space", 2))
	shares, err = repository.ListAccessibleToolShares(ctx, db, 2, types.ToolShareMCP)
	require.NoError(t, err)
	require.Empty(t, shares)
	require.NoError(t, repo.RemoveTenantMember(ctx, "space", 1))
	var count int64
	require.NoError(t, db.Model(&types.ToolShare{}).Count(&count).Error)
	require.Zero(t, count)
	for _, id := range []uint64{1, 2} {
		require.NoError(t, repo.AddTenantMember(ctx, &types.OrganizationTenantMember{ID: uuid.NewString(), OrganizationID: "space", TenantID: id, Role: types.OrgRoleViewer}, 0))
	}
	shares, err = repository.ListAccessibleToolShares(ctx, db, 2, types.ToolShareMCP)
	require.NoError(t, err)
	require.Empty(t, shares)
	grantTool(t, db, types.ToolShareMCP, "mcp")
	require.NoError(t, repo.Delete(ctx, "space"))
	require.NoError(t, db.Model(&types.ToolShare{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestSharedSkillsUsePlatformImageWithoutChangingOwnership(t *testing.T) {
	db := sharedToolsDB(t)
	require.NoError(t, db.AutoMigrate(&repository.PlatformInfrastructure{}, &types.TenantSandboxConfigEntity{}))
	require.NoError(t, db.Create(&repository.PlatformInfrastructure{ID: 1, TenantID: 1}).Error)
	configs := repository.NewTenantSandboxConfigRepository(db)
	cfg := usableSkillImageConfig("image", 1)
	require.NoError(t, configs.Create(context.Background(), cfg))
	svc := &TenantSkillService{configs: configs, now: nil}
	// switchImagePointer uses the configured clock; the regular constructor
	// supplies it, and this fixture keeps the same contract.
	svc.now = svc.clock()
	require.NoError(t, svc.switchImagePointer(context.Background(), 2, "image", "next", 4, skillOwnerFingerprint(cfg.Config)))
	got, err := configs.GetByID(context.Background(), 2, "image")
	require.NoError(t, err)
	require.Equal(t, uint64(1), got.TenantID)
	require.Equal(t, "next", got.Config.SkillImage.SnapshotID)
	require.NoError(t, svc.clearImagePointer(context.Background(), 2, "image", 5))
	got, err = configs.GetByID(context.Background(), 2, "image")
	require.NoError(t, err)
	require.Equal(t, uint64(1), got.TenantID)
	require.Empty(t, got.Config.SkillImage.SnapshotID)
}

func TestSharedSkillPersonalValuesUseExecutionWorkspace(t *testing.T) {
	agent := &agentService{db: &gorm.DB{}}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(2))
	resolver := agent.userEnvResolver(ctx, &types.AgentConfig{SandboxConfigID: "image", TenantSkills: []*types.TenantSkillEntity{{ID: "source-skill", Name: "report", TenantID: 1}}}).(*userEnvResolver)
	require.Equal(t, uint64(2), resolver.tenantID)
}

func TestSharedSkillCatalogShowsOnlyUsableImageAndSafeMetadata(t *testing.T) {
	db := sharedToolsDB(t)
	require.NoError(t, db.AutoMigrate(&repository.PlatformInfrastructure{}, &types.TenantSandboxConfigEntity{}))
	require.NoError(t, db.Create(&repository.PlatformInfrastructure{ID: 1, TenantID: 1}).Error)
	configs := repository.NewTenantSandboxConfigRepository(db)
	cfg := usableSkillImageConfig("image", 1)
	require.NoError(t, configs.Create(context.Background(), cfg))
	require.NoError(t, db.Create(&types.TenantSkillCatalogEntity{ID: "cat", TenantID: 1, Name: "report"}).Error)
	require.NoError(t, db.Create(&types.TenantSkillEntity{ID: "install", CatalogID: "cat", TenantID: 1, SandboxConfigID: "image", Name: "report", Status: types.SkillStatusReady, Enabled: true, Error: "private install details"}).Error)
	grantTool(t, db, types.ToolShareSkill, "cat")
	svc := &TenantSkillService{skills: repository.NewTenantSkillRepository(db), configs: configs}
	ctx := context.Background()
	rows, err := svc.ListCatalog(ctx, 2)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].Shared)
	require.Equal(t, "共享空间", rows[0].OrganizationName)
	require.Len(t, rows[0].Installations, 1)
	require.True(t, rows[0].Installations[0].Enabled)
	require.Empty(t, rows[0].Installations[0].Error)
	require.Equal(t, []string{"image"}, rows[0].InstalledOn)
	outsider, err := svc.ListCatalog(ctx, 3)
	require.NoError(t, err)
	require.Empty(t, outsider)
	cfg.Config.SkillImage.SnapshotID = ""
	require.NoError(t, configs.Update(ctx, cfg))
	rows, err = svc.ListCatalog(ctx, 2)
	require.NoError(t, err)
	require.False(t, rows[0].Installations[0].Enabled)
}
