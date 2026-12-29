from __future__ import annotations

import asyncio
import hashlib
import hmac
import json
import math
import os
from pathlib import Path
import re
import signal
import stat
import subprocess
import tempfile
import time
from datetime import datetime, timezone
from typing import Any, Awaitable, Callable
from urllib.parse import urlsplit

from .commands import validate_command
from .history import list_command, messages_command, selection
from .skill_import import (
    fetch_command, has_reference, list_command as skill_list_command, package_archive,
    reference_detail_command, reference_list_command, reference_name, shared_list_command,
)


_ERROR_MESSAGES = {
    "AUTH_REQUIRED": "A personal zloop authorization is required.",
    "REAUTH_REQUIRED": "The personal zloop authorization must be renewed.",
    "SKILL_FORBIDDEN": "This skill is unavailable to the current Zloop account.",
    "FORBIDDEN": "The upstream service denied this operation.",
    "RATE_LIMITED": "The upstream service rate limit was reached.",
    "UPSTREAM_TIMEOUT": "The zloop command timed out.",
    "UPSTREAM_AUTH_FAILED": "Zloop could not verify this request's authorization. Check the connection and retry.",
    "UPSTREAM_SCHEMA_MISMATCH": "The CLI response did not match the supported contract.",
    "UPSTREAM_OUTPUT_TOO_LARGE": "The CLI response exceeded the configured size limit.",
    "CLI_FAILED": "The zloop command could not be completed.",
}


class RunnerError(Exception):
    def __init__(self, code: str, message: str | None = None) -> None:
        self.code = code
        self.message = message or _ERROR_MESSAGES.get(code, _ERROR_MESSAGES["CLI_FAILED"])
        super().__init__(self.message)


class _OutputBudget:
    def __init__(self, maximum: int) -> None:
        self.maximum = maximum
        self.used = 0

    def consume(self, chunk: bytes) -> None:
        self.used += len(chunk)
        if self.used > self.maximum:
            raise RunnerError("UPSTREAM_OUTPUT_TOO_LARGE")


def _unique_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for name, value in pairs:
        if name in result:
            raise ValueError("Duplicate JSON field.")
        result[name] = value
    return result


def _reject_constant(value: str) -> Any:
    raise ValueError("Nonfinite JSON numbers are unsupported.")


def _finite_float(value: str) -> float:
    number = float(value)
    if not math.isfinite(number):
        raise ValueError("Nonfinite JSON numbers are unsupported.")
    return number


def _strict_json(value: str) -> Any:
    return json.loads(
        value,
        object_pairs_hook=_unique_object,
        parse_constant=_reject_constant,
        parse_float=_finite_float,
    )


def _origin(url: str, *, origin_only: bool = False) -> str:
    if (
        type(url) is not str
        or not url
        or len(url) > 4096
        or "\\" in url
        or any(ord(character) <= 32 or ord(character) == 127 for character in url)
    ):
        raise ValueError("Invalid authorization URL.")
    try:
        parts = urlsplit(url)
        if (
            parts.scheme not in {"https", "http"}
            or not parts.hostname
            or parts.username is not None
            or parts.password is not None
            or parts.fragment
        ):
            raise ValueError("Invalid authorization origin.")
        if origin_only and (parts.path not in ("", "/") or parts.query):
            raise ValueError("An origin cannot include a path or query.")
        hostname = parts.hostname.encode("idna").decode("ascii").lower()
        if ":" in hostname:
            hostname = f"[{hostname}]"
        port = parts.port
    except (ValueError, UnicodeError) as error:
        raise ValueError("Invalid authorization URL.") from error
    default_port = 443 if parts.scheme == "https" else 80
    suffix = "" if port in (None, default_port) else f":{port}"
    return f"{parts.scheme}://{hostname}{suffix}"


