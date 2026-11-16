// 第0092批：从应用进程的账号与挂载环境验证 Docker 沙箱，不调用模型。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

func check() (err error) {
	if len(os.Args) < 2 {
		return fmt.Errorf("需要配置 JSON 文件路径")
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		return err
	}
	var stored types.TenantSandboxConfig
	if err = json.Unmarshal(data, &stored); err != nil {
		return err
	}
	if stored.SandboxType != "docker" || stored.AllocationMode != "session" {
		return fmt.Errorf("只验证按会话分配的 Docker 配置")
	}
	if err = types.ValidateSandboxNetworkPolicy(&stored); err != nil {
		return err
	}
	cfg, err := sandbox.ResolveEffectiveConfig(&stored, sandbox.DefaultConfig())
	if err != nil {
		return err
	}
	client, err := sandbox.NewDockerRemoteClientForCheck(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err = client.Health(ctx); err != nil {
		return err
	}
	if len(os.Args) == 3 && os.Args[2] == "--validate" {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"config_valid": true, "daemon_reachable": true})
	}
	handle, err := client.Create(ctx, sandbox.RemoteCreateRequest{
		TemplateID: cfg.DockerImage,
		Metadata:   map[string]string{"deployment_probe": "sandbox-0092"},
	})
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if cleanupErr := client.Delete(cleanupCtx, handle.ID()); cleanupErr != nil {
			err = fmt.Errorf("清理探针沙箱失败：%w；原结果：%v", cleanupErr, err)
		}
	}()
	exec := func(command string, timeout time.Duration) (*sandbox.RemoteExecResult, error) {
		return client.Exec(ctx, handle, sandbox.RemoteExecRequest{
			Command: command, Shell: true, WorkDir: "/workspace", Timeout: timeout,
		})
	}
	result, err := exec("set -eu; python3 --version; node --version; npm --version; uv --version; git --version; command -v bash jq curl timeout find; test ! -e /var/run/docker.sock; test ! -e /app/config/config.yaml; printf '隔离与中文正常\\n'", 20*time.Second)
	if err != nil || result.ExitCode != 0 {
		return fmt.Errorf("运行环境探测失败：%+v，%v", result, err)
	}
	const output = "/workspace/output/部署验证.txt"
	if err = client.WriteFile(ctx, handle, output, []byte("中文文件读取正常\n")); err != nil {
		return err
	}
	content, err := client.ReadFile(ctx, handle, output)
	if err != nil || string(content) != "中文文件读取正常\n" {
		return fmt.Errorf("文件读写校验失败：%v", err)
	}
	listing, err := client.ListDir(ctx, handle, "/workspace/output")
	if err != nil || len(listing) == 0 {
		return fmt.Errorf("产物目录检查失败：%v", err)
	}
	again, err := client.Connect(ctx, sandbox.RemoteConnectRequest{SandboxID: handle.ID()})
	if err != nil || again.ID() != handle.ID() {
		return fmt.Errorf("会话重连失败：%v", err)
	}
	persisted, err := exec("cat "+output, 10*time.Second)
	if err != nil || persisted.ExitCode != 0 || !strings.Contains(persisted.Stdout, "中文文件读取正常") {
		return fmt.Errorf("跨命令状态保持失败：%v", err)
	}
	timed, err := exec("sleep 10", time.Second)
	if err == nil && timed.ExitCode == 0 {
		return fmt.Errorf("命令超时未生效")
	}
	egress, err := exec("curl --noproxy '*' -fsSI --connect-timeout 5 --max-time 12 https://pypi.org/simple/ >/dev/null", 15*time.Second)
	if err != nil || egress.ExitCode != 0 {
		return fmt.Errorf("软件源出网验证失败：%+v，%v", egress, err)
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"config_valid": true, "daemon_reachable": true, "sandbox_id": handle.ID(),
		"environment": strings.TrimSpace(result.Stdout), "utf8_file_io": true,
		"artifact_listing": true, "state_persisted": true, "timeout_enforced": true,
		"pypi_egress": true, "host_socket_absent_in_sandbox": true,
	})
}

func main() {
	if err := check(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
