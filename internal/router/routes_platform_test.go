package router

import (
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPlatformRoutesDenyNonAdminAndExposeNoSessionWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := &rbacGuards{cfg: &config.Config{}}
	r := gin.New()
	p := RouterParams{PlatformManagementHandler: &handler.PlatformManagementHandler{}, KBHandler: &handler.KnowledgeBaseHandler{}, KnowledgeHandler: &handler.KnowledgeHandler{}, CustomAgentHandler: &handler.CustomAgentHandler{}, InitializationHandler: &handler.InitializationHandler{}, ChunkHandler: &handler.ChunkHandler{}, FAQHandler: &handler.FAQHandler{}, TagHandler: &handler.TagHandler{}, WikiPageHandler: &handler.WikiPageHandler{}, TenantMemberHandler: &handler.TenantMemberHandler{}, TenantInvitationHandler: &handler.TenantInvitationHandler{}, MessageHandler: &handler.MessageHandler{}, SessionHandler: &session.Handler{}}
	RegisterPlatformManagementRoutes(r.Group("/api/v1"), p, g)
	for _, path := range []string{"/sessions", "/tenants", "/resources/agents", "/tenants/2/sessions/x/messages", "/tenants/2/agents", "/tenants/2/members"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/system/admin/platform"+path, nil))
		require.Equal(t, 403, w.Code, path)
	}
	for _, route := range r.Routes() {
		if route.Method != "GET" {
			require.NotContains(t, route.Path, "/sessions/", "read-only routes must never mount runtime or mutations")
		}
	}
}
