package router

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPlatformRoutesDenyNonAdminAndExposeNoSessionWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := &rbacGuards{cfg: &config.Config{}}
	r := gin.New()
	p := RouterParams{PlatformManagementHandler: &handler.PlatformManagementHandler{}, KBHandler: &handler.KnowledgeBaseHandler{}, KnowledgeHandler: &handler.KnowledgeHandler{}, CustomAgentHandler: &handler.CustomAgentHandler{}, InitializationHandler: &handler.InitializationHandler{}, ChunkHandler: &handler.ChunkHandler{}, FAQHandler: &handler.FAQHandler{}, TagHandler: &handler.TagHandler{}, WikiPageHandler: &handler.WikiPageHandler{}, TenantMemberHandler: &handler.TenantMemberHandler{}, TenantInvitationHandler: &handler.TenantInvitationHandler{}, MessageHandler: &handler.MessageHandler{}, SessionHandler: &session.Handler{}}
	RegisterPlatformManagementRoutes(r.Group("/api/v1"), p, g)
	for _, path := range []string{"/builtin-agents", "/sessions", "/tenants", "/resources/agents", "/tenants/2/sessions/x/messages", "/tenants/2/agents", "/tenants/2/members"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/system/admin/platform"+path, nil))
		require.Equal(t, 403, w.Code, path)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/system/admin/platform/tenants/2/ownership-transfer", nil))
	require.Equal(t, 403, w.Code, "空间交接必须拒绝非平台管理员")
	machine := gin.New()
	machine.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.SystemAdminContextKey, true)
		c.Request = c.Request.WithContext(types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPIPlatform, ID: "key"}))
	})
	RegisterPlatformManagementRoutes(machine.Group("/api/v1"), p, g)
	w = httptest.NewRecorder()
	machine.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/system/admin/platform/tenants/2/ownership-transfer", nil))
	require.Equal(t, 403, w.Code, "机器身份不得交接空间")
	for _, engine := range []*gin.Engine{r, machine} {
		w = httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("PUT", "/api/v1/system/admin/platform/builtin-agents/builtin-quick-answer", nil))
		require.Equal(t, 403, w.Code, "即使关闭空间RBAC或持有平台API key，也不能修改全局内置智能体")
	}
	for _, route := range r.Routes() {
		if route.Method != "GET" {
			require.NotContains(t, route.Path, "/sessions/", "read-only routes must never mount runtime or mutations")
		}
	}
}
