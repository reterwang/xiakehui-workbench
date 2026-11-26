import hashlib
import json
import sqlite3
import tempfile
import time
import unittest
import uuid
from pathlib import Path

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from starlette.testclient import TestClient

from zloop_adapter.config import Config
from zloop_adapter.history import HISTORY_ROUTES, list_command, messages_command
from zloop_adapter.security import sign_request
from zloop_adapter.server import create_app
from zloop_adapter.service import AdapterService


UPSTREAM_ID = "synthetic-zloop-session"
STAMP = "2026-11-25T12:00:00Z"
FILTER = {"from": "2026-11-01T00:00:00Z", "to": "2026-11-26T00:00:00Z"}


class HistoryRunner:
    def __init__(self):
        self.calls = []

    async def history_list(self, worker, arguments):
        self.calls.append((worker, list_command(arguments)))
        return {"data": {"results": [{"id": UPSTREAM_ID, "type": "chat", "title": "Imported history",
                                      "updated_at": STAMP, "first_question": "not-a-list-field"}], "next_cursor": "next"}}

    async def history_messages(self, worker, upstream_id, arguments):
        self.calls.append((worker, messages_command(upstream_id, arguments["offset"])))
        return {"data": {"session_id": upstream_id, "next_offset": None, "messages": [
            {"role": "system", "content": "hidden-system"},
            {"role": "tool", "content": "hidden-tool"},
            {"role": "user", "content": "visible question", "created_at": STAMP},
            {"role": "assistant", "content": "visible answer", "created_at": STAMP, "reasoning": "hidden-reasoning"},
        ]}}


class HistoryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        cls.private = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                                        serialization.NoEncryption()).decode()
        cls.public = key.public_key().public_bytes(serialization.Encoding.PEM,
                                                   serialization.PublicFormat.SubjectPublicKeyInfo).decode()

    def setUp(self):
        directory = Path(self.enterContext(tempfile.TemporaryDirectory()))
        conn = sqlite3.connect(directory / "adapter.db")
        with conn:
            conn.execute("""CREATE TABLE handles (handle TEXT PRIMARY KEY, sub TEXT NOT NULL, workspace_id TEXT NOT NULL,
                binding_id TEXT NOT NULL, revision INTEGER NOT NULL, upstream_id TEXT NOT NULL, expires_at REAL NOT NULL)""")
        conn.close()
        self.runner = HistoryRunner()
        self.config = Config(state_root=directory, public_keys={"test": self.public}, identities={}, workspaces={},
                             allowed_hosts=("testserver",), verified_member_tools=("zloop_connection_status",),
                             execution_mode="live", executable=directory / "fixture", executable_sha256="0" * 64,
                             authorize_origins=("https://auth.example.test",))
        self.service = AdapterService(self.config, runner=self.runner)
        self.client = self.enterContext(TestClient(create_app(self.config, self.service)))

    def bind(self, user):
        uid = f"uid-{user}"
        _, attempt = self.service.store.begin_attempt(user, "1", uid)
        self.assertTrue(self.service.store.finish_attempt(attempt["attempt_id"], uid, "***"))
        return self.service.store.get_binding(user)

    def signed_post(self, name, data, *, user="alice", workspace="1", **overrides):
        path = f"/v1/history/{name}"
        body = json.dumps(data).encode()
        claims = {"iss": self.config.issuer, "aud": self.config.audience, "principal_type": "web_user",
                  "connector_id": self.config.connector_id, "sub": user, "workspace_id": workspace,
                  "operation": HISTORY_ROUTES[path], "workspace_member": True, "expected_sso_uid": f"uid-{user}",
                  "request_id": uuid.uuid4().hex, **overrides}
        token = sign_request(self.private, "test", claims, "POST", path, body)
        return self.client.post(path, content=body, headers={"Authorization": f"Bearer {token}"})

    def test_only_signed_personal_history_is_visible(self):
        self.assertEqual(self.client.post("/v1/history/list", json=FILTER).status_code, 401)
        self.assertEqual(self.signed_post("list", FILTER, operation="status").status_code, 403)
        self.assertEqual(self.signed_post("list", FILTER, workspace_member=None).status_code, 401)
        self.assertEqual(self.signed_post("list", FILTER).json()["error"]["code"], "AUTH_REQUIRED")
        self.assertEqual(self.runner.calls, [])

        alice = self.bind("alice")
        self.bind("bob")
        response = self.signed_post("list", {**FILTER, "keyword": "--space forbidden", "cursor": "opaque"})
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.headers["cache-control"], "no-store")
        self.assertNotIn(UPSTREAM_ID, response.text)
        self.assertNotIn("not-a-list-field", response.text)
        self.assertEqual(self.runner.calls[0][1][-3:], ("--cursor=opaque", "--", "--space forbidden"))
        item = response.json()["data"]["items"][0]
        self.assertEqual(item["origin"], hashlib.sha256(f"uid-alice\0{UPSTREAM_ID}".encode()).hexdigest())
        handle = item["handle"]
        self.assertIsNone(self.service.store.resolve_handle("alice", "1", alice["binding_id"], alice["revision"], handle))
        self.assertEqual(self.signed_post("resolve", {"handle": handle}).json()["data"]["title"], "Imported history")
        self.assertEqual(len(self.runner.calls), 1)

        for scope in ({"user": "bob"}, {"workspace": "2"}):
            self.assertEqual(self.signed_post("messages", {"handle": handle}, **scope).json()["error"]["code"],
                             "INVALID_HANDLE")
        self.assertEqual(self.signed_post("messages", {"handle": handle, "id": UPSTREAM_ID}).status_code, 400)
        self.assertEqual(len(self.runner.calls), 1)
        transcript = self.signed_post("messages", {"handle": handle, "offset": 0})
        self.assertEqual(transcript.status_code, 200)
        self.assertEqual(transcript.json()["data"]["messages"], [
            {"role": "user", "content": "visible question", "created_at": STAMP},
            {"role": "assistant", "content": "visible answer", "created_at": STAMP},
        ])
        self.assertEqual(self.runner.calls[0][0], self.runner.calls[1][0])
        self.assertEqual(self.runner.calls[1][1][0:4], ("chat", "remote", "messages", UPSTREAM_ID))

        with sqlite3.connect(self.config.state_root / "adapter.db") as connection:
            connection.execute("UPDATE handles SET expires_at=? WHERE handle=?", (time.time() - 1, handle))
        self.assertEqual(self.signed_post("resolve", {"handle": handle}).json()["error"]["code"], "INVALID_HANDLE")
        fresh = self.signed_post("list", FILTER).json()["data"]["items"][0]["handle"]
        self.bind("alice")
        self.assertEqual(self.signed_post("messages", {"handle": fresh}).json()["error"]["code"], "INVALID_HANDLE")
        self.assertEqual(len(self.runner.calls), 3)
