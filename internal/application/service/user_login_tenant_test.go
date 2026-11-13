package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

type loginTenantTestTenants struct{ feishuTestTenants }

func (s loginTenantTestTenants) GetTenantsByIDs(ctx context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	tenants := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		tenants[id], _ = s.GetTenantByID(ctx, id)
	}
	return tenants, nil
}

func TestSystemAdminReloginReturnsHomeAndPreservesAccess(t *testing.T) {
	for _, tc := range []struct {
		method     string
		allTenants bool
	}{
		{types.LoginMethodPassword, false}, {types.LoginMethodPassword, true},
		{types.LoginMethodCompanySSO, false}, {types.LoginMethodCompanySSO, true},
		{types.LoginMethodFeishu, false}, {types.LoginMethodFeishu, true},
	} {
		name := tc.method
		if tc.allTenants {
			name += "/cross-tenant"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			svc, repo := companyTestService()
			svc.tenantService = loginTenantTestTenants{}
			hash, err := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.MinCost)
			require.NoError(t, err)
			oidcOnly := true
			repo.users["operator"] = &types.User{
				ID: "operator", TenantID: 7, Email: "operator@example.com", PasswordHash: string(hash),
				IsActive: true, IsSystemAdmin: true, CanAccessAllTenants: tc.allTenants,
				Preferences: types.UserPreferences{OidcOnlyLogin: &oidcOnly},
			}
			svc.memberService = &membershipLookupService{members: []*types.TenantMember{
				{TenantID: 7, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
			}}
			svc.config.CompanySSO.Bindings = map[string]string{"company-operator": "operator"}
			svc.config.FeishuAuth.Bindings = map[string]string{"feishu-operator": "operator"}

			checkToken := func(token string, tenantID uint64) *types.User {
				t.Helper()
				user, active, err := svc.ValidateToken(ctx, token)
				require.NoError(t, err)
				require.Equal(t, tenantID, active)
				require.Equal(t, uint64(7), user.TenantID)
				require.Equal(t, tc.method, user.LoginMethod)
				require.True(t, user.IsSystemAdmin)
				require.Equal(t, tc.allTenants, user.CanAccessAllTenants)
				return user
			}
			login := func() (*types.User, *types.Tenant, string, string) {
				t.Helper()
				switch tc.method {
				case types.LoginMethodPassword:
					response, err := svc.Login(ctx, &types.LoginRequest{Email: "operator@example.com", Password: "Password123"})
					require.NoError(t, err)
					require.True(t, response.Success)
					return response.User, response.ActiveTenant, response.Token, response.RefreshToken
				case types.LoginMethodCompanySSO:
					response, err := svc.loginCompanyProfile(ctx, &companyProfile{ID: "company-operator", LoginName: "operator"})
					require.NoError(t, err)
					require.True(t, response.Success)
					return response.User, response.Tenant, response.Token, response.RefreshToken
				default:
					response, err := svc.loginFeishuProfile(ctx, &feishuProfile{OpenID: "feishu-operator", TenantKey: "company", Name: "管理员"})
					require.NoError(t, err)
					require.True(t, response.Success)
					return response.User, response.Tenant, response.Token, response.RefreshToken
				}
			}

			user, _, _, refresh := login()
			// Enter another workspace and renew there before logging out.
			switched, err := svc.SwitchTenant(ctx, user, 42, refresh)
			require.NoError(t, err)
			checkToken(switched.Token, 42)
			access, _, err := svc.RefreshToken(ctx, switched.RefreshToken)
			require.NoError(t, err)
			checkToken(access, 42)
			require.NoError(t, svc.Logout(ctx, access))

			// A fresh login must agree on home in the response and JWT,
			// and its first renewal must not resurrect the previous workspace.
			user, tenant, access, refresh := login()
			require.NotNil(t, tenant)
			require.Equal(t, uint64(7), tenant.ID)
			checkToken(access, 7)
			access, refresh, err = svc.RefreshToken(ctx, refresh)
			require.NoError(t, err)
			checkToken(access, 7)
			require.Nil(t, repo.users["operator"].Preferences.LastActiveTenantID)
			require.True(t, *repo.users["operator"].Preferences.OidcOnlyLogin)
			require.Len(t, svc.buildMembershipsForUser(ctx, user, tenant), 1)

			// Relogin changes the landing space, not administrator access.
			switched, err = svc.SwitchTenant(ctx, user, 42, refresh)
			require.NoError(t, err)
			checkToken(switched.Token, 42)
			require.Equal(t, types.TenantRoleOwner, switched.Memberships[0].Role)
			require.Len(t, switched.Memberships, 1)
		})
	}
}

func TestOrdinaryCompanyReloginKeepsRememberedWorkspace(t *testing.T) {
	ctx := context.Background()
	svc, repo := companyTestService()
	svc.tenantService = loginTenantTestTenants{}
	preferred := uint64(42)
	repo.users["member"] = &types.User{
		ID: "member", TenantID: 7, IsActive: true,
		Preferences: types.UserPreferences{LastActiveTenantID: &preferred},
	}
	svc.config.CompanySSO.Bindings = map[string]string{"company-member": "member"}
	svc.memberService = &membershipLookupService{members: []*types.TenantMember{
		{TenantID: 7, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{TenantID: 42, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
	}}
	response, err := svc.loginCompanyProfile(ctx, &companyProfile{ID: "company-member", LoginName: "member"})
	require.NoError(t, err)
	require.Equal(t, uint64(42), response.Tenant.ID)
	user, active, err := svc.ValidateToken(ctx, response.Token)
	require.NoError(t, err)
	require.Equal(t, uint64(42), active)
	require.False(t, user.IsSystemAdmin)
	require.False(t, user.CanAccessAllTenants)
}
