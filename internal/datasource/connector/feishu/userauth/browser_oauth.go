// Package userauth manages Feishu grants for individual data source configurators.
package userauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
)

const (
	// CallbackPath is the callback registered for browser-based consent.
	CallbackPath = "/api/v1/feishu-wiki-oauth/callback"
	// BrowserOAuthTTL is the lifetime of a pending browser authorization.
	BrowserOAuthTTL     = 10 * time.Minute
	browserAuthorizeURL = "https://accounts.feishu.cn/open-apis/authen/v1/authorize"
)

type browserOAuthConfig struct {
	app         App
	tenantKey   string
	redirectURI string
	localHTTP   bool
}

// NewConfiguredService enables platform browser consent when its callback is configured.
func NewConfiguredService(db *gorm.DB, cfg *config.Config) *Service {
	service := NewService(db)
	service.configureSharedApp()
	if cfg == nil || cfg.FeishuAuth == nil {
		return service
	}
	redirectURI := strings.TrimSpace(os.Getenv("FEISHU_WIKI_OAUTH_REDIRECT_URI"))
	parsed, err := url.Parse(redirectURI)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawPath != "" ||
		parsed.Path != CallbackPath || strings.ContainsAny(redirectURI, "?#") {
		return service
	}
	loopback := strings.EqualFold(parsed.Hostname(), "localhost") || net.ParseIP(parsed.Hostname()).IsLoopback()
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopback) {
		return service
	}
	service.browser = browserOAuthConfig{
		app:       App{ID: cfg.FeishuAuth.ClientID, Secret: cfg.FeishuAuth.ClientSecret, browser: true},
		tenantKey: cfg.FeishuAuth.TenantKey, redirectURI: redirectURI, localHTTP: parsed.Scheme == "http",
	}
	return service
}

// PlatformApp returns the configured browser-consent app if it is available.
func (s *Service) PlatformApp() (App, bool) {
	if !s.Enabled() || s.browser.redirectURI == "" || s.browser.tenantKey == "" || !s.browser.app.valid() {
		return App{}, false
	}
	return s.browser.app, true
}

// SecureBrowserCookie allows a non-Secure cookie only on a configured loopback HTTP callback.
func (s *Service) SecureBrowserCookie() bool { return !s.browser.localHTTP }

// BrowserChallenge identifies a pending consent attempt and the URL to open.
type BrowserChallenge struct {
	AuthorizationURL string   `json:"authorization_url"`
	Attempt          string   `json:"attempt"`
	ExpiresIn        int64    `json:"expires_in"`
	PollAfter        int64    `json:"poll_after"`
	RemainingScopes  []string `json:"remaining_scopes,omitempty"`
}

type browserState struct {
	Owner     attemptOwner
	Challenge string
}

