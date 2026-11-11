package types

const LoginMethodCompanySSO = "company_sso"

func IsCorporateLogin(method string) bool {
	return method == LoginMethodFeishu || method == LoginMethodCompanySSO
}

// CompanyIdentity uses the provider record ID; WxID is retained as metadata,
// never silently substituted for an existing binding key.
type CompanyIdentity struct {
	Provider string `gorm:"primaryKey"`
	Subject  string `gorm:"primaryKey"`
	WxID     string
	UserID   string `gorm:"uniqueIndex;not null"`
}
