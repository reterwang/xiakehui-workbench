// Package feishucli executes the pinned official CLI in isolated, short-lived containers.
package feishucli

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// Version pins the official CLI and its runtime image compatibility.
const (
	Version        = "1.0.98"
	ConnectionPath = "/platform/toolbox/feishu"
	DefaultImage   = "weknora/feishu-cli:" + Version
)

// Actor identifies one platform member's private Feishu workspace.
type Actor struct {
	TenantID uint64
	UserID   string
}

// File describes a generated workspace file without exposing the host path.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Request is a structured invocation passed to the isolated runner.
type Request struct {
	Mode      string            `json:"mode"`
	Command   []string          `json:"command,omitempty"`
	Arguments map[string]any    `json:"arguments,omitempty"`
	Files     map[string]string `json:"files,omitempty"`
	Path      string            `json:"path,omitempty"`
	Confirmed bool              `json:"confirmed,omitempty"`
	Risk      string            `json:"risk,omitempty"`
}

// Result contains bounded CLI output and optional workspace artifacts.
type Result struct {
	ExitCode   int               `json:"exit_code"`
	Stdout     string            `json:"stdout"`
	Stderr     string            `json:"stderr"`
	Permission *PermissionAction `json:"-"`
	Error      string            `json:"error,omitempty"`
	Truncated  bool              `json:"truncated"`
	TimedOut   bool              `json:"timed_out"`
	Files      []File            `json:"files,omitempty"`
	File       string            `json:"file,omitempty"`
}

// Client creates and cleans up invocation containers through the local Docker daemon.
type Client struct {
	http  *http.Client
	image string
}

// New constructs a client using the configured pinned image and local Unix socket.
func New() *Client {
	image := strings.TrimSpace(os.Getenv("FEISHU_CLI_IMAGE"))
	if image == "" {
		image = DefaultImage
	}
	socket := "/var/run/docker.sock"
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", socket)
	}}
	return &Client{http: &http.Client{Transport: transport}, image: image}
}

func (c *Client) api(ctx context.Context, method, path string, body any) ([]byte, error) {
	var input io.Reader
	if raw, ok := body.([]byte); ok {
		input = bytes.NewReader(raw)
	} else if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		input = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker/v1.47"+path, input)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if _, ok := body.([]byte); ok {
		req.Header.Set("Content-Type", "application/x-tar")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("飞书CLI隔离运行环境不可用")
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, 96<<20))
	if err != nil || response.StatusCode >= 300 {
		return nil, fmt.Errorf("飞书CLI运行环境请求失败（%s %s：%d）", method, path, response.StatusCode)
	}
	return data, nil
}

// Ready checks the runtime image's compatibility label without starting a business operation.
func (c *Client) Ready(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	data, err := c.api(ctx, http.MethodGet, "/images/"+url.PathEscape(c.image)+"/json", nil)
	if err != nil {
		return false
	}
	var image struct {
		Config struct{ Labels map[string]string }
	}
	return json.Unmarshal(data, &image) == nil && image.Config.Labels["org.opencontainers.image.version"] == Version
}

// Valid checks that the private workspace has both an owner and tenant.
func (a Actor) Valid() bool { return a.TenantID > 0 && a.UserID != "" }

// Volume names the persistent file volume without embedding raw user identifiers.
func (a Actor) Volume() string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", a.TenantID, a.UserID)))
	return "weknora-feishu-" + hex.EncodeToString(digest[:])
}