def _error_code(envelope: Any) -> str:
    if type(envelope) is not dict or type(envelope.get("error")) is not dict:
        return "CLI_FAILED"
    detail = envelope["error"]
    status = detail.get("status_code")
    category = detail.get("type")
    marker = detail.get("error_code", detail.get("code"))
    if type(marker) is not str:
        marker = None
    if marker in {"SKILL_FORBIDDEN", "HUB_SKILL_NOT_FOUND"}:
        return "SKILL_FORBIDDEN"
    if status == 429 or category == "rate_limit_error":
        return "RATE_LIMITED"
    if status in (408, 504) or category == "timeout_error":
        return "UPSTREAM_TIMEOUT"
    if category == "network_error" or (type(status) is int and 500 <= status <= 599):
        return "CLI_FAILED"
    if marker in {"missing_auth", "not_authenticated", "auth_required"}:
        return "AUTH_REQUIRED"
    if marker in {
        "session_expired", "session_revoked", "reauth_required", "refresh_token_expired",
        "refresh_token_revoked", "invalid_refresh_token", "invalid_grant",
    }:
        return "REAUTH_REQUIRED"
    if status == 403 or category == "permission_error":
        return "FORBIDDEN"
    if status == 401 or category == "auth_error" or marker in {"token_expired", "invalid_token"}:
        return "UPSTREAM_AUTH_FAILED"
    return "CLI_FAILED"


