package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestToolShareManagementPermissions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{IgnoreRelationshipsWhenMigrating: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.Organization{}, &types.OrganizationTenantMember{}, &types.ToolShare{}, &types.MCPService{}))
	require.NoError(t, db.Exec("CREATE UNIQUE INDEX tool_share_unique ON tool_shares(organization_id, resource_type, resource_id, source_tenant_id)").Error)
	require.NoError(t, db.Create(&types.Organization{ID: "space", Name: "space", OwnerID: "manager", OwnerTenantID: 1}).Error)
	for _, id := range []uint64{1, 2} {
		require.NoError(t, db.Create(&types.OrganizationTenantMember{ID: uuid.NewString(), OrganizationID: "space", TenantID: id, Role: types.OrgRoleEditor}).Error)
	}
	require.NoError(t, db.Create(&types.MCPService{ID: "own", TenantID: 1, Name: "own", CreatedBy: "manager"}).Error)
	require.NoError(t, db.Create(&types.MCPService{ID: "foreign", TenantID: 2, Name: "foreign"}).Error)
	require.NoError(t, db.Create(&types.MCPService{ID: "builtin", TenantID: 1, Name: "builtin", IsBuiltin: true}).Error)
	h := &OrganizationHandler{db: db, orgService: service.NewOrganizationService(repository.NewOrganizationRepository(db), nil, nil, nil)}
	request := func(tenant uint64, role types.TenantRole, principal string, resource string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		ctx := context.WithValue(context.Background(), types.TenantRoleContextKey, role)
		ctx = context.WithValue(ctx, types.UserIDContextKey, "manager")
		ctx = types.WithPrincipal(ctx, types.Principal{Type: principal, ID: "manager"})
		c.Set(types.TenantIDContextKey.String(), tenant)
		c.Params = gin.Params{{Key: "id", Value: "space"}}
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"resource_type":"mcp","resource_id":"`+resource+`"}`)).WithContext(ctx)
		h.CreateToolShare(c)
		require.Empty(t, c.Errors)
		return w.Code
	}
	require.Equal(t, http.StatusOK, request(1, types.TenantRoleViewer, types.PrincipalWebUser, "own"))
	require.Equal(t, http.StatusForbidden, request(1, types.TenantRoleAdmin, types.PrincipalAPITenant, "own"))
	require.Equal(t, http.StatusForbidden, request(3, types.TenantRoleAdmin, types.PrincipalWebUser, "own"))
	require.Equal(t, http.StatusNotFound, request(1, types.TenantRoleAdmin, types.PrincipalWebUser, "foreign"))
	require.Equal(t, http.StatusNotFound, request(1, types.TenantRoleAdmin, types.PrincipalWebUser, "builtin"))
	require.Equal(t, http.StatusOK, request(1, types.TenantRoleAdmin, types.PrincipalWebUser, "own"))
	require.Equal(t, http.StatusOK, request(1, types.TenantRoleAdmin, types.PrincipalWebUser, "own"))
	var rows []types.ToolShare
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	remove := func(tenant uint64) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		ctx := context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleAdmin)
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "manager"})
		c.Set(types.TenantIDContextKey.String(), tenant)
		c.Params = gin.Params{{Key: "id", Value: "space"}, {Key: "share_id", Value: rows[0].ID}}
		c.Request = httptest.NewRequest("DELETE", "/", nil).WithContext(ctx)
		h.RemoveToolShare(c)
		require.Empty(t, c.Errors)
		return w.Code
	}
	require.Equal(t, http.StatusForbidden, remove(2))
	require.NoError(t, db.Model(&types.OrganizationTenantMember{}).Where("tenant_id = ?", 2).Update("role", types.OrgRoleAdmin).Error)
	require.Equal(t, http.StatusOK, remove(2))
}
