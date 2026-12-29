package zloop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	ApprovalTool    = "zloop_list_my_pending_approvals"
	ConnectionPath  = "/platform/toolbox/zloop"
	protocolVersion = "2025-06-18"
	maxResponseSize = 1 << 20
)

const (
	Status  = "status"
	Start   = "binding_start"
	Attempt = "binding_status"
	Check   = "connection_check"
	Revoke  = "binding_revoke"
)

var (
	attemptPattern = regexp.MustCompile(`^[a-f0-9-]{32,36}$`)
	codePattern    = regexp.MustCompile(`^[A-Z0-9_]{1,64}$`)
	Default        = sync.OnceValues(loadClient)
)

type Actor struct {
	UserID         string
	WorkspaceID    uint64
	CompanySubject string
	ExpectedUID    string
	verifiedMember bool
}

type config struct {
	BaseURL          string `json:"base_url"`
	KeyID            string `json:"key_id"`
	PrivateKeyFile   string `json:"private_key_file"`
	VerifiedMembers  bool   `json:"verified_members"`
	PilotUserID      string `json:"pilot_user_id"`
	PilotWorkspaceID uint64 `json:"pilot_workspace_id"`
}

type Client struct {
	baseURL         string
	keyID           string
	key             *rsa.PrivateKey
	pilot           Actor
	verifiedMembers bool
	http            *http.Client
}

type Reply struct {
	Status int
	Body   json.RawMessage
}

type Failure struct {
	Code    string
	Message string
}

func (failure *Failure) Error() string { return failure.Code }

