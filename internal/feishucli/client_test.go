package feishucli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOnlyBusinessCommandsAreReachable(t *testing.T) {
	for _, command := range [][]string{
		{"docs", "+fetch"},
		{"calendar", "calendars", "list"},
		{"skills", "read", "lark-doc/references/lark-doc-fetch.md"},
		{"schema", "drive.file.list"},
		{"api", "GET", "/open-apis/drive/v1/files"},
	} {
		require.NoError(t, ValidateCommand(command))
	}
	for _, command := range [][]string{
		nil,
		{"auth", "status"},
		{"config", "get"},
		{"whoami"},
		{"profile", "list"},
		{"docs", "--as", "bot"},
		{"docs", "+fetch;id"},
		{"skills", "read", "../../secret"},
		{"api", "GET", "https://example.com"},
		{"api", "POST", "/open-apis/auth/v3/tenant_access_token/internal"},
		{"api", "GET", "/open-apis/%2e%2e/secret"},
	} {
		require.Error(t, ValidateCommand(command), command)
	}
	require.NotEqual(t, Actor{7, "alice"}.Volume(), Actor{7, "bob"}.Volume())
	require.NotEqual(t, Actor{7, "alice"}.Volume(), Actor{8, "alice"}.Volume())
}

func TestContainerUsesOnlyCallerTokenAndPrivateVolumeAndIsRemoved(t *testing.T) {
	removed := false
	uploaded := false
	actor := Actor{7, "alice"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/create"):
			var config map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&config))
			raw, _ := json.Marshal(config)
			require.Contains(t, string(raw), "LARKSUITE_CLI_USER_ACCESS_TOKEN=caller-token")
			require.NotContains(t, string(raw), "APP_SECRET")
			require.NotContains(t, string(raw), "TENANT_ACCESS_TOKEN")
			require.Contains(t, string(raw), actor.Volume())
			require.Contains(t, string(raw), `"ReadonlyRootfs":true`)
			require.NotContains(t, string(raw), "docker.sock")
			_, _ = w.Write([]byte(`{"Id":"fixture-container"}`))
		case strings.HasSuffix(r.URL.Path, "/archive"):
			uploaded = true
			reader := tar.NewReader(r.Body)
			header, err := reader.Next()
			require.NoError(t, err)
			require.Equal(t, "feishu-request.json", header.Name)
			require.Equal(t, 10001, header.Uid)
			body, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.Contains(t, string(body), `"command":["docs","+fetch"]`)
		case strings.HasSuffix(r.URL.Path, "/logs"):
			data, _ := json.Marshal(Result{Stdout: `{"ok":true,"identity":"user","data":"caller-token"}`})
			var frame bytes.Buffer
			frame.Write([]byte{1, 0, 0, 0})
			_ = binary.Write(&frame, binary.BigEndian, uint32(len(data)))
			frame.Write(data)
			_, _ = w.Write(frame.Bytes())
		case r.Method == http.MethodDelete:
			removed = true
		}
	}))
	defer server.Close()
	client := &Client{image: DefaultImage, http: &http.Client{Transport: rewriteTransport{server.URL}}}
	result, err := client.Run(context.Background(), actor, "cli_fixture", "caller-token", Request{
		Mode: "call", Command: []string{"docs", "+fetch"},
	})
	require.NoError(t, err)
	require.True(t, uploaded)
	require.True(t, removed)
	require.Contains(t, result.Stdout, "[REDACTED]")
	require.NotContains(t, result.Stdout, "caller-token")
}

type rewriteTransport struct{ base string }

func (t rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Scheme = "http"
	r.URL.Host = strings.TrimPrefix(t.base, "http://")
	return http.DefaultTransport.RoundTrip(r)
}
