package userauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOneConsentRequestsEveryDocumentScopeWithoutUnrelatedBusinessScopes(t *testing.T) {
	s := newTestOAuth(t)
	s.sharedConfigured, s.sharedApp = true, testApp
	ctx := context.Background()
	enabled, err := normalizeConsentScopes(append(strings.Fields(scopes), documentScopes()...))
	require.NoError(t, err)
	wanted := slices.Clone(enabled)
	enabled = append(enabled,
		"im:message:read", "calendar:calendar:read", "approval:instance:read", "mail:user_mailbox:read")
	row := grant{
		TenantID: 7, UserID: "alice", ClientID: testApp.ID, ClientFingerprint: testApp.fingerprint(),
		OpenID: "ou-alice", TenantKey: "company", AccountName: "Alice",
	}
	require.NoError(t, s.saveGrant(ctx, row, oauthTokens{
		AccessToken: "legacy-access", RefreshToken: "legacy-refresh", ExpiresIn: 7200, RefreshExpiresIn: 86400,
	}))
	var requested []string
	dropScope := false
	s.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(r.URL.Path, "tenant_access_token"):
			return oauthJSONResponse(200, `{"code":0,"tenant_access_token":"metadata-only"}`)
		case strings.Contains(r.URL.Path, "/application/v6/"):
			entries := []map[string]any{{"scope": "tenant:admin", "token_types": []string{"tenant"}}}
			for _, scope := range enabled {
				entries = append(entries, map[string]any{"scope": scope, "token_types": []string{"user"}})
			}
			body, _ := json.Marshal(map[string]any{
				"code": 0, "data": map[string]any{"app": map[string]any{"scopes": entries}},
			})
			return oauthJSONResponse(200, string(body))
		case r.URL.String() == deviceURL:
			require.NoError(t, r.ParseForm())
			requested = strings.Fields(r.Form.Get("scope"))
			require.ElementsMatch(t, wanted, requested)
			require.NotContains(t, requested, "tenant:admin")
			require.NotContains(t, requested, "im:message:read")
			require.NotContains(t, requested, "calendar:calendar:read")
			require.NotContains(t, requested, "approval:instance:read")
			require.NotContains(t, requested, "mail:user_mailbox:read")
			return oauthJSONResponse(200, `{"device_code":"fixture-device","user_code":"TEST",
				"verification_uri":"https://accounts.feishu.cn/device","expires_in":600,"interval":1}`)
		case r.URL.String() == tokenURL:
			granted := append(slices.Clone(requested), "im:message:read", "calendar:calendar:read")
			if dropScope {
				granted = slices.DeleteFunc(granted, func(scope string) bool { return scope == "docx:document:create" })
			}
			body, _ := json.Marshal(oauthTokens{
				AccessToken: "full-access", RefreshToken: "full-refresh",
				ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: strings.Join(granted, " "),
			})
			return oauthJSONResponse(200, string(body))
		case r.URL.String() == profileURL:
			return oauthJSONResponse(200, `{"code":0,"data":{
				"open_id":"ou-alice","tenant_key":"company","name":"Alice"}}`)
		default:
			t.Fatalf("unexpected provider request: %s", r.URL.Path)
			return nil, nil
		}
	})
	status, err := s.DocumentStatus(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, status.Authorized, "legacy data source binding is preserved")
	require.False(t, status.AuthorizationComplete, "unknown legacy scope coverage is never called complete")
	require.Contains(t, status.MissingScopes, "docx:document:create")
	require.Empty(t, status.ApplicationMissingScopes)
	for _, scope := range []string{
		"im:message:read", "calendar:calendar:read", "approval:instance:read", "mail:user_mailbox:read",
	} {
		require.Contains(t, status.AvailableUserScopes, scope)
		require.NotContains(t, status.RequiredScopes, scope)
		require.NotContains(t, status.MissingScopes, scope)
	}
	require.NotContains(t, status.AvailableUserScopes, "tenant:admin")
	require.NotContains(t, status.AvailableUserScopes, "offline_access")
	require.NoError(t, s.db.Model(&row).Update("granted_scopes", "im:message:read calendar:calendar:read").Error)
	startAndPoll := func() PollResult {
		challenge, err := s.StartPersonalConsent(ctx, 7, "alice", "", "", nil)
		require.NoError(t, err)
		attempt := s.pending[attemptOwner{7, "alice"}]
		attempt.mu.Lock()
		attempt.nextPoll = time.Now().Add(-time.Second)
		attempt.mu.Unlock()
		return s.Poll(ctx, 7, "alice", challenge.Device.Attempt)
	}
	dropScope = true
	require.Equal(t, "failed", startAndPoll().State, "a partial grant must not replace the existing grant")
	stored, err := s.load(s.db, 7, "alice", testApp)
	require.NoError(t, err)
	require.Equal(t, "im:message:read calendar:calendar:read", stored.GrantedScopes)
	dropScope = false
	require.Equal(t, "authorized", startAndPoll().State)
	status, err = s.DocumentStatus(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, status.AuthorizationComplete)
	require.Empty(t, status.MissingScopes)
	require.NotContains(t, status.RequiredScopes, "offline_access")
	require.Contains(t, status.Scopes, "docx:document:create")
	enabled = append(enabled, "calendar:calendar.event:create")
	status, err = s.DocumentStatus(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, status.AuthorizationComplete, "unrelated permissions do not become required")
	enabled = append(enabled, "drive:file.version:read")
	status, err = s.DocumentStatus(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.False(t, status.AuthorizationComplete, "new app permissions require fresh consent")
	require.Equal(t, []string{"drive:file.version:read"}, status.MissingScopes)
	enabled = slices.DeleteFunc(enabled, func(scope string) bool { return scope == "docx:document:create" })
	status, err = s.DocumentStatus(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.Contains(t, status.ApplicationMissingScopes, "docx:document:create")
	require.NotContains(t, status.MissingScopes, "docx:document:create")
	s.client.Transport = testTransport(func(*http.Request) (*http.Response, error) {
		return oauthJSONResponse(500, `{"code":1}`)
	})
	status, err = s.DocumentStatus(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, status.Authorized)
	require.False(t, status.AuthorizationComplete)
	require.NotEmpty(t, status.ScopeCheckError)
	require.Empty(t, status.AvailableUserScopes)
}

func TestDocumentCatalogAndBrowserConsentExcludeOtherBusinessDomains(t *testing.T) {
	require.NotEmpty(t, documentScopes())
	for _, scope := range documentScopes() {
		require.True(t, consentScopePattern.MatchString(scope))
		require.True(t, IsDocumentScope(scope), scope)
	}
	t.Setenv("FEISHU_WIKI_OAUTH_REDIRECT_URI", "http://localhost:5173"+CallbackPath)
	s := NewConfiguredService(newTestOAuth(t).db, &config.Config{FeishuAuth: &config.FeishuAuthConfig{
		ClientID: testApp.ID, ClientSecret: testApp.Secret, TenantKey: "company",
	}})
	s.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			return oauthJSONResponse(200, `{"code":0,"tenant_access_token":"metadata-only"}`)
		}
		return oauthJSONResponse(200, `{"code":0,"data":{"app":{"scopes":[
			{"scope":"docx:document:create","token_types":["user"]},
			{"scope":"drive:file:read","token_types":["user"]},
			{"scope":"im:message:read","token_types":["user"]},
			{"scope":"docx:document","token_types":["tenant"]}
		]}}}`)
	})
	challenge, err := s.StartPersonalConsent(context.Background(), 7, "alice", "http://localhost:5173", "", nil)
	require.NoError(t, err)
	parsed, err := url.Parse(challenge.Browser.AuthorizationURL)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"offline_access", "docx:document:create", "drive:file:read"},
		strings.Fields(parsed.Query().Get("scope")))
}
