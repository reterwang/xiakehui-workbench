package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// FeishuAuthConfig connects directly to Feishu OAuth, independently of a company SSO gateway.
type FeishuAuthConfig struct {
	Enable       bool   `yaml:"enable" json:"enable"`
	ClientID     string `yaml:"client_id" json:"client_id"`
	ClientSecret string `yaml:"client_secret" json:"-"`
	TenantKey    string `yaml:"tenant_key" json:"-"`
	RedirectURI  string `yaml:"redirect_uri" json:"redirect_uri"`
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
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(f.RedirectURI, "?#") ||
		u.RawPath != "" || u.Path != "/api/v1/auth/feishu/callback" || (u.Scheme != "https" && !f.LocalHTTPCallback()) {
		return fmt.Errorf("feishu_auth.redirect_uri requires HTTPS (HTTP is allowed only for localhost/loopback) " +
			"and /api/v1/auth/feishu/callback without credentials, query or fragment")
	}
	if port := u.Port(); port != "" {
		value, err := strconv.Atoi(port)
		if err != nil || value < 1 || value > 65535 {
			return fmt.Errorf("feishu_auth.redirect_uri contains an invalid port")
		}
	}
	if c.OIDCAuth != nil && c.OIDCAuth.Enable {
		return fmt.Errorf("company Feishu login cannot be enabled together with generic OIDC")
	}
	return nil
}

// LocalHTTPCallback is based only on trusted configuration, never proxy headers.
// Production callbacks keep Secure cookies; local HTTP must set and clear the
// browser binding with the same cookie attributes.
func (f *FeishuAuthConfig) LocalHTTPCallback() bool {
	if f == nil {
		return false
	}
	u, err := url.Parse(f.RedirectURI)
	if err != nil || u.Scheme != "http" {
		return false
	}
	if strings.EqualFold(u.Hostname(), "localhost") {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}
