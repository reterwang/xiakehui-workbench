package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

type CompanySSOConfig struct {
	Enable       bool   `yaml:"enable"`
	AppCode      string `yaml:"app_code"`
	PublicOrigin string `yaml:"public_origin"`
	// Bindings are administrator-verified company record id -> local user id.
	Bindings map[string]string `yaml:"bindings" json:"-"`
}

func (c *Config) CompanySSOEnabled() bool {
	return c != nil && c.CompanySSO != nil && c.CompanySSO.Enable
}
func (c *Config) CorporateLoginEnabled() bool { return c.FeishuEnabled() || c.CompanySSOEnabled() }

func applyCompanySSO(c *Config) error {
	if c.CompanySSO == nil {
		c.CompanySSO = &CompanySSOConfig{}
	}
	f := c.CompanySSO
	if v := os.Getenv("COMPANY_SSO_ENABLE"); v != "" {
		f.Enable = strings.EqualFold(v, "true")
	}
	if v := strings.TrimSpace(os.Getenv("COMPANY_SSO_APP_CODE")); v != "" {
		f.AppCode = v
	}
	if v := strings.TrimSpace(os.Getenv("COMPANY_SSO_PUBLIC_ORIGIN")); v != "" {
		f.PublicOrigin = v
	}
	if !f.Enable {
		return nil
	}
	u, err := url.Parse(f.PublicOrigin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || f.AppCode == "" {
		return fmt.Errorf("company_sso requires app_code and HTTPS public_origin without path")
	}
	if c.FeishuEnabled() || (c.OIDCAuth != nil && c.OIDCAuth.Enable) {
		return fmt.Errorf("company_sso cannot coexist with Feishu OAuth or OIDC")
	}
	return nil
}
