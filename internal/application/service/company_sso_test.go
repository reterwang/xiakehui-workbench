package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"io"
	"net/http"
	"strings"
	"testing"
)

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
