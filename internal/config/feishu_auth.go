package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// FeishuAuthConfig connects directly to Feishu OAuth, independently of a company SSO gateway.
type FeishuAuthConfig struct {
	Enable       bool   `yaml:"enable" json:"enable"`
	ClientID     string `yaml:"client_id" json:"client_id"`
	ClientSecret string `yaml:"client_secret" json:"-"`
	TenantKey    string `yaml:"tenant_key" json:"-"`
	RedirectURI  string `yaml:"redirect_uri" json:"redirect_uri"`
	// Scopes is optional: basic identity and name need no additional scope.
	Scopes string `yaml:"scopes" json:"-"`
	// Bindings is an operator-verified open_id -> existing user ID mapping.
	// The repository persists each binding and refuses conflicting identities.
	Bindings map[string]string `yaml:"bindings" json:"-"`
}

func (c *Config) FeishuEnabled() bool {
	return c != nil && c.FeishuAuth != nil && c.FeishuAuth.Enable
}

func applyFeishuEnvOverrides(c *Config) {
	if c.FeishuAuth == nil {
		c.FeishuAuth = &FeishuAuthConfig{}
	}
	f := c.FeishuAuth
	if v := strings.TrimSpace(os.Getenv("FEISHU_AUTH_ENABLE")); v != "" {
		f.Enable = strings.EqualFold(v, "true")
	}
	for key, dst := range map[string]*string{
		"FEISHU_AUTH_CLIENT_ID": &f.ClientID, "FEISHU_AUTH_CLIENT_SECRET": &f.ClientSecret,
		"FEISHU_AUTH_TENANT_KEY": &f.TenantKey, "FEISHU_AUTH_REDIRECT_URI": &f.RedirectURI,
		"FEISHU_AUTH_SCOPES": &f.Scopes,
	} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			*dst = v
		}
	}
}

func validateFeishuAuth(c *Config) error {
	if !c.FeishuEnabled() {
		return nil
	}
	f := c.FeishuAuth
	if f.ClientID == "" || f.ClientSecret == "" || f.TenantKey == "" {
		return fmt.Errorf("feishu_auth requires client_id, client_secret and tenant_key")
	}
	u, err := url.Parse(f.RedirectURI)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/v1/auth/feishu/callback" {
		return fmt.Errorf("feishu_auth.redirect_uri must be an HTTPS origin with /api/v1/auth/feishu/callback")
	}
	if c.OIDCAuth != nil && c.OIDCAuth.Enable {
		return fmt.Errorf("company Feishu login cannot be enabled together with generic OIDC")
	}
	return nil
}
