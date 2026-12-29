package userauth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
)

const (
	deviceURL  = "https://accounts.feishu.cn/oauth/v1/device_authorization"
	tokenURL   = "https://accounts.feishu.cn/oauth/v3/token"
	profileURL = "https://open.feishu.cn/open-apis/authen/v1/user_info"
	scopes     = "offline_access wiki:node:read wiki:node:retrieve docs:permission.member:auth " +
		"docs:document:export docs:document.content:read docx:document:readonly docs:document.media:download " +
		"board:whiteboard:node:read drive:file:download"
	maxPending        = 512
	maxDeviceLifetime = 15 * time.Minute
)

var appIDPattern = regexp.MustCompile(`^cli_[A-Za-z0-9_-]{3,100}$`)

// App holds the app identity used for device or browser authorization.
type App struct {
	ID      string
	Secret  string
	browser bool
}

// AppFromCredentials parses and validates the data source's device authorization app.
func AppFromCredentials(credentials map[string]interface{}) (App, error) {
	id, _ := credentials["app_id"].(string)
	secret, _ := credentials["app_secret"].(string)
	app := App{ID: strings.TrimSpace(id), Secret: strings.TrimSpace(secret)}
	if !app.valid() {
		return App{}, errors.New("请填写有效的飞书 App ID 和 App Secret")
	}
	return app, nil
}

func (app App) valid() bool {
	return appIDPattern.MatchString(app.ID) && len(app.Secret) > 0 && len(app.Secret) <= 512 &&
		!strings.HasPrefix(app.Secret, utils.EncPrefix)
}

func (app App) fingerprint() string {
	mac := hmac.New(sha256.New, utils.GetAESKey())
	_, _ = io.WriteString(mac, "feishu-wiki-app\x00"+app.ID+"\x00"+app.Secret)
	return hex.EncodeToString(mac.Sum(nil))
}

type attemptOwner struct {
	TenantID uint64
	UserID   string
}

type consentMode uint8

const (
	consentDataSource consentMode = iota
	consentDocumentExpansion
	consentPersonalAll
	consentPersonalSelected
)

type deviceAttempt struct {
	mu         sync.Mutex
	id         string
	app        App
	scopes     []string
	mode       consentMode
	deviceCode string
	expires    time.Time
	interval   time.Duration
	nextPoll   time.Time
	result     PollResult
}

// Service manages pending authorizations and stored user grants per workspace and app.
type Service struct {
	db               *gorm.DB
	client           *http.Client
	pendingMu        sync.Mutex
	pending          map[attemptOwner]*deviceAttempt
	documentRequests map[string]documentConsentEntry
	sqliteWrite      sync.Mutex
	browser          browserOAuthConfig
	sharedApp        App
	sharedConfigured bool
}

