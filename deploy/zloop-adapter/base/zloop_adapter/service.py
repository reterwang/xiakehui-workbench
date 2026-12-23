import asyncio
import base64
import json
import math
import re
import shutil
import stat
import time
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import urlsplit

from .commands import TOOL_NAMES, build_command
from .config import Config, WorkspacePolicy
from .history import candidates, list_command, messages, selection
from .skill_import import candidates as skill_candidates, list_command as skill_list_command, shared_list_page, skill_handle
from .runner import CliRunner, RunnerError
from .security import Actor
from .state_lock import StateLock
from .store import Store


class ServiceError(Exception):
    def __init__(self, code: str, message: str, http_status: int = 400):
        super().__init__(message)
        self.code = code
        self.message = message
        self.http_status = http_status


def _now() -> str:
    return datetime.now(timezone.utc).isoformat()


def _mask(uid: str) -> str:
    return f"***{uid[-3:]}" if len(uid) >= 5 else "***"


def _private_directory(path: Path) -> None:
    for component in (*reversed(path.parents), path):
        try:
            metadata = component.lstat()
        except FileNotFoundError:
            continue
        if stat.S_ISLNK(metadata.st_mode) or component.is_junction() or not stat.S_ISDIR(metadata.st_mode):
            raise ValueError("Private state requires directories without symbolic links or junctions")


def _uid(envelope: dict) -> str:
    try:
        value = envelope["data"]["profile"]["sso_uid"]
    except (TypeError, KeyError):
        raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream identity schema is unsupported.", 502) from None
    if envelope.get("ok") is not True or type(value) is not str or not value or len(value) > 256:
        raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream identity schema is unsupported.", 502)
    return value


_SECRET_FIELD = re.compile(
    r"token|cookie|secret|password|credential|authorization|authorizeurl|privatekey|apikey|"
    r"configdir|path|workerref|ssouid|sessionid|upstreamid",
    re.IGNORECASE,
)
_SECRET_VALUE = re.compile(r"(?i)\bBearer\s+\S+|\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+")


def _sanitize(value, depth: int = 0):
    if depth > 12:
        raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream result is too deeply nested.", 502)
    if isinstance(value, dict):
        return {
            name: _sanitize(child, depth + 1)
            for name, child in value.items()
            if isinstance(name, str) and not _SECRET_FIELD.search(re.sub(r"[^a-zA-Z]", "", name))
        }
    if isinstance(value, list):
        return [_sanitize(child, depth + 1) for child in value]
    if isinstance(value, str):
        if len(value) > 12000:
            raise ServiceError("OUTPUT_TOO_LARGE", "The upstream result exceeds the safe output limit.", 502)
        return _SECRET_VALUE.sub("[REDACTED]", value)
    if value is None or type(value) in {bool, int, float}:
        if type(value) is float and not math.isfinite(value):
            raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream result contains invalid numbers.", 502)
        return value
    raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream result schema is unsupported.", 502)


