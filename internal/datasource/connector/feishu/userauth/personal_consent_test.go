package userauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPersonalDeviceConsentUsesExplicitScopePolicyAndPreservesExistingGrant(t *testing.T) {
	const calendar, approval = "calendar:calendar:read", "approval:instance:read"
	service := newTestOAuth(t)
	service.sharedConfigured, service.sharedApp = true, testApp
	original := seedDocumentRequestGrant(t, service, testApp)
	full := append(strings.Fields(retainedScopes), calendar, approval)
	var requested []string
	var returned, providerError string
	profile := "ou-alice"
	starts := 0
	service.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case deviceURL:
			starts++
			require.NoError(t, request.ParseForm())
			requested = strings.Fields(request.Form.Get("scope"))
			return oauthJSONResponse(http.StatusOK, `{"device_code":"fixture-device","user_code":"AB-CD",
				"verification_uri":"https://accounts.feishu.cn/device","expires_in":600,"interval":1}`)
		case tokenURL:
			if providerError != "" {
				return oauthJSONResponse(http.StatusBadRequest, `{"error":"`+providerError+`"}`)
			}
			return personalTokens(returned)
		case profileURL:
			return personalConsentProfile(profile)
		default:
			return personalScopeMetadata(t, request, full)
		}
	})
	start := func(mode string, selection ...string) (ConsentChallenge, error) {
		return service.StartPersonalConsent(t.Context(), 7, "alice", "", mode, selection)
	}
	for _, input := range []struct {
		mode   string
		scopes []string
	}{
		{"selected", nil},
		{"", []string{calendar}},
		{"all", []string{calendar}},
		{"invalid", nil},
		{"selected", []string{calendar, "tenant:admin"}},
		{"selected", []string{"offline_access"}},
		{"selected", []string{"drive:file:read"}},
		{"selected", []string{calendar + " " + approval}},
	} {
		_, err := start(input.mode, input.scopes...)
		require.Error(t, err, "%+v", input)
	}
	require.Zero(t, starts)
	startAndPoll := func(mode string, selection []string, expected []string) PollResult {
		challenge, err := start(mode, selection...)
		require.NoError(t, err)
		require.ElementsMatch(t, append([]string{"offline_access"}, expected...), requested)
		attempt := service.pending[attemptOwner{7, "alice"}]
		attempt.nextPoll = time.Now().Add(-time.Second)
		return service.Poll(t.Context(), 7, "alice", challenge.Device.Attempt)
	}
	for _, result := range []struct {
		scopes, err, account, state string
	}{
		{"", "access_denied", "ou-alice", "denied"},
		{calendar, "", "ou-alice", "failed"},
		{retainedScopes, "", "ou-alice", "failed"},
		{retainedScopes + " " + calendar, "", "ou-bob", "failed"},
	} {
		returned, providerError, profile = result.scopes, result.err, result.account
		require.Equal(t, result.state, startAndPoll("selected", []string{calendar, calendar}, []string{calendar}).State)
		stored, err := service.load(service.db, 7, "alice", testApp)
		require.NoError(t, err)
		require.Equal(t, original, stored)
	}
	returned, providerError, profile = retainedScopes+" "+calendar, "", "ou-alice"
	require.Equal(t, "authorized", startAndPoll("selected", []string{calendar}, []string{calendar}).State)
	stored, err := service.load(service.db, 7, "alice", testApp)
	require.NoError(t, err)
	require.Equal(t, returned, stored.GrantedScopes)
	require.NotEqual(t, original.AccessToken, stored.AccessToken)
	require.Equal(t, "failed", startAndPoll("all", nil, full).State, "the provider must return the whole requested set")
	returned = strings.Join(full, " ")
	require.Equal(t, "authorized", startAndPoll("all", nil, full).State)
	status, err := service.Status(t.Context(), 7, "alice", testApp)
	require.NoError(t, err)
	require.ElementsMatch(t, full, status.Scopes)
}

