package zloop

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestZloopSignedApprovalCall(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pilot := Actor{UserID: "pilot-user", WorkspaceID: 123}
	var requests []string
	seen := map[string]bool{}
	status := "unbound"
	const businessTool = "zloop_oa_approval_agree"
	fullCatalog := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, readErr := io.ReadAll(request.Body)
		if readErr != nil {
			t.Error(readErr)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		claims := jwt.MapClaims{}
		token, parseErr := jwt.ParseWithClaims(strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer "), claims,
			func(token *jwt.Token) (any, error) { return &key.PublicKey, nil },
			jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("weknora-backend"), jwt.WithAudience("zloop-adapter"))
		if parseErr != nil || !token.Valid {
			t.Errorf("invalid signature: %v", parseErr)
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		digest := sha256.Sum256(body)
		jti, _ := claims["jti"].(string)
		if token.Header["kid"] != "test" || claims["sub"] != pilot.UserID || claims["workspace_id"] != "123" ||
			claims["principal_type"] != "web_user" || claims["method"] != request.Method || claims["path"] != request.URL.Path ||
			claims["body_sha256"] != hex.EncodeToString(digest[:]) || jti == "" || seen[jti] {
			t.Error("request claims did not match the request")
		}
		seen[jti] = true
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/v1/me" {
			requests = append(requests, "status")
			if claims["operation"] != Status {
				t.Error("status operation mismatch")
			}
			_, _ = io.WriteString(writer, `{"data":{"authorization":{"status":"`+status+`","binding_id":"bind","revision":7},"workspace":{"enabled":true}}}`)
			return
		}
		var message struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(body, &message) != nil {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		requests = append(requests, message.Method)
		if message.Method != "tools/call" && (claims["operation"] != "mcp_protocol" || claims["tool_call_id"] != nil) {
			t.Error("protocol request carried incorrect authority")
		}
		var result string
		switch message.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-06-18"}`
		case "notifications/initialized":
			writer.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			result = `{"tools":[{"name":"` + ApprovalTool + `"}]}`
			if fullCatalog {
				if strings.Contains(string(message.Params), `"cursor":"business"`) {
					result = `{"tools":[{"name":"` + businessTool + `","inputSchema":{"type":"object"}}]}`
				} else {
					result = `{"tools":[{"name":"` + ApprovalTool + `"}],"nextCursor":"business"}`
				}
			}
		case "tools/call":
			if fullCatalog {
				if claims["operation"] != "mcp_tool" || claims["tool"] != businessTool ||
					claims["binding_id"] != "bind" || claims["binding_revision"] != float64(7) ||
					!strings.Contains(string(message.Params), `"flags":{"dry-run":true}`) {
					t.Error("business call lost tool, binding or parameters")
				}
				result = `{"structuredContent":{"tool":"` + businessTool + `","data":[{"dry_run":true}]}}`
				break
			}
			if claims["operation"] != "mcp_tool" || claims["tool"] != ApprovalTool || claims["session_id"] != "chat" ||
				claims["tool_call_id"] != "call" || claims["binding_id"] != "bind" || claims["binding_revision"] != float64(7) ||
				!strings.Contains(string(message.Params), `"arguments":{"page_num":1,"page_size":5}`) {
				t.Error("business call lost tool or owner metadata")
			}
			result = `{"isError":false,"structuredContent":{"tool":"` + ApprovalTool + `","is_error":false,"data":{"items":[]}}}`
		default:
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": json.RawMessage(result)})
	}))
	t.Cleanup(server.Close)
	client := &Client{baseURL: server.URL, keyID: "test", key: key, pilot: pilot, http: server.Client()}
	args := ApprovalArguments{PageNum: 1, PageSize: 5}
	_, err = client.PendingApprovals(t.Context(), Actor{UserID: "other", WorkspaceID: 123}, "chat", "call", args)
	require.EqualError(t, err, "FORBIDDEN")
	_, err = client.PendingApprovals(t.Context(), Actor{UserID: "pilot-user", WorkspaceID: 124}, "chat", "call", args)
	require.EqualError(t, err, "FORBIDDEN")
	require.Empty(t, requests)
	_, err = client.PendingApprovals(t.Context(), pilot, "chat", "call", args)
	require.EqualError(t, err, "AUTH_REQUIRED")
	require.Equal(t, []string{"status"}, requests)
	status = "active"
	result, err := client.PendingApprovals(t.Context(), pilot, "chat", "call", args)
	require.NoError(t, err)
	require.JSONEq(t, `{"items":[]}`, string(result))
	require.Equal(t, []string{"status", "status", "initialize", "notifications/initialized", "tools/list", "tools/call"}, requests)
	fullCatalog = true
	session, err := client.OpenToolSession(t.Context(), pilot)
	require.NoError(t, err)
	require.Len(t, session.Tools, 2)
	_, err = session.Call(t.Context(), "chat", "call", "zloop_auth_login", json.RawMessage(`{}`))
	require.EqualError(t, err, "TOOL_FORBIDDEN")
	result, err = session.Call(t.Context(), "chat", "call", businessTool, json.RawMessage(`{"flags":{"dry-run":true}}`))
	require.NoError(t, err)
	require.JSONEq(t, `[{"dry_run":true}]`, string(result))
	status = "revoked"
	_, err = client.OpenToolSession(t.Context(), pilot)
	require.EqualError(t, err, "AUTH_REQUIRED")
	require.Equal(t, "status", requests[len(requests)-1])
}

