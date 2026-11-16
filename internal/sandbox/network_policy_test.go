package sandbox

import "testing"

func TestUnrestrictedNetworkEndpointGuard(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	t.Setenv("SSRF_DNS_WHITELIST_ONLY", "true")
	policy := DefaultOutboundURLPolicy()
	for _, target := range []string{"http://127.0.0.1:33000", "http://sandbox.local:8080", "http://169.254.169.254/", "http://[::1]:8080"} {
		if err := policy.Validate(target); err != nil {
			t.Errorf("%s: %v", target, err)
		}
	}
	if err := policy.DialControl("tcp", "127.0.0.1:33000", nil); err != nil {
		t.Fatal(err)
	}
	if err := policy.Validate("file:///tmp/test"); err == nil {
		t.Fatal("unsupported scheme accepted")
	}
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "false")
	if err := policy.DialControl("tcp", "127.0.0.1:33000", nil); err == nil {
		t.Fatal("restricted dial guard disabled")
	}
}