// Run never passes application secrets or application access tokens to business commands.
func (c *Client) Run(ctx context.Context, actor Actor, appID, token string, request Request) (Result, error) {
	if !actor.Valid() {
		return Result{}, errors.New("无效的飞书调用身份")
	}
	if request.Mode == "call" && (appID == "" || token == "") {
		return Result{}, errors.New("请先连接我的飞书账号")
	}
	if request.Mode == "call" || request.Mode == "help" {
		if err := ValidateCommand(request.Command); err != nil {
			return Result{}, err
		}
	}
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return Result{}, err
	}
	env := []string{"LARKSUITE_CLI_STRICT_MODE=user", "LARKSUITE_CLI_DEFAULT_AS=user"}
	if token != "" {
		env = append(env, "LARKSUITE_CLI_APP_ID="+appID, "LARKSUITE_CLI_USER_ACCESS_TOKEN="+token)
	}
	config := map[string]any{
		"Image": c.image, "Env": env, "WorkingDir": "/workspace", "User": "10001:10001",
		"Labels": map[string]string{"weknora.feishu": "true"},
		"HostConfig": map[string]any{
			"ReadonlyRootfs": true, "CapDrop": []string{"ALL"}, "SecurityOpt": []string{"no-new-privileges:true"},
			"Memory": int64(1 << 30), "NanoCpus": int64(1e9), "PidsLimit": 128,
			"Tmpfs": map[string]string{
				"/tmp":      "rw,nosuid,nodev,size=256m,uid=10001,gid=10001",
				"/home/cli": "rw,nosuid,nodev,size=32m,uid=10001,gid=10001",
			},
			"Mounts": []map[string]any{
				{"Type": "volume", "Source": actor.Volume(), "Target": "/workspace"},
				{"Type": "volume", "Target": "/run/request"},
			},
			"LogConfig": map[string]any{
				"Type": "json-file", "Config": map[string]string{"max-size": "100m", "max-file": "1"},
			},
		},
	}
	data, err := c.api(ctx, http.MethodPost, "/containers/create", config)
	if err != nil {
		return Result{}, err
	}
	var created struct {
		ID string `json:"Id"`
	}
	if json.Unmarshal(data, &created) != nil || created.ID == "" {
		return Result{}, errors.New("无法创建飞书CLI隔离任务")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = c.api(cleanup, http.MethodDelete, "/containers/"+created.ID+"?force=true&v=true", nil)
	}()
	if _, err = c.api(ctx, http.MethodPost, "/containers/"+created.ID+"/start", nil); err != nil {
		return Result{}, err
	}
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	if err = w.WriteHeader(&tar.Header{
		Name: "feishu-request.json", Mode: 0o600, Uid: 10001, Gid: 10001, Size: int64(len(requestJSON)),
	}); err != nil {
		return Result{}, err
	}
	if _, err = w.Write(requestJSON); err != nil {
		return Result{}, err
	}
	if err = w.Close(); err != nil {
		return Result{}, err
	}
	_, err = c.api(ctx, http.MethodPut, "/containers/"+created.ID+"/archive?path=/run/request", archive.Bytes())
	if err != nil {
		return Result{}, err
	}
	if _, err = c.api(ctx, http.MethodPost, "/containers/"+created.ID+"/wait?condition=not-running", nil); err != nil {
		return Result{}, errors.New("飞书操作未能完成回读，请先检查实际结果再重试写操作")
	}
	data, err = c.api(ctx, http.MethodGet, "/containers/"+created.ID+"/logs?stdout=true&stderr=false", nil)
	if err != nil {
		return Result{}, err
	}
	var output bytes.Buffer
	for len(data) >= 8 {
		n := int(binary.BigEndian.Uint32(data[4:8]))
		data = data[8:]
		if n > len(data) {
			return Result{}, errors.New("飞书CLI返回不完整")
		}
		output.Write(data[:n])
		data = data[n:]
	}
	var result Result
	if json.Unmarshal(output.Bytes(), &result) != nil {
		return Result{}, errors.New("无法读取飞书CLI执行结果")
	}
	// A business API may echo request headers; redact the injected credential from every result field.
	if token != "" {
		result.Stdout = strings.ReplaceAll(result.Stdout, token, "[REDACTED]")
		result.Stderr = strings.ReplaceAll(result.Stderr, token, "[REDACTED]")
		result.Error = strings.ReplaceAll(result.Error, token, "[REDACTED]")
	}
	return result, nil
}

var (
	segment = regexp.MustCompile(`^\+?[A-Za-z][A-Za-z0-9_.-]{0,100}$`)
	domains = strings.Fields("approval apps attendance base calendar contact docs drive event im mail markdown " +
		"mindnotes minutes note okr sheets slides task vc whiteboard wiki application")
)

// ValidateCommand permits business paths and read-only CLI metadata, excluding credential management.
func ValidateCommand(command []string) error {
	if len(command) < 1 || len(command) > 5 {
		return errors.New("无效的飞书命令")
	}
	if command[0] == "api" {
		if len(command) != 3 {
			return errors.New("API命令须指定方法和路径")
		}
		method, path := command[1], strings.ToLower(command[2])
		if !strings.Contains("|GET|POST|PUT|PATCH|DELETE|", "|"+method+"|") || !strings.HasPrefix(path, "/open-apis/") {
			return errors.New("无效的飞书API")
		}
		for _, bad := range []string{
			"..", "%", "?", "#", "\\", "auth/", "authen/", "oauth", "tenant_access_token", "app_access_token",
		} {
			if strings.Contains(path, bad) {
				return errors.New("不允许通过业务工具调用凭据接口")
			}
		}
		return nil
	}
	if command[0] == "skills" {
		if len(command) < 2 || (command[1] != "read" && command[1] != "list") {
			return errors.New("只允许读取CLI技能")
		}
		for _, v := range command[2:] {
			if strings.ContainsAny(v, "\\:\x00") || strings.HasPrefix(v, "/") || strings.Contains(v, "..") {
				return errors.New("无效的技能路径")
			}
		}
		return nil
	}
	if command[0] == "schema" {
		if len(command) != 2 || !segment.MatchString(command[1]) {
			return errors.New("无效的API schema")
		}
		return nil
	}
	allowed := false
	for _, d := range domains {
		if command[0] == d {
			allowed = true
		}
	}
	if !allowed {
		return errors.New("该命令不属于飞书业务能力")
	}
	for _, part := range command {
		if !segment.MatchString(part) {
			return errors.New("命令名称不能包含参数或shell语法")
		}
	}
	return nil
}

// Help reads pinned CLI metadata and derives its declared risk, defaulting unknown commands to write.
func (c *Client) Help(ctx context.Context, actor Actor, command []string) (string, string, error) {
	result, err := c.Run(ctx, actor, "", "", Request{Mode: "help", Command: command})
	if err != nil {
		return "", "", err
	}
	if result.Error != "" || result.ExitCode != 0 {
		return "", "", errors.New("无法读取飞书命令帮助")
	}
	risk := "write"
	for _, line := range strings.Split(result.Stdout, "\n") {
		if strings.TrimSpace(line) == "Risk: read" {
			risk = "read"
		}
		if strings.TrimSpace(line) == "Risk: high-risk-write" {
			risk = "high-risk-write"
		}
	}
	if command[0] == "skills" || command[0] == "schema" {
		risk = "read"
	}
	return result.Stdout, risk, nil
}
