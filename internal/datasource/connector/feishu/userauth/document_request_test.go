package userauth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	requestedDocumentScope = "docx:document:create"
	retainedScopes         = "drive:file:read im:message:read"
)

func seedDocumentRequestGrant(t *testing.T, s *Service, app App) grant {
	t.Helper()
	row := grant{
		TenantID: 7, UserID: "alice", ClientID: app.ID, ClientFingerprint: app.fingerprint(),
		OpenID: "ou-alice", TenantKey: "company", AccountName: "Alice",
	}
	require.NoError(t, s.saveGrant(t.Context(), row, oauthTokens{
		AccessToken: "old-access", RefreshToken: "old-refresh",
		ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: retainedScopes,
	}))
	stored, err := s.load(s.db, 7, "alice", app)
	require.NoError(t, err)
	return stored
}

func TestDocumentRequestIsBoundToMemberWorkspaceAppAndExpiry(t *testing.T) {
	s := newTestOAuth(t)
	s.sharedConfigured, s.sharedApp = true, testApp
	seedDocumentRequestGrant(t, s, testApp)
	ctx := t.Context()
	request, err := s.NewDocumentRequest(ctx, 7, "alice", testApp, requestedDocumentScope)
	require.NoError(t, err)
	require.Regexp(t, `^[A-Z2-7]{26}$`, request.ID)
	again, err := s.NewDocumentRequest(ctx, 7, "alice", testApp, requestedDocumentScope)
	require.NoError(t, err)
	require.Equal(t, request, again)
	second, err := s.NewDocumentRequest(ctx, 7, "alice", testApp, "drive:file:download")
	require.NoError(t, err)
	require.NotEqual(t, second.ID, request.ID)
	for _, owner := range []attemptOwner{{8, "alice"}, {7, "bob"}} {
		_, err = s.DocumentRequest(owner.TenantID, owner.UserID, request.ID)
		require.ErrorIs(t, err, errDocumentRequestExpired)
		_, err = s.StartDocumentRequest(ctx, owner.TenantID, owner.UserID, request.ID, "")
		require.ErrorIs(t, err, errDocumentRequestExpired)
	}
	_, err = s.NewDocumentRequest(ctx, 7, "alice", testApp, "im:message:send_as_user")
	require.ErrorIs(t, err, errDocumentRequestExpired)
	_, err = s.NewDocumentRequest(ctx, 7, "alice", testApp, "drive:file:read")
	require.Error(t, err)
	s.sharedApp.Secret = "different-configured-secret"
	_, err = s.DocumentRequest(7, "alice", request.ID)
	require.ErrorIs(t, err, errDocumentRequestExpired)
	s.sharedApp = testApp
	visible, err := s.DocumentRequest(7, "alice", request.ID)
	require.NoError(t, err)
	require.Equal(t, request, visible)
	entry := s.documentRequests[request.ID]
	entry.ExpiresAt = time.Now().Add(-time.Second)
	s.documentRequests[request.ID] = entry
	_, err = s.DocumentRequest(7, "alice", request.ID)
	require.ErrorIs(t, err, errDocumentRequestExpired)
	_, err = s.StartDocumentRequest(ctx, 7, "alice", request.ID, "")
	require.ErrorIs(t, err, errDocumentRequestExpired)
	require.NoError(t, s.Disconnect(ctx, 7, "alice", testApp))
	_, err = s.DocumentRequest(7, "alice", second.ID)
	require.ErrorIs(t, err, errDocumentRequestExpired)
}

