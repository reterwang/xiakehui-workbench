package userauth

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/stretchr/testify/require"
)

func TestFeishuWikiSharedAppUsesDeviceWithoutLoginOrCallback(t *testing.T) {
	base := newTestOAuth(t)
	t.Setenv("FEISHU_WIKI_APP_ID", testApp.ID)
	t.Setenv("FEISHU_WIKI_APP_SECRET", testApp.Secret)
	t.Setenv("FEISHU_WIKI_APP_SECRET_FILE", "")
	t.Setenv("FEISHU_WIKI_OAUTH_REDIRECT_URI", "")
	s := NewConfiguredService(base.db, nil)
	app, ok := s.DefaultApp()
	require.True(t, ok)
	require.Equal(t, testApp, app)
	require.False(t, app.UsesBrowserConsent())
	_, browser := s.PlatformApp()
	require.False(t, browser)
	s.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		require.Equal(t, deviceURL, request.URL.String())
		require.NoError(t, request.ParseForm())
		require.Equal(t, testApp.ID, request.Form.Get("client_id"))
		return oauthJSONResponse(200, `{"device_code":"device","user_code":"ABCD",`+
			`"verification_uri":"https://accounts.feishu.cn/device","expires_in":600,"interval":5}`)
	})
	challenge, err := s.Start(t.Context(), 7, "alice", app)
	require.NoError(t, err)
	require.NotEmpty(t, challenge.VerificationURL)
	require.Equal(t, "expired", s.Poll(t.Context(), 8, "alice", challenge.Attempt).State)
	require.Equal(t, "expired", s.Poll(t.Context(), 7, "bob", challenge.Attempt).State)
	raw, err := json.Marshal(challenge)
	require.NoError(t, err)
	require.NotContains(t, string(raw), testApp.Secret)
	_, err = s.Start(context.Background(), 9, "alice", app)
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
}

func TestFeishuWikiSharedAppConfigurationFailsClosed(t *testing.T) {
	base := newTestOAuth(t)
	t.Setenv("FEISHU_WIKI_APP_ID", testApp.ID)
	t.Setenv("FEISHU_WIKI_APP_SECRET", "")
	t.Setenv("FEISHU_WIKI_APP_SECRET_FILE", "")
	t.Setenv("FEISHU_WIKI_OAUTH_REDIRECT_URI", "https://example.com"+CallbackPath)
	cfg := &config.Config{FeishuAuth: &config.FeishuAuthConfig{
		ClientID: "cli_other", ClientSecret: "other", TenantKey: "company",
	}}
	s := NewConfiguredService(base.db, cfg)
	_, ok := s.PlatformApp()
	require.True(t, ok)
	_, ok = s.DefaultApp()
	require.False(t, ok, "incomplete shared app must not switch to the login app")
	path := filepath.Join(t.TempDir(), "app-secret")
	require.NoError(t, os.WriteFile(path, []byte(testApp.Secret+"\n"), 0o600))
	t.Setenv("FEISHU_WIKI_APP_SECRET_FILE", path)
	s = NewConfiguredService(base.db, cfg)
	app, ok := s.DefaultApp()
	require.True(t, ok)
	require.Equal(t, testApp, app)
	t.Setenv("FEISHU_WIKI_APP_SECRET_FILE", path+"missing")
	s = NewConfiguredService(base.db, cfg)
	_, ok = s.DefaultApp()
	require.False(t, ok)
}

func TestFeishuWikiSharedGrantRetainsPersonalScope(t *testing.T) {
	s := newTestOAuth(t)
	s.sharedConfigured = true
	s.sharedApp = testApp
	app, ok := s.DefaultApp()
	require.True(t, ok)
	tokens := oauthTokens{
		AccessToken: "shared-personal-access", RefreshToken: "personal-refresh",
		ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: scopes,
	}
	row := grant{
		TenantID: 7, UserID: "alice", ClientID: app.ID, ClientFingerprint: app.fingerprint(),
		OpenID: "ou-alice", TenantKey: "company",
	}
	require.NoError(t, s.saveGrant(t.Context(), row, tokens))
	status, err := s.Status(t.Context(), 7, "alice", app)
	require.NoError(t, err)
	require.True(t, status.Authorized)
	for _, owner := range []attemptOwner{{7, "bob"}, {8, "alice"}} {
		status, err = s.Status(t.Context(), owner.TenantID, owner.UserID, app)
		require.NoError(t, err)
		require.False(t, status.Authorized)
		_, _, err = s.AccessToken(t.Context(), owner.TenantID, owner.UserID, app, "")
		require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	}
	token, expires, err := s.AccessToken(t.Context(), 7, "alice", app, "")
	require.NoError(t, err)
	require.Equal(t, tokens.AccessToken, token)
	require.True(t, expires.After(time.Now()))
}
