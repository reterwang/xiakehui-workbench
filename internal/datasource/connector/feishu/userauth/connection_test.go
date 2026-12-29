package userauth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/stretchr/testify/require"
)

func TestConnectionReusesWikiGrantAndPreservesExpandedScopesOnRefresh(t *testing.T) {
	s := newTestOAuth(t)
	ctx := context.Background()
	row := grant{
		TenantID: 7, UserID: "alice", ClientID: testApp.ID, ClientFingerprint: testApp.fingerprint(),
		OpenID: "ou-alice", TenantKey: "company", AccountName: "Alice",
	}
	expanded := scopes + " docx:document im:message:send_as_user"
	require.NoError(t, s.saveGrant(ctx, row, oauthTokens{
		AccessToken: "old-access", RefreshToken: "old-refresh", ExpiresIn: 7200,
		RefreshExpiresIn: 86400, Scope: expanded,
	}))
	status, err := s.Status(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, status.Authorized)
	require.Contains(t, status.Scopes, "docx:document")
	requested, err := s.consentScopes(ctx, 7, "alice", testApp, []string{"calendar:calendar:read"})
	require.NoError(t, err)
	require.Contains(t, requested, "docx:document")
	require.Contains(t, requested, "calendar:calendar:read")
	s.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, tokenURL, r.URL.String())
		require.NoError(t, r.ParseForm())
		require.Equal(t, "refresh_token", r.Form.Get("grant_type"))
		require.Empty(t, r.Form.Get("scope"))
		data, _ := json.Marshal(oauthTokens{
			AccessToken: "new-access", RefreshToken: "new-refresh", ExpiresIn: 7200,
			RefreshExpiresIn: 86400, Scope: expanded,
		})
		return oauthJSONResponse(200, string(data))
	})
	token, _, err := s.AccessToken(ctx, 7, "alice", testApp, "old-access")
	require.NoError(t, err)
	require.Equal(t, "new-access", token)
	_, _, err = s.AccessToken(ctx, 7, "bob", testApp, "")
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	_, _, err = s.AccessToken(ctx, 8, "alice", testApp, "")
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	revision, err := s.GrantRevision(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.NotEmpty(t, revision)
	other := row
	other.OpenID, other.AccountName = "ou-bob", "Bob"
	otherTokens := oauthTokens{
		AccessToken: "other", RefreshToken: "refresh", ExpiresIn: 7200, RefreshExpiresIn: 86400, Scope: expanded,
	}
	require.Error(t, s.saveGrant(ctx, other, otherTokens))
	require.Error(t, s.savePersonalGrant(ctx, other, otherTokens, true))
	require.NoError(t, s.saveGrant(ctx, row, otherTokens))
	stillBound, err := s.GrantRevision(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.Equal(t, revision, stillBound)
	require.NoError(t, s.Disconnect(ctx, 7, "alice", testApp))
	status, err = s.Status(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.False(t, status.Authorized)
	require.Empty(t, status.AccountName)
	_, _, err = s.AccessTokenForRevision(ctx, 7, "alice", testApp, "", revision)
	require.ErrorIs(t, err, datasource.ErrFeishuDataSourceRevalidation)
	require.NoError(t, s.saveGrant(ctx, other, otherTokens))
	status, err = s.Status(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, status.Authorized)
	require.Equal(t, "Bob", status.AccountName)
	_, _, err = s.AccessTokenForRevision(ctx, 7, "alice", testApp, "", revision)
	require.ErrorIs(t, err, datasource.ErrFeishuDataSourceRevalidation)
	newRevision, err := s.GrantRevision(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.NotEqual(t, revision, newRevision)
	token, _, err = s.AccessTokenForRevision(ctx, 7, "alice", testApp, "", newRevision)
	require.NoError(t, err)
	require.Equal(t, "other", token)
	require.NoError(t, s.Disconnect(ctx, 7, "alice", testApp))
	require.NoError(t, s.savePersonalGrant(ctx, row, otherTokens, true))
}

func TestConnectionListsOnlyUserScopesFromTheConfiguredApp(t *testing.T) {
	s := newTestOAuth(t)
	calls := 0
	s.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			var credentials map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&credentials))
			require.Equal(t, testApp.ID, credentials["app_id"])
			return oauthJSONResponse(200, `{"code":0,"tenant_access_token":"metadata-only-token"}`)
		}
		require.Equal(t, "/open-apis/application/v6/applications/"+testApp.ID, r.URL.Path)
		require.Equal(t, "Bearer metadata-only-token", r.Header.Get("Authorization"))
		return oauthJSONResponse(200, `{"code":0,"data":{"app":{"scopes":[
			{"scope":"docx:document","token_types":["user"]},
			{"scope":"im:message","token_types":["tenant"]},
			{"scope":"wiki:node:read","token_types":["user","tenant"]}
		]}}}`)
	})
	available, err := s.AvailableUserScopes(context.Background(), testApp)
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	require.ElementsMatch(t, []string{"offline_access", "docx:document", "wiki:node:read"}, available)
	_, err = s.consentScopes(context.Background(), 7, "alice", testApp, []string{"bad scope"})
	require.Error(t, err)
}
