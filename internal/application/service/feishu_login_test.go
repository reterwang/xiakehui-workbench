package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"golang.org/x/crypto/bcrypt"
)

type feishuRoundTripper func(*http.Request) (*http.Response, error)

func (f feishuRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFeishuProviderExchangeUsesServerCredentialsAndCompanyProfile(t *testing.T) {
	s, r := feishuTestService()
	s.config.FeishuAuth.ClientSecret = "test-only-secret"
	s.config.FeishuAuth.RedirectURI = "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback"
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	calls := 0
	http.DefaultTransport = feishuRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		body := ""
		switch req.URL.String() {
		case feishuTokenEndpoint:
			raw, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatal(err)
			}
			form, err := url.ParseQuery(string(raw))
			if err != nil {
				t.Fatal(err)
			}
			if req.Method != http.MethodPost || form.Get("code") != "one-time-code" || form.Get("client_secret") != "test-only-secret" || form.Get("redirect_uri") != s.config.FeishuAuth.RedirectURI {
				t.Fatal("incorrect server-side token exchange")
			}
			body = `{"access_token":"provider-only-token"}`
		case feishuProfileEndpoint:
			if req.Header.Get("Authorization") != "Bearer provider-only-token" {
				t.Fatal("missing provider credential")
			}
			body = `{"sub":"open-1","tenant_key":"company","name":"同事","picture":"https://example.com/avatar.png"}`
		default:
			t.Fatalf("unexpected destination %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	response, err := s.LoginWithFeishu(context.Background(), "one-time-code")
	if err != nil || response == nil || !response.Success || calls != 2 || r.created != 1 {
		t.Fatalf("provider exchange failed: %v", err)
	}
	if response.Token == "provider-only-token" {
		t.Fatal("provider token exposed as platform token")
	}
}

type feishuTestRepo struct {
	*stubUserRepoForAuth
	identities map[string]*types.FeishuIdentity
	created    int
}

func (r *feishuTestRepo) GetFeishuIdentity(_ context.Context, client, tenant, open string) (*types.FeishuIdentity, error) {
	return r.identities[client+":"+tenant+":"+open], nil
}
func (r *feishuTestRepo) BindFeishuIdentity(_ context.Context, i *types.FeishuIdentity) error {
	key := i.ClientID + ":" + i.TenantKey + ":" + i.OpenID
	if old := r.identities[key]; old != nil && old.UserID != i.UserID {
		return errors.New("conflict")
	}
	r.identities[key] = i
	return nil
}
func (r *feishuTestRepo) CreateUser(_ context.Context, u *types.User) error {
	r.users[u.ID] = u
	r.created++
	return nil
}
func (r *feishuTestRepo) UpdateUser(_ context.Context, u *types.User) error {
	cp := *u
	r.users[u.ID] = &cp
	return nil
}

type feishuTestTenants struct{ interfaces.TenantService }

func (feishuTestTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id, Name: "个人空间"}, nil
}
func (feishuTestTenants) CreateTenant(_ context.Context, tenant *types.Tenant) (*types.Tenant, error) {
	tenant.ID = 7
	return tenant, nil
}

func feishuTestService() (*userService, *feishuTestRepo) {
	repo := &feishuTestRepo{stubUserRepoForAuth: &stubUserRepoForAuth{users: map[string]*types.User{}}, identities: map[string]*types.FeishuIdentity{}}
	return &userService{config: &config.Config{FeishuAuth: &config.FeishuAuthConfig{Enable: true, ClientID: "app", TenantKey: "company"}}, userRepo: repo, tokenRepo: &stubAuthTokenRepo{tokens: map[string]*types.AuthToken{}}, tenantService: feishuTestTenants{}}, repo
}

func TestFeishuWrongCompanyAndEmailCollisionDoNotCreateOrBind(t *testing.T) {
	s, r := feishuTestService()
	r.users["old"] = &types.User{ID: "old", Email: "old@example.com", IsActive: true}
	for _, p := range []*feishuProfile{
		{OpenID: "outsider", TenantKey: "other"},
		{OpenID: "unbound", TenantKey: "company", Email: "old@example.com"},
	} {
		if _, err := s.loginFeishuProfile(context.Background(), p); err == nil {
			t.Fatal("expected rejection")
		}
	}
	if r.created != 0 || len(r.identities) != 0 {
		t.Fatal("rejected identities must not create or bind accounts")
	}
}

func TestFeishuNewUserHasPersonalSpaceAndStableIdentity(t *testing.T) {
	s, r := feishuTestService()
	p := &feishuProfile{OpenID: "open-1", TenantKey: "company", Name: "测试同事", Avatar: "https://example.com/avatar.png"}
	first, err := s.loginFeishuProfile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !first.IsNewUser || first.User.TenantID != 7 || first.User.IsSystemAdmin || first.User.LoginMethod != types.LoginMethodFeishu || first.User.Avatar != p.Avatar {
		t.Fatalf("unexpected user: %+v", first.User)
	}
	p.Email = "changed@example.com"
	second, err := s.loginFeishuProfile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if second.IsNewUser || second.User.ID != first.User.ID || r.created != 1 {
		t.Fatal("stable identity must reuse account despite changed email")
	}
}

func TestFeishuAdminBindingRefreshAndSwitchDoNotEscalate(t *testing.T) {
	s, r := feishuTestService()
	r.users["admin"] = &types.User{ID: "admin", TenantID: 7, IsActive: true, IsSystemAdmin: true, CanAccessAllTenants: true}
	s.config.FeishuAuth.Bindings = map[string]string{"open-admin": "admin"}
	response, err := s.loginFeishuProfile(context.Background(), &feishuProfile{OpenID: "open-admin", TenantKey: "company", Name: "管理员"})
	if err != nil {
		t.Fatal(err)
	}
	assertRestricted := func(token string) {
		t.Helper()
		u, _, err := s.ValidateToken(context.Background(), token)
		if err != nil {
			t.Fatal(err)
		}
		if u.LoginMethod != types.LoginMethodFeishu || u.IsSystemAdmin || u.CanAccessAllTenants {
			t.Fatal("Feishu session gained administrator permissions")
		}
		if !r.users["admin"].IsSystemAdmin || !r.users["admin"].CanAccessAllTenants {
			t.Fatal("session projection changed stored administrator")
		}
	}
	assertRestricted(response.Token)
	access, refresh, err := s.RefreshToken(context.Background(), response.RefreshToken)
	if err != nil || refresh == "" {
		t.Fatal(err)
	}
	assertRestricted(access)
	s.memberService = &membershipLookupService{members: []*types.TenantMember{
		{TenantID: 7, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
	}}
	switched, err := s.SwitchTenant(context.Background(), response.User, 7, refresh)
	if err != nil {
		t.Fatal(err)
	}
	assertRestricted(switched.Token)
	if len(switched.Memberships) != 1 || switched.Memberships[0].Role != types.TenantRoleContributor {
		t.Fatal("tenant switch lost session role cap")
	}
	// A stored admin preference for a workspace without membership cannot
	// become the landing workspace when logging in as an ordinary user.
	otherTenant := uint64(8)
	r.users["admin"].Preferences.LastActiveTenantID = &otherTenant
	access, _, err = s.RefreshToken(context.Background(), switched.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	_, activeTenant, err := s.ValidateToken(context.Background(), access)
	if err != nil || activeTenant != 7 {
		t.Fatal("scan refresh used persisted cross-tenant administrator privilege")
	}
	assertRestricted(access)
	s.config.FeishuAuth.Bindings["open-admin"] = "different"
	if _, err = s.loginFeishuProfile(context.Background(), &feishuProfile{OpenID: "open-admin", TenantKey: "company"}); err == nil {
		t.Fatal("conflicting binding accepted")
	}
}

func TestFeishuModePasswordOnlyAdmitsSystemAdministrators(t *testing.T) {
	s, r := feishuTestService()
	hash, err := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	r.users["ordinary"] = &types.User{ID: "ordinary", Email: "ordinary@example.com", IsActive: true, PasswordHash: string(hash)}
	r.users["admin"] = &types.User{ID: "admin", Email: "admin@example.com", IsActive: true, PasswordHash: string(hash), IsSystemAdmin: true}
	denied, err := s.Login(context.Background(), &types.LoginRequest{Email: "ordinary@example.com", Password: "Password123"})
	if err != nil || denied.Success || !strings.Contains(denied.Message, "扫码") {
		t.Fatal("ordinary password login accepted")
	}
	accepted, err := s.Login(context.Background(), &types.LoginRequest{Email: "admin@example.com", Password: "Password123"})
	if err != nil || !accepted.Success || accepted.User.LoginMethod != types.LoginMethodPassword {
		t.Fatalf("administrator password login failed: %v", err)
	}
}
