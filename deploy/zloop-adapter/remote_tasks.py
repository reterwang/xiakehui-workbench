"""Track foreground remote CLI streams independently of short MCP requests."""
import asyncio
import hashlib
import json
import re
import time
import uuid

from mcp import types

from zloop_adapter.history import MAX_OFFSET, MESSAGE_PAGE_SIZE, messages, messages_command, timestamp
from zloop_adapter.runner import RunnerError, _error_code, _strict_json
from zloop_adapter.service import ServiceError


STATUS_TOOL = "zloop_chat_task_status"
REMOTE_TOOLS = {"zloop_chat_remote", "zloop_chat_resume"}
REMOTE_TIMEOUT = 900
BUSINESS_CHAT_CALL_PREFIX = "zloop-selected-business:"
BUSINESS_READBACK_TIMEOUT = 6
STATUS_DEFINITION = types.Tool(
    name=STATUS_TOOL,
    description="Read the existing remote analysis task. Never submit a new message to check progress.",
    inputSchema={"type": "object", "properties": {"task_id": {"type": "string", "maxLength": 36}},
                 "required": ["task_id"], "additionalProperties": False},
    annotations=types.ToolAnnotations(readOnlyHint=True),
)


class PendingQuestion(Exception):
    def __init__(self, question):
        self.question = question


class StreamResult:
    """Only CLI envelopes carry lifecycle state; nested tool output is never interpreted."""
    def __init__(self, limit, update, business_id=None):
        self.limit = limit
        self.update = update
        self.business_id = business_id
        self.session_id = ""
        self.finished = False
        self.answer = None

    def accept(self, line):
        try:
            envelope = _strict_json(line.decode("utf-8-sig"))
        except (UnicodeError, ValueError, RecursionError):
            return
        if not isinstance(envelope, dict):
            return
        if envelope.get("ok") is False:
            raise cli_error(envelope)
        data = envelope.get("data", envelope)
        if not isinstance(data, dict):
            return
        session_id = data.get("remote_session_id")
        if self.business_id is not None and data.get("type") == "session.bound":
            if self.session_id or data.get("business_id") != self.business_id:
                raise RunnerError("REMOTE_ROUTE_MISMATCH")
            try:
                messages_command(session_id, 0)
            except ValueError:
                raise RunnerError("UPSTREAM_SCHEMA_MISMATCH") from None
            self.session_id = session_id
            self.update(session_id)
        elif self.business_id is None and isinstance(session_id, str):
            try:
                self.session_id = str(uuid.UUID(session_id))
            except ValueError:
                pass
            else:
                self.update(self.session_id)
        if data.get("type") == "stream.done":
            if self.business_id is not None:
                self.finished = True
                return
            answer = data.get("final_text")
            if not isinstance(answer, str):
                raise RunnerError("UPSTREAM_SCHEMA_MISMATCH")
            if not answer.strip():
                raise RunnerError("REMOTE_EMPTY_RESULT", "远端已结束，但未返回最终答案；请检查原任务。")
            if len(answer.encode("utf-8")) > self.limit:
                raise RunnerError("UPSTREAM_OUTPUT_TOO_LARGE", "The final answer exceeds the safe output limit.")
            self.answer = answer
        elif data.get("type") == "stream.event":
            event = data.get("event", {})
            if not isinstance(event, dict):
                return
            detail = event.get("data", event)
            if not isinstance(detail, dict):
                return
            if event.get("type") in {"error", "abort"}:
                raise RunnerError("REMOTE_FAILED")
            if event.get("type") == "finish" and self.business_id is not None:
                if detail.get("finishReason") in {"error", "length"}:
                    raise RunnerError("REMOTE_INCOMPLETE")
                self.finished = True
            if (event.get("type") == "tool-input-available" and
                    detail.get("toolName", event.get("toolName")) == "AskUserQuestion"):
                question = {k: detail[k] for k in ("toolCallId", "requestId", "input") if k in detail}
                # A question is returned for the user to answer, never chosen locally.
                if len(json.dumps(question).encode()) <= self.limit // 2:
                    raise PendingQuestion(question)

    def result(self):
        if self.business_id is not None:
            if not self.session_id or not self.finished:
                raise RunnerError("REMOTE_INCOMPLETE")
            return self.session_id
        if self.answer is None:
            raise RunnerError("REMOTE_INTERRUPTED", "结果尚未确认完成，请恢复原任务，不要重新发起分析。")
        return self.answer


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
    except (KeyError, TypeError, ValueError, OverflowError, RunnerError):
        raise RunnerError("REMOTE_READBACK_UNAVAILABLE") from None
    return answer_row["content"]


