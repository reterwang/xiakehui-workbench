package feishucli

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Explicitly opt in against a local test daemon; never use a real user's volume or token.
func TestIsolatedOfficialCLIContainer(t *testing.T) {
	if os.Getenv("FEISHU_CLI_INTEGRATION") != "1" {
		t.Skip("requires the pinned local CLI image and Docker")
	}
	client := New()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	require.True(t, client.Ready(ctx))
	actor := Actor{TenantID: 999999, UserID: fmt.Sprintf("integration-%d", time.Now().UnixNano())}
	other := actor
	other.UserID += "-other"
	t.Cleanup(func() {
		for _, a := range []Actor{actor, other} {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = client.api(cleanup, http.MethodDelete, "/volumes/"+a.Volume(), nil)
			cancel()
		}
	})
	result, err := client.Run(ctx, actor, "", "", Request{
		Mode: "help", Command: []string{"docs", "+fetch"},
		Files: map[string]string{"reports/fixture.bin": base64.StdEncoding.EncodeToString([]byte{0, 1, 255})},
	})
	require.NoError(t, err)
	require.Empty(t, result.Error)
	require.Zero(t, result.ExitCode)
	require.Contains(t, result.Stdout, "Risk: read")
	require.Len(t, result.Files, 1)
	result, err = client.Run(ctx, other, "", "", Request{Mode: "files"})
	require.NoError(t, err)
	require.Empty(t, result.Files)
	result, err = client.Run(ctx, actor, "", "", Request{Mode: "download", Path: "reports/fixture.bin"})
	require.NoError(t, err)
	body, err := base64.StdEncoding.DecodeString(result.File)
	require.NoError(t, err)
	require.Equal(t, []byte{0, 1, 255}, body)
	result, err = client.Run(ctx, actor, "cli_fixture", "synthetic-token-never-sent", Request{
		Mode: "call", Command: []string{"api", "GET", "/open-apis/calendar/v4/calendars"},
		Arguments: map[string]any{"dry-run": true},
	})
	require.NoError(t, err)
	require.Empty(t, result.Error)
	require.Zero(t, result.ExitCode)
	require.NotContains(t, result.Stdout, "synthetic-token-never-sent")
	require.Contains(t, strings.ToLower(result.Stdout), "user")
}
