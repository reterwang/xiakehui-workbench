package embedpolicy

import "testing"

func TestUnrestrictedNetworkOrigins(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	if !Allows("http://192.168.95.47:3453", nil) || FrameAncestors(nil) != "frame-ancestors *" {
		t.Fatal("internal network mode must allow HTTP origins and framing without a host list")
	}
	if Allows("javascript:alert(1)", nil) {
		t.Fatal("origin format validation must remain active")
	}
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "false")
	if Allows("http://192.168.95.47:3453", nil) || FrameAncestors(nil) != "frame-ancestors 'none'" {
		t.Fatal("restricted mode must retain the configured origin policy")
	}
}
