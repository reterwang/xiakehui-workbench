package types

import "testing"

func TestLoginSessionPreservesBaselinePermissions(t *testing.T) {
	for _, method := range []string{LoginMethodFeishu, LoginMethodCompanySSO, LoginMethodPassword} {
		for _, admin := range []bool{false, true} {
			account := &User{ID: "user", TenantID: 7, IsSystemAdmin: admin, CanAccessAllTenants: admin}
			session := account.ForLoginSession(method)
			if session == account || session.LoginMethod != method || account.LoginMethod != "" || session.IsSystemAdmin != admin || session.CanAccessAllTenants != admin {
				t.Fatalf("%s changed account permissions or mutated the account", method)
			}
			for _, tenantID := range []uint64{7, 8} {
				for _, role := range []TenantRole{TenantRoleViewer, TenantRoleContributor, TenantRoleAdmin, TenantRoleOwner} {
					if session.LoginRole(tenantID, role) != role {
						t.Fatalf("%s changed resolved membership role %s", method, role)
					}
				}
			}
		}
	}
}
