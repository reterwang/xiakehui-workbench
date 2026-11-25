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

type feishuIdentityRepository interface {
	GetFeishuIdentity(context.Context, string, string, string) (*types.FeishuIdentity, error)
	BindFeishuIdentity(context.Context, *types.FeishuIdentity) error
}

type feishuProfile struct {
	OpenID    string `json:"open_id"`
	TenantKey string `json:"tenant_key"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Avatar    string `json:"avatar_url"`
}

// Fixed HTTPS endpoints prevent operator/user-controlled callback URLs from
// becoming credential-bearing HTTP requests to arbitrary services.
const (
	feishuTokenEndpoint   = "https://passport.feishu.cn/suite/passport/oauth/token"
	feishuProfileEndpoint = "https://passport.feishu.cn/suite/passport/oauth/userinfo"
)

func (s *userService) LoginWithFeishu(ctx context.Context, code string) (*types.OIDCCallbackResponse, error) {
	if !s.config.FeishuEnabled() || code == "" {
		return nil, errors.New("飞书登录未启用或授权码缺失")
	}
	f := s.config.FeishuAuth
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {f.ClientID}, "client_secret": {f.ClientSecret}, "code": {code}, "redirect_uri": {f.RedirectURI}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, feishuTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Code        *int   `json:"code"`
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Error       string `json:"error"`
	}
	if err := feishuJSON(req, &token); err != nil || (token.Code != nil && *token.Code != 0) ||
		token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") || token.Error != "" {
		return nil, errors.New("飞书授权失败，请刷新二维码重试；仍失败请联系管理员检查应用可用范围")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, feishuProfileEndpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	var profile struct {
		feishuProfile
		Code    *int   `json:"code"`
		Error   string `json:"error"`
		Sub     string `json:"sub"`
		Picture string `json:"picture"`
	}
	// The QR flow returns top-level OAuth fields, not the v1 API's code/data
	// envelope. Explicit provider errors must never be treated as identities.
	if err := feishuJSON(req, &profile); err != nil ||
		(profile.Code != nil && *profile.Code != 0) || profile.Error != "" {
		return nil, errors.New("无法获取飞书账号信息，请重试")
	}
	if profile.OpenID == "" {
		profile.OpenID = profile.Sub
	} else if profile.Sub != "" && profile.Sub != profile.OpenID {
		return nil, errors.New("飞书返回的账号标识不一致，请重新登录")
	}
	if !strings.HasPrefix(profile.Avatar, "https://") && strings.HasPrefix(profile.Picture, "https://") {
		profile.Avatar = profile.Picture
	}
	return s.loginFeishuProfile(ctx, &profile.feishuProfile)
}

func feishuJSON(req *http.Request, dst interface{}) error {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("Feishu request rejected")
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst)
}

func (s *userService) loginFeishuProfile(ctx context.Context, p *feishuProfile) (*types.OIDCCallbackResponse, error) {
	f := s.config.FeishuAuth
	if p == nil || p.OpenID == "" || p.TenantKey == "" || p.TenantKey != f.TenantKey {
		return nil, errors.New("该飞书账号不属于允许登录的公司组织")
	}
	if strings.TrimSpace(p.Name) == "" {
		return nil, errors.New("飞书未返回用户姓名，请联系管理员检查应用的身份信息获取配置")
	}
	repo, ok := s.userRepo.(feishuIdentityRepository)
	if !ok {
		return nil, errors.New("飞书身份存储尚未就绪")
	}
	identity, err := repo.GetFeishuIdentity(ctx, f.ClientID, f.TenantKey, p.OpenID)
	if err != nil {
		return nil, errors.New("无法读取账号绑定，请稍后重试")
	}
	verifiedID := f.Bindings[p.OpenID]
	if identity != nil && verifiedID != "" && verifiedID != identity.UserID {
		return nil, errors.New("飞书身份绑定冲突，请联系管理员核实")
	}
	isNew := false
	var user *types.User
	if identity != nil {
		user, err = s.userRepo.GetUserByID(ctx, identity.UserID)
	} else if verifiedID != "" {
		user, err = s.userRepo.GetUserByID(ctx, verifiedID)
		if err == nil && user != nil && user.IsActive {
			err = repo.BindFeishuIdentity(ctx, &types.FeishuIdentity{ClientID: f.ClientID, TenantKey: f.TenantKey, OpenID: p.OpenID, UserID: user.ID})
		}
	} else {
		// Email is only a collision signal, never proof that identities match.
		if p.Email != "" {
			existing, lookupErr := s.userRepo.GetUserByEmail(ctx, p.Email)
			if lookupErr != nil && !isUserLookupNotFound(lookupErr) {
				return nil, errors.New("无法核实已有账号，请稍后重试")
			}
			if existing != nil {
				return nil, errors.New("发现已有同邮箱账号，请联系管理员核实并绑定飞书后登录")
			}
		}
		sum := sha256.Sum256([]byte(f.ClientID + ":" + f.TenantKey + ":" + p.OpenID))
		suffix := hex.EncodeToString(sum[:12])
		email := p.Email
		if email == "" {
			email = "feishu-" + suffix + "@identity.invalid"
		}
		password, randomErr := generateRandomString(32)
		if randomErr != nil {
			return nil, randomErr
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = "飞书用户"
		}
		if runes := []rune(name); len(runes) > 60 {
			name = string(runes[:60])
		}
		user, err = s.Register(ctx, &types.RegisterRequest{Username: name + "-" + suffix[:8], Email: email, Password: password, TenantProvisioning: types.TenantProvisioningCreatePersonal})
		if err == nil {
			err = repo.BindFeishuIdentity(ctx, &types.FeishuIdentity{ClientID: f.ClientID, TenantKey: f.TenantKey, OpenID: p.OpenID, UserID: user.ID})
			if err != nil {
				_ = s.userRepo.DeleteUser(ctx, user.ID)
				_ = s.tenantService.DeleteTenant(ctx, user.TenantID)
			}
		}
		isNew = true
	}
	if err != nil || user == nil {
		return nil, errors.New("无法完成账号绑定或创建，请联系管理员核实")
	}
	if !user.IsActive {
		return nil, errors.New("账号已停用")
	}
	// Update profile on the durable account before producing a restricted
	// projection. Session flags must never revoke the stored admin role.
	if strings.HasPrefix(p.Avatar, "https://") {
		user.Avatar = p.Avatar
	}
	if name := strings.TrimSpace(p.Name); name != "" && len([]rune(name)) <= 100 {
		other, lookupErr := s.userRepo.GetUserByUsername(ctx, name)
		if lookupErr != nil && !isUserLookupNotFound(lookupErr) {
			return nil, errors.New("无法同步飞书资料，请稍后重试")
		}
		if other == nil || other.ID == user.ID {
			user.Username = name
		}
	}
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return nil, errors.New("无法同步飞书资料，请稍后重试")
	}
	user.LoginMethod = types.LoginMethodFeishu
	tenantID := s.resolveLoginTenantID(ctx, user)
	access, refresh, err := s.generateTokensForTenant(ctx, user, tenantID)
	if err != nil {
		return nil, errors.New("无法创建登录状态")
	}
	var tenant *types.Tenant
	if tenantID != 0 {
		tenant, err = s.tenantService.GetTenantByID(ctx, tenantID)
		if err != nil {
			return nil, errors.New("无法读取个人空间")
		}
	}
	projected := user.ForLoginSession(types.LoginMethodFeishu)
	return &types.OIDCCallbackResponse{Success: true, Message: "登录成功", User: projected, Tenant: tenant, Memberships: s.buildMembershipsForUser(ctx, projected, tenant), Token: access, RefreshToken: refresh, IsNewUser: isNew}, nil
}
