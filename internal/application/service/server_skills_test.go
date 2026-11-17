package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func serverToolUser(tenant uint64, user string) context.Context {
	return context.WithValue(context.WithValue(context.Background(), types.TenantIDContextKey, tenant), types.UserIDContextKey, user)
}

func TestServerSkillLegacySelectionsAndPinnedNames(t *testing.T) {
	rows := []*types.TenantSkillEntity{{Name: "example--first", OriginalName: "example", Description: "description", ServerStored: true}}
	require.Equal(t, []string{"example--first"}, resolveServerSkillSelections([]string{"example"}, rows))
	cfg := &types.AgentConfig{SkillsEnabled: true, AllowedSkills: []string{"example"}, TenantSkills: rows}
	applyPerRequestSkillScope(context.Background(), cfg, "selected", []string{"example--first"})
	require.Equal(t, []string{"example--first"}, cfg.PinnedSkillNames)
	svc := &agentService{}
	cfg.PinnedSkillNames = []string{"example"}
	require.Equal(t, "example--first", svc.resolvePinnedSkillInfos(cfg)[0].Name)
	rows = append(rows, &types.TenantSkillEntity{Name: "example--second", OriginalName: "example", ServerStored: true})
	require.Equal(t, []string{"example"}, resolveServerSkillSelections([]string{"example"}, rows), "ambiguous names must not choose a different resource")
}

func TestServerSkillCatalogWithoutSandboxAndCachedRevocation(t *testing.T) {
	db := sharedToolsDB(t)
	repo := repository.NewTenantSkillRepository(db)
	svc := NewTenantSkillService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, HostSandboxManager{})
	owner := serverToolUser(1, "manager")
	other := serverToolUser(1, "colleague")
	receiver := serverToolUser(2, "receiver")
	cat := &types.TenantSkillCatalogEntity{ID: "skill", TenantID: 1, Name: "example", CreatedBy: "manager", Enabled: true, BundleRef: "server.zip", Instructions: "Private instructions"}
	require.NoError(t, db.Create(cat).Error)
	require.Empty(t, svc.ListUsableSkills(other, 1, ""))
	require.Len(t, svc.ListUsableSkills(owner, 1, ""), 1)
	_, err := svc.resolveCatalog(other, 1, cat.ID)
	require.Error(t, err)
	require.Error(t, svc.DeleteCatalog(other, 1, cat.ID))
	grant := grantTool(t, db, types.ToolShareSkill, cat.ID)
	rows := svc.ListUsableSkills(receiver, 2, "")
	require.Len(t, rows, 1)
	require.True(t, rows[0].ServerStored)
	list, err := svc.ListCatalog(receiver, 2)
	require.NoError(t, err)
	require.Equal(t, "shared", list[0].ResourceGroup)
	require.False(t, list[0].CanManage)
	require.Error(t, svc.SetCatalogEnabled(receiver, 2, cat.ID, false))
	agent := &agentService{db: db}
	source := skills.NewTenantSkillSource(rows, nil)
	source.Authorize = func(row *types.TenantSkillEntity) error { return agent.authorizeSharedSkill(receiver, 2, row) }
	_, err = source.LoadSkillInstructions(rows[0].Name)
	require.NoError(t, err)
	require.NoError(t, db.Delete(grant).Error)
	_, err = source.LoadSkillInstructions(rows[0].Name)
	require.Error(t, err, "captured/cached rows must recheck grants")
	require.Empty(t, svc.ListUsableSkills(receiver, 2, ""))
	require.NoError(t, svc.SetCatalogEnabled(owner, 1, cat.ID, false))
	require.Empty(t, svc.ListUsableSkills(owner, 1, ""))
	require.NoError(t, svc.SetCatalogEnabled(owner, 1, cat.ID, true))
	require.Len(t, svc.ListUsableSkills(owner, 1, ""), 1)
	require.NoError(t, svc.DeleteCatalog(owner, 1, cat.ID))
	require.Empty(t, svc.ListUsableSkills(owner, 1, ""))
}

