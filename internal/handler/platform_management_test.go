package handler

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPlatformSessionListIncludesKindsAndScopesDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Session{}))
	for _, s := range []types.Session{
		{ID: "one", TenantID: 1, UserID: "alice", Title: "普通"},
		{ID: "two", TenantID: 2, UserID: "bob", Kind: types.SessionKindAssistant, Title: "助手"},
		{ID: "child", TenantID: 2, UserID: "channel-user", Kind: types.SessionKindAgentDelegated, ParentSessionID: "two"},
		{ID: "unknown", TenantID: 2},
	} {
		require.NoError(t, db.Create(&s).Error)
	}
	h := NewPlatformManagementHandler(db)
	r := gin.New()
	r.GET("/sessions", h.Sessions)
	r.GET("/detail/:id", func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1)))
	}, h.ReadSession, h.Session)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/sessions", nil))
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"total":4`)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/sessions?tenant_id=2&user_id=bob", nil))
	require.Contains(t, w.Body.String(), `"total":1`)
	require.NotContains(t, w.Body.String(), "alice")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/detail/two", nil))
	require.Equal(t, 404, w.Code)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/sessions?tenant_id=bad", nil))
	require.Equal(t, 400, w.Code)
}

func TestPlatformDefaultsRejectDisabledAndWrongCapability(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.PlatformModelDefaults{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1}).Error)
	m := types.Model{ID: "embedding", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive}
	require.NoError(t, db.Create(&m).Error)
	h := NewPlatformManagementHandler(db)
	r := gin.New()
	r.PUT("/defaults", h.UpdateDefaults)
	r.Use(func(c *gin.Context) {
		c.Next()
		if len(c.Errors) > 0 {
			c.JSON(400, gin.H{"error": c.Errors.String()})
		}
	})
	// Handler errors are recorded even without the application's error middleware.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("PUT", "/defaults", strings.NewReader(`{"chat_model_id":"embedding"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpdateDefaults(c)
	require.NotEmpty(t, c.Errors)
	var state types.PlatformModelDefaults
	require.NoError(t, db.First(&state, 1).Error)
	require.Empty(t, state.Settings.ChatModelID)
}

func TestPlatformScopeRetainsIdentityAndGrantsOnlyTargetTenant(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}))
	require.NoError(t, db.Create(&types.Tenant{ID: 7, Name: "target"}).Error)
	h := NewPlatformManagementHandler(db)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 1, UserID: "real-admin", Role: types.TenantRoleViewer})
		c.Request = c.Request.WithContext(ctx)
	})
	r.GET("/tenants/:tenant_id", h.Scope, func(c *gin.Context) {
		caller := types.CallerFromContext(c.Request.Context())
		require.Equal(t, uint64(7), caller.TenantID)
		require.Equal(t, types.TenantRoleOwner, caller.Role)
		require.Equal(t, "real-admin", caller.UserID)
		c.Status(204)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/tenants/7", nil))
	require.Equal(t, 204, w.Code)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/tenants/8", nil))
	require.Equal(t, 404, w.Code)
}
