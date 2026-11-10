#!/usr/bin/env python3
"""为现有 8081 前端临时增加公司 SSO 转发检测，不读取或记录凭证。"""

import argparse
import json
import os
import subprocess
from pathlib import Path

CONTAINER = "weknora-images-frontend"
CONFIG = "/etc/nginx/conf.d/default.conf"
PROBE_PATH = "/api/v1/auth/company-sso/probe"
MARKER = "weknora-company-sso-probe-v1"
BEGIN = "    # BEGIN WEKNORA COMPANY SSO ROUTE PROBE\n"
END = "    # END WEKNORA COMPANY SSO ROUTE PROBE\n"
BLOCK = BEGIN + """    location = /api/v1/auth/company-sso/probe {
        default_type application/json;
        add_header Cache-Control "no-store" always;
        add_header X-WeKnora-Route-Probe "weknora-company-sso-probe-v1" always;
        # 单独记录时间与状态，不记录 Cookie、身份、查询参数或 Referer。
        access_log /var/log/nginx/company-sso-route-probe.log company_sso_probe;
        return 200 '{"marker":"weknora-company-sso-probe-v1","purpose":"routing-only","identity_verified":false}';
    }
""" + END
FORMAT_PATH = "/etc/nginx/conf.d/01-company-sso-probe.conf"
FORMAT = "log_format company_sso_probe '$time_iso8601 $status';\n"


def run(*args, **kwargs):
    return subprocess.run(args, check=True, capture_output=True, text=True, **kwargs).stdout


def deploy_file(source, target):
    run("docker", "cp", str(source), CONTAINER + ":" + target)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["install", "remove", "status"])
    parser.add_argument("--state-dir", required=True, type=Path)
    args = parser.parse_args()
    if run("hostname", "-s").strip() != "tjtx168-24-143":
        raise SystemExit("目标主机不匹配")
    info = json.loads(run("docker", "inspect", CONTAINER))[0]
    bindings = info["HostConfig"]["PortBindings"].get("80/tcp", [])
    if not any(b["HostPort"] == "8081" for b in bindings):
        raise SystemExit("目标容器未发布 8081，停止操作")
    current = run("docker", "exec", CONTAINER, "cat", CONFIG)
    if args.action == "status":
        print(json.dumps({"installed": BEGIN in current, "path": PROBE_PATH,
                          "marker": MARKER, "container_id": info["Id"][:12]}))
        return
    state = args.state_dir.resolve()
    if not state.is_relative_to(Path("/home/work/apps")):
        raise SystemExit("状态目录必须位于 /home/work/apps 内")
    os.umask(0o077)
    state.mkdir(parents=True, exist_ok=True)
    backup = state / "default.conf.before-probe"
    if args.action == "install":
        if BEGIN in current:
            raise SystemExit("检测入口已存在，请先检查状态")
        if backup.exists():
            raise SystemExit("备份已存在，不覆盖")
        if current.count("    server_name localhost;") != 1:
            raise SystemExit("前端配置结构不匹配，不自动修改")
        backup.write_text(current, encoding="utf-8")
        updated = current.replace("    server_name localhost;",
                                  "    server_name localhost;\n\n" + BLOCK, 1)
    else:
        if BEGIN not in current:
            raise SystemExit("未找到本批检测入口")
        start, end = current.index(BEGIN), current.index(END) + len(END)
        updated = current[:start] + current[end:]
    staged = state / "default.conf.next"
    staged.write_text(updated, encoding="utf-8")
    format_file = state / "01-company-sso-probe.conf"
    format_file.write_text(FORMAT, encoding="utf-8")
    previous = state / "default.conf.previous"
    previous.write_text(current, encoding="utf-8")
    deploy_file(format_file, FORMAT_PATH)
    deploy_file(staged, CONFIG)
    try:
        run("docker", "exec", CONTAINER, "nginx", "-t")
        run("docker", "exec", CONTAINER, "nginx", "-s", "reload")
    except subprocess.CalledProcessError:
        deploy_file(previous, CONFIG)
        run("docker", "exec", CONTAINER, "nginx", "-t")
        run("docker", "exec", CONTAINER, "nginx", "-s", "reload")
        raise SystemExit("配置检查或重载失败，已恢复上一步配置")
    print(json.dumps({"action": args.action, "path": PROBE_PATH, "marker": MARKER,
                      "database_changed": False, "container_recreated": False}))


if __name__ == "__main__":
    main()