func loadClient() (*Client, error) {
	path := os.Getenv("WEKNORA_ZLOOP_CONFIG")
	if path == "" {
		return nil, nil
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read zloop client configuration")
	}
	var cfg config
	decoder := json.NewDecoder(bytes.NewReader(source))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid zloop client configuration")
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" ||
		(base.Path != "" && base.Path != "/") || cfg.KeyID == "" || cfg.PrivateKeyFile == "" ||
		(!cfg.VerifiedMembers && (cfg.PilotUserID == "" || cfg.PilotWorkspaceID == 0)) ||
		(cfg.VerifiedMembers && (cfg.PilotUserID != "" || cfg.PilotWorkspaceID != 0)) {
		return nil, errors.New("invalid zloop client configuration values")
	}
	keyPath := cfg.PrivateKeyFile
	if !filepath.IsAbs(keyPath) {
		keyPath = filepath.Join(filepath.Dir(path), keyPath)
	}
	pem, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, errors.New("cannot read zloop signing key")
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil || key.N.BitLen() < 2048 {
		return nil, errors.New("invalid zloop RSA signing key")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{
		baseURL: strings.TrimRight(base.String(), "/"), keyID: cfg.KeyID, key: key,
		pilot:           Actor{UserID: cfg.PilotUserID, WorkspaceID: cfg.PilotWorkspaceID},
		verifiedMembers: cfg.VerifiedMembers,
		http: &http.Client{
			Transport: transport,
			Timeout:   45 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (client *Client) Allows(actor Actor) bool {
	if client == nil || actor.UserID == "" || actor.WorkspaceID == 0 {
		return false
	}
	if client.verifiedMembers {
		return actor.verifiedMember
	}
	return actor.UserID == client.pilot.UserID && actor.WorkspaceID == client.pilot.WorkspaceID
}

func (client *Client) UsesVerifiedMembers() bool { return client != nil && client.verifiedMembers }

func (client *Client) Control(ctx context.Context, actor Actor, operation, attemptID string) (Reply, error) {
	method, path := http.MethodGet, "/v1/me"
	switch operation {
	case Status:
	case Start:
		method, path = http.MethodPost, "/v1/binding-attempts"
	case Attempt:
		if !attemptPattern.MatchString(attemptID) {
			return Reply{}, &Failure{Code: "INVALID_ATTEMPT"}
		}
		path = "/v1/binding-attempts/" + attemptID
	case Check:
		method, path = http.MethodPost, "/v1/check-connection"
	case Revoke:
		method, path = http.MethodDelete, "/v1/binding"
	default:
		return Reply{}, &Failure{Code: "FORBIDDEN"}
	}
	return client.send(ctx, actor, method, path, operation, nil, nil)
}

func (client *Client) send(ctx context.Context, actor Actor, method, path, operation string, body []byte, extra jwt.MapClaims) (Reply, error) {
	if !client.Allows(actor) {
		return Reply{}, &Failure{Code: "FORBIDDEN"}
	}
	digest := sha256.Sum256(body)
	now := time.Now().Unix()
	claims := jwt.MapClaims{
		"iss": "weknora-backend", "aud": "zloop-adapter", "principal_type": "web_user",
		"sub": actor.UserID, "workspace_id": strconv.FormatUint(actor.WorkspaceID, 10),
		"connector_id": "zloop", "request_id": rand.Text(), "operation": operation,
		"method": method, "path": path, "body_sha256": hex.EncodeToString(digest[:]),
		"iat": now, "exp": now + 30, "jti": rand.Text(),
	}
	for name, value := range extra {
		claims[name] = value
	}
	if client.verifiedMembers {
		claims["workspace_member"] = true
		if actor.ExpectedUID != "" {
			claims["expected_sso_uid"] = actor.ExpectedUID
		}
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = client.keyID
	signed, err := token.SignedString(client.key)
	if err != nil {
		return Reply{}, &Failure{Code: "SIGNING_FAILED"}
	}
	request, err := http.NewRequestWithContext(ctx, method, client.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return Reply{}, &Failure{Code: "ADAPTER_UNAVAILABLE"}
	}
	request.Header.Set("Authorization", "Bearer "+signed)
	request.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	if path == "/mcp" {
		request.Header.Set("MCP-Protocol-Version", protocolVersion)
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	response, err := client.http.Do(request)
	if err != nil {
		return Reply{}, &Failure{Code: "ADAPTER_UNAVAILABLE"}
	}
	defer response.Body.Close()
	limit := int64(maxResponseSize)
	if path == skillArchivePath && operation == "skill_archive" {
		limit = int64(base64.StdEncoding.EncodedLen(MaxSkillArchiveBytes) + 1024) // JSON envelope
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(content)) > limit || (len(content) != 0 && !json.Valid(content)) {
		return Reply{}, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return Reply{}, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return Reply{Status: response.StatusCode, Body: content}, nil
}

type ApprovalArguments struct {
	PageNum  int `json:"page_num"`
	PageSize int `json:"page_size"`
}

type adapterError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func errorCode(upstream adapterError) string {
	if codePattern.MatchString(upstream.Code) {
		return upstream.Code
	}
	return "INVALID_ADAPTER_RESPONSE"
}

func (client *Client) PendingApprovals(ctx context.Context, actor Actor, sessionID, callID string, arguments ApprovalArguments) (json.RawMessage, error) {
	if sessionID == "" || callID == "" || arguments.PageNum < 1 || arguments.PageNum > 100 || arguments.PageSize < 1 || arguments.PageSize > 5 {
		return nil, &Failure{Code: "INVALID_ARGUMENTS"}
	}
	session, err := client.OpenToolSession(ctx, actor)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return nil, err
	}
	return session.Call(ctx, sessionID, callID, ApprovalTool, encoded)
}

func (client *Client) activeBinding(ctx context.Context, actor Actor) (string, int, error) {
	reply, err := client.Control(ctx, actor, Status, "")
	if err != nil {
		return "", 0, err
	}
	var me struct {
		Data struct {
			Authorization struct {
				Status   string `json:"status"`
				ID       string `json:"binding_id"`
				Revision int    `json:"revision"`
			} `json:"authorization"`
			Workspace struct {
				Enabled bool `json:"enabled"`
			} `json:"workspace"`
		} `json:"data"`
		Error adapterError `json:"error"`
	}
	if err := json.Unmarshal(reply.Body, &me); err != nil || reply.Status != http.StatusOK {
		return "", 0, &Failure{Code: errorCode(me.Error)}
	}
	if !me.Data.Workspace.Enabled {
		return "", 0, &Failure{Code: "WORKSPACE_DISABLED"}
	}
	binding := me.Data.Authorization
	if binding.Status == "reauth_required" {
		return "", 0, &Failure{Code: "REAUTH_REQUIRED"}
	}
	if binding.Status != "active" || binding.ID == "" || binding.Revision < 1 {
		return "", 0, &Failure{Code: "AUTH_REQUIRED"}
	}
	return binding.ID, binding.Revision, nil
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
	Annotations struct {
		ReadOnly    bool `json:"readOnlyHint,omitempty"`
		Destructive bool `json:"destructiveHint,omitempty"`
	} `json:"annotations"`
}

type ToolSession struct {
	client          *Client
	actor           Actor
	bindingID       string
	bindingRevision int
	Tools           []Tool
}

func (client *Client) OpenToolSession(ctx context.Context, actor Actor) (*ToolSession, error) {
	bindingID, revision, err := client.activeBinding(ctx, actor)
	if err != nil {
		return nil, err
	}
	initialized, err := client.rpc(ctx, actor, 1, "initialize", map[string]any{
		"protocolVersion": protocolVersion, "capabilities": struct{}{},
		"clientInfo": map[string]string{"name": "weknora-zloop", "version": "1.0"},
	}, nil)
	if err != nil {
		return nil, err
	}
	var negotiated struct {
		Version string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(initialized, &negotiated); err != nil || negotiated.Version != protocolVersion {
		return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	if _, err := client.rpc(ctx, actor, 0, "notifications/initialized", nil, nil); err != nil {
		return nil, err
	}
	session := &ToolSession{client: client, actor: actor, bindingID: bindingID, bindingRevision: revision}
	seenNames := make(map[string]bool)
	seenCursors := make(map[string]bool)
	var params any
	for page := 0; page < 32; page++ {
		directory, err := client.rpc(ctx, actor, 2, "tools/list", params, nil)
		if err != nil {
			return nil, err
		}
		var catalog struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(directory, &catalog); err != nil || catalog.Tools == nil || len(session.Tools)+len(catalog.Tools) > 4096 {
			break
		}
		for _, tool := range catalog.Tools {
			if !toolNamePattern.MatchString(tool.Name) || seenNames[tool.Name] {
				return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
			}
			seenNames[tool.Name] = true
			if tool.Name == ApprovalTool {
				tool.Annotations.ReadOnly = true
			}
			session.Tools = append(session.Tools, tool)
		}
		if catalog.NextCursor == "" {
			return session, nil
		}
		if len(catalog.NextCursor) > 256 || seenCursors[catalog.NextCursor] {
			break
		}
		seenCursors[catalog.NextCursor] = true
		params = map[string]string{"cursor": catalog.NextCursor}
	}
	return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
}

var toolNamePattern = regexp.MustCompile(`^zloop_[a-z0-9_]{1,120}$`)

func (session *ToolSession) Find(name string) (Tool, bool) {
	for _, tool := range session.Tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return Tool{}, false
}

func (session *ToolSession) Call(ctx context.Context, sessionID, callID, name string, arguments json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if sessionID == "" || callID == "" || json.Unmarshal(arguments, &fields) != nil || fields == nil {
		return nil, &Failure{Code: "INVALID_ARGUMENTS"}
	}
	if _, ok := session.Find(name); !ok {
		return nil, &Failure{Code: "TOOL_FORBIDDEN"}
	}
	result, err := session.client.rpc(ctx, session.actor, 3, "tools/call", map[string]any{
		"name": name, "arguments": arguments,
	}, jwt.MapClaims{
		"tool": name, "session_id": sessionID, "tool_call_id": callID,
		"binding_id": session.bindingID, "binding_revision": session.bindingRevision,
	})
	if err != nil {
		return nil, err
	}
	var toolReply struct {
		IsError    bool `json:"isError"`
		Structured struct {
			Tool    string          `json:"tool"`
			IsError bool            `json:"is_error"`
			Data    json.RawMessage `json:"data"`
			Error   adapterError    `json:"error"`
		} `json:"structuredContent"`
	}
	if err := json.Unmarshal(result, &toolReply); err != nil || toolReply.Structured.Tool != name {
		return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	if toolReply.IsError || toolReply.Structured.IsError {
		return nil, &Failure{Code: errorCode(toolReply.Structured.Error), Message: toolReply.Structured.Error.Message}
	}
	if len(toolReply.Structured.Data) == 0 || (name == ApprovalTool && toolReply.Structured.Data[0] != '{') {
		return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return toolReply.Structured.Data, nil
}

func (client *Client) rpc(ctx context.Context, actor Actor, id int, method string, params any, extra jwt.MapClaims) (json.RawMessage, error) {
	request := struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int    `json:"id,omitempty"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{"2.0", id, method, params}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode zloop request: %w", err)
	}
	operation := "mcp_protocol"
	if method == "tools/call" {
		operation = "mcp_tool"
	}
	reply, err := client.send(ctx, actor, http.MethodPost, "/mcp", operation, body, extra)
	if err != nil {
		return nil, err
	}
	if id == 0 && reply.Status == http.StatusAccepted {
		return nil, nil
	}
	var response struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   adapterError    `json:"error"`
	}
	if err := json.Unmarshal(reply.Body, &response); err != nil || reply.Status != http.StatusOK ||
		response.JSONRPC != "2.0" || response.ID != id || len(response.Result) == 0 {
		return nil, &Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	return response.Result, nil
}
