import argparse
import asyncio
import base64
import binascii
import contextvars
import hashlib
import json
import os
import re
import stat
import tempfile
import time
import uuid
from contextlib import nullcontext
from pathlib import Path

import uvicorn

from catalog import argv, discover, private_path
from remote_tasks import BUSINESS_CHAT_CALL_PREFIX, REMOTE_TOOLS, STATUS_DEFINITION, STATUS_TOOL, RemoteTasks, cli_error, run_stream
from zloop_adapter import server
from zloop_adapter.config import load_config
from zloop_adapter.runner import CliRunner, RunnerError, _strict_json
from zloop_adapter.service import AdapterService, ServiceError, _SECRET_VALUE, _private_directory
from zloop_adapter.skill_import import selected_references


PILOT_TOOL = "zloop_list_my_pending_approvals"
EXECUTION_FILES = contextvars.ContextVar("zloop_business_execution_files", default=("", ""))
SECRET_FIELDS = {
    "accesstoken", "refreshtoken", "apptoken", "idtoken", "runtoken", "authorization", "cookie", "setcookie",
    "privatekey", "clientsecret", "secret", "secretkey", "apikey", "password", "authorizeurl", "sessiontoken",
}


class BusinessRunner(CliRunner):
    def __init__(self, base, config, launcher):
        self.base = base
        super().__init__(
            launcher, hashlib.sha256(launcher.read_bytes()).hexdigest(), base.environment, base.state_root,
            config.authorize_origins, timeout=base.timeout, max_output_bytes=base.max_output_bytes,
        )
        self._semaphore = base._semaphore
        self._locks = base._locks
        self._last_finished = base._last_finished

    def _environment(self, worker):
        environment = super()._environment(worker)
        workspace, stdin = EXECUTION_FILES.get()
        environment.update(WEKNORA_ZLOOP_BIN=str(self.base.executable), WEKNORA_ZLOOP_STDIN=stdin,
                           WEKNORA_ZLOOP_WORKSPACE=workspace, ZLOOP_NO_UPDATE_NOTICE="1")
        return environment

    async def _fetch_skill(self, worker, workspace, command):
        await self.invoke(worker, workspace, command, None)

    def stream_environment(self, worker, workspace):
        reset = EXECUTION_FILES.set((str(workspace), ""))
        try:
            return self._environment(worker)
        finally:
            EXECUTION_FILES.reset(reset)

    async def invoke_remote(self, worker, workspace, command, collector):
        return await run_stream(self, worker, workspace, command, collector)

    async def invoke(self, worker, workspace, command, stdin, *, timeout=None):
        self.base._verify_executable()
        with (tempfile.NamedTemporaryFile(dir=worker, mode="w", encoding="utf-8") if stdin is not None else nullcontext()) as stream:
            if stream is not None:
                stream.write(stdin)
                stream.flush()
            reset = EXECUTION_FILES.set((str(workspace), stream.name if stream is not None else ""))
            try:
                stdout, exit_code = await self._run_locked(worker, command, timeout or self.timeout)
            finally:
                EXECUTION_FILES.reset(reset)
        try:
            text = stdout.decode("utf-8-sig")
            try:
                payload = _strict_json(text)
            except (ValueError, RecursionError):
                payload = text
        except UnicodeError as error:
            raise RunnerError("UPSTREAM_SCHEMA_MISMATCH") from error
        if isinstance(payload, dict) and payload.get("ok") is False:
            error = cli_error(payload)
            if command[:1] == ("skill-forge",) and error.code == "CLI_FAILED":
                raise skill_forge_error(payload)
            raise error
        if exit_code:
            if command[:1] == ("skill-forge",):
                raise skill_forge_error(payload)
            raise RunnerError("CLI_FAILED")
        if isinstance(payload, dict) and payload.get("ok") is True and "data" in payload:
            return payload["data"]
        return payload


def sanitized(value):
    if isinstance(value, dict):
        return {key: sanitized(child) for key, child in value.items()
                if re.sub(r"[^a-zA-Z]", "", key).lower() not in SECRET_FIELDS}
    if isinstance(value, list):
        return [sanitized(child) for child in value]
    if isinstance(value, str):
        return _SECRET_VALUE.sub("[REDACTED]", value)
    return value


def skill_forge_error(payload):
    """Preserve bounded validation hints, never echo a complete CLI response."""
    detail = payload.get("error", {}) if isinstance(payload, dict) else {}
    message = detail.get("message", "") if isinstance(detail, dict) else ""
    if not isinstance(message, str) or not message.strip():
        message = "Skill Forge 校验或命令执行失败；请核对完整技能包、必填参数和基线版本。"
    message = sanitized(message[:1500])
    message = re.sub(r"(?i)(bearer\s+|(?:token|secret|password|api[_-]?key)\s*[:=]\s*)[^\s,;]+",
                     r"\1[REDACTED]", message)
    return RunnerError("SKILL_FORGE_FAILED", message)


