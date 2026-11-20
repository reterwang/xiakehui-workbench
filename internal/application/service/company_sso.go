package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

type companyIdentityRepository interface {
	GetCompanyIdentity(context.Context, string) (*types.CompanyIdentity, error)
	BindCompanyIdentity(context.Context, *types.CompanyIdentity) error
}
type companyProfile struct {
	ID         string `json:"id"`
	WxID       string `json:"wxId"`
	LoginName  string `json:"loginName"`
	Name       string `json:"nickName"`
	Email      string `json:"email"`
	Avatar     string `json:"image"`
	Department string `json:"deptName"`
}

func (s *userService) LoginWithCompanySSO(ctx context.Context, cookies []*http.Cookie) (*types.OIDCCallbackResponse, error) {
	profile, err := s.verifyCompanyProfile(ctx, cookies)
	if err != nil {
		return nil, err
	}
	return s.loginCompanyProfile(ctx, profile)
}

func (s *userService) VerifyCompanySSOIdentity(ctx context.Context, userID string, cookies []*http.Cookie) (types.CompanyIdentity, bool, error) {
	profile, err := s.verifyCompanyProfile(ctx, cookies)
	if err != nil {
		return types.CompanyIdentity{}, false, err
	}
	if profile.ID == "" || strings.TrimSpace(profile.ID) != profile.ID || len(profile.ID) > 128 {
		return types.CompanyIdentity{}, false, errors.New("公司身份资料不完整")
	}
	identity := types.CompanyIdentity{
		Provider: "uniqueauth", Subject: profile.ID, WxID: profile.WxID,
		UserID: s.config.CompanySSO.Bindings[profile.ID],
	}
	if identity.UserID != "" {
		return identity, identity.UserID == userID, nil
	}
	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil || user == nil || !user.IsActive {
		return types.CompanyIdentity{}, false, errors.New("无法核实平台账号归属")
	}
	matches := profile.LoginName != "" && profile.Email != "" &&
		strings.EqualFold(user.Username, profile.LoginName) && strings.EqualFold(user.Email, profile.Email)
	return identity, matches, nil
}

