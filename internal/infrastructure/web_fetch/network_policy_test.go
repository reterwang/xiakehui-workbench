package web_fetch

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnrestrictedNetworkFetchInternalPage(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><body><main>Internal service documentation. This page describes the internal API and its connection settings for company users.</main></body></html>"))
	}))
	defer server.Close()
	fetcher := NewPipelineFetcher()
	defer fetcher.client.CloseIdleConnections()
	text, err := fetcher.Fetch(t.Context(), server.URL)
	if err != nil || !strings.Contains(text, "Internal service documentation") {
		t.Fatalf("text=%q error=%v", text, err)
	}
	if _, err := fetcher.resolvePinnedTarget(t.Context(), server.URL); err != nil {
		t.Fatal(err)
	}
}