func browserChallengeFor(verifier string) string {
	digest := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

// StartBrowser opens a consent attempt for a workspace member and returns its cookie verifier.
func (s *Service) StartBrowser(
	ctx context.Context, tenantID uint64, userID, origin string,
) (BrowserChallenge, string, error) {
	return s.StartBrowserWithScopes(ctx, tenantID, userID, origin, strings.Fields(scopes))
}

// StartBrowserWithScopes shares the existing browser binding and callback with data source consent.
func (s *Service) StartBrowserWithScopes(
	ctx context.Context, tenantID uint64, userID, origin string, requested []string,
) (BrowserChallenge, string, error) {
	return s.startBrowserWithScopes(ctx, tenantID, userID, origin, requested, consentDataSource)
}

func (s *Service) startBrowserWithScopes(
	ctx context.Context, tenantID uint64, userID, origin string, requested []string, mode consentMode,
) (BrowserChallenge, string, error) {
	app, ok := s.PlatformApp()
	if !ok {
		return BrowserChallenge{}, "", datasource.ErrFeishuOAuthUnavailable
	}
	if origin+CallbackPath != s.browser.redirectURI {
		return BrowserChallenge{}, "", errors.New("请使用管理员配置的侠客汇地址进行飞书授权")
	}
	if err := s.checkMember(ctx, tenantID, userID); err != nil {
		return BrowserChallenge{}, "", err
	}
	var err error
	if mode == consentDataSource {
		requested, err = s.consentScopes(ctx, tenantID, userID, app, requested)
	} else {
		requested, err = normalizeConsentScopes(requested)
	}
	if err != nil {
		return BrowserChallenge{}, "", err
	}
	owner := attemptOwner{tenantID, userID}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return BrowserChallenge{}, "", err
	}
	verifier := base64.RawURLEncoding.EncodeToString(nonce[:])
	challenge := browserChallengeFor(verifier)
	payload, err := json.Marshal(browserState{Owner: owner, Challenge: challenge})
	if err != nil {
		return BrowserChallenge{}, "", err
	}
	state, err := utils.EncryptAESGCM(string(payload), utils.GetAESKey())
	if err != nil {
		return BrowserChallenge{}, "", err
	}
	attempt := &deviceAttempt{
		id: challenge, app: app, scopes: requested, mode: mode, expires: time.Now().Add(BrowserOAuthTTL),
	}
	forget, err := s.reserveAttempt(owner, attempt)
	if err != nil {
		return BrowserChallenge{}, "", err
	}
	time.AfterFunc(time.Until(attempt.expires), forget)
	query := url.Values{
		"client_id": {app.ID}, "redirect_uri": {s.browser.redirectURI}, "response_type": {"code"},
		"scope": {strings.Join(requested, " ")}, "state": {state}, "prompt": {"consent"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	return BrowserChallenge{
		AuthorizationURL: browserAuthorizeURL + "?" + query.Encode(),
		Attempt:          challenge,
		ExpiresIn:        int64(BrowserOAuthTTL.Seconds()),
		PollAfter:        2,
	}, verifier, nil
}

// CompleteBrowser verifies the browser callback and completes the pending grant.
func (s *Service) CompleteBrowser(ctx context.Context, state, verifier, code string) error {
	if code == "" {
		return errors.New("飞书授权请求无效或已取消，请重新发起授权")
	}
	return s.resolveBrowser(ctx, state, verifier, code)
}

// DenyBrowser verifies a cancellation callback without changing the stored grant.
func (s *Service) DenyBrowser(ctx context.Context, state, verifier string) error {
	return s.resolveBrowser(ctx, state, verifier, "")
}

func (s *Service) resolveBrowser(ctx context.Context, state, verifier, code string) error {
	if _, ok := s.PlatformApp(); !ok || len(verifier) != base64.RawURLEncoding.EncodedLen(32) ||
		len(state) > 4096 || !strings.HasPrefix(state, utils.EncPrefix) {
		return errors.New("飞书授权请求无效或已取消，请重新发起授权")
	}
	plain, err := utils.DecryptStoredSecret(state)
	var pending browserState
	if err != nil || json.Unmarshal([]byte(plain), &pending) != nil ||
		subtle.ConstantTimeCompare([]byte(pending.Challenge), []byte(browserChallengeFor(verifier))) != 1 {
		return errors.New("飞书授权请求无效，请重新发起授权")
	}
	s.pendingMu.Lock()
	attempt := s.pending[pending.Owner]
	s.pendingMu.Unlock()
	if attempt == nil || attempt.id != pending.Challenge {
		return errors.New("飞书授权请求已过期，请重新发起授权")
	}
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	if !attempt.app.browser || !time.Now().Before(attempt.expires) || attempt.result.State != "" {
		return errors.New("飞书授权请求已结束，请返回发起授权的页面")
	}
	if code == "" {
		attempt.finish("denied", "", "")
		return nil
	}
	if err := s.completeBrowserGrant(ctx, pending.Owner, attempt, verifier, code); err != nil {
		attempt.finish("failed", "", err.Error())
		return err
	}
	return nil
}

func (s *Service) completeBrowserGrant(
	ctx context.Context, owner attemptOwner, attempt *deviceAttempt, verifier, code string,
) error {
	if err := s.checkMember(ctx, owner.TenantID, owner.UserID); err != nil {
		return err
	}
	params := url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {s.browser.redirectURI},
	}
	if attempt.mode != consentPersonalAll && attempt.mode != consentPersonalSelected {
		params.Set("scope", strings.Join(attempt.scopes, " "))
	}
	tokens, status, err := s.exchange(ctx, attempt.app, params)
	if err != nil || status != http.StatusOK || tokens.Error != "" || tokens.Code != 0 {
		return providerFailure(tokens.providerError, "完成飞书浏览器授权")
	}
	if err := validateTokensFor(tokens, false, attempt.scopes); err != nil {
		return err
	}
	name, err := s.complete(ctx, owner, attempt, tokens)
	if err != nil {
		return err
	}
	attempt.finish("authorized", name, "")
	return nil
}
