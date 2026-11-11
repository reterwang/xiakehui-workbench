package config

import "testing"

func TestCompanySSOConfig(t *testing.T) {
	for _, origin := range []string{"http://kb.example.com", "https://kb.example.com/path", "https://user@kb.example.com", "https://kb.example.com?x=1"} {
		c := &Config{CompanySSO: &CompanySSOConfig{Enable: true, AppCode: "weknora", PublicOrigin: origin}}
		if applyCompanySSO(c) == nil {
			t.Fatalf("unsafe origin %s", origin)
		}
	}
	c := &Config{CompanySSO: &CompanySSOConfig{Enable: true, AppCode: "weknora", PublicOrigin: "https://kb.example.com"}}
	if err := applyCompanySSO(c); err != nil {
		t.Fatal(err)
	}
	c.FeishuAuth = &FeishuAuthConfig{Enable: true}
	if applyCompanySSO(c) == nil {
		t.Fatal("ambiguous providers accepted")
	}
}