func TestReadSkillArchiveAbovePreviousResponseLimit(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pilot := Actor{UserID: "pilot-user", WorkspaceID: 123}
	const archiveSize = 10 << 20
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != skillArchivePath {
			t.Errorf("unexpected adapter request: %s %s", request.Method, request.URL.Path)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		response := map[string]any{"data": map[string][]byte{"archive": make([]byte, archiveSize)}}
		if err := json.NewEncoder(writer).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	client := &Client{baseURL: server.URL, keyID: "test", key: key, pilot: pilot, http: server.Client()}
	archive, err := client.ReadSkillArchive(t.Context(), pilot, strings.Repeat("a", 43))
	require.NoError(t, err)
	require.Len(t, archive, archiveSize)
}

func TestZloopAdapterIntegration(t *testing.T) {
	if os.Getenv("WEKNORA_ZLOOP_MOCK_TEST") != "1" {
		t.Skip("requires a dedicated synthetic adapter")
	}
	client, err := loadClient()
	require.NoError(t, err)
	require.NotNil(t, client)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if client.UsesVerifiedMembers() {
		testVerifiedMemberAdapter(t, ctx, client)
		return
	}
	started, err := client.Control(ctx, client.pilot, Start, "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, started.Status, string(started.Body))
	var attempt struct {
		Data struct {
			ID     string `json:"attempt_id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(started.Body, &attempt))
	require.NotEmpty(t, attempt.Data.ID)
	for attempt.Data.Status == "pending" && ctx.Err() == nil {
		time.Sleep(50 * time.Millisecond)
		polled, err := client.Control(ctx, client.pilot, Attempt, attempt.Data.ID)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, polled.Status)
		require.NoError(t, json.Unmarshal(polled.Body, &attempt))
	}
	require.Equal(t, "verified", attempt.Data.Status)
	result, err := client.PendingApprovals(ctx, client.pilot, "synthetic-chat", "synthetic-call", ApprovalArguments{PageNum: 1, PageSize: 5})
	require.NoError(t, err)
	require.Contains(t, string(result), "Synthetic approval")
	revoked, err := client.Control(ctx, client.pilot, Revoke, "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, revoked.Status)
	_, err = client.PendingApprovals(ctx, client.pilot, "synthetic-chat", "synthetic-call", ApprovalArguments{PageNum: 1, PageSize: 5})
	require.EqualError(t, err, "AUTH_REQUIRED")
}

func testVerifiedMemberAdapter(t *testing.T, ctx context.Context, client *Client) {
	alice := Actor{UserID: "alice", WorkspaceID: 123, ExpectedUID: "synthetic-alice", verifiedMember: true}
	bob := Actor{UserID: "bob", WorkspaceID: 456, ExpectedUID: "synthetic-bob", verifiedMember: true}
	type attemptPayload struct {
		Data struct {
			ID     string `json:"attempt_id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	attempts := map[string]attemptPayload{}
	for _, actor := range []Actor{alice, bob} {
		started, err := client.Control(ctx, actor, Start, "")
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, started.Status, string(started.Body))
		var attempt attemptPayload
		require.NoError(t, json.Unmarshal(started.Body, &attempt))
		require.NotEmpty(t, attempt.Data.ID)
		attempts[actor.UserID] = attempt
	}
	other, err := client.Control(ctx, alice, Attempt, attempts[bob.UserID].Data.ID)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, other.Status)
	for _, actor := range []Actor{alice, bob} {
		attempt := attempts[actor.UserID]
		for attempt.Data.Status == "pending" && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
			status, err := client.Control(ctx, actor, Attempt, attempt.Data.ID)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, status.Status)
			require.NoError(t, json.Unmarshal(status.Body, &attempt))
		}
		require.Equal(t, "verified", attempt.Data.Status)
	}
	args := ApprovalArguments{PageNum: 1, PageSize: 5}
	for _, actor := range []Actor{bob, alice, bob} {
		result, err := client.PendingApprovals(ctx, actor, actor.UserID+"-chat", "synthetic-call", args)
		require.NoError(t, err)
		require.Contains(t, string(result), "Synthetic approval for "+actor.ExpectedUID)
	}
	revoked, err := client.Control(ctx, alice, Revoke, "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, revoked.Status)
	_, err = client.PendingApprovals(ctx, alice, "alice-chat", "synthetic-call", args)
	require.EqualError(t, err, "AUTH_REQUIRED")
	result, err := client.PendingApprovals(ctx, bob, "bob-chat", "synthetic-call", args)
	require.NoError(t, err)
	require.Contains(t, string(result), "Synthetic approval for synthetic-bob")
}
