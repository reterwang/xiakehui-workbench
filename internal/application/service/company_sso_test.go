package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"io"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestCompanySSOPasswordLoginRefreshAndRevocation(t *testing.T) {
	for _, admin := range []bool{false, true} {
		s, r := companyTestService()
		hash, err := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		r.users["existing"] = &types.User{ID: "existing", Email: "existing@example.com", IsActive: true, IsSystemAdmin: admin, TenantID: 7, PasswordHash: string(hash)}
		ctx := context.Background()
		bad, err := s.Login(ctx, &types.LoginRequest{Email: "existing@example.com", Password: "wrong"})
		if err != nil || bad.Success {
			t.Fatal("wrong password accepted")
		}
		result, err := s.Login(ctx, &types.LoginRequest{Email: "existing@example.com", Password: "Password123"})
		if !admin {
			if err != nil || result.Success || result.Token != "" {
				t.Fatal("ordinary password login allowed")
			}
			continue
		}
		if err != nil || !result.Success {
			t.Fatalf("password login failed: %v", err)
		}
		check := func(token string) {
			t.Helper()
			u, tenantID, err := s.ValidateToken(ctx, token)
			if err != nil || u.IsSystemAdmin != admin || u.LoginMethod != types.LoginMethodPassword || tenantID != 7 {
				t.Fatalf("password session changed permissions: %v", err)
			}
		}
		check(result.Token)
		access, refresh, err := s.RefreshToken(ctx, result.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		check(access)
		if err := s.Logout(ctx, access); err != nil {
			t.Fatal(err)
		}
		revoked := s.tokenRepo.(*stubAuthTokenRepo).revokedUserIDs
		if len(revoked) != 1 || revoked[0] != "existing" {
			t.Fatal("logout did not request revocation for the current user")
		}
		r.users["existing"].IsActive = false
		if _, _, err := s.RefreshToken(ctx, refresh); err == nil {
			t.Fatal("disabled account refreshed")
		}
	}
}

type companyTestRepo struct {
	*feishuTestRepo
	identities map[string]*types.CompanyIdentity
}

func (r *companyTestRepo) GetCompanyIdentity(_ context.Context, id string) (*types.CompanyIdentity, error) {
	return r.identities[id], nil
}
func (r *companyTestRepo) BindCompanyIdentity(_ context.Context, v *types.CompanyIdentity) error {
	r.identities[v.Subject] = v
	return nil
}
func companyTestService() (*userService, *companyTestRepo) {
	s, r := feishuTestService()
	s.config.FeishuAuth.Enable = false
	s.config.CompanySSO = &config.CompanySSOConfig{Enable: true, AppCode: "weknora", PublicOrigin: "https://kb.example.com"}
	repo := &companyTestRepo{r, map[string]*types.CompanyIdentity{}}
	s.userRepo = repo
	return s, repo
}
func TestCompanySSOProfileLifecycle(t *testing.T) {
	s, r := companyTestService()
	p := &companyProfile{ID: "record", WxID: "stable", LoginName: "colleague", Name: "同事", Department: "业务部", Email: "colleague@example.com"}
	first, err := s.loginCompanyProfile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !first.IsNewUser || first.User.DisplayName != "同事" || first.User.DepartmentName != "业务部" || first.User.LoginMethod != types.LoginMethodCompanySSO || first.User.IsSystemAdmin {
		t.Fatal("incorrect provisioning")
	}
	p.Name = "新姓名"
	p.Department = ""
	second, err := s.loginCompanyProfile(context.Background(), p)
	if err != nil || second.User.ID != first.User.ID || second.User.DepartmentName != "业务部" || second.User.DisplayName != "新姓名" || r.created != 1 {
		t.Fatalf("unstable identity or missing-value sync: %v", err)
	}
	p.WxID = "different"
	if _, err = s.loginCompanyProfile(context.Background(), p); err == nil {
		t.Fatal("identity mismatch accepted")
	}
}
func TestCompanySSOConflictsAndBaselinePermissions(t *testing.T) {
	s, r := companyTestService()
	r.users["old"] = &types.User{ID: "old", Username: "old", Email: "old@example.com", IsActive: true, IsSystemAdmin: true, CanAccessAllTenants: true, TenantID: 7}
	p := &companyProfile{ID: "record", LoginName: "colleague", Email: "old@example.com"}
	if _, err := s.loginCompanyProfile(context.Background(), p); err == nil || r.created != 0 {
		t.Fatal("email implicitly merged")
	}
	s.config.CompanySSO.Bindings = map[string]string{"record": "old"}
	result, err := s.loginCompanyProfile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if result.User.ID != "old" || !result.User.IsSystemAdmin || !result.User.CanAccessAllTenants || !r.users["old"].IsSystemAdmin {
		t.Fatal("existing administrator permissions changed")
	}
	access, refresh, err := s.RefreshToken(context.Background(), result.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := s.ValidateToken(context.Background(), access)
	if err != nil || !u.IsSystemAdmin || !u.CanAccessAllTenants || u.LoginMethod != types.LoginMethodCompanySSO {
		t.Fatalf("refresh changed baseline permissions: %v", err)
	}
	s.memberService = &membershipLookupService{members: []*types.TenantMember{{TenantID: 7, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}}}
	switched, err := s.SwitchTenant(context.Background(), u, 7, refresh)
	if err != nil {
		t.Fatal(err)
	}
	u, _, err = s.ValidateToken(context.Background(), switched.Token)
	if err != nil || !u.IsSystemAdmin || !u.CanAccessAllTenants || len(switched.Memberships) != 1 || switched.Memberships[0].Role != types.TenantRoleOwner {
		t.Fatalf("switch changed baseline permissions: %v", err)
	}
}
func TestCompanySSOProviderValidation(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		success    bool
	}{
		{"success", `{"respCode":0,"respData":{"id":"record","wxId":"stable","loginName":"colleague","nickName":"同事"}}`, 200, true},
		{"redirect", "", 302, false}, {"missing-code", `{"respData":{"id":"record","loginName":"colleague"}}`, 200, false},
		{"provider-error", `{"respCode":1,"respData":{"id":"record","loginName":"colleague"}}`, 200, false},
		{"missing-id", `{"respCode":0,"respData":{"loginName":"colleague"}}`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r := companyTestService()
			previous := http.DefaultTransport
			defer func() { http.DefaultTransport = previous }()
			http.DefaultTransport = feishuRoundTripper(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "uniqueauth.zhuanspirit.com" || req.URL.Path != "/common/login" || req.URL.Query().Get("appCode") != "weknora" {
					t.Fatal("unexpected destination")
				}
				if _, err := req.Cookie("unrelated"); err == nil {
					t.Fatal("unrelated credential forwarded")
				}
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			cookies := []*http.Cookie{{Name: "sso_code", Value: "test"}, {Name: "sso_uid", Value: "123"}, {Name: "unrelated", Value: "private"}}
			_, err := s.LoginWithCompanySSO(context.Background(), cookies)
			if (err == nil) != tc.success {
				t.Fatalf("unexpected outcome %v", err)
			}
			if !tc.success && r.created != 0 {
				t.Fatal("invalid identity created user")
			}
			if _, err = s.LoginWithCompanySSO(context.Background(), nil); err == nil {
				t.Fatal("missing cookie accepted")
			}
		})
	}
}

func TestCompanySSOZloopVerificationDoesNotLinkPlatformLogin(t *testing.T) {
	service, repo := companyTestService()
	repo.users["existing"] = &types.User{ID: "existing", Username: "colleague", Email: "colleague@example.test", IsActive: true}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	profile := `{"respCode":0,"respData":{"id":"record","wxId":"qy-company-uid","loginName":"colleague","email":"colleague@example.test"}}`
	http.DefaultTransport = feishuRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(profile))}, nil
	})
	cookies := []*http.Cookie{{Name: "sso_code", Value: "test"}, {Name: "sso_uid", Value: "untrusted-cookie-value"}}
	identity, matches, err := service.VerifyCompanySSOIdentity(t.Context(), "existing", cookies)
	if err != nil || !matches || identity.WxID != "qy-company-uid" {
		t.Fatalf("expected verified provider identity: %v", err)
	}
	repo.users["existing"].Email = "other@example.test"
	if _, matches, err = service.VerifyCompanySSOIdentity(t.Context(), "existing", cookies); err != nil || matches {
		t.Fatalf("another account was accepted: %v", err)
	}
	service.config.CompanySSO.Bindings = map[string]string{"record": "existing"}
	if _, matches, err = service.VerifyCompanySSOIdentity(t.Context(), "existing", cookies); err != nil || !matches {
		t.Fatalf("administrator-verified mapping was not used: %v", err)
	}
	if _, err = repo.GetCompanyIdentity(t.Context(), "record"); err != nil || repo.created != 0 {
		t.Fatalf("verification changed platform login state: %v", err)
	}
}