func (s *userService) verifyCompanyProfile(ctx context.Context, cookies []*http.Cookie) (*companyProfile, error) {
	if !s.config.CompanySSOEnabled() {
		return nil, errors.New("公司SSO未启用")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://uniqueauth.zhuanspirit.com/common/login?appCode="+url.QueryEscape(s.config.CompanySSO.AppCode), nil)
	if err != nil {
		return nil, err
	}
	required := map[string]bool{"sso_code": false, "sso_uid": false}
	seen := map[string]bool{}
	for _, c := range cookies {
		if c.Name != "sso_code" && c.Name != "sso_uid" && c.Name != "sso_company_code" && c.Name != "kid" {
			continue
		}
		if seen[c.Name] || c.Value == "" || len(c.Value) > 4096 {
			return nil, errors.New("公司登录凭证无效")
		}
		seen[c.Name] = true
		req.AddCookie(c)
		if _, ok := required[c.Name]; ok {
			required[c.Name] = true
		}
	}
	for _, ok := range required {
		if !ok {
			return nil, errors.New("请先完成公司扫码登录")
		}
	}
	// Keep the credential on the fixed company endpoint; never follow redirects.
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		direct := transport.Clone()
		direct.Proxy = nil
		client.Transport = direct
		defer direct.CloseIdleConnections()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("公司身份服务暂不可用")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("公司登录已失效，请重新扫码")
	}
	var result struct {
		Code    *int            `json:"respCode"`
		Profile *companyProfile `json:"respData"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || result.Code == nil || *result.Code != 0 || result.Profile == nil {
		return nil, errors.New("公司身份校验未通过")
	}
	return result.Profile, nil
}

func (s *userService) loginCompanyProfile(ctx context.Context, p *companyProfile) (*types.OIDCCallbackResponse, error) {
	if p == nil || strings.TrimSpace(p.ID) == "" || len(p.ID) > 128 || len(p.WxID) > 128 || strings.TrimSpace(p.LoginName) == "" {
		return nil, errors.New("公司身份资料不完整")
	}
	repo, ok := s.userRepo.(companyIdentityRepository)
	if !ok {
		return nil, errors.New("公司身份存储尚未就绪")
	}
	identity, err := repo.GetCompanyIdentity(ctx, p.ID)
	if err != nil {
		return nil, errors.New("无法读取公司身份绑定")
	}
	verified := s.config.CompanySSO.Bindings[p.ID]
	if identity != nil && (verified != "" && identity.UserID != verified || identity.WxID != "" && p.WxID != "" && identity.WxID != p.WxID) {
		return nil, errors.New("公司身份绑定冲突，请联系管理员")
	}
	var user *types.User
	isNew := false
	if identity != nil {
		user, err = s.userRepo.GetUserByID(ctx, identity.UserID)
	} else if verified != "" {
		user, err = s.userRepo.GetUserByID(ctx, verified)
	} else {
		if p.Email != "" {
			existing, e := s.userRepo.GetUserByEmail(ctx, p.Email)
			if e != nil && !isUserLookupNotFound(e) {
				return nil, errors.New("无法核实已有账号")
			}
			if existing != nil {
				return nil, errors.New("已有同邮箱账号，请管理员核实绑定后登录")
			}
		}
		name := strings.TrimSpace(p.LoginName)
		if len([]rune(name)) > 80 {
			return nil, errors.New("公司登录名过长")
		}
		existing, e := s.userRepo.GetUserByUsername(ctx, name)
		if e != nil && !isUserLookupNotFound(e) {
			return nil, errors.New("无法核实已有账号")
		}
		if existing != nil {
			return nil, errors.New("已有同用户名账号，请管理员核实绑定后登录")
		}
		sum := sha256.Sum256([]byte("uniqueauth:" + p.ID))
		suffix := hex.EncodeToString(sum[:12])
		email := p.Email
		if email == "" {
			email = "company-" + suffix + "@identity.invalid"
		}
		password, e := generateRandomString(32)
		if e != nil {
			return nil, e
		}
		user, err = s.Register(ctx, &types.RegisterRequest{Username: name, Email: email, Password: password, TenantProvisioning: types.TenantProvisioningCreatePersonal})
		isNew = true
	}
	if err != nil || user == nil || !user.IsActive {
		return nil, errors.New("账号不存在、停用或无法创建")
	}
	if identity == nil {
		err = repo.BindCompanyIdentity(ctx, &types.CompanyIdentity{Provider: "uniqueauth", Subject: p.ID, WxID: p.WxID, UserID: user.ID})
		if err != nil {
			if isNew {
				_ = s.userRepo.DeleteUser(ctx, user.ID)
				_ = s.tenantService.DeleteTenant(ctx, user.TenantID)
			}
			return nil, errors.New("无法绑定公司身份，请联系管理员")
		}
	}
	if p.Email != "" && p.Email != user.Email {
		other, e := s.userRepo.GetUserByEmail(ctx, p.Email)
		if e != nil && !isUserLookupNotFound(e) {
			return nil, errors.New("无法核实邮箱")
		}
		if other != nil && other.ID != user.ID {
			return nil, errors.New("公司邮箱与已有账号冲突，请联系管理员")
		}
		user.Email = p.Email
	}
	if name := strings.TrimSpace(p.Name); name != "" && len([]rune(name)) <= 100 {
		user.DisplayName = name
	}
	if dept := strings.TrimSpace(p.Department); dept != "" && len([]rune(dept)) <= 255 {
		user.DepartmentName = dept
	}
	if u, e := url.Parse(p.Avatar); e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && len(p.Avatar) <= 500 {
		user.Avatar = p.Avatar
	}
	if isNew {
		v := true
		user.Preferences.OidcOnlyLogin = &v
	}
	if err = s.userRepo.UpdateUser(ctx, user); err != nil {
		return nil, errors.New("无法同步公司资料")
	}
	user.LoginMethod = types.LoginMethodCompanySSO
	tenantID := s.resolveLoginTenantID(ctx, user)
	access, refresh, err := s.generateTokensForTenant(ctx, user, tenantID)
	if err != nil {
		return nil, errors.New("无法创建平台登录状态")
	}
	var tenant *types.Tenant
	if tenantID != 0 {
		tenant, err = s.tenantService.GetTenantByID(ctx, tenantID)
		if err != nil {
			return nil, err
		}
	}
	projected := user.ForLoginSession(types.LoginMethodCompanySSO)
	return &types.OIDCCallbackResponse{Success: true, User: projected, Tenant: tenant, Memberships: s.buildMembershipsForUser(ctx, projected, tenant), Token: access, RefreshToken: refresh, IsNewUser: isNew}, nil
}
