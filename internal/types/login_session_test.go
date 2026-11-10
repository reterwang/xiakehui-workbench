package types

import "testing"

func TestFeishuSessionRoleProjectionDoesNotChangeAccount(t *testing.T) {
	account := &User{ID: "admin", TenantID: 7, IsSystemAdmin: true, CanAccessAllTenants: true}
	session := account.ForLoginSession(LoginMethodFeishu)
	if session.IsSystemAdmin || session.CanAccessAllTenants || !account.IsSystemAdmin || !account.CanAccessAllTenants {
		t.Fatal("invalid session projection")
	}
	if session.LoginRole(7, TenantRoleOwner) != TenantRoleContributor || session.LoginRole(8, TenantRoleOwner) != TenantRoleViewer {
		t.Fatal("Feishu role cap not applied")
	}
	if session.LoginRole(7, TenantRoleViewer) != TenantRoleViewer {
		t.Fatal("projection must not grant missing membership permissions")
	}
	if account.ForLoginSession(LoginMethodPassword).LoginRole(7, TenantRoleOwner) != TenantRoleOwner {
		t.Fatal("administrator password permissions changed")
	}
}
