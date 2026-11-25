package userauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/stretchr/testify/require"
)

func TestFeishuWikiBrowserConsentBindsVerifierUserAndCompany(t *testing.T) {
	ctx := context.Background()
	const origin = "http://localhost:5173"
	t.Setenv("FEISHU_WIKI_OAUTH_REDIRECT_URI", origin+CallbackPath)
	service := NewConfiguredService(newTestOAuth(t).db, &config.Config{FeishuAuth: &config.FeishuAuthConfig{
		ClientID: testApp.ID, ClientSecret: testApp.Secret, TenantKey: "company",
	}})
	app, configured := service.PlatformApp()
	require.True(t, configured)
	require.False(t, service.SecureBrowserCookie())
	company := "other-company"
	var expectedVerifier string
	service.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case tokenURL:
			require.Equal(t, "application/json", request.Header.Get("Content-Type"))
			var payload map[string]string
			require.NoError(t, json.NewDecoder(request.Body).Decode(&payload))
			require.Equal(t, "authorization_code", payload["grant_type"])
			require.Equal(t, expectedVerifier, payload["code_verifier"])
			require.Equal(t, origin+CallbackPath, payload["redirect_uri"])
			require.Equal(t, testApp.ID, payload["client_id"])
			body, err := json.Marshal(oauthTokens{
				AccessToken: "browser-access", RefreshToken: "browser-refresh",
				ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: scopes,
			})
			require.NoError(t, err)
			return oauthJSONResponse(http.StatusOK, string(body))
		case profileURL:
			require.Equal(t, "Bearer browser-access", request.Header.Get("Authorization"))
			profile := `{"data":{"open_id":"ou-alice","tenant_key":"` + company + `","name":"Alice"}}`
			return oauthJSONResponse(http.StatusOK, profile)
		default:
			t.Fatalf("unexpected OAuth endpoint %s", request.URL.Path)
			return nil, nil
		}
	})
	_, _, err := service.StartBrowser(ctx, 7, "alice", "https://unrelated.example.com")
	require.Error(t, err)
	start := func() (BrowserChallenge, string) {
		challenge, verifier, err := service.StartBrowser(ctx, 7, "alice", origin)
		require.NoError(t, err)
		authorization, err := url.Parse(challenge.AuthorizationURL)
		require.NoError(t, err)
		require.Equal(t, browserChallengeFor(verifier), authorization.Query().Get("code_challenge"))
		require.Equal(t, "S256", authorization.Query().Get("code_challenge_method"))
		expectedVerifier = verifier
		return challenge, authorization.Query().Get("state")
	}
	challenge, state := start()
	require.Equal(t, "pending", service.Poll(ctx, 7, "alice", challenge.Attempt).State)
	require.Equal(t, "expired", service.Poll(ctx, 8, "alice", challenge.Attempt).State)
	require.Equal(t, "expired", service.Poll(ctx, 7, "bob", challenge.Attempt).State)
	require.Error(t, service.CompleteBrowser(ctx, state, "", "fake-code"))
	require.ErrorContains(t, service.CompleteBrowser(ctx, state, expectedVerifier, "fake-code"), "本企业")
	require.Equal(t, "failed", service.Poll(ctx, 7, "alice", challenge.Attempt).State)
	status, err := service.Status(ctx, 7, "alice", app)
	require.NoError(t, err)
	require.False(t, status.Authorized)

	company = "company"
	challenge, state = start()
	require.NoError(t, service.CompleteBrowser(ctx, state, expectedVerifier, "fake-code"))
	require.Equal(t, PollResult{State: "authorized", AccountName: "Alice"},
		service.Poll(ctx, 7, "alice", challenge.Attempt))
	require.Error(t, service.CompleteBrowser(ctx, state, expectedVerifier, "fake-code"))
	token, _, err := service.AccessToken(ctx, 7, "alice", app, "")
	require.NoError(t, err)
	require.Equal(t, "browser-access", token)
}
