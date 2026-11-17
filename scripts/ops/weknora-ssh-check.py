"""检查 WSL SSH 共享连接，并通过堡垒机只读验证目标主机。"""

import argparse
import json
import os
import re
import select
import stat
import subprocess
import time


ANSI = re.compile(rb"\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07")


class Session:
    def __init__(self, bastion, control_path):
        self.process = subprocess.Popen(
            ["ssh", "-S", control_path, "-o", "ControlMaster=no", "-o",
             "BatchMode=yes", "-o", "ConnectTimeout=10", "-tt", bastion],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT, bufsize=0,
        )
        self.pending = b""

    def receive(self, pattern, timeout=30):
        deadline = time.monotonic() + timeout
        while True:
            clean = ANSI.sub(b"", self.pending).replace(b"\r", b"")
            match = re.search(pattern, clean, re.MULTILINE)
            if match:
                self.pending = b""
                return clean, match
            if time.monotonic() >= deadline:
                raise TimeoutError("等待堡垒机或目标机响应超时")
            if select.select([self.process.stdout], [], [], 0.5)[0]:
                block = os.read(self.process.stdout.fileno(), 65536)
                if not block:
                    raise RuntimeError("SSH 通道已关闭")
                self.pending += block
                if len(self.pending) > 262144:
                    raise RuntimeError("SSH 响应超出诊断上限")

    def send(self, text):
        self.process.stdin.write(text.encode("utf-8") + b"\n")
        self.process.stdin.flush()

    def close(self):
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait(timeout=5)


def inspect(bastion):
    effective = subprocess.run(
        ["ssh", "-G", bastion], capture_output=True, text=True, timeout=15,
    )
    if effective.returncode:
        return {"state": "configuration_error", "reason": "无法解析 SSH 配置"}
    config = dict(line.split(" ", 1) for line in effective.stdout.splitlines() if " " in line)
    control_path = os.path.expanduser(config.get("controlpath", "none"))
    report = {
        "state": "no_master", "bastion": bastion,
        "control_path": control_path,
        "control_master": config.get("controlmaster", "false"),
        "control_persist_seconds": config.get("controlpersist", "0"),
        "gssapi_authentication": config.get("gssapiauthentication", "no"),
        "gssapi_delegation": config.get("gssapidelegatecredentials", "no"),
    }
    if control_path == "none":
        report.update(state="configuration_error", reason="ControlPath 禁用了连接共享")
        return report
    try:
        if not stat.S_ISSOCK(os.stat(control_path).st_mode):
            report.update(state="configuration_error", reason="共享路径存在，但不是 SSH socket")
            return report
    except FileNotFoundError:
        return report
    result = subprocess.run(
        ["ssh", "-S", control_path, "-O", "check", bastion],
        capture_output=True, timeout=15,
    )
    report["state"] = "master_available" if result.returncode == 0 else "stale_socket"
    return report


def verify(report, target):
    session = Session(report["bastion"], report["control_path"])
    try:
        session.receive(rb"^INPUT:\s*$")
        session.send("klist")
        ticket_output, _ = session.receive(rb"^INPUT:\s*$")
        # 只报告到期时间，不输出账号、票据缓存路径或票据内容。
        expiry = re.search(rb"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\s+(\S+)\s+krbtgt/", ticket_output)
        report["bastion_ticket_expires_display"] = expiry.group(1).decode() if expiry else None
        session.send(target)
        login_output, match = session.receive(rb"(^INPUT:\s*$)|(^[^\n]*\][#$]\s*$)")
        if match.group(1):
            reason = "目标服务器拒绝 SSH 认证" if b"Permission denied" in login_output else "堡垒机未进入目标服务器"
            report.update(state="target_authentication_failed", reason=reason)
            return report
        session.send("stty -echo")
        session.receive(rb"^[^\n]*\][#$]\s*$")
        session.send("printf '\\n__WEKNORA_SSH_CHECK_BEGIN__\\n'; id -un; hostname; hostname -I; printf '__WEKNORA_SSH_CHECK_END__\\n'")
        output, _ = session.receive(rb"^__WEKNORA_SSH_CHECK_END__$")
        identity = re.search(rb"^__WEKNORA_SSH_CHECK_BEGIN__\n([^\n]+)\n([^\n]+)\n([^\n]*)\n__WEKNORA_SSH_CHECK_END__$", output, re.MULTILINE)
        if not identity:
            raise RuntimeError("无法读取目标主机身份")
        report.update(
            remote_user=identity.group(1).decode(),
            remote_hostname=identity.group(2).decode(),
            remote_addresses=identity.group(3).decode().split(),
        )
        expected_user, expected_host = target.split("@", 1)
        expected_matches = expected_host in report["remote_addresses"] or expected_host == report["remote_hostname"]
        report["state"] = "verified" if report["remote_user"] == expected_user and expected_matches else "unexpected_target"
        session.send("stty echo; exit")
        session.receive(rb"^INPUT:\s*$")
        session.send("quit")
        return report
    finally:
        session.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--bastion", default="rig.zhuanos.com")
    parser.add_argument("--target", default="work@192.168.24.143")
    parser.add_argument("--inspect-only", action="store_true")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9_.-]+", args.bastion):
        parser.error("堡垒机名称格式不正确")
    if not re.fullmatch(r"[A-Za-z0-9_.-]+@[A-Za-z0-9_.-]+", args.target):
        parser.error("目标必须采用 user@host 格式")
    report = {}
    try:
        report = inspect(args.bastion)
        if report["state"] == "master_available" and not args.inspect_only:
            report = verify(report, args.target)
    except (OSError, RuntimeError, TimeoutError, subprocess.TimeoutExpired) as error:
        report.update(state="probe_error", reason=str(error))
    print(json.dumps(report, ensure_ascii=False))


if __name__ == "__main__":
    main()