func TestServerToolsSharedMCPRejectsMutationAndRedactsConnection(t *testing.T) {
	db := sharedToolsDB(t)
	repo := repository.NewMCPServiceRepository(db)
	svc := NewMCPServiceService(repo, nil, nil)
	url := "https://example.test/mcp"
	row := &types.MCPService{ID: "mcp", TenantID: 1, CreatedBy: "manager", Name: "private", URL: &url, Enabled: true, TransportType: types.MCPTransportHTTPStreamable}
	require.NoError(t, db.Create(row).Error)
	other := serverToolUser(1, "colleague")
	receiver := serverToolUser(2, "receiver")
	_, err := svc.GetMCPServiceByID(other, 1, row.ID)
	require.Error(t, err)
	grantTool(t, db, types.ToolShareMCP, row.ID)
	_, err = svc.GetMCPServiceByID(receiver, 2, row.ID)
	require.NoError(t, err)
	require.Error(t, svc.UpdateMCPService(receiver, &types.MCPService{ID: row.ID, TenantID: 2, Name: "hijacked"}, map[string]bool{"name": true}))
	require.Error(t, svc.DeleteMCPService(receiver, 2, row.ID))
	token := "replacement"
	_, err = svc.UpdateMCPCredentials(receiver, 2, row.ID, nil, &token, nil)
	require.Error(t, err)
	require.Error(t, svc.ClearMCPCredential(receiver, 2, row.ID, "token"))
	var count int64
	require.NoError(t, db.Model(row).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestServerSkillUploadStoresOneServerVersionWithoutInstallation(t *testing.T) {
	fx := newInstallFixture(t)
	db := sharedToolsDB(t)
	repo := repository.NewTenantSkillRepository(db)
	svc := NewTenantSkillService(repo, nil, fx.svc.resolver, nil, nil, nil, nil, nil, nil, nil, nil, nil, HostSandboxManager{})
	owner := serverToolUser(1, "manager")
	archive, err := zipSkillFiles(map[string][]byte{"SKILL.md": []byte(validSkillMD), "scripts/run.py": []byte("print('ok')")})
	require.NoError(t, err)
	cat, err := svc.RegisterCatalogFromArchive(owner, 1, archive)
	require.NoError(t, err)
	require.Equal(t, "manager", cat.CreatedBy)
	require.False(t, cat.PlatformProvided)
	require.Len(t, svc.ListUsableSkills(owner, 1, ""), 1)
	files, err := svc.ListCatalogFiles(owner, 1, cat.ID)
	require.NoError(t, err)
	require.Len(t, files, 2)
	grant := grantTool(t, db, types.ToolShareSkill, cat.ID)
	receiver := serverToolUser(2, "receiver")
	content, err := svc.ReadCatalogFile(receiver, 2, cat.ID, "scripts/run.py")
	require.NoError(t, err)
	require.NotNil(t, content)
	require.NoError(t, db.Delete(grant).Error)
	_, err = svc.ReadCatalogFile(receiver, 2, cat.ID, "scripts/run.py")
	require.Error(t, err)
	oldRef := cat.BundleRef
	next, err := zipSkillFiles(map[string][]byte{"SKILL.md": []byte(validSkillMD), "scripts/run.py": []byte("print('new')")})
	require.NoError(t, err)
	updated, err := svc.RegisterCatalogFromArchive(owner, 1, next)
	require.NoError(t, err)
	require.Equal(t, cat.ID, updated.ID)
	require.NotEqual(t, oldRef, updated.BundleRef)
	require.NotEmpty(t, fx.storedBundles[oldRef], "a run pinned to the old version must retain its bytes")
	var count int64
	require.NoError(t, db.Model(&types.TenantSkillEntity{}).Count(&count).Error)
	require.Zero(t, count, "uploading must never create account installations")
	other, err := svc.RegisterCatalogFromArchive(serverToolUser(1, "colleague"), 1, archive)
	require.NoError(t, err)
	require.NotEqual(t, cat.ID, other.ID)
}
