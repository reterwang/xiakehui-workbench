"""每次调用独立容器；仅使用当前用户令牌，工作文件按用户及空间隔离。"""
import base64
import json
import os
from pathlib import Path
import re
import subprocess
import threading
import time

DOMAINS = set("approval apps attendance base calendar contact docs drive event im mail markdown mindnotes minutes note okr sheets slides task vc whiteboard wiki application".split())
SEGMENT = re.compile(r"^\+?[A-Za-z][A-Za-z0-9_.-]{0,100}$")
FLAG = re.compile(r"^[a-z][a-z0-9-]{0,80}$")
FORBIDDEN_FLAGS = {"as", "profile", "yes", "help", "format", "json", "jq", "debug", "verbose", "version"}
LIMIT = 2 * 1024 * 1024


def command_path(command):
    if not isinstance(command, list) or not 1 <= len(command) <= 5 or any(not isinstance(p, str) for p in command):
        raise ValueError("无效的飞书命令")
    if command[0] == "api":
        if len(command) != 3 or command[1] not in {"GET", "POST", "PUT", "PATCH", "DELETE"}:
            raise ValueError("无效的飞书API方法")
        path = command[2]
        if not path.startswith("/open-apis/") or any(p in path.lower() for p in ("..", "%", "?", "#", "\\", "auth/", "authen/", "oauth", "tenant_access_token", "app_access_token")):
            raise ValueError("不允许通过业务工具调用凭据接口或非飞书API路径")
    elif command[0] in {"schema", "skills"}:
        if command[0] == "schema" and (len(command) != 2 or not SEGMENT.fullmatch(command[1])):
            raise ValueError("无效的API schema名称")
        if command[0] == "skills" and (len(command) < 2 or command[1] not in {"read", "list"}):
            raise ValueError("只允许读取官方CLI技能")
        for part in command[2:]:
            safe_relative(part)
    elif command[0] not in DOMAINS or any(not SEGMENT.fullmatch(p) for p in command):
        raise ValueError("该命令不属于飞书业务能力")
    return command


def safe_relative(value):
    if not isinstance(value, str) or not value or len(value) > 1024 or "\\" in value or ":" in value or "\x00" in value:
        raise ValueError("文件路径必须是当前飞书工作目录内的相对路径")
    parts = value.split("/")
    if any(p in {"", ".", ".."} or p.startswith(".") for p in parts):
        raise ValueError("不允许访问隐藏目录、上级目录或绝对路径")
    return parts


def open_file(root, relative, write=False):
    parts = safe_relative(relative)
    fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        for part in parts[:-1]:
            if write:
                try:
                    os.mkdir(part, mode=0o700, dir_fd=fd)
                except FileExistsError:
                    pass
            child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = child
        flags = os.O_WRONLY | os.O_CREAT | os.O_TRUNC if write else os.O_RDONLY
        result = os.open(parts[-1], flags | os.O_NOFOLLOW | os.O_NONBLOCK, mode=0o600, dir_fd=fd)
        import stat
        if not stat.S_ISREG(os.fstat(result).st_mode):
            os.close(result)
            raise ValueError("只允许普通文件")
        return os.fdopen(result, "wb" if write else "rb")
    finally:
        os.close(fd)


def workspace_files(root):
    result = []
    for base, dirs, files in os.walk(root, followlinks=False):
        dirs[:] = sorted(d for d in dirs if not d.startswith(".") and not Path(base, d).is_symlink())[:100]
        for name in sorted(files):
            p = Path(base, name)
            if name.startswith(".") or p.is_symlink() or not p.is_file():
                continue
            result.append({"path": p.relative_to(root).as_posix(), "size": p.stat().st_size})
            if len(result) >= 100:
                return result
    return result


