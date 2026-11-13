package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPlatformBuiltinManagementListsExactlyFourAndScopesConfigurationOnly(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../config"))
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&repository.PlatformInfrastructure{}, &types.Tenant{}, &types.CustomAgent{}, &types.Model{}, &types.PlatformModelDefaults{}))
	require.NoError(t, db.Create(&repository.PlatformInfrastructure{ID: 1, TenantID: 10}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 10, Name: "固定配置空间"}).Error)
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1, Settings: types.DefaultSettings{ChatModelID: "global"}}).Error)
	require.NoError(t, db.Create(&types.Model{ID: "global", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive}).Error)
	h := NewPlatformManagementHandler(db)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(20))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "actual-admin")
		c.Request = c.Request.WithContext(ctx)
	})
	r.GET("/builtins", h.BuiltinAgents)
	r.PUT("/builtins/:id", h.BuiltinAgentScope, func(c *gin.Context) {
		tenantID, _ := types.TenantIDFromContext(c.Request.Context())
		userID, _ := types.UserIDFromContext(c.Request.Context())
		c.JSON(200, gin.H{"tenant": tenantID, "user": userID})
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/builtins", nil))
	require.Equal(t, 200, w.Code)
	var body struct {
		Data     []*types.CustomAgent `json:"data"`
		TenantID uint64               `json:"config_tenant_id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.EqualValues(t, 10, body.TenantID)
	require.Len(t, body.Data, 4)
	for i, id := range types.PlatformBuiltinAgentIDs() {
		require.Equal(t, id, body.Data[i].ID)
		require.Equal(t, "global", body.Data[i].Config.ModelID)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("PUT", "/builtins/builtin-quick-answer", nil))
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"tenant":10,"user":"actual-admin"}`, w.Body.String())
	for _, id := range []string{types.BuiltinWeKnoraAssistantID, "custom-agent"} {
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("PUT", "/builtins/"+id, nil))
		require.Equal(t, 404, w.Code)
	}
}
