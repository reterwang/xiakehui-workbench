import json
import os
from dataclasses import dataclass
from pathlib import Path
from urllib.parse import urlsplit


DEFAULT_TOOLS = (
    "zloop_connection_status",
    "zloop_list_my_pending_approvals",
    "zloop_list_my_businesses",
    "zloop_list_my_skills",
    "zloop_list_my_sessions",
    "zloop_read_my_session",
)


@dataclass(frozen=True)
class WorkspacePolicy:
    enabled: bool
    users: frozenset[str]
    tools: frozenset[str]


@dataclass(frozen=True)
class Config:
    state_root: Path
    public_keys: dict[str, str]
    identities: dict[str, str]
    workspaces: dict[str, WorkspacePolicy]
    issuer: str = "weknora-backend"
    audience: str = "zloop-adapter"
    connector_id: str = "zloop"
    execution_mode: str = "disabled"
    executable: Path | None = None
    executable_sha256: str = ""
    environment: str = "production"
    authorize_origins: tuple[str, ...] = ()
    host: str = "127.0.0.1"
    port: int = 8766
    allowed_hosts: tuple[str, ...] = ("127.0.0.1:*", "localhost:*")
    allowed_origins: tuple[str, ...] = ()
    verified_member_tools: tuple[str, ...] = ()
    cli_timeout: float = 30
    login_timeout: float = 180
    max_output_bytes: int = 262144
    max_body_bytes: int = 65536
    max_concurrency: int = 4
    max_pending_bindings: int = 8
    handle_ttl: int = 600
    public_connection_path: str = "/platform/toolbox/zloop"

    def __post_init__(self):
        if self.execution_mode not in {"disabled", "mock", "live"}:
            raise ValueError("execution_mode must be disabled, mock or live")
        if not self.public_keys or not self.allowed_hosts:
            raise ValueError("trusted public keys and allowed_hosts are required")
        if not self.state_root.is_absolute():
            raise ValueError("state_root must be absolute")
        if not self.public_connection_path.startswith("/") or self.public_connection_path.startswith("//"):
            raise ValueError("public_connection_path must be a local absolute path")
        if self.execution_mode == "live":
            if self.executable is None or not self.executable.is_absolute():
                raise ValueError("live mode requires an absolute CLI executable")
            if len(self.executable_sha256) != 64 or any(
                character not in "0123456789abcdefABCDEF" for character in self.executable_sha256
            ):
                raise ValueError("live mode requires the pinned CLI SHA256")
            if not self.authorize_origins:
                raise ValueError("live mode requires official authorization origins")
        for origin in (*self.authorize_origins, *self.allowed_origins):
            parsed = urlsplit(origin)
            if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.password:
                raise ValueError("origins must be exact HTTPS origins")
            if parsed.path or parsed.query or parsed.fragment:
                raise ValueError("origins must not include paths, queries or fragments")
        for policy in self.workspaces.values():
            if not policy.tools.issubset(DEFAULT_TOOLS):
                raise ValueError("unknown workspace tool")
        if self.verified_member_tools and (
            self.identities or self.workspaces or not set(self.verified_member_tools).issubset(DEFAULT_TOOLS)
        ):
            raise ValueError("verified workspace members require a separate tool policy")
        if not all(isinstance(value, str) and value.strip() for value in self.identities.values()):
            raise ValueError("identity mappings must contain nonempty trusted UIDs")
        if not 1 <= self.port <= 65535 or not 1 <= self.max_concurrency <= 32:
            raise ValueError("invalid port or concurrency")
        if not 1 <= self.max_pending_bindings <= 64 or not 10 <= self.login_timeout <= 600:
            raise ValueError("invalid authorization limits")
        if not 1 <= self.cli_timeout <= 120 or not 1024 <= self.max_output_bytes <= 1048576:
            raise ValueError("invalid execution limits")


def load_config(path: Path, overrides: dict | None = None) -> Config:
    config_path = path.resolve(strict=True)
    values = json.loads(config_path.read_text(encoding="utf-8"))
    values.update({name: value for name, value in (overrides or {}).items() if value is not None})
    parent = config_path.parent
    values["state_root"] = Path(os.path.abspath(parent / values.get("state_root", ".state")))
    if values.get("executable"):
        values["executable"] = Path(os.path.abspath(parent / values["executable"]))
    values["public_keys"] = {
        kid: (parent / key_path).resolve(strict=True).read_text(encoding="utf-8")
        for kid, key_path in values.pop("public_key_files").items()
    }
    values["workspaces"] = {
        workspace_id: WorkspacePolicy(
            enabled=policy.get("enabled") is True,
            users=frozenset(policy.get("users", [])),
            tools=frozenset(policy.get("tools", [])),
        )
        for workspace_id, policy in values.get("workspaces", {}).items()
    }
    for name in ("allowed_hosts", "allowed_origins", "authorize_origins", "verified_member_tools"):
        if name in values:
            values[name] = tuple(values[name])
    return Config(**values)