class CliRunner:
    def __init__(
        self,
        executable: Path,
        expected_sha256: str,
        environment: str,
        state_root: Path,
        authorize_origins: tuple[str, ...],
        timeout: float = 30,
        login_timeout: float = 180,
        max_output_bytes: int = 262144,
        min_interval: float = 0.3,
        max_concurrency: int = 4,
    ) -> None:
        self.executable = Path(executable)
        self.state_root = Path(state_root)
        if (
            not self.executable.is_absolute()
            or self.executable.name.lower() not in {"zloop", "zloop.exe"}
            or not self.state_root.is_absolute()
            or type(expected_sha256) is not str
            or re.fullmatch(r"[a-fA-F0-9]{64}", expected_sha256) is None
            or environment not in {"production", "test", "development"}
        ):
            raise ValueError("A fixed zloop executable, digest, environment and state root are required.")
        for duration in (timeout, login_timeout, min_interval):
            if (
                type(duration) not in (int, float)
                or not math.isfinite(duration)
                or duration <= 0
            ):
                raise ValueError("Timeouts and intervals must be finite positive numbers.")
        if min_interval < 0.3:
            raise ValueError("The per-user command interval must be at least 300 milliseconds.")
        if type(max_output_bytes) is not int or max_output_bytes < 1:
            raise ValueError("The output limit must be a positive integer.")
        if type(max_concurrency) is not int or max_concurrency < 1:
            raise ValueError("The concurrency limit must be a positive integer.")
        if type(authorize_origins) is not tuple:
            raise ValueError("Authorization origins must be an explicit tuple.")
        self.authorize_origins = frozenset(
            _origin(origin, origin_only=True) for origin in authorize_origins
        )
        self.expected_sha256 = expected_sha256.lower()
        self.environment = environment
        self.timeout = float(timeout)
        self.login_timeout = float(login_timeout)
        self.max_output_bytes = max_output_bytes
        self.min_interval = float(min_interval)
        self._semaphore = asyncio.Semaphore(max_concurrency)
        self._locks: dict[Path, asyncio.Lock] = {}
        self._last_finished: dict[Path, float] = {}
        self._check_path_components(self.state_root)
        if not self.state_root.is_dir():
            raise ValueError("The state root must already exist as a private directory.")
        self._verify_executable()

    @staticmethod
    def _check_path_components(path: Path) -> None:
        for component in (*reversed(path.parents), path):
            try:
                metadata = component.lstat()
            except FileNotFoundError:
                continue
            if stat.S_ISLNK(metadata.st_mode) or component.is_junction():
                raise ValueError("Symbolic links and junctions are not supported for private state.")
            if not stat.S_ISDIR(metadata.st_mode):
                raise ValueError("Private state paths must contain only directories.")

    def _private_directory(self, private_dir: Path) -> Path:
        candidate = Path(private_dir)
        if not candidate.is_absolute():
            raise ValueError("A private directory must be absolute.")
        candidate = Path(os.path.abspath(candidate))
        try:
            relative = candidate.relative_to(self.state_root)
        except ValueError as error:
            raise ValueError("The private directory is outside the state root.") from error
        if not relative.parts:
            raise ValueError("The shared state root cannot be a user directory.")
        self._check_path_components(candidate)
        if not candidate.is_dir():
            raise ValueError("The private user directory does not exist.")
        return candidate

    def _verify_executable(self) -> None:
        try:
            if self.executable.is_symlink() or not self.executable.is_file():
                raise RunnerError("CLI_FAILED")
            digest = hashlib.sha256()
            with self.executable.open("rb") as binary:
                while chunk := binary.read(1024 * 1024):
                    digest.update(chunk)
            if not hmac.compare_digest(digest.hexdigest(), self.expected_sha256):
                raise RunnerError("CLI_FAILED")
        except OSError as error:
            raise RunnerError("CLI_FAILED") from error

    def session_expired(self, private_dir: Path, uid: str) -> bool:
        """Read the pinned CLI's local session metadata without invoking the CLI."""
        try:
            sessions = self._private_directory(private_dir) / "zloop" / "sessions"
            self._check_path_components(sessions)
            matching = []
            for path in sessions.glob("*.json"):
                if not re.fullmatch(r"[a-f0-9]{64}\.json", path.name):
                    continue
                info = path.lstat()
                if not stat.S_ISREG(info.st_mode) or info.st_size > 65536:
                    continue
                with path.open(encoding="utf-8") as source:
                    data = _strict_json(source.read(65537))
                if (isinstance(data, dict) and data.get("environment") == self.environment
                        and data.get("sso_uid") == uid):
                    matching.append(data)
            if len(matching) != 1:
                return False
            metadata = matching[0]
            access, refresh = (
                datetime.fromisoformat(metadata[key]) for key in ("access_expires_at", "refresh_expires_at")
            )
            if access.tzinfo is None or refresh.tzinfo is None:
                return False
            return max(access, refresh) <= datetime.now(timezone.utc)
        except (OSError, ValueError, TypeError, KeyError, RecursionError):
            # Missing or unfamiliar metadata cannot prove authorization expired.
            return False

    def _environment(self, private_dir: Path) -> dict[str, str]:
        paths = {
            "HOME": private_dir / "home",
            "USERPROFILE": private_dir / "home",
            "APPDATA": private_dir / "appdata" / "roaming",
            "LOCALAPPDATA": private_dir / "appdata" / "local",
            "XDG_CONFIG_HOME": private_dir / "config",
            "XDG_CACHE_HOME": private_dir / "cache",
            "XDG_DATA_HOME": private_dir / "data",
            "XDG_RUNTIME_DIR": private_dir / "run",
            "TMP": private_dir / "tmp",
            "TEMP": private_dir / "tmp",
            "TMPDIR": private_dir / "tmp",
            "ZLOOP_CONFIG_DIR": private_dir / "zloop",
        }
        for path in set(paths.values()):
            self._check_path_components(path)
            path.mkdir(mode=0o700, parents=True, exist_ok=True)
            self._check_path_components(path)
        environment = {name: str(path) for name, path in paths.items()}
        if os.name == "nt":
            for name in ("SYSTEMROOT", "WINDIR", "SYSTEMDRIVE"):
                if value := os.environ.get(name):
                    environment[name] = value
            system_root = Path(os.environ.get("SYSTEMROOT", r"C:\Windows"))
            environment["PATH"] = os.pathsep.join(
                (str(self.executable.parent), str(system_root / "System32"), str(system_root))
            )
        else:
            environment["PATH"] = "/usr/bin:/bin"
        environment.update(
            {"ZLOOP_ENV": self.environment, "NO_COLOR": "1", "ZLOOP_NO_COLOR": "1",
             "LANG": "C.UTF-8", "LC_ALL": "C.UTF-8"}
        )
        return environment

    async def run(self, private_dir: Path, command: tuple[str, ...]) -> dict[str, Any]:
        validate_command(command)
        return await self._run_json(private_dir, command)

    async def history_list(self, private_dir: Path, arguments: dict) -> dict:
        return await self._run_json(private_dir, list_command(arguments))

    async def history_messages(self, private_dir: Path, upstream_id: str, arguments: dict) -> dict:
        _, offset = selection(arguments, read=True)
        return await self._run_json(private_dir, messages_command(upstream_id, offset))

    async def skill_list(self, private_dir: Path, arguments: dict) -> dict:
        return await self._run_json(private_dir, skill_list_command(arguments))

    async def skill_shared(self, private_dir: Path, page: int) -> dict:
        return await self._run_json(private_dir, shared_list_command(page))

    async def require_skill_reference(self, private_dir: Path, public_id: str) -> None:
        details = await self._run_json(private_dir, reference_detail_command(public_id))
        name = reference_name(details["data"], public_id)
        if not name:
            raise RunnerError("SKILL_FORBIDDEN")
        visible = await self._run_json(private_dir, reference_list_command(name))
        if not has_reference(visible["data"], public_id):
            raise RunnerError("SKILL_FORBIDDEN")

    async def skill_archive(self, private_dir: Path, public_id: str, version_id: str) -> bytes:
        directory = self._private_directory(private_dir)
        workspaces = directory / "workspaces"
        self._check_path_components(workspaces)
        workspaces.mkdir(mode=0o700, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="skill-import-", dir=workspaces) as staging:
            workspace = Path(staging)
            output = workspace / "package"
            command = fetch_command(public_id, version_id, output)
            await self._fetch_skill(directory, workspace, command)
            try:
                return package_archive(output)
            except (OSError, ValueError) as error:
                raise RunnerError("SKILL_BUNDLE_INVALID") from error

    async def _fetch_skill(self, directory: Path, workspace: Path, command: tuple[str, ...]) -> None:
        stdout, returncode = await self._run_locked(directory, command, self.timeout)
        if returncode:
            try:
                reply = _strict_json(stdout.decode("utf-8-sig"))
            except (UnicodeError, ValueError, RecursionError):
                reply = None
            raise RunnerError(_error_code(reply))

    async def _run_json(self, private_dir: Path, command: tuple[str, ...]) -> dict[str, Any]:
        stdout, returncode = await self._run_locked(private_dir, command, self.timeout)
        try:
            envelope = _strict_json(stdout.decode("utf-8-sig"))
        except (UnicodeError, ValueError, RecursionError) as error:
            code = "CLI_FAILED" if returncode else "UPSTREAM_SCHEMA_MISMATCH"
            raise RunnerError(code) from error
        if type(envelope) is not dict or type(envelope.get("ok")) is not bool:
            raise RunnerError("UPSTREAM_SCHEMA_MISMATCH")
        if not envelope["ok"]:
            raise RunnerError(_error_code(envelope))
        if returncode:
            raise RunnerError("CLI_FAILED")
        if "data" not in envelope:
            raise RunnerError("UPSTREAM_SCHEMA_MISMATCH")
        return envelope

    async def login(
        self,
        private_dir: Path,
        on_url: Callable[[str], Awaitable[None]],
    ) -> None:
        seen_url: str | None = None
        json_lines: list[str] = []
        json_size = 0

        async def accept_line(line: bytes) -> None:
            nonlocal seen_url, json_size
            try:
                text = line.decode("utf-8").strip()
            except UnicodeError:
                return
            candidate: Any = None
            if json_lines or text == "{":
                json_size += len(line)
                if json_size > 16_384:
                    raise RunnerError("UPSTREAM_SCHEMA_MISMATCH")
                json_lines.append(text)
                if line.rstrip() != b"}":
                    return
                text = "\n".join(json_lines)
                json_lines.clear()
                json_size = 0
            try:
                event = _strict_json(text)
            except (ValueError, RecursionError) as error:
                if text.startswith(("{", "[")):
                    raise RunnerError("UPSTREAM_SCHEMA_MISMATCH") from error
                match = re.fullmatch(r"authorize_url:\s*(\S+)", text)
                if match:
                    candidate = match.group(1)
            else:
                if type(event) is dict:
                    candidate = event.get("authorize_url")
                    if candidate is None and event.get("ok") is True and type(event.get("data")) is dict:
                        candidate = event["data"].get("authorize_url")
            if candidate is None:
                return
            try:
                if _origin(candidate) not in self.authorize_origins:
                    raise ValueError("The authorization origin is not allowed.")
            except ValueError as error:
                raise RunnerError("UPSTREAM_SCHEMA_MISMATCH") from error
            if seen_url is not None:
                if candidate != seen_url:
                    raise RunnerError("UPSTREAM_SCHEMA_MISMATCH")
                return
            seen_url = candidate
            await on_url(candidate)

        stdout, returncode = await self._run_locked(
            private_dir,
            ("auth", "login", "--device-name", "weknora-zloop-adapter"),
            self.login_timeout,
            accept_line,
        )
        if returncode:
            try:
                envelope = _strict_json(stdout.decode("utf-8-sig"))
            except (UnicodeError, ValueError, RecursionError):
                envelope = None
            raise RunnerError(_error_code(envelope))
        if seen_url is None or json_lines:
            raise RunnerError("UPSTREAM_SCHEMA_MISMATCH")

    async def _run_locked(
        self,
        private_dir: Path,
        command: tuple[str, ...],
        timeout: float,
        on_stderr_line: Callable[[bytes], Awaitable[None]] | None = None,
    ) -> tuple[bytes, int]:
        directory = self._private_directory(private_dir)
        lock = self._locks.setdefault(directory, asyncio.Lock())
        async with lock:
            delay = self._last_finished.get(directory, 0) + self.min_interval - time.monotonic()
            if delay > 0:
                await asyncio.sleep(delay)
            async with self._semaphore:
                try:
                    directory = self._private_directory(directory)
                    self._verify_executable()
                    environment = self._environment(directory)
                    return await self._execute(
                        directory, environment, command, timeout, on_stderr_line
                    )
                finally:
                    self._last_finished[directory] = time.monotonic()

    async def _execute(
        self,
        directory: Path,
        environment: dict[str, str],
        command: tuple[str, ...],
        timeout: float,
        on_stderr_line: Callable[[bytes], Awaitable[None]] | None,
    ) -> tuple[bytes, int]:
        options: dict[str, Any] = {
            "cwd": str(directory),
            "env": environment,
            "stdin": asyncio.subprocess.DEVNULL,
            "stdout": asyncio.subprocess.PIPE,
            "stderr": asyncio.subprocess.PIPE,
            "limit": min(max(self.max_output_bytes, 1024), 65536),
        }
        if os.name == "nt":
            options["creationflags"] = subprocess.CREATE_NO_WINDOW
        else:
            options["start_new_session"] = True
        try:
            process = await asyncio.create_subprocess_exec(
                str(self.executable), "--env", self.environment, *command, **options
            )
        except OSError as error:
            raise RunnerError("CLI_FAILED") from error
        budget = _OutputBudget(self.max_output_bytes)
        stdout_task = asyncio.create_task(self._read_stdout(process.stdout, budget))
        stderr_task = asyncio.create_task(
            self._read_stderr(process.stderr, budget, on_stderr_line)
        )
        wait_task = asyncio.create_task(process.wait())
        tasks = (stdout_task, stderr_task, wait_task)
        try:
            async with asyncio.timeout(timeout):
                stdout, _, returncode = await asyncio.gather(*tasks)
        except TimeoutError as error:
            await self._kill_and_drain(process, tasks)
            raise RunnerError("UPSTREAM_TIMEOUT") from error
        except BaseException:
            await self._kill_and_drain(process, tasks)
            raise
        return stdout, returncode

    @staticmethod
    async def _read_stdout(
        stream: asyncio.StreamReader | None, budget: _OutputBudget
    ) -> bytes:
        if stream is None:
            raise RunnerError("CLI_FAILED")
        chunks: list[bytes] = []
        while chunk := await stream.read(4096):
            budget.consume(chunk)
            chunks.append(chunk)
        return b"".join(chunks)

    @staticmethod
    async def _read_stderr(
        stream: asyncio.StreamReader | None,
        budget: _OutputBudget,
        on_line: Callable[[bytes], Awaitable[None]] | None,
    ) -> None:
        if stream is None:
            raise RunnerError("CLI_FAILED")
        pending = b""
        while chunk := await stream.read(4096):
            budget.consume(chunk)
            if on_line is not None:
                pending += chunk
                while b"\n" in pending:
                    line, pending = pending.split(b"\n", 1)
                    await on_line(line)
        if pending and on_line is not None:
            await on_line(pending)

    @staticmethod
    async def _kill_and_drain(
        process: asyncio.subprocess.Process, tasks: tuple[asyncio.Task[Any], ...]
    ) -> None:
        if process.returncode is None:
            try:
                if os.name == "nt":
                    process.kill()
                else:
                    os.killpg(process.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)

        async def discard(stream: asyncio.StreamReader | None) -> None:
            if stream is not None:
                while await stream.read(4096):
                    pass

        async with asyncio.timeout(5):
            await asyncio.gather(discard(process.stdout), discard(process.stderr), process.wait())