def check_skill_package(definition, arguments, workspace):
    if definition.path not in {("skill-forge", "package-check"), ("skill-forge", "upload")}:
        return
    slots = definition.positionals()
    if "<package-dir>" not in slots:
        return
    directory = private_path(arguments["positionals"][slots.index("<package-dir>")], workspace)
    if not directory.is_dir():
        raise ValueError("技能包目录不存在；请先将完整包暂存到 Zloop 工作区，再使用相对目录调用")
    prefix = "" if directory == workspace else directory.relative_to(workspace).as_posix() + "/"
    missing = [name for name in ("SKILL.md", "skill.manifest.json")
               if not private_path(prefix + name, workspace).is_file()]
    if missing:
        raise ValueError("技能包缺少必需文件：" + ", ".join(missing))


def work_files(arguments, workspace, limit):
    files = arguments.get("files", {})
    reads = arguments.get("read_files", [])
    stdin = arguments.get("stdin")
    if type(files) is not dict or len(files) > 64 or type(reads) is not list or len(reads) > 64:
        raise ValueError("A bounded collection of workspace files is required")
    if stdin is not None and (type(stdin) is not str or len(stdin.encode("utf-8")) > limit):
        raise ValueError("The standard input is too large")
    output = {name: private_path(name, workspace) for name in reads}
    staged = []
    used = 0
    for name, content in files.items():
        path = private_path(name, workspace)
        if type(content) is not str or path == workspace:
            raise ValueError("Named workspace files must contain base64 strings")
        decoded = base64.b64decode(content, validate=True)
        used += len(decoded)
        if used > limit:
            raise ValueError("The workspace inputs are too large")
        staged.append((path, decoded))
    return staged, output, stdin


def collect_files(files, workspace, limit):
    result = {}
    remaining = limit * 3 // 4
    for name in files:
        path = private_path(name, workspace)
        if not path.exists():
            continue
        metadata = path.stat()
        if not stat.S_ISREG(metadata.st_mode) or metadata.st_nlink != 1:
            raise ServiceError("INVALID_ARGUMENTS", "Only regular workspace files may be returned.", 400)
        with path.open("rb") as stream:
            content = stream.read(remaining + 1)
        if len(content) > remaining:
            raise ServiceError("OUTPUT_TOO_LARGE", "The requested workspace files exceed the output limit.", 502)
        remaining -= len(content)
        result[name] = base64.b64encode(content).decode("ascii")
    return result


