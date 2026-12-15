import base64
import hashlib
import json
import sqlite3
import tempfile
import time
import unittest
import uuid
import zipfile
from io import BytesIO
from pathlib import Path

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from starlette.testclient import TestClient

from zloop_adapter.config import Config
from zloop_adapter.security import sign_request
from zloop_adapter.server import create_app
from zloop_adapter.service import AdapterService
from zloop_adapter.skill_import import SKILL_ROUTES, fetch_command, list_command, package_archive


PUBLIC_ID = "15b83e19-e1bb-430a-8675-ba4a331f05b0"
VERSION_ID = "1" * 32


class SkillRunner:
    def __init__(self):
        self.calls = []

    async def skill_list(self, worker, arguments):
        self.calls.append((worker, list_command(arguments)))
        return {"data": {"code": 0, "data": {"page": arguments["page"], "page_size": 10, "total": 11,
                "items": [{"public_id": PUBLIC_ID, "current_version_id": VERSION_ID, "current_version_number": 3,
                           "name": "report-check", "description": "Check a report", "status": "active",
                           "owner_id": "private-metadata"}, {"status": "draft"}]}}}

    async def skill_archive(self, worker, public_id, version_id):
        self.calls.append((worker, fetch_command(public_id, version_id, worker / "test-output")))
        with tempfile.TemporaryDirectory() as staging:
            root = Path(staging)
            (root / "SKILL.md").write_text("Fixture instructions", encoding="utf-8")
            (root / "references").mkdir()
            (root / "references" / "report.md").write_bytes(b"report")
            return package_archive(root)


class SkillImportTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        cls.private = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                                        serialization.NoEncryption()).decode()
        cls.public = key.public_key().public_bytes(serialization.Encoding.PEM,
                                                   serialization.PublicFormat.SubjectPublicKeyInfo).decode()

    def setUp(self):
        directory = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.runner = SkillRunner()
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

    def post(self, route, data, *, resource="skills", user="alice", workspace="1", **overrides):
        path = f"/v1/{resource}/{route}"
        body = json.dumps(data).encode()
        claims = {"iss": self.config.issuer, "aud": self.config.audience, "principal_type": "web_user",
                  "connector_id": self.config.connector_id, "sub": user, "workspace_id": workspace,
                  "operation": SKILL_ROUTES.get(path, f"history_{route}"), "workspace_member": True,
                  "expected_sso_uid": f"uid-{user}", "request_id": uuid.uuid4().hex, **overrides}
        token = sign_request(self.private, "test", claims, "POST", path, body)
        return self.client.post(path, content=body, headers={"Authorization": f"Bearer {token}"})

    def test_personal_selection_pins_version_and_never_accepts_external_identifiers(self):
        self.assertEqual(self.client.post("/v1/skills/list", json={"page": 1}).status_code, 401)
        self.assertEqual(self.post("list", {"page": 1}, operation="history_list").status_code, 403)
        self.assertEqual(self.post("list", {"page": 1}).json()["error"]["code"], "AUTH_REQUIRED")
        self.assertEqual(self.runner.calls, [])
        binding = self.bind("alice")
        self.bind("bob")
        self.assertEqual(self.post("list", {"page": 1, "scope": "visible"}).status_code, 400)
        reply = self.post("list", {"page": 1, "keyword": "--scope visible"})
        self.assertEqual(reply.status_code, 200)
        self.assertEqual(reply.headers["cache-control"], "no-store")
        self.assertNotIn(PUBLIC_ID, reply.text)
        self.assertNotIn(VERSION_ID, reply.text)
        self.assertNotIn("private-metadata", reply.text)
        data = reply.json()["data"]
        self.assertEqual(data["next_page"], 2)
        self.assertEqual(len(data["items"]), 1)
        item = data["items"][0]
        self.assertEqual(item["origin"], hashlib.sha256(f"skill-forge\0uid-alice\0{PUBLIC_ID}".encode()).hexdigest())
        self.assertEqual(item["version"], 3)
        self.assertEqual(item["description"], "Check a report")
        handle = item["handle"]
        scope = ("alice", "1", binding["binding_id"], binding["revision"])
        self.assertIsNone(self.service.store.resolve_handle(*scope, handle))
        self.assertEqual(self.post("resolve", {"handle": handle}, resource="history").json()["error"]["code"],
                         "INVALID_HANDLE")
        self.assertEqual(self.post("resolve", {"handle": handle}).json()["data"]["name"], "report-check")
        query = self.runner.calls[0][1]
        self.assertEqual(query[:4], ("api", "GET", "/gw/skill-forge/skills/mine", "--params"))
        self.assertEqual(json.loads(query[4])["keyword"], "--scope visible")
        for scope_override in ({"user": "bob"}, {"workspace": "2"}):
            self.assertEqual(self.post("archive", {"handle": handle}, **scope_override).json()["error"]["code"],
                             "INVALID_HANDLE")
        self.assertEqual(self.post("archive", {"handle": handle, "version_id": VERSION_ID}).status_code, 400)
        self.assertEqual(len(self.runner.calls), 1)

        saved = self.post("archive", {"handle": handle})
        self.assertEqual(saved.status_code, 200)
        archive = base64.b64decode(saved.json()["data"]["archive"], validate=True)
        with zipfile.ZipFile(BytesIO(archive)) as package:
            self.assertEqual(set(package.namelist()), {"SKILL.md", "references/report.md"})
            self.assertEqual(package.read("references/report.md"), b"report")
        self.assertEqual(self.runner.calls[1][0], self.runner.calls[0][0])
        self.assertEqual(self.runner.calls[1][1][:5], ("skill-forge", "fetch", PUBLIC_ID, "--version-id", VERSION_ID))

        with sqlite3.connect(self.config.state_root / "adapter.db") as connection:
            connection.execute("UPDATE handles SET expires_at=? WHERE handle=?", (time.time() - 1, handle))
        self.assertEqual(self.post("archive", {"handle": handle}).json()["error"]["code"], "INVALID_HANDLE")
        fresh = self.post("list", {"page": 1}).json()["data"]["items"][0]["handle"]
        self.bind("alice")
        self.assertEqual(self.post("archive", {"handle": fresh}).json()["error"]["code"], "INVALID_HANDLE")

    def test_archive_bounds_uncompressed_size_and_file_count(self):
        root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        manifest_size = (root / "SKILL.md").write_bytes(b"Fixture instructions")
        asset = root / "asset.bin"
        with asset.open("wb") as stream:
            stream.truncate((32 << 20) - manifest_size)
        with zipfile.ZipFile(BytesIO(package_archive(root))) as archive:
            self.assertEqual(sum(info.file_size for info in archive.infolist()), 32 << 20)
        with asset.open("ab") as stream:
            stream.write(b"x")
        with self.assertRaisesRegex(ValueError, "exceeds the import limits"):
            package_archive(root)

        asset.unlink()
        for index in range(1023):
            (root / f"file-{index}").touch()
        with zipfile.ZipFile(BytesIO(package_archive(root))) as archive:
            self.assertEqual(len(archive.infolist()), 1024)
        asset.touch()
        with self.assertRaisesRegex(ValueError, "exceeds the import limits"):
            package_archive(root)

    def test_archive_rejects_secrets_links_and_missing_skill_file(self):
        root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        with self.assertRaises(ValueError):
            package_archive(root)
        (root / "SKILL.md").write_text("Fixture", encoding="utf-8")
        (root / ".env").write_text("fixture only", encoding="utf-8")
        with self.assertRaises(ValueError):
            package_archive(root)
        (root / ".env").unlink()
        (root / "alias.md").symlink_to(root / "SKILL.md")
        with self.assertRaises(ValueError):
            package_archive(root)