func TestDocumentDeviceExpansionRequiresNewScopeAndPreservesAllExistingScopes(t *testing.T) {
	s := newTestOAuth(t)
	s.sharedConfigured, s.sharedApp = true, testApp
	ctx := t.Context()
	original := seedDocumentRequestGrant(t, s, testApp)
	var tokenScope, providerError, profileID string
	enabled := true
	deviceStarts := 0
	s.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(request.URL.Path, "tenant_access_token"):
			return oauthJSONResponse(http.StatusOK, `{"code":0,"tenant_access_token":"metadata-only"}`)
		case strings.Contains(request.URL.Path, "/application/v6/"):
			if !enabled {
				return oauthJSONResponse(http.StatusOK, `{"data":{"app":{"scopes":[
					{"scope":"drive:file:read","token_types":["user"]},
					{"scope":"docx:document:create","token_types":["tenant"]}
				]}}}`)
			}
			return oauthJSONResponse(http.StatusOK, `{"data":{"app":{"scopes":[
				{"scope":"docx:document:create","token_types":["user"]}
			]}}}`)
		case request.URL.String() == deviceURL:
			deviceStarts++
			require.NoError(t, request.ParseForm())
			require.ElementsMatch(t, []string{"offline_access", requestedDocumentScope},
				strings.Fields(request.Form.Get("scope")))
			return oauthJSONResponse(http.StatusOK, `{"device_code":"fixture-device","user_code":"AB-CD",
				"verification_uri":"https://accounts.feishu.cn/device","expires_in":600,"interval":1}`)
		case request.URL.String() == tokenURL:
			if providerError != "" {
				return oauthJSONResponse(http.StatusBadRequest, `{"error":"`+providerError+`"}`)
			}
			body, err := json.Marshal(oauthTokens{
				AccessToken: "new-access", RefreshToken: "new-refresh",
				ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: tokenScope,
			})
			require.NoError(t, err)
			return oauthJSONResponse(http.StatusOK, string(body))
		case request.URL.String() == profileURL:
			return oauthJSONResponse(http.StatusOK, `{"data":{
				"open_id":"`+profileID+`","tenant_key":"company","name":"Alice"}}`)
		default:
			t.Fatalf("unexpected provider request: %s", request.URL.Path)
			return nil, nil
		}
	})
	newRequest := func(t *testing.T) DocumentConsentRequest {
		t.Helper()
		request, err := s.NewDocumentRequest(ctx, 7, "alice", testApp, requestedDocumentScope)
		require.NoError(t, err)
		return request
	}
	request := newRequest(t)
	_, err := s.DocumentRequest(7, "alice", request.ID)
	require.NoError(t, err)
	require.Zero(t, deviceStarts, "GET or link creation must not start consent")
	enabled = false
	_, err = s.StartDocumentRequest(ctx, 7, "alice", request.ID, "")
	require.ErrorContains(t, err, "应用未开通")
	require.Zero(t, deviceStarts)
	enabled = true
	for _, step := range []struct{ name, scope, oauthError, account, state string }{
		{"rejected", "", "access_denied", "ou-alice", "denied"},
		{"missing new permission", retainedScopes, "", "ou-alice", "failed"},
		{"missing old permission", requestedDocumentScope, "", "ou-alice", "failed"},
		{"different account", retainedScopes + " " + requestedDocumentScope, "", "ou-bob", "failed"},
		{"authorized", retainedScopes + " " + requestedDocumentScope, "", "ou-alice", "authorized"},
	} {
		t.Run(step.name, func(t *testing.T) {
			tokenScope, providerError, profileID = step.scope, step.oauthError, step.account
			request := newRequest(t)
			challenge, err := s.StartDocumentRequest(ctx, 7, "alice", request.ID, "")
			require.NoError(t, err)
			require.NotNil(t, challenge.Device)
			require.Nil(t, challenge.Browser)
			_, err = s.StartDocumentRequest(ctx, 7, "alice", request.ID, "")
			require.ErrorIs(t, err, errDocumentRequestExpired)
			attempt := s.pending[attemptOwner{7, "alice"}]
			attempt.nextPoll = time.Now().Add(-time.Second)
			require.Equal(t, step.state, s.Poll(ctx, 7, "alice", challenge.Device.Attempt).State)
			stored, err := s.load(s.db, 7, "alice", testApp)
			require.NoError(t, err)
			if step.state == "authorized" {
				require.Equal(t, step.scope, stored.GrantedScopes)
				require.NotEqual(t, original.AccessToken, stored.AccessToken)
			} else {
				require.Equal(t, original, stored)
			}
		})
	}
}

