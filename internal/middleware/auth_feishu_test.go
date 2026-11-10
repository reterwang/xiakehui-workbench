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

func TestFeishuCannotUseAdminRoleEvenWithRBACRolloutOff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.UserContextKey, &types.User{ID: "admin", LoginMethod: types.LoginMethodFeishu})
		ctx = types.WithCaller(ctx, types.Caller{UserID: "admin", TenantID: 7, Role: types.TenantRoleOwner})
		c.Request = c.Request.WithContext(ctx)
	})
	r.GET("/admin", RequireRole(types.TenantRoleAdmin, &config.Config{Tenant: &config.TenantConfig{}}), func(c *gin.Context) { c.Status(http.StatusOK) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatal("Feishu session bypassed administrator login requirement")
	}
}