def cli_error(envelope):
    detail = envelope.get("error", {})
    message = detail.get("message", "") if isinstance(detail, dict) else ""
    if isinstance(message, str) and ("远端分析仍在运行" in message or "stream_busy" in message):
        return RunnerError("REMOTE_BUSY", "远端分析仍在运行，请恢复现有任务；不要重复提交、切换路由或取消重跑。")
    if isinstance(detail, dict) and detail.get("type") == "validation_error":
        # Keep field-level hints while removing common credential forms.
        safe = str(message)[:1500]
        safe = re.sub(r"(?i)bearer\s+\S+", "Bearer [REDACTED]", safe)
        safe = re.sub(r"(?i)(token|secret|password|authorization|cookie)([\s\"':=]+)[^,}\s]+",
                      r"\1\2[REDACTED]", safe)
        return RunnerError("INVALID_ARGUMENTS", safe or "CLI 参数校验失败，请按工具 schema 核对必填项。")
    return RunnerError(_error_code(envelope))


async def run_stream(runner, worker, workspace, command, collector):
    """The service owns one live foreground CLI, not a detached shell command."""
    worker = runner._private_directory(worker)
    async with runner._locks.setdefault(worker, asyncio.Lock()):
        delay = runner._last_finished.get(worker, 0) + runner.min_interval - time.monotonic()
        if delay > 0:
            await asyncio.sleep(delay)
        async with runner._semaphore:
            runner.base._verify_executable()
            runner._verify_executable()
            environment = runner.stream_environment(worker, workspace)
            process = await asyncio.create_subprocess_exec(
                str(runner.executable), "--env", runner.environment, *command,
                cwd=str(worker), env=environment, stdin=asyncio.subprocess.DEVNULL,
                stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE, start_new_session=True,
            )
            stderr = bytearray()

            async def read_stdout():
                pending = bytearray()
                discarding = False
                while chunk := await process.stdout.read(8192):
                    for index, part in enumerate(chunk.split(b"\n")):
                        if not discarding:
                            pending.extend(part)
                            if len(pending) > 4 * 1024 * 1024:
                                pending.clear()
                                discarding = True
                        if index < chunk.count(b"\n"):
                            if not discarding and pending:
                                collector.accept(bytes(pending))
                            pending.clear()
                            discarding = False
                if pending and not discarding:
                    collector.accept(bytes(pending))

            async def read_stderr():
                while chunk := await process.stderr.read(8192):
                    stderr.extend(chunk)
                    del stderr[:-65536]

            tasks = (asyncio.create_task(read_stdout()), asyncio.create_task(read_stderr()),
                     asyncio.create_task(process.wait()))
            try:
                async with asyncio.timeout(REMOTE_TIMEOUT):
                    _, _, code = await asyncio.gather(*tasks)
                if code:
                    try:
                        envelope = _strict_json(stderr.decode("utf-8-sig"))
                    except (UnicodeError, ValueError, RecursionError):
                        raise RunnerError("CLI_FAILED") from None
                    raise cli_error(envelope) if isinstance(envelope, dict) else RunnerError("CLI_FAILED")
                return collector.result()
            except BaseException:
                await runner._kill_and_drain(process, tasks)
                raise
            finally:
                runner._last_finished[worker] = time.monotonic()


