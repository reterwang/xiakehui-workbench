package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFeishuConfigAllowsOnlyHTTPSOrLocalHTTPCallback(t *testing.T) {
	c := &Config{FeishuAuth: &FeishuAuthConfig{Enable: true, ClientID: "app", ClientSecret: "test-only", TenantKey: "company", RedirectURI: "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback"}}
	if err := validateFeishuAuth(c); err != nil {
		t.Fatal(err)
	}
	for _, origin := range []string{
		"http://localhost:5173", "http://127.0.0.1:5173", "http://[::1]:5173", "https://localhost:5173",
	} {
		c.FeishuAuth.RedirectURI = origin + "/api/v1/auth/feishu/callback"
		if err := validateFeishuAuth(c); err != nil {
			t.Fatalf("valid local callback rejected: %s: %v", origin, err)
		}
	}
	for _, redirect := range []string{
		"http://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback", "https://xkhub.zhuanspirit.com/other",
		"https://user@example.com/api/v1/auth/feishu/callback",
		"https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback?next=bad",
		"http://localhost.evil.example:5173/api/v1/auth/feishu/callback",
		"http://192.168.1.2:5173/api/v1/auth/feishu/callback",
		"http://localhost:5173/api/v1/auth/feishu/callback#", "http://localhost:5173/api/v1/auth/feishu/callback?",
		"http://user@localhost:5173/api/v1/auth/feishu/callback", "http://localhost:5173/api/v1/auth/feishu/%63allback",
		"http://localhost:65536/api/v1/auth/feishu/callback", "http://localhost:0/api/v1/auth/feishu/callback",
		"http:///api/v1/auth/feishu/callback", "ftp://localhost:5173/api/v1/auth/feishu/callback",
	} {
		c.FeishuAuth.RedirectURI = redirect
		if validateFeishuAuth(c) == nil {
			t.Fatalf("unsafe callback accepted: %s", redirect)
		}
	}
	c.FeishuAuth.RedirectURI = "http://localhost:5173/api/v1/auth/feishu/callback"
	c.FeishuAuth.TenantKey = ""
	if validateFeishuAuth(c) == nil {
		t.Fatal("local testing must still validate the organization")
	}
}

func TestFeishuEnvOverridesAreExplicitAndSecretsAreNotPublic(t *testing.T) {
	t.Setenv("FEISHU_AUTH_ENABLE", "true")
	t.Setenv("FEISHU_AUTH_CLIENT_ID", "app-test")
	t.Setenv("FEISHU_AUTH_CLIENT_SECRET", "dummy-secret")
	t.Setenv("FEISHU_AUTH_TENANT_KEY", "company-test")
	t.Setenv("FEISHU_AUTH_REDIRECT_URI", "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback")
	c := &Config{}
	applyFeishuEnvOverrides(c)
	if err := validateFeishuAuth(c); err != nil {
		t.Fatal(err)
	}
	if c.FeishuAuth.ClientID != "app-test" || c.FeishuAuth.TenantKey != "company-test" {
		t.Fatal("environment not applied")
	}
	c.FeishuAuth.Bindings = map[string]string{"private-open-id": "private-user-id"}
	public, err := json.Marshal(c.FeishuAuth)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"dummy-secret", "company-test", "private-open-id", "private-user-id"} {
		if strings.Contains(string(public), private) {
			t.Fatal("private identity configuration exposed in JSON")
		}
	}
	c.OIDCAuth = &OIDCAuthConfig{Enable: true}
	if validateFeishuAuth(c) == nil {
		t.Fatal("generic OIDC must not bypass company identity policy")
	}
}