class AdapterService:
    def __init__(self, config: Config, runner=None):
        self.config = config
        _private_directory(config.state_root)
        config.state_root.mkdir(parents=True, exist_ok=True, mode=0o700)
        _private_directory(config.state_root)
        config.state_root.chmod(0o700)
        self._state_lock = StateLock(config.state_root / "adapter.lock")
        try:
            self._initialize(runner)
        except BaseException:
            self._state_lock.close()
            raise

    def _initialize(self, runner) -> None:
        config = self.config
        for filename in ("adapter.db", "adapter.db-wal", "adapter.db-shm"):
            candidate = config.state_root / filename
            if candidate.is_symlink() or candidate.is_junction():
                raise ValueError("Private state database files must not be links")
        self.store = Store(config.state_root / "adapter.db")
        self.store.recover_pending()
        self._cleanup_orphans()
        self.runner = runner
        if runner is None and config.execution_mode == "live":
            self.runner = CliRunner(
                executable=config.executable,
                expected_sha256=config.executable_sha256,
                environment=config.environment,
                state_root=config.state_root,
                authorize_origins=config.authorize_origins,
                timeout=config.cli_timeout,
                login_timeout=config.login_timeout,
                max_output_bytes=config.max_output_bytes,
                max_concurrency=config.max_concurrency,
            )
        elif runner is None and config.execution_mode == "mock":
            from .demo import DemoRunner
            self.runner = DemoRunner()
        self.skill_archive_runner = self.runner
        self._login_tasks: dict[str, asyncio.Task] = {}
        self._attempt_urls: dict[str, str] = {}
        self._running: dict[str, set[asyncio.Task]] = {}
        self._locks: dict[str, asyncio.Lock] = {}
        self._control_locks: dict[str, asyncio.Lock] = {}
        self._closing = False

    def policy(self, actor: Actor, require_enabled: bool = True):
        if actor.connector_id != self.config.connector_id:
            raise ServiceError("FORBIDDEN", "This connector is not available.", 403)
        if self.config.verified_member_tools:
            if not actor.workspace_member:
                raise ServiceError("FORBIDDEN", "Verified workspace membership is required.", 403)
            return WorkspacePolicy(True, frozenset(), frozenset(self.config.verified_member_tools))
        policy = self.config.workspaces.get(actor.workspace_id)
        if policy is None or actor.sub not in policy.users:
            raise ServiceError("FORBIDDEN", "Workspace membership is not allowed.", 403)
        if require_enabled and not policy.enabled:
            raise ServiceError("WORKSPACE_DISABLED", "This workspace has not enabled zloop.", 403)
        return policy

    def status(self, actor: Actor) -> dict:
        policy = self.policy(actor, require_enabled=False)
        binding = self.store.get_binding(actor.sub)
        attempt = self.store.get_pending_attempt(actor.sub)
        status = self._status(binding)
        if status == "active" and (
            binding["uid"] != self._expected_uid(actor, binding) or self._session_expired(binding)
        ):
            status = "reauth_required"
        return {
            "execution_mode": self.config.execution_mode,
            "history_import": policy.enabled and self.config.execution_mode == "live",
            "skill_import": policy.enabled and self.config.execution_mode == "live",
            "authorization": {
                "status": status,
                "binding_id": binding["binding_id"] if binding else None,
                "revision": binding["revision"] if binding else None,
                "masked_account": binding["masked_account"] if binding else None,
                "verified_at": binding["verified_at"] if binding else None,
                "attempt_id": attempt["attempt_id"] if attempt and attempt["workspace_id"] == actor.workspace_id else None,
            },
            "adapter": {"status": "ready" if self.runner is not None else "disabled", "checked_at": _now()},
            "workspace": {"enabled": policy.enabled, "tools": sorted(policy.tools)},
            "connection_action": {"type": "open_connection_card", "path": self.config.public_connection_path},
        }

    @staticmethod
    def _status(binding: dict | None) -> str:
        if binding is None:
            return "unbound"
        return "active" if binding["status"] == "connected" else binding["status"]

    def _expected_uid(self, actor: Actor, binding: dict | None = None) -> str | None:
        if not self.config.verified_member_tools:
            return self.config.identities.get(actor.sub)
        return actor.expected_sso_uid or (binding["uid"] if binding else None)

    def _session_expired(self, binding: dict) -> bool:
        if not isinstance(self.runner, CliRunner) or not binding["worker_ref"] or not binding["uid"]:
            return False
        try:
            worker = self._worker_path(binding["worker_ref"], create=False)
        except (OSError, ValueError, ServiceError):
            return False
        return self.runner.session_expired(worker, binding["uid"])

    def _worker_path(self, worker_ref: str, create: bool = True) -> Path:
        if not re.fullmatch(r"[a-f0-9]{32}", worker_ref):
            raise ServiceError("INTERNAL_ERROR", "The private execution environment is invalid.", 500)
        root = self.config.state_root
        _private_directory(root)
        workers = root / "workers"
        candidate = workers / worker_ref
        _private_directory(candidate)
        if not candidate.resolve().is_relative_to(root.resolve()):
            raise ValueError("Private state path escaped the configured directory")
        if create:
            candidate.mkdir(parents=True, exist_ok=True, mode=0o700)
            _private_directory(candidate)
        return candidate

    def _cleanup_orphans(self) -> None:
        workers = self.config.state_root / "workers"
        if not workers.exists():
            return
        if workers.is_symlink() or workers.is_junction():
            raise ValueError("workers directory must not be a link or junction")
        retained = self.store.retained_workers()
        for candidate in workers.iterdir():
            if re.fullmatch(r"[a-f0-9]{32}", candidate.name) and candidate.name not in retained:
                self._cleanup(candidate.name)

    def _cleanup(self, worker_ref: str | None) -> None:
        if not worker_ref:
            return
        target = self._worker_path(worker_ref, create=False)
        if target.exists():
            shutil.rmtree(target)

    def _require_runner(self):
        if self.runner is None or self._closing:
            raise ServiceError("SERVICE_UNAVAILABLE", "The adapter is not enabled.", 503)

    async def start_binding(self, actor: Actor) -> dict:
        async with self._control_locks.setdefault(actor.sub, asyncio.Lock()):
            return await self._start_binding(actor)

    async def _start_binding(self, actor: Actor) -> dict:
        self.policy(actor)
        self._require_runner()
        expected_uid = self._expected_uid(actor)
        if not expected_uid:
            raise ServiceError("IDENTITY_MAPPING_REQUIRED", "A trusted company identity mapping is required.", 409)
        existing = self.store.get_pending_attempt(actor.sub)
        if existing:
            if existing["workspace_id"] != actor.workspace_id or existing["expected_uid"] != expected_uid:
                raise ServiceError("BINDING_IN_PROGRESS", "Complete or revoke the existing binding first.", 409)
            return self.attempt_status(actor, existing["attempt_id"])
        if len(self._login_tasks) >= self.config.max_pending_bindings:
            raise ServiceError("RATE_LIMITED", "Too many authorization attempts are in progress.", 429)
        previous = self.store.get_binding(actor.sub)
        binding, attempt = self.store.begin_attempt(
            actor.sub, actor.workspace_id, expected_uid, ttl_seconds=int(self.config.login_timeout),
        )
        self._cancel_running(actor.sub)
        private_dir = self._worker_path(attempt["worker_ref"])
        if self.config.execution_mode == "mock":
            self.runner.prepare(private_dir, expected_uid)
        task = asyncio.create_task(self._complete_binding(actor, attempt, private_dir))
        self._login_tasks[attempt["attempt_id"]] = task
        if previous and previous["worker_ref"]:
            await self._drain_running(actor.sub)
            self._cleanup(previous["worker_ref"])
        return self.attempt_status(actor, attempt["attempt_id"])

    async def _complete_binding(self, actor: Actor, attempt: dict, private_dir: Path) -> None:
        attempt_id = attempt["attempt_id"]

        async def capture_url(url: str) -> None:
            parsed = urlsplit(url)
            origin = f"{parsed.scheme}://{parsed.netloc}"
            if (origin not in self.config.authorize_origins or parsed.username or parsed.password
                    or parsed.scheme != "https" or len(url) > 8192):
                raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The official authorization URL is unsupported.", 502)
            current = self.store.get_attempt(actor.sub, attempt_id)
            if current and current["status"] == "pending":
                self._attempt_urls[attempt_id] = url

        active = False
        try:
            await self.runner.login(private_dir, capture_url)
            self.policy(actor)
            current_uid = _uid(await self.runner.run(private_dir, ("user", "+current", "--no-cache")))
            active = self.store.finish_attempt(attempt_id, current_uid, _mask(current_uid))
        except asyncio.CancelledError:
            self.store.fail_attempt(attempt_id, "CANCELLED")
            raise
        except (RunnerError, ServiceError) as error:
            self.store.fail_attempt(attempt_id, error.code)
        except Exception:
            self.store.fail_attempt(attempt_id, "INTERNAL_ERROR")
        finally:
            self._attempt_urls.pop(attempt_id, None)
            self._login_tasks.pop(attempt_id, None)
            if not active:
                self._cleanup(attempt["worker_ref"])

    def attempt_status(self, actor: Actor, attempt_id: str) -> dict:
        self.policy(actor, require_enabled=False)
        attempt = self.store.get_attempt(actor.sub, attempt_id)
        if not attempt or attempt["workspace_id"] != actor.workspace_id:
            raise ServiceError("NOT_FOUND", "The authorization attempt was not found.", 404)
        result = {
            "attempt_id": attempt_id,
            "status": "verified" if attempt["status"] == "connected" else attempt["status"],
            "expires_at": attempt["expires_at"],
            "error_code": attempt["error_code"],
            "execution_mode": self.config.execution_mode,
        }
        if attempt["status"] == "pending" and attempt_id in self._attempt_urls:
            result["authorize_url"] = self._attempt_urls[attempt_id]
        if self.config.execution_mode == "mock":
            result["notice"] = "Synthetic local binding; no zloop authorization was performed."
        return result

    def _cancel_running(self, sub: str) -> None:
        for task in self._running.get(sub, set()).copy():
            if task is not asyncio.current_task():
                task.cancel()

    async def _drain_running(self, sub: str) -> None:
        tasks = [task for task in self._running.get(sub, set()).copy() if task is not asyncio.current_task()]
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)

    async def revoke(self, actor: Actor) -> dict:
        async with self._control_locks.setdefault(actor.sub, asyncio.Lock()):
            return await self._revoke(actor)

    async def _revoke(self, actor: Actor) -> dict:
        self.policy(actor, require_enabled=False)
        previous = self.store.get_binding(actor.sub)
        attempt = self.store.get_pending_attempt(actor.sub)
        self.store.revoke(actor.sub)
        self._cancel_running(actor.sub)
        if attempt:
            self._attempt_urls.pop(attempt["attempt_id"], None)
            task = self._login_tasks.get(attempt["attempt_id"])
            if task:
                task.cancel()
                await asyncio.gather(task, return_exceptions=True)
            self._login_tasks.pop(attempt["attempt_id"], None)
            self._cleanup(attempt["worker_ref"])
        await self._drain_running(actor.sub)
        if previous and previous["worker_ref"]:
            self._cleanup(previous["worker_ref"])
        return {"authorization": self.status(actor)["authorization"], "upstream_logout": "not_performed"}

    def _active_binding(self, actor: Actor) -> dict:
        binding = self.store.get_binding(actor.sub)
        if binding is None or binding["status"] != "connected":
            code = "REAUTH_REQUIRED" if binding and binding["status"] == "reauth_required" else "AUTH_REQUIRED"
            raise ServiceError(code, "Connect your own zloop account in the connection card.", 409)
        if actor.binding_id is not None and (
            actor.binding_id != binding["binding_id"] or actor.binding_revision != binding["revision"]
        ):
            raise ServiceError("STALE_BINDING", "Refresh the current connection before using this tool.", 409)
        if not binding["uid"] or binding["uid"] != self._expected_uid(actor, binding):
            self.store.mark_reauth(actor.sub, binding["binding_id"], binding["revision"])
            raise ServiceError("IDENTITY_MISMATCH", "The trusted identity mapping no longer matches this binding.", 403)
        if self._session_expired(binding):
            raise ServiceError("REAUTH_REQUIRED", "The personal zloop authorization has expired.", 409)
        return binding

    def _assert_current(self, actor: Actor, binding: dict) -> None:
        self.policy(actor)
        if not self.store.binding_is_current(actor.sub, binding["binding_id"], binding["revision"]):
            raise ServiceError("BINDING_REVOKED", "This binding has changed or been revoked.", 409)

    async def check_connection(self, actor: Actor) -> dict:
        self.policy(actor)
        self._require_runner()
        binding = self._active_binding(actor)
        async with self._locks.setdefault(actor.sub, asyncio.Lock()):
            self._assert_current(actor, binding)
            current_task = asyncio.current_task()
            self._running.setdefault(actor.sub, set()).add(current_task)
            try:
                current_uid = _uid(await self.runner.run(
                    self._worker_path(binding["worker_ref"]), ("user", "+current", "--no-cache"),
                ))
                self._assert_current(actor, binding)
                if current_uid != self._expected_uid(actor, binding):
                    self.store.mark_reauth(actor.sub, binding["binding_id"], binding["revision"])
                    raise ServiceError("IDENTITY_MISMATCH", "The authorized account does not match the caller.", 403)
                self.store.touch_verified(actor.sub, binding["binding_id"], binding["revision"])
            except RunnerError as error:
                self._handle_runner_error(actor, binding, error)
            except asyncio.CancelledError:
                self._assert_current(actor, binding)
                raise
            finally:
                self._running[actor.sub].discard(current_task)
        return self.status(actor)

    def _handle_runner_error(self, actor: Actor, binding: dict, error: RunnerError):
        if error.code in {"AUTH_REQUIRED", "REAUTH_REQUIRED"}:
            self.store.mark_reauth(actor.sub, binding["binding_id"], binding["revision"])
        raise ServiceError(error.code, error.message, 502) from None

    async def history(self, actor: Actor, arguments: dict) -> dict:
        started = time.monotonic()
        outcome = "INTERNAL_ERROR"
        try:
            self.policy(actor)
            if self.config.execution_mode != "live":
                raise ServiceError("HISTORY_UNAVAILABLE", "Live Zloop history is not available.", 503)
            self._require_runner()
            operation = actor.operation
            try:
                if operation == "history_list":
                    list_command(arguments)
                elif operation in {"history_resolve", "history_messages"}:
                    handle, offset = selection(arguments, read=operation == "history_messages")
                else:
                    raise ServiceError("FORBIDDEN", "This history operation is not allowed.", 403)
            except ValueError:
                raise ServiceError("INVALID_ARGUMENTS", "The history arguments are invalid.") from None
            binding = self._active_binding(actor)
            scope = (actor.sub, actor.workspace_id, binding["binding_id"], binding["revision"])
            async with self._locks.setdefault(actor.sub, asyncio.Lock()):
                self._assert_current(actor, binding)
                if operation != "history_list":
                    stored = self.store.resolve_history_handle(*scope, handle)
                    if stored is None:
                        raise ServiceError("INVALID_HANDLE", "List your sessions again to refresh your selection.", 409)
                    upstream_id, metadata = stored
                    if operation == "history_resolve":
                        outcome = "OK"
                        return json.loads(metadata)
                worker = self._worker_path(binding["worker_ref"])
                current_task = asyncio.current_task()
                self._running.setdefault(actor.sub, set()).add(current_task)
                try:
                    if operation == "history_list":
                        envelope = await self.runner.history_list(worker, arguments)
                    else:
                        envelope = await self.runner.history_messages(worker, upstream_id, arguments)
                    self._assert_current(actor, binding)
                except RunnerError as error:
                    self._handle_runner_error(actor, binding, error)
                except asyncio.CancelledError:
                    self._assert_current(actor, binding)
                    raise
                finally:
                    self._running[actor.sub].discard(current_task)
                try:
                    if operation == "history_list":
                        rows, cursor = candidates(envelope["data"], binding["uid"])
                        results = []
                        for upstream_id, metadata in rows:
                            handle = self.store.save_handle(*scope, upstream_id, ttl_seconds=self.config.handle_ttl,
                                                            history_metadata=json.dumps(metadata, ensure_ascii=False))
                            results.append({**metadata, "handle": handle})
                        result = {"items": results, "next_cursor": cursor}
                    else:
                        result = messages(envelope["data"], upstream_id, offset)
                except (KeyError, TypeError, ValueError):
                    raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream history format is unsupported.", 502) from None
                outcome = "OK"
                return result
        except ServiceError as error:
            outcome = error.code
            raise
        finally:
            self.store.audit(actor.request_id, actor.sub, actor.workspace_id, actor.operation, outcome,
                             int((time.monotonic() - started) * 1000))

    async def skills(self, actor: Actor, arguments: dict) -> dict:
        started = time.monotonic()
        outcome = "INTERNAL_ERROR"
        operation = actor.operation
        try:
            self.policy(actor)
            if self.config.execution_mode != "live":
                raise ServiceError("SKILL_IMPORT_UNAVAILABLE", "Live Zloop skill import is not available.", 503)
            self._require_runner()
            try:
                if operation == "skill_list":
                    skill_list_command(arguments)
                else:
                    handle = skill_handle(arguments)
            except ValueError:
                raise ServiceError("INVALID_ARGUMENTS", "The skill import arguments are invalid.") from None
            binding = self._active_binding(actor)
            scope = (actor.sub, actor.workspace_id, binding["binding_id"], binding["revision"])
            async with self._locks.setdefault(actor.sub, asyncio.Lock()):
                self._assert_current(actor, binding)
                if operation != "skill_list":
                    stored = self.store.resolve_skill_handle(*scope, handle)
                    if stored is None:
                        raise ServiceError("INVALID_HANDLE", "Reload the skill list to refresh your selection.", 409)
                    upstream_id, encoded = stored
                    version_id, metadata = json.loads(encoded)
                    reference = metadata.get("source", "mine") != "mine"
                worker = self._worker_path(binding["worker_ref"])
                current_task = asyncio.current_task()
                self._running.setdefault(actor.sub, set()).add(current_task)
                try:
                    if operation == "skill_list":
                        envelope = await self.runner.skill_list(worker, arguments)
                        page, keyword = arguments["page"], arguments.get("keyword", "")
                        rows, next_page = skill_candidates(envelope["data"], binding["uid"], page,
                                                           None if keyword else "mine")
                        if not keyword:
                            shared = await self.runner.skill_shared(worker, page)
                            shared_rows, shared_next = skill_candidates(shared_list_page(shared["data"]),
                                                                        binding["uid"], page, "shared")
                            rows.extend(shared_rows)
                            next_page = next_page or shared_next
                        self._assert_current(actor, binding)
                        items = []
                        seen = set()
                        for upstream_id, version_id, metadata in rows:
                            if metadata["origin"] in seen:
                                continue
                            seen.add(metadata["origin"])
                            handle = self.store.save_handle(
                                *scope, upstream_id, ttl_seconds=self.config.handle_ttl,
                                skill_metadata=json.dumps((version_id, metadata), ensure_ascii=False),
                            )
                            items.append({**metadata, "handle": handle})
                        result = {"items": items, "next_page": next_page}
                    elif operation == "skill_resolve":
                        result = metadata
                        if reference:
                            await self.runner.require_skill_reference(worker, upstream_id)
                            self._assert_current(actor, binding)
                            result = {**metadata, "reference_id": upstream_id.lower()}
                    elif operation == "skill_archive":
                        if reference:
                            raise ServiceError("SKILL_FORBIDDEN", "This skill is a remote reference.", 403)
                        archive = await self.skill_archive_runner.skill_archive(worker, upstream_id, version_id)
                        self._assert_current(actor, binding)
                        result = {"archive": base64.b64encode(archive).decode("ascii")}
                    else:
                        raise ServiceError("FORBIDDEN", "This skill import operation is not allowed.", 403)
                except RunnerError as error:
                    self._handle_runner_error(actor, binding, error)
                except (KeyError, TypeError, ValueError):
                    raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream skill format is unsupported.", 502) from None
                except asyncio.CancelledError:
                    self._assert_current(actor, binding)
                    raise
                finally:
                    self._running[actor.sub].discard(current_task)
                outcome = "OK"
                return result
        except ServiceError as error:
            outcome = error.code
            raise
        finally:
            self.store.audit(actor.request_id, actor.sub, actor.workspace_id, operation, outcome,
                             (time.monotonic() - started) * 1000)

    def allowed_tools(self, actor: Actor) -> list[str]:
        policy = self.policy(actor)
        return [tool for tool in TOOL_NAMES if tool in policy.tools]

    async def call_tool(self, actor: Actor, tool: str, arguments: dict) -> dict:
        started = time.monotonic()
        outcome = "INTERNAL_ERROR"
        try:
            policy = self.policy(actor)
            if actor.operation != "mcp_tool" or not actor.session_id or not actor.tool_call_id:
                raise ServiceError("FORBIDDEN", "A signed user tool invocation is required.", 403)
            if tool not in TOOL_NAMES or tool not in policy.tools:
                raise ServiceError("TOOL_FORBIDDEN", "This tool is not enabled for this workspace.", 403)
            try:
                build_command(tool, arguments, upstream_session_id="validation-only" if tool == "zloop_read_my_session" else None)
            except (TypeError, ValueError):
                raise ServiceError("INVALID_ARGUMENTS", "The tool arguments are invalid.") from None
            if tool == "zloop_connection_status":
                outcome = "OK"
                return self._result(actor, tool, self.status(actor))
            self._require_runner()
            binding = self._active_binding(actor)
            async with self._locks.setdefault(actor.sub, asyncio.Lock()):
                self._assert_current(actor, binding)
                upstream_id = None
                if tool == "zloop_read_my_session":
                    upstream_id = self.store.resolve_handle(
                        actor.sub, actor.workspace_id, binding["binding_id"], binding["revision"], arguments["session_handle"],
                    )
                    if upstream_id is None:
                        raise ServiceError("INVALID_HANDLE", "List your sessions again to obtain a valid handle.", 409)
                command = build_command(tool, arguments, upstream_session_id=upstream_id)
                current_task = asyncio.current_task()
                self._running.setdefault(actor.sub, set()).add(current_task)
                try:
                    envelope = await self.runner.run(self._worker_path(binding["worker_ref"]), command)
                    self._assert_current(actor, binding)
                except RunnerError as error:
                    self._handle_runner_error(actor, binding, error)
                except asyncio.CancelledError:
                    self._assert_current(actor, binding)
                    raise
                finally:
                    self._running[actor.sub].discard(current_task)
                data = self._normalize(actor, binding, tool, envelope, arguments)
                self._assert_current(actor, binding)
                outcome = "OK"
                return self._result(actor, tool, data)
        except ServiceError as error:
            outcome = error.code
            return self.error_result(actor, tool, error)
        except Exception:
            return self.error_result(actor, tool, ServiceError("INTERNAL_ERROR", "The tool could not be completed.", 500))
        finally:
            self.store.audit(actor.request_id, actor.sub, actor.workspace_id, tool, outcome, int((time.monotonic() - started) * 1000))

    def _normalize(self, actor: Actor, binding: dict, tool: str, envelope: dict, arguments: dict):
        if not isinstance(envelope, dict) or envelope.get("ok") is not True or "data" not in envelope:
            raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream result schema is unsupported.", 502)
        data = envelope["data"]
        if not isinstance(data, dict):
            raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream result schema is unsupported.", 502)
        if tool in {"zloop_list_my_pending_approvals", "zloop_list_my_businesses", "zloop_list_my_skills"}:
            collection = {
                "zloop_list_my_pending_approvals": "items",
                "zloop_list_my_businesses": "businesses",
                "zloop_list_my_skills": "skills",
            }[tool]
            records = data.get(collection)
            if tool == "zloop_list_my_pending_approvals" and "result" in data:
                result = data["result"]
                if not isinstance(result, dict) or "list" not in result:
                    raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream approval result schema is unsupported.", 502)
                records = result["list"]
                if records is None and type(result.get("total")) is int and result["total"] == 0:
                    records = []
            if not isinstance(records, list) or any(not isinstance(record, dict) for record in records):
                raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream collection schema is unsupported.", 502)
            limit = arguments.get("page_size", 5) if tool == "zloop_list_my_pending_approvals" else arguments.get("limit", 5)
            if tool != "zloop_list_my_businesses" and len(records) > limit:
                raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream collection limit was not respected.", 502)
            if tool == "zloop_list_my_businesses" and len(records) > 100:
                raise ServiceError("OUTPUT_TOO_LARGE", "The business directory exceeds the safe result limit.", 502)
            data = {collection: records}
        if tool == "zloop_list_my_sessions":
            if not isinstance(data, dict) or not isinstance(data.get("sessions"), list):
                raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream session schema is unsupported.", 502)
            sessions = data["sessions"]
            if len(sessions) > arguments.get("limit", 5):
                raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream session limit was not respected.", 502)
            records = []
            for session in sessions:
                if not isinstance(session, dict):
                    raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream session identifier is unsupported.", 502)
                try:
                    build_command("zloop_read_my_session", {"session_handle": "validation-only"}, session.get("id"))
                except ValueError:
                    raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream session identifier is unsupported.", 502) from None
                handle = self.store.save_handle(
                    actor.sub, actor.workspace_id, binding["binding_id"], binding["revision"], session["id"], ttl_seconds=self.config.handle_ttl,
                )
                record = {key: session[key] for key in ("title", "created_at", "updated_at") if key in session}
                records.append({**_sanitize(record), "session_handle": handle})
            data = {"sessions": records}
        elif tool == "zloop_read_my_session":
            if (not isinstance(data.get("messages"), list) or len(data["messages"]) > 4
                    or any(not isinstance(message, dict) or message.get("role") not in {"user", "assistant", "system"}
                           or not isinstance(message.get("content"), str) for message in data["messages"])):
                raise ServiceError("UPSTREAM_SCHEMA_MISMATCH", "The upstream message schema is unsupported.", 502)
            data = {"messages": [
                {key: message[key] for key in ("role", "content", "created_at") if key in message}
                for message in data["messages"]
            ]}
        data = _sanitize(data)
        if len(json.dumps(data, ensure_ascii=False).encode("utf-8")) > self.config.max_output_bytes:
            raise ServiceError("OUTPUT_TOO_LARGE", "The upstream result exceeds the safe output limit.", 502)
        return data

    def _result(self, actor: Actor, tool: str, data) -> dict:
        return {
            "schema_version": "1.0",
            "execution_mode": self.config.execution_mode,
            "tool": tool,
            "request_id": actor.request_id,
            "fetched_at": _now(),
            "data": data,
            "pagination": {"next_cursor": None, "complete": False},
            "truncated": False,
            "source_url": None,
            "is_error": False,
        }

    def error_result(self, actor: Actor, tool: str, error: ServiceError) -> dict:
        result = self._result(actor, tool, None)
        result.update({"is_error": True, "error": {"code": error.code, "message": error.message}})
        if error.code in {"AUTH_REQUIRED", "REAUTH_REQUIRED", "STALE_BINDING", "BINDING_REVOKED"}:
            result["connection_action"] = {"type": "open_connection_card", "path": self.config.public_connection_path}
        return result

    async def close(self) -> None:
        if self._closing:
            return
        try:
            await self._close()
        finally:
            self._state_lock.close()

    async def _close(self) -> None:
        self._closing = True
        tasks = list(self._login_tasks.values())
        for pending in self._running.values():
            tasks.extend(pending.copy())
        for task in tasks:
            if task is not asyncio.current_task():
                task.cancel()
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        self._login_tasks.clear()
        self._attempt_urls.clear()
        self.store.recover_pending()
        self._cleanup_orphans()
