package utils

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnrestrictedNetworkValidation(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	t.Setenv("SSRF_DNS_WHITELIST_ONLY", "true")
	t.Setenv("SSRF_WHITELIST", "")
	t.Setenv("SSRF_WHITELIST_EXTRA", "")
	ResetSSRFWhitelistForTest()
	t.Cleanup(ResetSSRFWhitelistForTest)
	for _, target := range []string{
		"http://192.168.95.47:3453/mcp", "http://127.0.0.1:9200",
		"http://service.internal:6379", "http://service.local:5432", "http://[::1]:8080",
		"http://169.254.169.254/", "https://not-resolved.invalid/",
	} {
		if err := ValidateURLForSSRF(target); err != nil {
			t.Errorf("%s: %v", target, err)
		}
	}
	for _, target := range []string{"file:///etc/passwd", "gopher://localhost", "http://", "http://[bad"} {
		if err := ValidateURLForSSRF(target); err == nil {
			t.Errorf("accepted malformed or unsupported target %s", target)
		}
	}
	if IsSSRFWhitelisted("192.168.95.47") {
		t.Fatal("network mode must not expand the credential trust whitelist")
	}
	for _, flag := range []string{"", "false", "0", "invalid"} {
		t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", flag)
		if NetworkAccessUnrestricted() || ValidateURLForSSRF("http://192.168.95.47:3453/mcp") == nil {
			t.Fatalf("flag %q unexpectedly opened the network", flag)
		}
	}
}

func TestUnrestrictedNetworkHTTPAndRedirect(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "false")
	ResetSSRFWhitelistForTest()
	t.Cleanup(ResetSSRFWhitelistForTest)
	ResetSSRFOutboundValidationCacheForTest()
	t.Cleanup(ResetSSRFOutboundValidationCacheForTest)
	var receivedCredential bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedCredential = r.Header.Get("X-Connector-Token") != ""
		_, _ = io.WriteString(w, "connected")
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	client := NewSSRFSafeHTTPClient(DefaultSSRFSafeHTTPClientConfig())
	defer client.CloseIdleConnections()
	if _, err := client.Get(redirect.URL); err == nil {
		t.Fatal("restricted mode reached loopback without a whitelist")
	}
	// Reuse the same client and origin to cover a cached rejection as well.
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	req, _ := http.NewRequest(http.MethodGet, redirect.URL, nil)
	req.Header.Set("X-Connector-Token", "test-only")
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || string(body) != "connected" || receivedCredential {
		t.Fatalf("status=%d body=%s credentialForwarded=%v", response.StatusCode, body, receivedCredential)
	}
	if _, err := client.Post(redirect.URL, "text/plain", strings.NewReader("body")); err == nil {
		t.Fatal("network access must not enable credential-bearing cross-origin request replay")
	}
}