// NewService constructs a grant service backed by the workspace database.
func NewService(db *gorm.DB) *Service {
	return &Service{
		db: db, pending: make(map[attemptOwner]*deviceAttempt),
		documentRequests: make(map[string]documentConsentEntry), client: &http.Client{
			Timeout:       12 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Enabled reports whether the service can store encrypted user grants.
func (s *Service) Enabled() bool {
	return s != nil && s.db != nil && utils.GetAESKey() != nil
}

// DeviceChallenge contains the information needed to start device consent.
type DeviceChallenge struct {
	Attempt         string `json:"attempt"`
	VerificationURL string `json:"verification_url"`
	UserCode        string `json:"user_code"`
	ExpiresIn       int64  `json:"expires_in"`
	PollAfter       int64  `json:"poll_after"`
}

// PollResult reports the current attempt state and when to poll again.
type PollResult struct {
	State       string `json:"state"`
	AccountName string `json:"account_name,omitempty"`
	PollAfter   int64  `json:"poll_after,omitempty"`
	Message     string `json:"message,omitempty"`
}

type providerError struct {
	Code  int    `json:"code"`
	Error string `json:"error"`
}

type oauthTokens struct {
	providerError
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
	Scope            string `json:"scope"`
}

// Start requests device consent for the active workspace member.
func (s *Service) Start(ctx context.Context, tenantID uint64, userID string, app App) (DeviceChallenge, error) {
	return s.StartWithScopes(ctx, tenantID, userID, app, strings.Fields(scopes))
}

// StartWithScopes uses the same personal grant as data sources, with explicit business permissions.
func (s *Service) StartWithScopes(
	ctx context.Context, tenantID uint64, userID string, app App, requested []string,
) (DeviceChallenge, error) {
	return s.startWithScopes(ctx, tenantID, userID, app, requested, consentDataSource)
}

func (s *Service) startWithScopes(
	ctx context.Context, tenantID uint64, userID string, app App, requested []string, mode consentMode,
) (DeviceChallenge, error) {
	if !s.Enabled() || !app.valid() {
		return DeviceChallenge{}, datasource.ErrFeishuOAuthUnavailable
	}
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return DeviceChallenge{}, err
	}
	owner := attemptOwner{tenantID, userID}
	var err error
	if mode == consentDataSource {
		requested, err = s.consentScopes(ctx, tenantID, userID, app, requested)
	} else {
		requested, err = normalizeConsentScopes(requested)
	}
	if err != nil {
		return DeviceChallenge{}, err
	}
	attempt := &deviceAttempt{id: rand.Text(), app: app, scopes: requested, mode: mode}
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	forget, err := s.reserveAttempt(owner, attempt)
	if err != nil {
		return DeviceChallenge{}, err
	}
	defer func() {
		if attempt.deviceCode == "" {
			forget()
		}
	}()
	var response struct {
		providerError
		DeviceCode  string `json:"device_code"`
		UserCode    string `json:"user_code"`
		URI         string `json:"verification_uri"`
		CompleteURI string `json:"verification_uri_complete"`
		ExpiresIn   int64  `json:"expires_in"`
		Interval    int64  `json:"interval"`
	}
	params := url.Values{"client_id": {app.ID}, "scope": {strings.Join(requested, " ")}}
	status, err := s.request(ctx, http.MethodPost, deviceURL, params, app, "", &response)
	if err != nil {
		return DeviceChallenge{}, errors.New("飞书授权服务暂时不可用，请重试")
	}
	if status != http.StatusOK || response.Error != "" || response.Code != 0 {
		return DeviceChallenge{}, providerFailure(response.providerError, "发起飞书扫码授权")
	}
	verificationURL := response.CompleteURI
	if verificationURL == "" {
		verificationURL = response.URI
	}
	if response.DeviceCode == "" || response.UserCode == "" || !trustedVerificationURL(verificationURL) ||
		response.ExpiresIn < 1 || response.ExpiresIn > int64(maxDeviceLifetime.Seconds()) ||
		response.Interval > response.ExpiresIn {
		return DeviceChallenge{}, errors.New("飞书未返回有效的设备授权请求，请联系应用管理员")
	}
	if response.Interval < 1 {
		response.Interval = 5
	}
	attempt.deviceCode = response.DeviceCode
	attempt.interval = time.Duration(response.Interval) * time.Second
	now := time.Now()
	attempt.expires = now.Add(time.Duration(response.ExpiresIn) * time.Second)
	attempt.nextPoll = now.Add(attempt.interval)
	time.AfterFunc(time.Until(attempt.expires), forget)
	return DeviceChallenge{attempt.id, verificationURL, response.UserCode, response.ExpiresIn, response.Interval}, nil
}

func trustedVerificationURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || len(raw) > 1800 || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "feishu.cn" || strings.HasSuffix(host, ".feishu.cn")
}

func (s *Service) reserveAttempt(owner attemptOwner, attempt *deviceAttempt) (func(), error) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if s.pending[owner] == nil && len(s.pending) >= maxPending {
		return nil, errors.New("飞书授权请求过多，请稍后再试")
	}
	s.pending[owner] = attempt
	return func() {
		s.pendingMu.Lock()
		defer s.pendingMu.Unlock()
		if s.pending[owner] == attempt {
			delete(s.pending, owner)
		}
	}, nil
}

// Poll advances or reads the member's matching authorization attempt.
func (s *Service) Poll(ctx context.Context, tenantID uint64, userID, id string) PollResult {
	expired := PollResult{State: "expired"}
	if !s.Enabled() || id == "" {
		return expired
	}
	owner := attemptOwner{tenantID, userID}
	s.pendingMu.Lock()
	attempt := s.pending[owner]
	s.pendingMu.Unlock()
	if attempt == nil || attempt.id != id {
		return expired
	}
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	if !time.Now().Before(attempt.expires) {
		return expired
	}
	if attempt.result.State != "" {
		return attempt.result
	}
	if attempt.app.browser {
		return PollResult{State: "pending", PollAfter: 2}
	}
	if time.Now().Before(attempt.nextPoll) {
		return attempt.wait()
	}
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return attempt.finish("failed", "", "无法验证当前工作空间的授权身份")
	}
	params := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {attempt.deviceCode},
	}
	tokens, status, err := s.exchange(ctx, attempt.app, params)
	switch {
	case err != nil || status == http.StatusTooManyRequests || status >= 500:
		attempt.interval += 5 * time.Second
	case tokens.Error == "slow_down":
		attempt.interval += 5 * time.Second
	case tokens.Error == "authorization_pending":
	case tokens.Error == "access_denied":
		return attempt.finish("denied", "", "")
	case tokens.Error == "expired_token" || tokens.Error == "invalid_grant":
		return attempt.finish("expired", "", "")
	case status != http.StatusOK || tokens.Error != "" || tokens.Code != 0:
		return attempt.finish("failed", "", providerFailure(tokens.providerError, "完成飞书扫码授权").Error())
	default:
		if err := validateTokensFor(tokens, false, attempt.scopes); err != nil {
			return attempt.finish("failed", "", err.Error())
		}
		name, err := s.complete(ctx, owner, attempt, tokens)
		if err != nil {
			return attempt.finish("failed", "", err.Error())
		}
		return attempt.finish("authorized", name, "")
	}
	attempt.nextPoll = time.Now().Add(attempt.interval)
	return attempt.wait()
}

