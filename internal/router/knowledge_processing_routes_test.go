package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestKnowledgeProcessingRoutesRejectUnprivilegedCalls(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1))
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "viewer"})
		c.Request = c.Request.WithContext(ctx)
	})
	enabled := true
	g := &rbacGuards{
		cfg:       &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}},
		kbService: &stubWikiKBLookup{kbs: map[string]*types.KnowledgeBase{}},
		kbCreator: func(*gin.Context) (string, error) { return "other-owner", nil },
	}
	RegisterKnowledgeProcessingRoutes(r.Group("/api/v1"), &handler.KnowledgeProcessingHandler{}, g)
	for _, suffix := range []string{"processing-tasks", "processing-syncs"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases/private/"+suffix, nil))
		require.NotEqual(t, http.StatusOK, w.Code)
	}
	w := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/knowledge-bases/private/processing-tasks/retry",
		strings.NewReader(`{"knowledge_ids":["private-doc"]}`))
	r.ServeHTTP(w, request)
	require.Equal(t, http.StatusForbidden, w.Code)
}
