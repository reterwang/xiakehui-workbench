package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type platformProvidedAgentService struct {
	interfaces.CustomAgentService
	err error
}

func (stub *platformProvidedAgentService) GetAgentByID(context.Context, string) (*types.CustomAgent, error) {
	if stub.err != nil {
		return nil, stub.err
	}
	return &types.CustomAgent{ID: "global", TenantID: 20, IsBuiltin: true, PlatformProvided: true}, nil
}

func TestPlatformDisabledAgentDetailReturnsNotFound(t *testing.T) {
	handler := &CustomAgentHandler{service: &platformProvidedAgentService{err: service.ErrPlatformAgentDisabled}}
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.GET("/agents/:id", handler.GetAgent)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/agents/global", nil))
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestPlatformProvidedAgentsManagementGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name      string
		admin     bool
		principal string
		status    int
	}{
		{"空间所有者", false, types.PrincipalWebUser, 403},
		{"系统管理员", true, types.PrincipalWebUser, 204},
		{"机器身份", true, types.PrincipalAPIPlatform, 403},
		{"旧身份回退", true, "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &CustomAgentHandler{service: &platformProvidedAgentService{}}
			router := gin.New()
			router.PUT("/agents/:id", func(c *gin.Context) {
				ctx := context.WithValue(c.Request.Context(), types.SystemAdminContextKey, tc.admin)
				ctx = types.WithPrincipal(ctx, types.Principal{Type: tc.principal, ID: "user"})
				c.Request = c.Request.WithContext(ctx)
				if _, allowed := h.CheckAgentManagement(c); allowed {
					c.Status(http.StatusNoContent)
				}
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/agents/global", nil))
			require.Equal(t, tc.status, rec.Code)
		})
	}
}

func TestPlatformProvidedAgentsDeleteHasNoChannelSideEffects(t *testing.T) {
	h := &CustomAgentHandler{service: &platformProvidedAgentService{}}
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.DELETE("/agents/:id", h.DeleteAgent)
	req := httptest.NewRequest(http.MethodDelete, "/agents/global", nil)
	req = req.WithContext(context.WithValue(req.Context(), types.TenantIDContextKey, uint64(20)))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, 403, rec.Code, "拒绝删除前不得调用IM服务或删除关联渠道")
}
