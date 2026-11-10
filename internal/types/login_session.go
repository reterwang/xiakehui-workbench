package types

const LoginMethodFeishu = "feishu"
const LoginMethodPassword = "password"

// ForLoginSession returns a projection. Never persist session permission flags
// back into the account's durable administrator role.
func (u *User) ForLoginSession(method string) *User {
	if u == nil {
		return nil
	}
	cp := *u
	cp.LoginMethod = method
	if method == LoginMethodFeishu {
		cp.IsSystemAdmin = false
		cp.CanAccessAllTenants = false
	}
	return &cp
}

func (u *User) LoginRole(tenantID uint64, role TenantRole) TenantRole {
	if u == nil || u.LoginMethod != LoginMethodFeishu {
		return role
	}
	if tenantID != u.TenantID {
		return TenantRoleViewer
	}
	if role.HasPermission(TenantRoleAdmin) {
		return TenantRoleContributor
	}
	return role
}

// FeishuIdentity binds an application-scoped stable identity to one local user.
type FeishuIdentity struct {
	ClientID  string `gorm:"primaryKey"`
	TenantKey string `gorm:"primaryKey"`
	OpenID    string `gorm:"primaryKey"`
	UserID    string `gorm:"uniqueIndex;not null"`
}