func (a *deviceAttempt) wait() PollResult {
	after := time.Until(a.nextPoll) + time.Second - time.Nanosecond
	return PollResult{State: "pending", PollAfter: max(1, int64(after.Seconds()))}
}

func (a *deviceAttempt) finish(state, account, message string) PollResult {
	a.deviceCode, a.app = "", App{}
	a.result = PollResult{State: state, AccountName: account, Message: message}
	return a.result
}

func (s *Service) complete(
	ctx context.Context, owner attemptOwner, attempt *deviceAttempt, tokens oauthTokens,
) (string, error) {
	var profile struct {
		Code int `json:"code"`
		Data struct {
			OpenID    string `json:"open_id"`
			TenantKey string `json:"tenant_key"`
			Name      string `json:"name"`
		} `json:"data"`
	}
	status, err := s.request(ctx, http.MethodGet, profileURL, nil, App{}, tokens.AccessToken, &profile)
	if err != nil || status != http.StatusOK || profile.Code != 0 ||
		profile.Data.OpenID == "" || profile.Data.TenantKey == "" || profile.Data.Name == "" {
		return "", errors.New("无法读取飞书授权账号信息，请重新授权")
	}
	if attempt.app.browser && profile.Data.TenantKey != s.browser.tenantKey {
		return "", errors.New("请选择本企业的飞书账号完成授权")
	}
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if s.pending[owner] != attempt || !time.Now().Before(attempt.expires) {
		return "", errors.New("本次飞书授权已失效，请重新扫码")
	}
	row := grant{
		TenantID: owner.TenantID, UserID: owner.UserID,
		ClientID: attempt.app.ID, ClientFingerprint: attempt.app.fingerprint(),
		TenantKey: profile.Data.TenantKey, OpenID: profile.Data.OpenID, AccountName: profile.Data.Name,
	}
	switch attempt.mode {
	case consentDocumentExpansion:
		err = s.saveExpandedGrant(ctx, row, attempt.app, tokens)
	case consentPersonalAll, consentPersonalSelected:
		err = s.savePersonalGrant(ctx, row, tokens, attempt.mode == consentPersonalAll)
	default:
		err = s.saveGrant(ctx, row, tokens)
	}
	return profile.Data.Name, err
}

func providerFailure(result providerError, action string) error {
	if result.Error == "invalid_scope" {
		return fmt.Errorf("%s失败：请确认飞书应用已开通所需的用户身份权限（飞书错误码 %d）", action, result.Code)
	}
	return fmt.Errorf("%s失败：请检查 App ID、App Secret 和应用权限（飞书错误码 %d）", action, result.Code)
}

func (s *Service) exchange(ctx context.Context, app App, params url.Values) (oauthTokens, int, error) {
	params.Set("client_id", app.ID)
	params.Set("client_secret", app.Secret)
	var tokens oauthTokens
	if app.browser {
		fields := make(map[string]string, len(params))
		for name := range params {
			fields[name] = params.Get(name)
		}
		payload, err := json.Marshal(fields)
		if err != nil {
			return tokens, 0, err
		}
		status, err := s.requestBody(ctx, http.MethodPost, tokenURL, bytes.NewReader(payload),
			"application/json", App{}, "", &tokens)
		return tokens, status, err
	}
	status, err := s.request(ctx, http.MethodPost, tokenURL, params, App{}, "", &tokens)
	return tokens, status, err
}

func validateTokens(tokens oauthTokens, refreshing bool) error {
	return validateTokensFor(tokens, refreshing, strings.Fields(scopes))
}

func validateTokensFor(tokens oauthTokens, refreshing bool, required []string) error {
	if tokens.AccessToken == "" || tokens.RefreshToken == "" || tokens.ExpiresIn <= 0 || tokens.RefreshExpiresIn <= 0 ||
		tokens.ExpiresIn > int64((24*time.Hour).Seconds()) ||
		tokens.RefreshExpiresIn > int64((365*24*time.Hour).Seconds()) {
		return errors.New("飞书未返回可续期授权，请确认已授权 offline_access")
	}
	if refreshing && tokens.Scope == "" {
		return nil
	}
	granted := strings.Fields(tokens.Scope)
	for _, scope := range required {
		if scope == "offline_access" {
			continue
		}
		if !slices.Contains(granted, scope) {
			return fmt.Errorf("飞书账号尚未授予所需权限 %s", scope)
		}
	}
	return nil
}

func (s *Service) request(
	ctx context.Context, method, endpoint string, params url.Values, basic App, bearer string, dest any,
) (int, error) {
	if params != nil {
		return s.requestBody(ctx, method, endpoint, strings.NewReader(params.Encode()),
			"application/x-www-form-urlencoded", basic, bearer, dest)
	}
	return s.requestBody(ctx, method, endpoint, nil, "", basic, bearer, dest)
}

func (s *Service) requestBody(
	ctx context.Context, method, endpoint string, body io.Reader,
	contentType string, basic App, bearer string, dest any,
) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if basic.ID != "" {
		req.SetBasicAuth(basic.ID, basic.Secret)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	response, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode, json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(dest)
}
