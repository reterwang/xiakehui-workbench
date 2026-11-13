package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSharedSkillManagementPreservesSourceAndSystemAdminGuard(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&repository.PlatformInfrastructure{}, &types.TenantSkillEntity{}))
	require.NoError(t, db.Create(&repository.PlatformInfrastructure{ID: 1, TenantID: 1}).Error)
	for _, owner := range []uint64{1, 2, 3} {
		require.NoError(t, db.Create(&types.TenantSkillEntity{ID: fmt.Sprint(owner), TenantID: owner, SandboxConfigID: "image", Name: fmt.Sprint(owner)}).Error)
	}
	for _, tc := range []struct {
		name        string
		resource    string
		systemAdmin bool
		status      int
		owner       uint64
	}{
		{"source keeps ownership", "2", true, http.StatusOK, 2},
		{"legacy uses platform", "1", true, http.StatusOK, 1},
		{"foreign never selects its owner", "3", true, http.StatusOK, 1},
		{"workspace admin cannot install", "2", false, http.StatusForbidden, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &rbacGuards{cfg: &config.Config{}, db: db}
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set(types.TenantIDContextKey.String(), uint64(2))
				ctx := context.WithValue(c.Request.Context(), types.SystemAdminContextKey, tc.systemAdmin)
				ctx = types.WithExecutionTenant(ctx, 2)
				c.Request = c.Request.WithContext(ctx)
				c.Next()
			})
			r.GET("/:id/skills/:skillId", g.SystemAdmin(), g.SkillResourceScope(), func(c *gin.Context) {
				owner := c.GetUint64(types.TenantIDContextKey.String())
				contextOwner, _ := types.TenantIDFromContext(c.Request.Context())
				require.Equal(t, tc.owner, owner)
				require.Equal(t, owner, contextOwner)
				c.Status(http.StatusOK)
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/image/skills/"+tc.resource, nil))
			require.Equal(t, tc.status, w.Code)
		})
	}
}
