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
from zloop_adapter import server
from zloop_adapter.config import load_config
from zloop_adapter.history import MAX_OFFSET, MESSAGE_PAGE_SIZE, messages, messages_command, timestamp
from zloop_adapter.runner import CliRunner, RunnerError, _error_code, _strict_json
from zloop_adapter.service import AdapterService, ServiceError, _SECRET_VALUE, _private_directory


PILOT_TOOL = "zloop_list_my_pending_approvals"
BUSINESS_CHAT_CALL_PREFIX = "zloop-selected-business:"
BUSINESS_CHAT_TIMEOUT = 600
BUSINESS_READBACK_TIMEOUT = 6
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
            raise RunnerError(_error_code(payload))
        if exit_code:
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


def finished_business_session(stream, business_id):
    session_id, finished = None, False
    try:
        for line in stream.splitlines():
            if not line.strip():
                continue
            frame = _strict_json(line)
            frame_type = frame["type"]
            if frame_type == "session.bound":
                if session_id is not None or frame["business_id"] != business_id:
                    raise RunnerError("REMOTE_ROUTE_MISMATCH")
                session_id = frame["remote_session_id"]
            elif frame_type == "stream.done":
                finished = True
            elif frame_type == "stream.event":
                event = frame["event"]
                event_type = event["type"]
                details = event.get("data", {})
                if event_type in {"error", "abort"}:
                    raise RunnerError("REMOTE_FAILED")
                if event_type == "finish":
                    if details.get("finishReason") in {"error", "length"}:
                        raise RunnerError("REMOTE_INCOMPLETE")
                    finished = True
                if event_type == "tool-input-available" and details.get("toolName") == "AskUserQuestion":
                    raise RunnerError("REMOTE_NEEDS_INPUT")
    except (AttributeError, KeyError, TypeError, ValueError, RecursionError):
        raise RunnerError("UPSTREAM_SCHEMA_MISMATCH") from None
    if not session_id or not finished:
        raise RunnerError("REMOTE_INCOMPLETE")
    return session_id


async def read_business_answer(runner, worker, workspace, session_id, question, submitted_at):
    async def page(offset):
        command = messages_command(session_id, offset)
        return await runner.invoke(worker, workspace, command, None, timeout=BUSINESS_READBACK_TIMEOUT)

    try:
        result = await page(0)
        total = result["raw_total"]
        if type(total) is not int or not 2 <= total <= MAX_OFFSET + MESSAGE_PAGE_SIZE:
            raise ValueError("Invalid transcript length")
        offset = max(0, total - MESSAGE_PAGE_SIZE)
        if offset:
            result = await page(offset)
        if result.get("raw_total") != total or result.get("next_offset") is not None:
            raise ValueError("Transcript changed during readback")
        question_row, answer_row = messages(result, session_id, offset)["messages"][-2:]
        if (question_row["role"] != "user" or answer_row["role"] != "assistant"
                or question_row["content"].strip() != question.strip()
                or not submitted_at <= timestamp(question_row["created_at"]).timestamp()
                <= timestamp(answer_row["created_at"]).timestamp()):
            raise ValueError("The answer is not from the submitted turn")
    except (KeyError, TypeError, ValueError, OverflowError):
        raise RunnerError("REMOTE_READBACK_UNAVAILABLE") from None
    return {"answer": answer_row["content"]}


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
        except BaseException:
            self._state_lock.close()
            raise

    def allowed_tools(self, actor):
        legacy = super().allowed_tools(actor)
        return [*legacy, *self.commands] if PILOT_TOOL in legacy else legacy

    async def call_tool(self, actor, tool, arguments):
        if tool not in self.commands:
            return await super().call_tool(actor, tool, arguments)
        started = time.monotonic()
        outcome = "INTERNAL_ERROR"
        try:
            if (tool not in self.allowed_tools(actor) or actor.operation != "mcp_tool" or not actor.session_id
                    or not actor.tool_call_id or not actor.binding_id or actor.binding_revision is None):
                raise ServiceError("TOOL_FORBIDDEN", "A signed invocation for the active personal binding is required.", 403)
            self._require_runner()
            binding = self._active_binding(actor)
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
                except (TypeError, ValueError, binascii.Error):
                    raise ServiceError("INVALID_ARGUMENTS", "The command arguments or workspace files are invalid.") from None
                task = asyncio.current_task()
                self._running.setdefault(actor.sub, set()).add(task)
                try:
                    extended = (tool == "zloop_chat_remote" and actor.tool_call_id.startswith(BUSINESS_CHAT_CALL_PREFIX)
                                and set(arguments) == {"flags"}
                                and set(arguments["flags"]) == {"business-id", "message", "format"}
                                and arguments["flags"]["format"] == "jsonl")
                    options = {"timeout": BUSINESS_CHAT_TIMEOUT} if extended else {}
                    submitted_at = time.time()
                    data = await self.business.invoke(worker, workspace, command, stdin, **options)
                    self._assert_current(actor, binding)
                    if extended:
                        flags = arguments["flags"]
                        session_id = finished_business_session(data, flags["business-id"])
                        data = await read_business_answer(self.business, worker, workspace, session_id,
                                                          flags["message"], submitted_at)
                        self._assert_current(actor, binding)
                except RunnerError as error:
                    self._handle_runner_error(actor, binding, error)
                except asyncio.CancelledError:
                    self._assert_current(actor, binding)
                    raise
                finally:
                    self._running[actor.sub].discard(task)
                data = sanitized(data)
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
    uvicorn.run(server.create_app(config, adapter), host=config.host, port=config.port, access_log=False, workers=1)


if __name__ == "__main__":
    main()
