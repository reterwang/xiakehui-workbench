package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type platformSwitchTenants struct{ interfaces.TenantService }

func (platformSwitchTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if id == 1 || id == 42 {
		return &types.Tenant{ID: id}, nil
	}
	return nil, nil
}

// Exercise the actual JWT session construction and role gates with cross-tenant
// superuser access disabled. Temporary platform access must preserve identity.
func TestPlatformAdministratorTenantSwitch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name   string
		admin  bool
		member types.TenantRole
		target string
		floor  types.TenantRole
		status int
		role   types.TenantRole
	}{
		{"temporary admin without membership", true, "", "42", types.TenantRoleAdmin, 204, types.TenantRoleAdmin},
		{"foreign viewer temporarily becomes admin", true, types.TenantRoleViewer, "42", types.TenantRoleAdmin, 204, types.TenantRoleAdmin},
		{"foreign owner is capped at admin", true, types.TenantRoleOwner, "42", types.TenantRoleAdmin, 204, types.TenantRoleAdmin},
		{"owner-only action rejected", true, "", "42", types.TenantRoleOwner, 403, ""},
		{"home owner retained", true, "", "1", types.TenantRoleOwner, 204, types.TenantRoleOwner},
		{"missing tenant rejected", true, "", "999", types.TenantRoleViewer, 400, ""},
		{"ordinary or revoked nonmember rejected", false, "", "42", types.TenantRoleViewer, 403, ""},
		{"revoked admin retains only real viewer", false, types.TenantRoleViewer, "42", types.TenantRoleViewer, 204, types.TenantRoleViewer},
		{"revoked viewer cannot mutate", false, types.TenantRoleViewer, "42", types.TenantRoleAdmin, 403, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members := newFakeMemberService()
			members.seedActive("operator", 1, types.TenantRoleOwner)
			if tc.member != "" {
				members.seedActive("operator", 42, tc.member)
			}
			memberCount := len(members.members)
			user := &types.User{ID: "operator", TenantID: 1, IsSystemAdmin: tc.admin, IsActive: true}
			cfg := cfgWithRBAC(true)
			r := gin.New()
			r.Use(func(c *gin.Context) {
				if !authenticateJWTUser(c, platformSwitchTenants{}, members, cfg, user, 1) {
					return
				}
				c.Next()
			})
			r.GET("/resource", RequireRole(tc.floor, cfg), func(c *gin.Context) {
				ctx := c.Request.Context()
				caller := types.CallerFromContext(ctx)
				if caller.UserID != user.ID || caller.Role != tc.role {
					t.Fatalf("unexpected caller: %+v", caller)
				}
				principal, _ := types.PrincipalFromContext(ctx)
				if principal != (types.Principal{Type: types.PrincipalWebUser, ID: user.ID}) {
					t.Fatalf("identity changed: %+v", principal)
				}
				if caller.TenantID != 42 && tc.target != "1" {
					t.Fatalf("wrong target: %+v", caller)
				}
				c.Status(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodGet, "/resource", nil)
			req.Header.Set("X-Tenant-ID", tc.target)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.status, w.Body.String())
			}
			if len(members.addCalls) != 0 || len(members.members) != memberCount {
				t.Fatal("visiting must not write memberships")
			}
			if tc.member != "" && members.members[memberKey(user.ID, 42)].Role != tc.member {
				t.Fatal("persistent role changed")
			}
		})
	}
}
