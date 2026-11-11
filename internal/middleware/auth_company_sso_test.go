package middleware

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompanySSOPublicRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Auth(nil, nil, nil, nil, nil))
	for _, route := range []struct{ method, path string }{{"GET", "/api/v1/auth/company-sso/config"}, {"POST", "/api/v1/auth/company-sso/exchange"}} {
		r.Handle(route.method, route.path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(route.method, route.path, nil))
		if w.Code != http.StatusNoContent {
			t.Fatalf("anonymous %s %s blocked: %d", route.method, route.path, w.Code)
		}
	}
	if isNoAuthAPI("/api/v1/auth/company-sso/exchange", "GET") || isNoAuthAPI("/api/v1/auth/company-sso/config", "POST") || isNoAuthAPI("/api/v1/auth/me", "GET") {
		t.Fatal("unintended anonymous access")
	}
}
