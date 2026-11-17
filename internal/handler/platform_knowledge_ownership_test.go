package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPlatformKnowledgeBaseOwnershipUsesMembersAndSuccessfulTransfers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.TenantMember{}, &types.KnowledgeBase{}, &types.AuditLog{}))
	for _, user := range []types.User{
		{ID: "alice", Username: "alice", DisplayName: "原用户", Email: "alice@example.test", PasswordHash: "private-password-hash"},
		{ID: "root", Username: "root", Email: "root@example.test", IsSystemAdmin: true},
		{ID: "carol", Username: "carol", Email: "carol@example.test"},
	} {
		require.NoError(t, db.Create(&user).Error)
	}
	for _, member := range []types.TenantMember{
		{TenantID: 1, UserID: "alice", Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
		{TenantID: 1, UserID: "root", Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{TenantID: 1, UserID: "carol", Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{TenantID: 1, UserID: "suspended", Role: types.TenantRoleOwner, Status: types.TenantMemberStatusSuspended},
		{TenantID: 1, UserID: "deleted", Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, DeletedAt: gorm.DeletedAt{Time: time.Now(), Valid: true}},
	} {
		require.NoError(t, db.Create(&member).Error)
	}
	for _, kb := range []types.KnowledgeBase{
		{ID: "kb-a", TenantID: 1, Name: "原用户名下的资料", CreatorID: "alice"},
		{ID: "kb-b", TenantID: 1, Name: "另一个知识库", CreatorID: "carol"},
		{ID: "kb-c", TenantID: 2, Name: "未记录创建者的旧知识库"},
	} {
		require.NoError(t, db.Create(&kb).Error)
	}
	transferredAt := time.Date(2026, 11, 17, 10, 0, 19, 0, time.UTC)
	for _, audit := range []types.AuditLog{
		{ID: 1, TenantID: 1, Action: types.AuditActionWorkspaceOwnershipTransferred, Outcome: types.AuditOutcomeSuccess, Details: types.JSON(`{"previous_owner_id":"carol","successor_id":"alice"}`)},
		{ID: 2, TenantID: 1, Action: types.AuditActionWorkspaceOwnershipTransferred, Outcome: types.AuditOutcomeSuccess, CreatedAt: transferredAt, Details: types.JSON(`{"previous_owner_id":"alice","successor_id":"root"}`)},
		{ID: 3, TenantID: 1, Action: types.AuditActionWorkspaceOwnershipTransferred, Outcome: types.AuditOutcomeFailed, Details: types.JSON(`{"previous_owner_id":"root","successor_id":"carol"}`)},
		{ID: 4, TenantID: 1, Action: types.AuditAction("workspace.copied_to_root"), Outcome: types.AuditOutcomeSuccess, Details: types.JSON(`{}`)},
		{ID: 5, TenantID: 2, Action: types.AuditAction("workspace.copied_to_root"), Outcome: types.AuditOutcomeSuccess, Details: types.JSON(`{}`)},
	} {
		require.NoError(t, db.Create(&audit).Error)
	}
	h := NewPlatformManagementHandler(db)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Next()
		if len(c.Errors) > 0 {
			c.JSON(500, gin.H{"error": c.Errors.String()})
		}
	})
	r.GET("/resources/:kind", h.Resources)
	read := func(query string) []platformKnowledgeBaseRow {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/resources/knowledge-bases"+query, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "private-password-hash")
		require.NotContains(t, w.Body.String(), "alice@example.test")
		var response struct {
			Data  []platformKnowledgeBaseRow `json:"data"`
			Total int64                      `json:"total"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		if query == "" {
			require.EqualValues(t, 3, response.Total)
		}
		return response.Data
	}
	rows := read("")
	require.Len(t, rows, 3)
	require.Equal(t, "原用户名下的资料", rows[0].Name)
	require.Equal(t, "alice", rows[0].Creator.ID)
	require.Equal(t, "原用户", rows[0].Creator.DisplayName)
	require.Equal(t, []platformOwnershipUser{{ID: "root", Username: "root"}, {ID: "carol", Username: "carol"}}, rows[0].WorkspaceOwners)
	require.NotNil(t, rows[0].LastOwnershipTransfer)
	require.Equal(t, "alice", rows[0].LastOwnershipTransfer.PreviousOwner.ID)
	require.Equal(t, "root", rows[0].LastOwnershipTransfer.Successor.ID)
	require.True(t, transferredAt.Equal(rows[0].LastOwnershipTransfer.CreatedAt))
	require.Equal(t, rows[0].WorkspaceOwners, rows[1].WorkspaceOwners)
	require.Equal(t, "carol", rows[1].Creator.ID)
	require.NotNil(t, rows[2].WorkspaceOwners)
	require.Empty(t, rows[2].WorkspaceOwners)
	require.Empty(t, rows[2].Creator.ID)
	require.Nil(t, rows[2].LastOwnershipTransfer)

	// 分页、空间筛选和搜索仍以知识库为单位，不因多个 owner 扩大行数。
	page := read("?tenant_id=1&page=2&page_size=1")
	require.Len(t, page, 1)
	require.Equal(t, "kb-b", page[0].ID)
	require.Equal(t, "carol", page[0].Creator.ID)
	require.Len(t, read("?q=未记录"), 1)
	require.Empty(t, read("?tenant_id=99"))

	// 删除账号后仍保留创建者 ID；不能把平台管理员或当前 owner 回填成创建者。
	require.NoError(t, db.Delete(&types.User{}, "id = ?", "alice").Error)
	rows = read("?tenant_id=1")
	require.Equal(t, platformOwnershipUser{ID: "alice"}, rows[0].Creator)
	var member types.TenantMember
	require.NoError(t, db.Where("tenant_id = ? AND user_id = ?", 1, "alice").First(&member).Error)
	require.Equal(t, types.TenantRoleViewer, member.Role)
	var auditCount int64
	require.NoError(t, db.Model(&types.AuditLog{}).Count(&auditCount).Error)
	require.EqualValues(t, 5, auditCount)
}
