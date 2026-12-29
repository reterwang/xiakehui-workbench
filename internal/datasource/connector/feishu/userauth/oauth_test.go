package userauth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func oauthJSONResponse(status int, raw string) (*http.Response, error) {
	return &http.Response{
		StatusCode: status, Body: io.NopCloser(strings.NewReader(raw)),
		Header: http.Header{"Content-Type": {"application/json"}},
	}, nil
}

func newTestOAuth(t *testing.T) *Service {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", strings.Repeat("a", 32))
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/oauth.db?_busy_timeout=5000"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.TenantMember{}, &grant{}))
	for _, userID := range []string{"alice", "bob"} {
		user := types.User{ID: userID, Username: userID, Email: userID + "@example.com", IsActive: true}
		require.NoError(t, db.Omit("Preferences").Create(&user).Error)
		for _, tenantID := range []uint64{7, 8} {
			member := types.TenantMember{
				UserID: userID, TenantID: tenantID, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive,
			}
			require.NoError(t, db.Create(&member).Error)
		}
	}
	return NewService(db)
}

var testApp = App{ID: "cli_fixture", Secret: "fixture-app-secret"}

func TestFeishuWikiDeviceAuthorizationBindsConsentToWorkspaceUserAndApp(t *testing.T) {
	ctx := context.Background()
	service := newTestOAuth(t)
	var tokenCalls int
	openID := "ou-alice"
	company := "test-company"
	providerState := "authorization_pending"
	service.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case deviceURL:
			require.Equal(t, http.MethodPost, request.Method)
			client, secret, ok := request.BasicAuth()
			require.True(t, ok)
			require.Equal(t, testApp.ID, client)
			require.Equal(t, testApp.Secret, secret)
			require.NoError(t, request.ParseForm())
			require.Equal(t, testApp.ID, request.Form.Get("client_id"))
			require.Equal(t, scopes, request.Form.Get("scope"))
			return oauthJSONResponse(http.StatusOK, `{"device_code":"fixture-device","user_code":"AB-CD",`+
				`"verification_uri":"https://accounts.feishu.cn/device",`+
				`"verification_uri_complete":"https://accounts.feishu.cn/device?user_code=AB-CD",`+
				`"expires_in":600,"interval":5}`)
		case tokenURL:
			tokenCalls++
			require.Equal(t, http.MethodPost, request.Method)
			require.NoError(t, request.ParseForm())
			require.Equal(t, "urn:ietf:params:oauth:grant-type:device_code", request.Form.Get("grant_type"))
			require.Equal(t, "fixture-device", request.Form.Get("device_code"))
			require.Equal(t, testApp.ID, request.Form.Get("client_id"))
			require.Equal(t, testApp.Secret, request.Form.Get("client_secret"))
			if providerState != "" {
				return oauthJSONResponse(http.StatusBadRequest, `{"error":"`+providerState+`"}`)
			}
			tokens, err := json.Marshal(oauthTokens{
				AccessToken: "test-access", RefreshToken: "test-refresh",
				ExpiresIn: 7200, RefreshExpiresIn: 604800, Scope: scopes,
			})
			require.NoError(t, err)
			return oauthJSONResponse(http.StatusOK, string(tokens))
		case profileURL:
			require.Equal(t, "Bearer test-access", request.Header.Get("Authorization"))
			profile, err := json.Marshal(map[string]any{
				"data": map[string]string{"name": "Alice", "open_id": openID, "tenant_key": company},
			})
			require.NoError(t, err)
			return oauthJSONResponse(http.StatusOK, string(profile))
		default:
			t.Fatalf("unexpected OAuth endpoint %s", request.URL.Path)
			return nil, nil
		}
	})
	_, err := service.Start(ctx, 9, "alice", testApp)
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	start := func() DeviceChallenge {
		challenge, err := service.Start(ctx, 7, "alice", testApp)
		require.NoError(t, err)
		require.Equal(t, "https://accounts.feishu.cn/device?user_code=AB-CD", challenge.VerificationURL)
		require.Equal(t, "AB-CD", challenge.UserCode)
		return challenge
	}
	pollNow := func(challenge DeviceChallenge) PollResult {
		service.pending[attemptOwner{7, "alice"}].nextPoll = time.Time{}
		return service.Poll(ctx, 7, "alice", challenge.Attempt)
	}
	old := start()
	challenge := start()
	require.Equal(t, "expired", service.Poll(ctx, 7, "alice", old.Attempt).State)
	require.Equal(t, "expired", service.Poll(ctx, 7, "bob", challenge.Attempt).State)
	require.Equal(t, "expired", service.Poll(ctx, 8, "alice", challenge.Attempt).State)
	require.Equal(t, "pending", service.Poll(ctx, 7, "alice", challenge.Attempt).State)
	require.Zero(t, tokenCalls)
	require.Equal(t, "pending", pollNow(challenge).State)
	providerState = "slow_down"
	require.GreaterOrEqual(t, pollNow(challenge).PollAfter, int64(10))
	providerState = ""
	require.Equal(t, PollResult{State: "authorized", AccountName: "Alice"}, pollNow(challenge))
	status, err := service.Status(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.Equal(t, Status{
		Enabled: true, Authorized: true, AccountName: "Alice", Scopes: strings.Fields(scopes),
	}, status)
	stored, err := service.load(service.db, 7, "alice", testApp)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(stored.AccessToken, utils.EncPrefix))
	require.True(t, strings.HasPrefix(stored.RefreshToken, utils.EncPrefix))
	for _, other := range []struct {
		tenant uint64
		user   string
		app    App
	}{
		{7, "bob", testApp},
		{8, "alice", testApp},
		{7, "alice", App{ID: "cli_other", Secret: testApp.Secret}},
		{7, "alice", App{ID: testApp.ID, Secret: "different"}},
	} {
		_, _, err := service.AccessToken(ctx, other.tenant, other.user, other.app, "")
		require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	}
	openID = "ou-other"
	require.Contains(t, pollNow(start()).Message, "此前绑定")
	openID, company = "ou-alice", "another-company"
	require.Equal(t, "failed", pollNow(start()).State)
	company = "test-company"
	require.Equal(t, "authorized", pollNow(start()).State)
	providerState = "access_denied"
	require.Equal(t, "denied", pollNow(start()).State)
	providerState = "expired_token"
	require.Equal(t, "expired", pollNow(start()).State)
}

