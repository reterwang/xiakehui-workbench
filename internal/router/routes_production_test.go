package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProductionRoutesRejectInsufficientRoles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		role         types.TenantRole
		method, path string
	}{
		{types.TenantRoleViewer, "POST", "/documents"},
		{types.TenantRoleViewer, "POST", "/documents/source/runs"},
		{types.TenantRoleViewer, "PUT", "/runs/run/units"},
		{types.TenantRoleContributor, "POST", "/tags/tag/review"},
		{types.TenantRoleContributor, "PUT", "/tags/tag"},
	} {
		t.Run(string(tc.role)+tc.path, func(t *testing.T) {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Request = c.Request.WithContext(types.WithCaller(c.Request.Context(), types.Caller{TenantID: 1, UserID: "member", Role: tc.role}))
				c.Next()
			})
			on := true
			RegisterProductionRoutes(r.Group("/production"), &handler.ProductionHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &on}}})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(tc.method, "/production/production"+tc.path, strings.NewReader("{}")))
			require.Equal(t, http.StatusForbidden, w.Code)
		})
	}
}
