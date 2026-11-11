package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFeishuConfigRequiresOrganizationAndHTTPSCallback(t *testing.T) {
	c := &Config{FeishuAuth: &FeishuAuthConfig{Enable: true, ClientID: "app", ClientSecret: "test-only", TenantKey: "company", RedirectURI: "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback"}}
	if err := validateFeishuAuth(c); err != nil {
		t.Fatal(err)
	}
	for _, redirect := range []string{"http://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback", "https://xkhub.zhuanspirit.com/other", "https://user@example.com/api/v1/auth/feishu/callback", "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback?next=bad"} {
		c.FeishuAuth.RedirectURI = redirect
		if validateFeishuAuth(c) == nil {
			t.Fatalf("unsafe callback accepted: %s", redirect)
		}
	}
}

func TestFeishuEnvOverridesAreExplicitAndSecretsAreNotPublic(t *testing.T) {
	t.Setenv("FEISHU_AUTH_ENABLE", "true")
	t.Setenv("FEISHU_AUTH_CLIENT_ID", "app-test")
	t.Setenv("FEISHU_AUTH_CLIENT_SECRET", "dummy-secret")
	t.Setenv("FEISHU_AUTH_TENANT_KEY", "company-test")
	t.Setenv("FEISHU_AUTH_SCOPES", "contact:user.email:readonly")
	t.Setenv("FEISHU_AUTH_REDIRECT_URI", "https://xkhub.zhuanspirit.com/api/v1/auth/feishu/callback")
	c := &Config{}
	applyFeishuEnvOverrides(c)
	if err := validateFeishuAuth(c); err != nil {
		t.Fatal(err)
	}
	if c.FeishuAuth.ClientID != "app-test" || c.FeishuAuth.TenantKey != "company-test" || c.FeishuAuth.Scopes != "contact:user.email:readonly" {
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
