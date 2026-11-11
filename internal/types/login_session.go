package types

const LoginMethodFeishu = "feishu"
const LoginMethodPassword = "password"

// ForLoginSession records the login method without changing account permissions.
func (u *User) ForLoginSession(method string) *User {
	if u == nil {
		return nil
	}
	cp := *u
	cp.LoginMethod = method
	return &cp
}

// LoginRole preserves the resolved membership role for every login method.
func (u *User) LoginRole(_ uint64, role TenantRole) TenantRole {
	return role
}

// FeishuIdentity binds an application-scoped stable identity to one local user.
type FeishuIdentity struct {
	ClientID  string `gorm:"primaryKey"`
	TenantKey string `gorm:"primaryKey"`
	OpenID    string `gorm:"primaryKey"`
	UserID    string `gorm:"uniqueIndex;not null"`
}
