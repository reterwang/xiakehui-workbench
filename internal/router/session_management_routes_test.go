package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	sessionhandler "github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUserSessionHistoryDeletionRoutesAreForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(middleware.ErrorHandler())
	guards := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{}}}
	api := engine.Group("/api/v1")
	RegisterSessionRoutes(api, &sessionhandler.Handler{}, nil, guards)
	RegisterMessageRoutes(api, &handler.MessageHandler{}, guards)
	for _, path := range []string{"/sessions/batch", "/sessions/s1", "/sessions/s1/messages", "/messages/s1/m1", "/sessions/s1/rewind"} {
		t.Run(path, func(t *testing.T) {
			method := http.MethodDelete
			if path == "/sessions/s1/rewind" {
				method = http.MethodPost
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, httptest.NewRequest(method, "/api/v1"+path, nil))
			require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
		})
	}
}
