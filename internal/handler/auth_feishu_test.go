package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type stubFeishuCallbackUserService struct {
	interfaces.UserService
	code string
}

func (s *stubFeishuCallbackUserService) LoginWithFeishu(_ context.Context, code string) (*types.OIDCCallbackResponse, error) {
	s.code = code
	return &types.OIDCCallbackResponse{Success: true, IsNewUser: true, User: &types.User{ID: "new-user", Username: "扫码同事", Avatar: "https://example.com/avatar.png", LoginMethod: types.LoginMethodFeishu}, Token: "platform-token", RefreshToken: "platform-refresh"}, nil
}

func TestFeishuCallbackCompletesRegistrationAndHandlesCancellation(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		wantSuccess bool
	}{
		{"success", "code=one-time-code", true},
		{"cancelled", "error=access_denied", false},
		{"missing code", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			svc := &stubFeishuCallbackUserService{}
			h := NewAuthHandler(&config.Config{FeishuAuth: &config.FeishuAuthConfig{Enable: true, ClientID: "app", RedirectURI: "https://login.example.com/api/v1/auth/feishu/callback"}}, svc, nil, nil, nil)
			r := gin.New()
			r.GET("/url", h.GetFeishuURL)
			r.GET("/callback", h.FeishuCallback)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/url", nil))
			var urls map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &urls); err != nil {
				t.Fatal(err)
			}
			auth, _ := url.Parse(urls["authorization_url"])
			req := httptest.NewRequest(http.MethodGet, "/callback?state="+url.QueryEscape(auth.Query().Get("state"))+"&"+tc.query, nil)
			req.AddCookie(w.Result().Cookies()[0])
			w = httptest.NewRecorder()
			r.ServeHTTP(w, req)
			location, err := url.Parse(w.Header().Get("Location"))
			if err != nil || w.Code != http.StatusFound || location.Path != "/login" || location.RawQuery != "" {
				t.Fatal("callback must return to login without URL query credentials")
			}
			fragment, _ := url.ParseQuery(location.Fragment)
			if tc.wantSuccess {
				raw, err := base64.RawURLEncoding.DecodeString(fragment.Get("oidc_result"))
				if err != nil {
					t.Fatal(err)
				}
				var response types.OIDCCallbackResponse
				if err := json.Unmarshal(raw, &response); err != nil || !response.IsNewUser || response.User == nil || response.User.Username != "扫码同事" || response.Token != "platform-token" || svc.code != "one-time-code" {
					t.Fatal("callback lost auto-registration/profile result")
				}
			} else if fragment.Get("oidc_error") == "" || svc.code != "" {
				t.Fatal("failed consent must not reach registration")
			}
			cleared := w.Result().Cookies()
			if len(cleared) != 1 || cleared[0].Name != feishuNonceCookie || cleared[0].MaxAge >= 0 {
				t.Fatal("callback did not consume browser binding")
			}
		})
	}
}

func TestFeishuURLAndBrowserBinding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &AuthHandler{configInfo: &config.Config{FeishuAuth: &config.FeishuAuthConfig{Enable: true, ClientID: "app", RedirectURI: "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback"}}}
	r := gin.New()
	r.GET("/url", h.GetFeishuURL)
	r.GET("/callback", h.FeishuCallback)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/url", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	auth, _ := url.Parse(payload["authorization_url"])
	query := auth.Query()
	if auth.Host != "passport.feishu.cn" || auth.Path != "/suite/passport/oauth/authorize" ||
		query.Get("redirect_uri") != h.configInfo.FeishuAuth.RedirectURI ||
		query.Get("response_type") != "code" || query.Get("client_id") != "app" || query.Has("scope") {
		t.Fatal("incorrect authorize URL")
	}
	qr, err := url.Parse(payload["qr_url"])
	if err != nil || qr.Host != auth.Host || qr.Path != "/suite/passport/sso/qr" ||
		qr.Query().Get("goto") != auth.String() || qr.Query().Get("sdk_version") != "1.0.3" {
		t.Fatal("QR URL does not match the official SDK's authorize target")
	}
	if strings.Contains(w.Body.String(), "client_secret") {
		t.Fatal("secret leaked")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("cookie not protected")
	}
	// Signed state without this browser's cookie cannot complete login.
	callback := "/callback?code=anything&state=" + url.QueryEscape(auth.Query().Get("state"))
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, callback, nil))
	if w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "oidc_error=") {
		t.Fatal("unbound callback accepted")
	}
	// A changed state must fail even with a valid browser cookie.
	req := httptest.NewRequest(http.MethodGet, callback+"tampered", nil)
	req.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if !strings.Contains(w.Header().Get("Location"), "oidc_error=") {
		t.Fatal("tampered callback accepted")
	}
}