func TestFeishuWikiOAuthRefreshRotatesOnceAndRevocationStopsAccess(t *testing.T) {
	ctx := context.Background()
	service := newTestOAuth(t)
	first := oauthTokens{
		AccessToken: "first-access", RefreshToken: "first-refresh",
		ExpiresIn: 1, RefreshExpiresIn: 604800, Scope: scopes,
	}
	require.NoError(t, service.saveGrant(ctx, grant{
		TenantID: 7, UserID: "alice", ClientID: testApp.ID, ClientFingerprint: testApp.fingerprint(),
		TenantKey: "test-company", OpenID: "ou-alice",
	}, first))
	var refreshes atomic.Int32
	service.client.Transport = testTransport(func(request *http.Request) (*http.Response, error) {
		if err := request.ParseForm(); err != nil {
			return nil, err
		}
		if refreshes.Add(1) == 1 && request.Form.Get("refresh_token") == "first-refresh" {
			encoded, _ := json.Marshal(oauthTokens{
				AccessToken: "second-access", RefreshToken: "second-refresh",
				ExpiresIn: 7200, RefreshExpiresIn: 604800, Scope: scopes,
			})
			return oauthJSONResponse(http.StatusOK, string(encoded))
		}
		return oauthJSONResponse(http.StatusBadRequest, `{"code":20064}`)
	})
	var users sync.WaitGroup
	for range 6 {
		users.Go(func() {
			token, _, err := service.AccessToken(ctx, 7, "alice", testApp, "")
			if err != nil || token != "second-access" {
				t.Errorf("did not reuse renewed authorization: %v", err)
			}
		})
	}
	users.Wait()
	require.EqualValues(t, 1, refreshes.Load())
	stored, err := service.load(service.db, 7, "alice", testApp)
	require.NoError(t, err)
	refreshToken, err := utils.DecryptStoredSecret(stored.RefreshToken)
	require.NoError(t, err)
	require.Equal(t, "second-refresh", refreshToken)
	_, _, err = service.AccessToken(ctx, 7, "alice", testApp, "second-access")
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	status, err := service.Status(ctx, 7, "alice", testApp)
	require.NoError(t, err)
	require.False(t, status.Authorized)
	_, _, err = service.AccessToken(ctx, 7, "alice", testApp, "")
	require.ErrorIs(t, err, datasource.ErrFeishuUserReauthorization)
	require.EqualValues(t, 2, refreshes.Load())
}