func TestDocumentBrowserExpansionHandlesDeniedCallbackAndCumulativeConsent(t *testing.T) {
	s := newTestOAuth(t)
	ctx := t.Context()
	const origin = "http://localhost:5173"
	app := testApp
	app.browser = true
	s.browser = browserOAuthConfig{app: app, tenantKey: "company", redirectURI: origin + CallbackPath, localHTTP: true}
	original := seedDocumentRequestGrant(t, s, app)
	var verifier string
	s.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(request.URL.Path, "tenant_access_token"):
			return oauthJSONResponse(http.StatusOK, `{"code":0,"tenant_access_token":"metadata-only"}`)
		case strings.Contains(request.URL.Path, "/application/v6/"):
			return oauthJSONResponse(http.StatusOK, `{"data":{"app":{"scopes":[
				{"scope":"docx:document:create","token_types":["user"]}
			]}}}`)
		case request.URL.String() == tokenURL:
			var payload map[string]string
			require.NoError(t, json.NewDecoder(request.Body).Decode(&payload))
			require.Equal(t, verifier, payload["code_verifier"])
			require.ElementsMatch(t, []string{"offline_access", requestedDocumentScope},
				strings.Fields(payload["scope"]))
			body, err := json.Marshal(oauthTokens{
				AccessToken: "browser-new-access", RefreshToken: "browser-new-refresh",
				ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: retainedScopes + " " + requestedDocumentScope,
			})
			require.NoError(t, err)
			return oauthJSONResponse(http.StatusOK, string(body))
		case request.URL.String() == profileURL:
			return oauthJSONResponse(http.StatusOK,
				`{"data":{"open_id":"ou-alice","tenant_key":"company","name":"Alice"}}`)
		default:
			t.Fatalf("unexpected provider request: %s", request.URL.Path)
			return nil, nil
		}
	})
	start := func() (string, string) {
		request, err := s.NewDocumentRequest(ctx, 7, "alice", app, requestedDocumentScope)
		require.NoError(t, err)
		challenge, err := s.StartDocumentRequest(ctx, 7, "alice", request.ID, origin)
		require.NoError(t, err)
		require.NotNil(t, challenge.Browser)
		require.Nil(t, challenge.Device)
		verifier = challenge.Verifier
		authorization, err := url.Parse(challenge.Browser.AuthorizationURL)
		require.NoError(t, err)
		query := authorization.Query()
		require.ElementsMatch(t, []string{"offline_access", requestedDocumentScope}, strings.Fields(query.Get("scope")))
		require.Equal(t, browserChallengeFor(verifier), query.Get("code_challenge"))
		return challenge.Browser.Attempt, query.Get("state")
	}
	attempt, state := start()
	require.Error(t, s.DenyBrowser(ctx, state, "wrong-cookie"))
	require.Equal(t, "pending", s.Poll(ctx, 7, "alice", attempt).State)
	require.NoError(t, s.DenyBrowser(ctx, state, verifier))
	require.Equal(t, "denied", s.Poll(ctx, 7, "alice", attempt).State)
	stored, err := s.load(s.db, 7, "alice", app)
	require.NoError(t, err)
	require.Equal(t, original, stored)
	attempt, state = start()
	require.NoError(t, s.CompleteBrowser(ctx, state, verifier, "fixture-code"))
	require.Equal(t, "authorized", s.Poll(ctx, 7, "alice", attempt).State)
	status, err := s.Status(ctx, 7, "alice", app)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"drive:file:read", "im:message:read", requestedDocumentScope}, status.Scopes)
}