def argv_for(request):
    command = command_path(request.get("command"))
    if request.get("mode") == "help":
        if command[0] == "api":
            return ["lark-cli", "api", "--help"]
        if command[0] in {"skills", "schema"}:
            return ["lark-cli", *command]
        return ["lark-cli", *command, "--help"]
    arguments = request.get("arguments", {})
    if not isinstance(arguments, dict) or len(arguments) > 80:
        raise ValueError("无效的命令参数")
    argv = ["lark-cli", *command]
    for key, value in arguments.items():
        if not FLAG.fullmatch(key) or key in FORBIDDEN_FLAGS:
            raise ValueError("不允许覆盖身份、配置或确认参数")
        if isinstance(value, bool):
            argv.append("--" + key + ("=true" if value else "=false"))
        elif isinstance(value, dict) and set(value) == {"repeat"}:
            values = value["repeat"]
            if not isinstance(values, list) or len(values) > 200 or any(not isinstance(v, (str, int, float)) for v in values):
                raise ValueError("无效的重复参数")
            for item in values:
                argv.extend(["--" + key, str(item)])
        elif isinstance(value, (str, int, float, dict, list)):
            text = json.dumps(value, ensure_ascii=False) if isinstance(value, (dict, list)) else str(value)
            argv.extend(["--" + key, text])
        else:
            raise ValueError("不支持的参数类型")
    if command[0] not in {"skills", "schema"}:
        argv.extend(["--as", "user"])
    # Added only after the platform confirmation gate has approved this exact call.
    if request.get("confirmed") is True and request.get("risk") == "high-risk-write":
        argv.append("--yes")
    return argv


def execute(request, root="/workspace"):
    mode = request.get("mode", "call")
    if mode == "files":
        return {"files": workspace_files(root)}
    if mode == "download":
        with open_file(root, request.get("path")) as source:
            body = source.read(64 * 1024 * 1024 + 1)
        if len(body) > 64 * 1024 * 1024:
            raise ValueError("单个下载文件不能超过64 MiB")
        return {"file": base64.b64encode(body).decode()}
    argv = argv_for(request)
    files = request.get("files", {})
    if not isinstance(files, dict) or len(files) > 32:
        raise ValueError("本次文件数超过限制")
    total = 0
    for name, value in files.items():
        body = base64.b64decode(value, validate=True)
        total += len(body)
        if total > 8 * 1024 * 1024:
            raise ValueError("单次文件传入不能超过8 MiB")
        with open_file(root, name, write=True) as output:
            output.write(body)
    env = {k: v for k, v in os.environ.items() if k != "WEKNORA_CLI_REQUEST"}
    env.update({"LARKSUITE_CLI_STRICT_MODE": "user", "LARKSUITE_CLI_DEFAULT_AS": "user",
                "LARKSUITE_CLI_NO_UPDATE_NOTIFIER": "1", "LARKSUITE_CLI_NO_SKILLS_NOTIFIER": "1"})
    process = subprocess.Popen(argv, cwd=root, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, stdin=subprocess.DEVNULL)
    captured = [bytearray(), bytearray()]
    truncated = threading.Event()

    def collect(stream, target):
        while True:
            block = stream.read(65536)
            if not block:
                return
            if len(target) + len(block) > LIMIT:
                truncated.set()
                process.kill()
                return
            target.extend(block)

    threads = [threading.Thread(target=collect, args=(stream, target), daemon=True)
               for stream, target in zip((process.stdout, process.stderr), captured)]
    for thread in threads:
        thread.start()
    timed_out = False
    try:
        process.wait(timeout=110)
    except subprocess.TimeoutExpired:
        timed_out = True
        process.kill()
        process.wait()
    for thread in threads:
        thread.join(timeout=2)
    return {"exit_code": process.returncode, "stdout": captured[0].decode("utf-8", errors="replace"),
            "stderr": captured[1].decode("utf-8", errors="replace"), "truncated": truncated.is_set(),
            "timed_out": timed_out, "files": workspace_files(root)}


if __name__ == "__main__":
    try:
        deadline = time.monotonic() + 30
        while True:
            try:
                request = json.loads(Path("/run/request/feishu-request.json").read_text())
                Path("/run/request/feishu-request.json").unlink()
                break
            except (OSError, json.JSONDecodeError):
                if time.monotonic() >= deadline:
                    raise ValueError("未收到有效的CLI任务")
                time.sleep(0.05)
        value = execute(request)
    except (ValueError, OSError, KeyError, TypeError) as error:
        value = {"error": str(error)[:500]}
    print(json.dumps(value, ensure_ascii=False))
