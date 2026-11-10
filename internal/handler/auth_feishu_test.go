package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/gin-gonic/gin"
)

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
	if auth.Host != "passport.feishu.cn" || auth.Query().Get("redirect_uri") != h.configInfo.FeishuAuth.RedirectURI {
		t.Fatal("incorrect authorize URL")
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
