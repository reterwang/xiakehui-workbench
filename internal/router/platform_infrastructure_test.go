package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPlatformInfrastructureRejectsWorkspaceOwnerEvenWithoutRBAC(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := &rbacGuards{cfg: &config.Config{}}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.TenantRoleContextKey, types.TenantRoleOwner))
		c.Next()
	})
	group := r.Group("/api/v1")
	RegisterVectorStoreRoutes(group, &handler.VectorStoreHandler{}, g)
	RegisterStorageBackendRoutes(group, &handler.StorageBackendHandler{}, g)
	RegisterSandboxConfigRoutes(group, &handler.SandboxConfigHandler{}, &handler.SandboxSkillHandler{}, g)
	RegisterWebSearchProviderRoutes(group, &handler.WebSearchProviderHandler{}, &handler.WebSearchProviderCredentialsHandler{}, g)
	for _, tc := range []struct{ method, path string }{
		{"POST", "/vector-stores"}, {"PUT", "/vector-stores/id"}, {"DELETE", "/vector-stores/id"},
		{"POST", "/storage-backends"}, {"PUT", "/storage-backends/id/default"},
		{"POST", "/sandbox-configs"}, {"PUT", "/sandbox-configs/workspace-policy"},
		{"POST", "/web-search-providers"}, {"PUT", "/web-search-providers/id/credentials"},
		{"GET", "/sandbox-configs/id"}, {"GET", "/storage-backends/id"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1"+tc.path, nil))
		require.Equal(t, http.StatusForbidden, w.Code, tc.method+tc.path)
	}
	for _, key := range []string{"parser-engine-config", "storage-engine-config", "web-search-config"} {
		route := gin.New()
		route.PUT("/:key", g.InfrastructureKVScope(), func(c *gin.Context) { t.Fatal("configuration write must be denied") })
		w := httptest.NewRecorder()
		route.ServeHTTP(w, httptest.NewRequest("PUT", "/"+key, nil))
		require.Equal(t, http.StatusForbidden, w.Code)
	}
}