class RemoteTasks:
    def __init__(self, service):
        self.service = service
        self.store = service.store
        self.tasks = {}
        with self.store._transaction() as connection:
            connection.execute("""CREATE TABLE IF NOT EXISTS remote_tasks (
                id TEXT PRIMARY KEY, sub TEXT NOT NULL, workspace TEXT NOT NULL, session TEXT NOT NULL,
                binding TEXT NOT NULL, revision INTEGER NOT NULL, call_id TEXT NOT NULL,
                fingerprint TEXT NOT NULL, state TEXT NOT NULL, remote_session TEXT NOT NULL DEFAULT '',
                recoveries INTEGER NOT NULL DEFAULT 0,
                result TEXT, error_code TEXT, error_message TEXT, created_at REAL NOT NULL, updated_at REAL NOT NULL,
                UNIQUE(sub,workspace,session,binding,revision,call_id))""")
            connection.execute("UPDATE remote_tasks SET state='interrupted' WHERE state='running'")

    @staticmethod
    def scope(actor):
        return (actor.sub, actor.workspace_id, actor.session_id, actor.binding_id, actor.binding_revision)

    def record(self, actor, task_id):
        with self.store._connection() as connection:
            row = connection.execute("SELECT * FROM remote_tasks WHERE id=? AND sub=? AND workspace=? "
                                     "AND session=? AND binding=? AND revision=?",
                                     (task_id, *self.scope(actor))).fetchone()
        if row is None:
            raise ServiceError("TASK_NOT_FOUND", "This remote task is not available in this conversation.", 404)
        return dict(row)

    def change(self, task_id, **fields):
        fields["updated_at"] = time.time()
        with self.store._transaction() as connection:
            connection.execute("UPDATE remote_tasks SET " + ",".join(key + "=?" for key in fields) + " WHERE id=?",
                               (*fields.values(), task_id))

    def view(self, row):
        result = {"kind": "zloop_remote_task", "task_id": row["id"], "status": row["state"],
                  "remote_session_id": row["remote_session"], "message": "正在取数", "poll_after_ms": 1000}
        if row["result"]:
            result.update(json.loads(row["result"]))
        if row["error_code"]:
            result["error_code"] = row["error_code"]
        if row["state"] == "completed":
            result["message"] = "取数完成"
        elif row["state"] == "waiting_input":
            result["message"] = "等待你补充信息"
        elif row["state"] == "interrupted":
            result["message"] = "连接中断，远端状态未确认；请恢复原任务，不要重新提交。"
        elif row["state"] == "failed":
            result["message"] = row["error_message"] or "远端任务未完成，请检查错误后处理。"
        elif row["state"] == "cancelled":
            result["message"] = "远端任务已取消。"
        return result

    def submit(self, actor, binding, worker, workspace, tool, command, selection=None):
        fingerprint = hashlib.sha256(json.dumps(command).encode()).hexdigest()
        with self.store._transaction() as connection:
            row = connection.execute("SELECT * FROM remote_tasks WHERE sub=? AND workspace=? AND session=? "
                                     "AND binding=? AND revision=? AND call_id=?",
                                     (*self.scope(actor), actor.tool_call_id)).fetchone()
            if row:
                if row["fingerprint"] != fingerprint:
                    raise ServiceError("INVALID_ARGUMENTS", "A retried invocation cannot change its arguments.")
                return self.view(dict(row))
            row = connection.execute("SELECT * FROM remote_tasks WHERE sub=? AND workspace=? AND session=? "
                                     "AND binding=? AND revision=? AND state IN ('running','interrupted','waiting_input') "
                                     "ORDER BY created_at DESC LIMIT 1", self.scope(actor)).fetchone()
            if row:
                row = dict(row)
                if selection and (row["state"] != "interrupted" or time.time() - row["created_at"] < REMOTE_TIMEOUT):
                    raise ServiceError("REMOTE_BUSY", "先检查当前会话中的原 Zloop 任务，工作台没有发送这条问题。", 409)
                if selection:
                    row = None
            if row:
                if tool != "zloop_chat_resume" or row["state"] == "running":
                    return self.view(row)
                task_id = row["id"]
                connection.execute("UPDATE remote_tasks SET state='running',result=NULL,error_code=NULL,error_message=NULL WHERE id=?",
                                   (task_id,))
            else:
                task_id = str(uuid.uuid4())
                now = time.time()
                connection.execute("INSERT INTO remote_tasks "
                                   "(id,sub,workspace,session,binding,revision,call_id,fingerprint,state,created_at,updated_at) "
                                   "VALUES (?,?,?,?,?,?,?,?,'running',?,?)",
                                   (task_id, *self.scope(actor), actor.tool_call_id, fingerprint, now, now))
        # Always use incremental machine output; do not replay from sequence zero.
        command = tuple(arg for arg in command if not arg.startswith(("--format=", "--start-seq="))) + ("--format=jsonl",)
        task = asyncio.create_task(self.execute(task_id, actor, binding, worker, workspace, command, selection))
        self.tasks[task_id] = task
        self.service._running.setdefault(actor.sub, set()).add(task)
        return self.view(self.record(actor, task_id))

    async def execute(self, task_id, actor, binding, worker, workspace, command, selection=None):
        limit = max(1024, self.service.config.max_output_bytes - 4096)
        business_id = selection[0] if selection else None
        collector = StreamResult(limit, lambda session: self.change(task_id, remote_session=session), business_id)
        try:
            self.service._assert_current(actor, binding)
            age = time.time() - self.record(actor, task_id)["created_at"]
            async with asyncio.timeout(max(1, REMOTE_TIMEOUT - age)):
                submitted_at = time.time()
                answer = await self.service.business.invoke_remote(worker, workspace, command, collector)
                if selection:
                    self.service._assert_current(actor, binding)
                    answer = await read_business_answer(self.service.business, worker, workspace, answer,
                                                        selection[1], submitted_at)
            self.service._assert_current(actor, binding)
            result = json.dumps({"final_answer": self.service.sanitize_result(answer)}, ensure_ascii=False)
            if len(result.encode("utf-8")) > limit:
                raise RunnerError("UPSTREAM_OUTPUT_TOO_LARGE")
            self.change(task_id, state="completed", result=result)
        except PendingQuestion as question:
            self.change(task_id, state="waiting_input", result=json.dumps(
                {"pending_question": self.service.sanitize_result(question.question)}))
        except (asyncio.CancelledError, TimeoutError):
            self.change(task_id, state="interrupted", error_code="REMOTE_INTERRUPTED")
        except (RunnerError, ServiceError) as error:
            state = "interrupted" if error.code in {"REMOTE_INTERRUPTED", "UPSTREAM_TIMEOUT", "REMOTE_BUSY"} else "failed"
            self.change(task_id, state=state, error_code=error.code,
                        error_message=self.service.sanitize_result(error.message)[:2048])
        except Exception:
            self.change(task_id, state="interrupted", error_code="REMOTE_INTERRUPTED")
        finally:
            self.tasks.pop(task_id, None)
            self.service._running.get(actor.sub, set()).discard(asyncio.current_task())

    def recover(self, actor, binding, row):
        if (row["state"] != "interrupted" or row["call_id"].startswith(BUSINESS_CHAT_CALL_PREFIX) or row["recoveries"] >= 2 or
                time.time() - row["created_at"] >= REMOTE_TIMEOUT):
            return self.view(row)
        worker = self.service._worker_path(binding["worker_ref"])
        workspace = worker / "workspaces" / hashlib.sha256(actor.workspace_id.encode()).hexdigest()
        scope = json.dumps(("weknora:zloop:chat", actor.sub, actor.workspace_id, actor.session_id))
        key = f"codex:{uuid.uuid5(uuid.NAMESPACE_URL, scope)}"
        self.change(row["id"], state="running", error_code=None, recoveries=row["recoveries"] + 1)
        command = ("chat", "resume", f"--agent-session-key={key}", "--format=jsonl")
        task = asyncio.create_task(self.execute(row["id"], actor, binding, worker, workspace, command))
        self.tasks[row["id"]] = task
        self.service._running.setdefault(actor.sub, set()).add(task)
        return self.view(self.record(actor, row["id"]))

    async def stop_local(self, actor):
        """Only used before the already-approved upstream cancel command."""
        with self.store._connection() as connection:
            ids = [row[0] for row in connection.execute(
                "SELECT id FROM remote_tasks WHERE sub=? AND workspace=? AND session=? AND binding=? AND revision=? "
                "AND state='running'", self.scope(actor))]
        tasks = [self.tasks[task_id] for task_id in ids if task_id in self.tasks]
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)

    def cancelled(self, actor):
        with self.store._transaction() as connection:
            connection.execute("UPDATE remote_tasks SET state='cancelled',updated_at=? WHERE sub=? AND workspace=? "
                               "AND session=? AND binding=? AND revision=? AND state IN ('running','interrupted','waiting_input')",
                               (time.time(), *self.scope(actor)))
