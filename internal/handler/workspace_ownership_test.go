package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWorkspaceOwnershipHandlerValidatesAndScopesTransfer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.Tenant{}, &types.TenantMember{}, &types.AuditLog{}))
	for _, id := range []uint64{1, 2} {
		require.NoError(t, db.Create(&types.Tenant{ID: id, Name: fmt.Sprintf("space-%d", id)}).Error)
		require.NoError(t, db.Create(&types.TenantMember{UserID: "a", TenantID: id, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}).Error)
	}
	require.NoError(t, db.Create(&types.User{ID: "b", Username: "b", Email: "b@example.test", TenantID: 1}).Error)
	h := NewPlatformManagementHandler(db)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.SystemAdminContextKey, true)
		c.Request = c.Request.WithContext(types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "operator"}))
		c.Next()
		if len(c.Errors) > 0 {
			appErr, ok := apperrors.IsAppError(c.Errors.Last().Err)
			if ok {
				c.JSON(appErr.HTTPCode, gin.H{"error": appErr.Message})
			}
		}
	})
	r.POST("/tenants/:tenant_id/ownership-transfer", h.Scope, h.TransferOwnership)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"previous_owner_id":"a","successor_email":"invalid"}`, 400},
		{`{"previous_owner_id":"a","successor_email":"missing@example.test"}`, 404},
		{`{"previous_owner_id":"wrong","successor_email":"b@example.test"}`, 409},
		{`{"previous_owner_id":"a","successor_email":"b@example.test","previous_owner_role":"owner"}`, 200},
		{`{"previous_owner_id":"a","successor_email":"b@example.test"}`, 409},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/tenants/1/ownership-transfer", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, w.Body.String())
	}
	var members []types.TenantMember
	require.NoError(t, db.Order("tenant_id, user_id").Find(&members).Error)
	require.Len(t, members, 3)
	require.Equal(t, types.TenantRoleViewer, members[0].Role)
	require.Equal(t, types.TenantRoleOwner, members[1].Role)
	require.Equal(t, uint64(2), members[2].TenantID)
	require.Equal(t, types.TenantRoleOwner, members[2].Role)
	var audit types.AuditLog
	require.NoError(t, db.First(&audit).Error)
	require.Equal(t, "operator", audit.ActorUserID)
	var details map[string]string
	require.NoError(t, json.Unmarshal(audit.Details, &details))
	require.Equal(t, "viewer", details["previous_owner_new_role"])
}
