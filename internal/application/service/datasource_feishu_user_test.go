package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/wiki"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestFeishuWikiDataSourceUsesTheConfiguratorAndKeepsExistingDocuments(t *testing.T) {
	const tenantID uint64 = 7
	const parentURL = "https://team.feishu.cn/wiki/parent-node"
	newConfig := func() *types.DataSourceConfig {
		return &types.DataSourceConfig{
			Type: types.ConnectorTypeFeishu, ResourceIDs: []string{"12345:parent-node"},
			Settings:    map[string]interface{}{"parse_mode": "blocks", feishuWikiParentURL: parentURL},
			Credentials: map[string]interface{}{"app_id": "cli_fixture", "app_secret": "fixture-secret"},
		}
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
	ctx = context.WithValue(ctx, types.UserIDContextKey, "configurator")
	web := types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	tokens := &testFeishuWikiTokens{}
	service := &DataSourceService{feishuWikiOAuth: tokens}
	source := &types.DataSource{TenantID: tenantID, Type: types.ConnectorTypeFeishu, SyncDeletions: true}

	err := service.prepareFeishuUserSource(ctx, source, nil, newConfig(), nil)
	require.Error(t, err)
	err = service.prepareFeishuUserSource(web, source, nil, newConfig(), nil)
	require.NoError(t, err)
	require.Equal(t, "configurator", source.FeishuUserID)
	require.False(t, source.SyncDeletions)
	require.Equal(t, types.SyncModeIncremental, source.SyncMode)
	require.Equal(t, types.ConflictStrategyOverwrite, source.ConflictStrategy)
	saved, err := source.ParseConfig()
	require.NoError(t, err)
	require.Equal(t, "cli_fixture", saved.Credentials["app_id"])
	require.Equal(t, "fixture-secret", saved.Credentials["app_secret"])
	require.NotContains(t, saved.Settings, "parse_mode")
	require.Equal(t, parentURL, saved.Settings[feishuWikiParentURL])

	otherAdmin := context.WithValue(web, types.UserIDContextKey, "other-admin")
	provider := core.UserTokenProviderFromContext(service.dataSourceContext(otherAdmin, source, saved))
	require.NotNil(t, provider)
	_, _, err = provider(otherAdmin, "")
	require.NoError(t, err)
	require.Equal(t, tenantID, tokens.tenantID)
	require.Equal(t, "configurator", tokens.userID)
	require.Equal(t, "cli_fixture", tokens.app.ID)

	update := &types.DataSource{TenantID: tenantID, Type: types.ConnectorTypeFeishu}
	err = service.prepareFeishuUserSource(otherAdmin, update, source, newConfig(), saved)
	require.ErrorContains(t, err, "绑定此数据源的配置者")
	legacy := *source
	legacy.FeishuUserID = ""
	changed := newConfig()
	err = service.prepareFeishuUserSource(web, update, &legacy, changed, saved)
	require.NoError(t, err)
	require.Equal(t, true, changed.Settings[feishuSettingResyncRequired])
	changed = newConfig()
	delete(changed.Settings, feishuWikiParentURL)
	links := []string{parentURL, "https://team.feishu.cn/wiki/second-parent"}
	changed.Settings[types.FeishuWikiParentURLsSetting] = links
	changed.ResourceIDs = append(changed.ResourceIDs, "12345:second-parent")
	require.NoError(t, service.prepareFeishuUserSource(web, update, source, changed, saved))
	require.Equal(t, true, changed.Settings[feishuSettingResyncRequired])
	updated, err := update.ParseConfig()
	require.NoError(t, err)
	savedLinks, err := updated.FeishuWikiParentURLs()
	require.NoError(t, err)
	require.Equal(t, links, savedLinks)
	require.Equal(t, "configurator", update.FeishuUserID)
}

func TestFeishuWikiNeverFallsBackToAppIdentity(t *testing.T) {
	connector := wiki.NewConnector(core.RegionFeishu)
	config := &types.DataSourceConfig{
		Type:        types.ConnectorTypeFeishu,
		Credentials: map[string]interface{}{"app_id": "cli_fixture", "app_secret": "fixture-secret"},
		ResourceIDs: []string{"12345:parent-node"},
		Settings:    map[string]interface{}{feishuWikiParentURL: "https://team.feishu.cn/wiki/parent-node"},
	}
	ctx := t.Context()
	require.ErrorIs(t, connector.Validate(ctx, config), datasource.ErrFeishuUserReauthorization)
	_, err := connector.FetchStream(ctx, config, nil, &feishuUpgradeHandler{})
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	source := &types.DataSource{Type: types.ConnectorTypeFeishu, TenantID: 7}
	service := &DataSourceService{}
	_, err = connector.FetchStream(service.dataSourceContext(ctx, source, config), config, nil, &feishuUpgradeHandler{})
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
}

type testFeishuWikiTokens struct {
	tenantID uint64
	userID   string
	app      userauth.App
}

type sharedFeishuWikiTokens struct {
	testFeishuWikiTokens
	configured bool
}

func (tokens *sharedFeishuWikiTokens) DefaultApp() (userauth.App, bool) {
	return userauth.App{ID: "cli_shared", Secret: "server-only-secret"}, tokens.configured
}

func TestFeishuWikiSharedAppKeepsCredentialsServerSideAndPreservesLegacy(t *testing.T) {
	tokens := &sharedFeishuWikiTokens{configured: true}
	s := &DataSourceService{feishuWikiOAuth: tokens}
	app, err := s.feishuWikiApp(nil)
	require.NoError(t, err)
	require.Equal(t, "cli_shared", app.ID)
	legacy := map[string]interface{}{"app_id": "cli_legacy", "app_secret": "legacy-secret"}
	app, err = s.feishuWikiApp(legacy)
	require.NoError(t, err)
	require.Equal(t, "cli_legacy", app.ID)
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "alice")
	ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	cfg := &types.DataSourceConfig{
		Type: types.ConnectorTypeFeishu, ResourceIDs: []string{"space:parent"},
		Settings: map[string]interface{}{feishuWikiParentURL: "https://team.feishu.cn/wiki/parent"},
	}
	ds := &types.DataSource{TenantID: 7, Type: types.ConnectorTypeFeishu}
	require.NoError(t, s.prepareFeishuUserSource(ctx, ds, nil, cfg, nil))
	saved, err := ds.ParseConfig()
	require.NoError(t, err)
	require.Empty(t, saved.Credentials)
	require.Equal(t, "alice", ds.FeishuUserID)
	provider := core.UserTokenProviderFromContext(s.dataSourceContext(ctx, ds, saved))
	_, _, err = provider(ctx, "")
	require.NoError(t, err)
	require.Equal(t, "alice", tokens.userID)
	require.Equal(t, "cli_shared", tokens.app.ID)
	tokens.configured = false
	_, err = s.feishuWikiApp(nil)
	require.ErrorIs(t, err, datasource.ErrFeishuOAuthUnavailable)
	app, err = s.feishuWikiApp(legacy)
	require.NoError(t, err)
	require.Equal(t, "cli_legacy", app.ID)
}

func (tokens *testFeishuWikiTokens) AccessToken(
	_ context.Context, tenantID uint64, userID string, app userauth.App, _ string,
) (string, time.Time, error) {
	tokens.tenantID = tenantID
	tokens.userID = userID
	tokens.app = app
	return "personal-test-token", time.Now().Add(time.Hour), nil
}