class BusinessAdapter(AdapterService):
    sanitize_result = staticmethod(sanitized)

    def __init__(self, config, launcher, *, runner=None, commands=None):
        super().__init__(config, runner)
        try:
            if commands is None:
                commands = {}
                if isinstance(self.runner, CliRunner):
                    self.runner._verify_executable()
                    commands = discover(self.runner.executable)
            self.commands = commands
            self.business = BusinessRunner(self.runner, config, launcher) if isinstance(self.runner, CliRunner) else runner
            self.skill_archive_runner = self.business
            self.remote_tasks = RemoteTasks(self)
        except BaseException:
            self._state_lock.close()
            raise

    def allowed_tools(self, actor):
        legacy = super().allowed_tools(actor)
        return [*legacy, *self.commands, STATUS_TOOL] if PILOT_TOOL in legacy else legacy

    async def call_tool(self, actor, tool, arguments):
        if tool not in self.commands and tool != STATUS_TOOL:
            return await super().call_tool(actor, tool, arguments)
        started = time.monotonic()
        outcome = "INTERNAL_ERROR"
        try:
            if (tool not in self.allowed_tools(actor) or actor.operation != "mcp_tool" or not actor.session_id
                    or not actor.tool_call_id or not actor.binding_id or actor.binding_revision is None):
                raise ServiceError("TOOL_FORBIDDEN", "A signed invocation for the active personal binding is required.", 403)
            self._require_runner()
            binding = self._active_binding(actor)
            if tool == STATUS_TOOL:
                if not isinstance(arguments, dict) or set(arguments) != {"task_id"} or not isinstance(arguments["task_id"], str):
                    raise ServiceError("INVALID_ARGUMENTS", "A task ID is required.")
                self._assert_current(actor, binding)
                row = self.remote_tasks.record(actor, arguments["task_id"])
                data = self.remote_tasks.recover(actor, binding, row)
                outcome = "OK"
                return self._result(actor, tool, data)
            if tool == "zloop_chat_cancel":
                argv(self.commands[tool], arguments, self.config.state_root, agent_session_key="codex:cancel")
                await self.remote_tasks.stop_local(actor)
            async with self._locks.setdefault(actor.sub, asyncio.Lock()):
                self._assert_current(actor, binding)
                worker = self._worker_path(binding["worker_ref"])
                workspace = worker / "workspaces" / hashlib.sha256(actor.workspace_id.encode("utf-8")).hexdigest()
                _private_directory(workspace)
                workspace.mkdir(mode=0o700, parents=True, exist_ok=True)
                try:
                    definition = self.commands[tool]
                    agent_session_key = None
                    if definition.session_bound:
                        scope = json.dumps(("weknora:zloop:chat", actor.sub, actor.workspace_id, actor.session_id))
                        agent_session_key = f"codex:{uuid.uuid5(uuid.NAMESPACE_URL, scope)}"
                    command = argv(definition, arguments, workspace, agent_session_key=agent_session_key)
                    inputs, outputs, stdin = work_files(arguments, workspace, self.config.max_body_bytes)
                    for path, content in inputs:
                        _private_directory(path.parent)
                        path.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
                        with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as output:
                            try:
                                output.write(content)
                                output.close()
                                os.replace(output.name, path)
                            finally:
                                Path(output.name).unlink(missing_ok=True)
                    check_skill_package(definition, arguments, workspace)
                except (TypeError, ValueError, binascii.Error) as error:
                    hint = str(error)[:300]
                    raise ServiceError("INVALID_ARGUMENTS", "命令参数或工作区文件无效：" + hint) from None
                selection = None
                if tool == "zloop_chat_remote" and actor.tool_call_id.startswith(BUSINESS_CHAT_CALL_PREFIX):
                    flags = arguments.get("flags", {})
                    if (set(arguments) != {"flags"} or set(flags) != {"business-id", "message", "format"}
                            or flags["format"] != "jsonl"):
                        raise ServiceError("INVALID_ARGUMENTS", "A selected business and question are required.")
                    selection = (flags["business-id"], flags["message"])
                if tool in REMOTE_TOOLS and (selection or hasattr(self.business, "invoke_remote")):
                    if outputs or stdin is not None:
                        raise ServiceError("INVALID_ARGUMENTS", "Remote analysis accepts CLI flags and staged attachments.")
                    references = arguments.get("flags", {}).get("referenced-skills")
                    if tool == "zloop_chat_remote" and references:
                        try:
                            if references.startswith("@"):
                                ref_file = private_path(references[1:], workspace)
                                if not ref_file.is_file():
                                    raise ValueError("Expected a regular skill reference file")
                                with ref_file.open("rb") as stream:
                                    references = stream.read(self.config.max_body_bytes + 1)
                                if len(references) > self.config.max_body_bytes:
                                    raise ValueError("Skill reference list is too large")
                                references = references.decode("utf-8-sig")
                            parsed = _strict_json(references)
                            ids = selected_references(parsed)
                        except (OSError, ValueError, TypeError, RecursionError):
                            raise ServiceError("INVALID_ARGUMENTS", "Invalid remote skill references.") from None
                        try:
                            for public_id in ids:
                                await self.runner.require_skill_reference(worker, public_id)
                        except RunnerError as error:
                            self._handle_runner_error(actor, binding, error)
                        except (KeyError, TypeError, ValueError):
                            raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "Invalid remote skill details.", 502) from None
                        self._assert_current(actor, binding)
                        checked = "--referenced-skills=" + json.dumps(parsed, ensure_ascii=False, separators=(",", ":"))
                        command = tuple(checked if arg.startswith("--referenced-skills=") else arg for arg in command)
                    data = self.remote_tasks.submit(actor, binding, worker, workspace, tool, command, selection)
                    outcome = "OK"
                    return self._result(actor, tool, data)
                task = asyncio.current_task()
                self._running.setdefault(actor.sub, set()).add(task)
                try:
                    data = await self.business.invoke(worker, workspace, command, stdin)
                    self._assert_current(actor, binding)
                except RunnerError as error:
                    self._handle_runner_error(actor, binding, error)
                except asyncio.CancelledError:
                    self._assert_current(actor, binding)
                    raise
                finally:
                    self._running[actor.sub].discard(task)
                data = sanitized(data)
                if tool == "zloop_chat_cancel":
                    self.remote_tasks.cancelled(actor)
                if outputs:
                    data = {"result": data, "files": collect_files(outputs, workspace, self.config.max_output_bytes)}
                if len(json.dumps(data, ensure_ascii=False, allow_nan=False).encode("utf-8")) > self.config.max_output_bytes:
                    raise ServiceError("OUTPUT_TOO_LARGE", "The CLI result exceeds the output limit.", 502)
                outcome = "OK"
                return self._result(actor, tool, data)
        except ServiceError as error:
            outcome = error.code
            return self.error_result(actor, tool, error)
        except Exception:
            return self.error_result(actor, tool, ServiceError("INTERNAL_ERROR", "The tool could not be completed.", 500))
        finally:
            self.store.audit(actor.request_id, actor.sub, actor.workspace_id, tool, outcome, int((time.monotonic() - started) * 1000))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--config", type=Path, required=True)
    args = parser.parse_args()
    config = load_config(args.config)
    adapter = BusinessAdapter(config, Path(__file__).resolve().parent / "business-bin" / "zloop")
    server.TOOLS.extend(command.tool() for command in adapter.commands.values())
    server.TOOLS.append(STATUS_DEFINITION)
    uvicorn.run(server.create_app(config, adapter), host=config.host, port=config.port, access_log=False, workers=1)


if __name__ == "__main__":
    main()
