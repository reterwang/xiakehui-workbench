package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func TestCorporateLoginUsesBaselineRoleGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, method := range []string{types.LoginMethodFeishu, types.LoginMethodCompanySSO, types.LoginMethodPassword} {
		for _, role := range []types.TenantRole{types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner} {
			r := gin.New()
			r.Use(func(c *gin.Context) {
				ctx := context.WithValue(c.Request.Context(), types.UserContextKey, &types.User{ID: "user", LoginMethod: method})
				ctx = types.WithCaller(ctx, types.Caller{UserID: "user", TenantID: 7, Role: role})
				c.Request = c.Request.WithContext(ctx)
			})
			enforced := true
			r.GET("/admin", RequireRole(types.TenantRoleAdmin, &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforced}}), func(c *gin.Context) { c.Status(http.StatusOK) })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/admin", nil))
			want := http.StatusForbidden
			if role.HasPermission(types.TenantRoleAdmin) {
				want = http.StatusOK
			}
			if w.Code != want {
				t.Fatalf("%s role %s: got %d, want %d", method, role, w.Code, want)
			}
		}
	}
}