func TestPersonalBrowserConsentContinuesFromVerifiedScopesWithoutNarrowingTheToken(t *testing.T) {
	const origin = "http://localhost:5173"
	service := newTestOAuth(t)
	app := testApp
	app.browser = true
	service.browser = browserOAuthConfig{
		app: app, tenantKey: "company", redirectURI: origin + CallbackPath, localHTTP: true,
	}
	var enabled, granted, requested []string
	for index := range 123 {
		enabled = append(enabled, fmt.Sprintf("im:fixture%d:read", index))
	}
	service.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case tokenURL:
			var payload map[string]string
			require.NoError(t, json.NewDecoder(request.Body).Decode(&payload))
			require.NotContains(t, payload, "scope")
			granted = append(granted, requested...)
			return personalTokens(strings.Join(granted, " "))
		case profileURL:
			return personalConsentProfile("ou-alice")
		default:
			return personalScopeMetadata(t, request, enabled)
		}
	})
	for index, expected := range []int{49, 49, 25} {
		challenge, err := service.StartPersonalConsent(t.Context(), 7, "alice", origin, "all", nil)
		require.NoError(t, err)
		parsed, err := url.Parse(challenge.Browser.AuthorizationURL)
		require.NoError(t, err)
		query := parsed.Query()
		requested = strings.Fields(query.Get("scope"))
		require.Len(t, requested, expected+1)
		require.Equal(t, "offline_access", requested[0])
		requested = requested[1:]
		require.Len(t, challenge.Browser.RemainingScopes, max(0, len(enabled)-len(granted)-expected))
		for _, scope := range requested {
			require.NotContains(t, granted, scope, "batch %d", index)
		}
		require.NoError(t, service.CompleteBrowser(t.Context(), query.Get("state"), challenge.Verifier, "fixture-code"))
		require.Equal(t, "authorized", service.Poll(t.Context(), 7, "alice", challenge.Browser.Attempt).State)
	}
	status, err := service.Status(t.Context(), 7, "alice", app)
	require.NoError(t, err)
	require.ElementsMatch(t, enabled, status.Scopes)
	var selected []string
	for index := range 60 {
		selected = append(selected, fmt.Sprintf("calendar:fixture%d:read", index))
	}
	enabled = append(enabled, selected...)
	challenge, err := service.StartPersonalConsent(t.Context(), 7, "alice", origin, "selected", selected)
	require.NoError(t, err)
	require.Equal(t, selected[49:], challenge.Browser.RemainingScopes)
	parsed, err := url.Parse(challenge.Browser.AuthorizationURL)
	require.NoError(t, err)
	require.Equal(t, append([]string{"offline_access"}, selected[:49]...), strings.Fields(parsed.Query().Get("scope")))
}

func personalScopeMetadata(t *testing.T, request *http.Request, enabled []string) (*http.Response, error) {
	t.Helper()
	if strings.Contains(request.URL.Path, "tenant_access_token") {
		return oauthJSONResponse(http.StatusOK, `{"tenant_access_token":"metadata-only"}`)
	}
	require.Contains(t, request.URL.Path, "/application/v6/")
	entries := []map[string]any{{"scope": "tenant:admin", "token_types": []string{"tenant"}}}
	for _, scope := range enabled {
		entries = append(entries, map[string]any{"scope": scope, "token_types": []string{"user"}})
	}
	body, err := json.Marshal(map[string]any{"data": map[string]any{"app": map[string]any{"scopes": entries}}})
	require.NoError(t, err)
	return oauthJSONResponse(http.StatusOK, string(body))
}

func personalTokens(scopes string) (*http.Response, error) {
	body, err := json.Marshal(oauthTokens{
		AccessToken: "new-access", RefreshToken: "new-refresh", ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: scopes,
	})
	if err != nil {
		return nil, err
	}
	return oauthJSONResponse(http.StatusOK, string(body))
}

func personalConsentProfile(openID string) (*http.Response, error) {
	return oauthJSONResponse(http.StatusOK, `{"data":{"open_id":"`+openID+`","tenant_key":"company","name":"Alice"}}`)
}
