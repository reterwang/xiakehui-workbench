import asyncio
import json
from pathlib import Path

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa

from .config import DEFAULT_TOOLS


class DemoRunner:
    def __init__(self):
        self.identities: dict[Path, str] = {}
        self.calls: list[tuple[Path, tuple[str, ...]]] = []

    def prepare(self, private_dir: Path, expected_uid: str) -> None:
        self.identities[private_dir] = expected_uid

    async def login(self, private_dir: Path, on_url) -> None:
        await asyncio.sleep(0.03)

    async def run(self, private_dir: Path, command: tuple[str, ...]) -> dict:
        self.calls.append((private_dir, command))
        uid = self.identities.get(private_dir, "unknown-demo-user")
        if command == ("user", "+current", "--no-cache"):
            return {"ok": True, "data": {"profile": {"sso_uid": uid}}}
        if command[:2] == ("oa", "approval"):
            data = {"items": [{"title": f"Synthetic approval for {uid}", "status": "pending"}]}
        elif command[:2] == ("chat", "businesses"):
            data = {"businesses": [{"name": f"Synthetic business for {uid}"}]}
        elif command[:3] == ("chat", "remote", "skills"):
            data = {"skills": [{"name": f"Synthetic skill for {uid}", "description": "Metadata only"}]}
        elif command[:3] == ("chat", "remote", "list"):
            data = {"sessions": [{"id": f"synthetic-{uid}", "title": f"Synthetic session for {uid}"}]}
        elif command[:3] == ("chat", "remote", "messages"):
            data = {"messages": [{"role": "user", "content": f"Synthetic message for {uid}"}]}
        else:
            raise ValueError("Unsupported synthetic command")
        return {"ok": True, "data": data}


def init_demo(directory: Path) -> Path:
    directory = directory.resolve()
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    if any(directory.iterdir()):
        raise ValueError("Demo directory must be empty; existing keys are never overwritten")
    private_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    private_path = directory / "platform-private.pem"
    private_path.write_bytes(private_key.private_bytes(
        serialization.Encoding.PEM,
        serialization.PrivateFormat.PKCS8,
        serialization.NoEncryption(),
    ))
    private_path.chmod(0o600)
    (directory / "platform-public.pem").write_bytes(private_key.public_key().public_bytes(
        serialization.Encoding.PEM, serialization.PublicFormat.SubjectPublicKeyInfo,
    ))
    config = {
        "state_root": ".state",
        "execution_mode": "mock",
        "issuer": "weknora-backend",
        "audience": "zloop-adapter",
        "connector_id": "zloop",
        "public_key_files": {"demo-key": "platform-public.pem"},
        "identities": {"demo-alice": "synthetic-alice", "demo-bob": "synthetic-bob"},
        "workspaces": {"demo-workspace": {
            "enabled": True,
            "users": ["demo-alice", "demo-bob"],
            "tools": list(DEFAULT_TOOLS),
        }},
        "host": "127.0.0.1",
        "port": 8766,
        "allowed_hosts": ["127.0.0.1:*", "localhost:*"],
        "allowed_origins": [],
    }
    config_path = directory / "config.json"
    config_path.write_text(json.dumps(config, indent=2) + "\n", encoding="utf-8")
    return config_path
