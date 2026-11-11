package handler

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

type companyStubService struct {
	interfaces.UserService
	calls int
}

func TestCompanySSOBrowserEntry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewAuthHandler(&config.Config{CompanySSO: &config.CompanySSOConfig{Enable: true, PublicOrigin: "https://kb.example.com", AppCode: "weknora"}}, &companyStubService{}, nil, nil, nil)
	r := gin.New()
	r.Use(middleware.Auth(nil, nil, nil, nil, nil))
	r.GET("/api/v1/auth/company-sso/config", h.GetCompanySSOConfig)
	r.POST("/api/v1/auth/company-sso/exchange", h.CompanySSOExchange)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/auth/company-sso/config", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("anonymous config blocked: %d", w.Code)
	}
	var body struct {
		LoginURL string `json:"login_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(body.LoginURL)
	if err != nil || u.Host != "zzsso.zhuanspirit.com" || u.Path != "/login" || u.Query().Get("targetHost") != "kb.example.com" || u.Query().Get("urlParam") != "/redirect?redirect=https://kb.example.com%2Flogin" {
		t.Fatalf("unexpected browser entry: %s", body.LoginURL)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/company-sso/exchange", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected handler CSRF check, got %d", w.Code)
	}
}

func (s *companyStubService) LoginWithCompanySSO(context.Context, []*http.Cookie) (*types.OIDCCallbackResponse, error) {
	s.calls++
	return &types.OIDCCallbackResponse{Success: true, Token: "local-token"}, nil
}
func TestCompanySSOExchangeOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &companyStubService{}
	h := NewAuthHandler(&config.Config{CompanySSO: &config.CompanySSOConfig{Enable: true, PublicOrigin: "https://kb.example.com", AppCode: "weknora"}}, svc, nil, nil, nil)
	r := gin.New()
	r.POST("/exchange", h.CompanySSOExchange)
	for _, tc := range []struct {
		origin, header string
		status         int
	}{{"", "", 403}, {"https://evil.example", "1", 403}, {"https://kb.example.com", "", 403}, {"https://kb.example.com", "1", 200}} {
		req := httptest.NewRequest(http.MethodPost, "/exchange", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-WeKnora-SSO", tc.header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("got %d want %d", w.Code, tc.status)
		}
	}
	if svc.calls != 1 {
		t.Fatal("CSRF request reached identity service")
	}
}