func TestFeishuLocalHTTPBrowserBindingAndCallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, origin := range []string{
		"http://localhost:5173", "http://127.0.0.1:5173", "http://[::1]:5173", "https://login.example.com",
	} {
		t.Run(origin, func(t *testing.T) {
			svc := &stubFeishuCallbackUserService{}
			cfg := &config.Config{FeishuAuth: &config.FeishuAuthConfig{
				Enable: true, ClientID: "app", RedirectURI: origin + "/api/v1/auth/feishu/callback",
			}}
			h := NewAuthHandler(cfg, svc, nil, nil, nil)
			r := gin.New()
			r.GET("/api/v1/auth/feishu/url", h.GetFeishuURL)
			r.GET("/api/v1/auth/feishu/callback", h.FeishuCallback)
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, origin+"/api/v1/auth/feishu/url", nil)
			// An untrusted forwarded protocol cannot change cookie security.
			req.Header.Set("X-Forwarded-Proto", "http")
			r.ServeHTTP(w, req)
			var payload map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			auth, _ := url.Parse(payload["authorization_url"])
			cookie := w.Result().Cookies()[0]
			wantSecure := strings.HasPrefix(origin, "https:")
			if cookie.Secure != wantSecure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode ||
				cookie.Path != "/api/v1/auth/feishu" || cookie.Domain != "" {
				t.Fatalf("incorrect browser binding attributes: %+v", cookie)
			}
			callback := cfg.FeishuAuth.RedirectURI + "?code=local-code&state=" +
				url.QueryEscape(auth.Query().Get("state"))
			// Local development does not skip browser binding.
			w = httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, callback, nil))
			if svc.code != "" || !strings.Contains(w.Header().Get("Location"), "oidc_error=") {
				t.Fatal("local callback without cookie accepted")
			}
			req = httptest.NewRequest(http.MethodGet, callback, nil)
			req.AddCookie(cookie)
			w = httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if svc.code != "local-code" || !strings.HasPrefix(w.Header().Get("Location"), "/login#oidc_result=") {
				t.Fatal("browser-bound local callback did not complete")
			}
			cleared := w.Result().Cookies()[0]
			if cleared.Secure != cookie.Secure || cleared.HttpOnly != cookie.HttpOnly || cleared.Path != cookie.Path ||
				cleared.SameSite != cookie.SameSite || cleared.MaxAge >= 0 {
				t.Fatal("callback did not clear the same binding cookie")
			}
		})
	}
}

func TestFeishuModeRejectsAlternateRegistrationAndAutoSetup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &AuthHandler{configInfo: &config.Config{FeishuAuth: &config.FeishuAuthConfig{Enable: true}}}
	for name, handler := range map[string]gin.HandlerFunc{
		"register": h.Register, "invite": h.RegisterByInvite, "auto-setup": h.AutoSetup,
		"oidc-url": h.GetOIDCAuthorizationURL, "oidc-start": h.OIDCStart,
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			handler(c)
			if w.Code != http.StatusForbidden {
				t.Fatal("alternate authentication path accepted")
			}
		})
	}
}
