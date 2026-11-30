import asyncio
import hashlib
import json
import tempfile
import unittest
import uuid
from datetime import datetime, timezone
from pathlib import Path
from unittest.mock import patch

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from starlette.testclient import TestClient

from business import BUSINESS_CHAT_CALL_PREFIX, BUSINESS_CHAT_TIMEOUT, BUSINESS_READBACK_TIMEOUT, BusinessAdapter, PILOT_TOOL
from catalog import MAINTENANCE, argv, discover
from zloop_adapter import server
from zloop_adapter.config import Config
from zloop_adapter.security import sign_request


CLI = Path("/usr/local/bin/zloop")
LAUNCHER = Path("/opt/zloop-adapter/business-bin/zloop")
PENDING = "zloop_oa_approval_pending"
AGREE = "zloop_oa_approval_agree"
REMOTE = "zloop_chat_remote"
SESSION_KEY_PREFIX = "--agent-session-key="
USERS = ("alice", "bob")
BUSINESS_SESSION = "fixture-remote-session"
BUSINESS_QUESTION = "Fixture text"
BUSINESS_ANSWER = "| 指标 | 数量 |\n| --- | ---: |\n| Sample A | 6 |"
BUSINESS_FINISH = {"type": "stream.event", "event": {"type": "finish"}}


class FakeRunner:
    def __init__(self):
        self.calls = []
        self.timeouts = []
        self.business_id = "163"
        self.terminal = BUSINESS_FINISH
        self.timestamp = None
        self.history_total = 2

    async def invoke(self, worker, workspace, command, stdin, *, timeout=None):
        self.calls.append((worker, workspace, command, stdin))
        self.timeouts.append(timeout)
        if timeout == BUSINESS_CHAT_TIMEOUT:
            self.turn_stamp = self.timestamp or datetime.now(timezone.utc).isoformat()
            frames = [{"type": "session.bound", "business_id": self.business_id, "remote_session_id": BUSINESS_SESSION},
                      {"type": "stream.text.delta", "delta": "| 指标 | 数量 || --- | ---: |"}]
            if self.terminal is not None:
                frames.append(self.terminal)
            return "\n".join(json.dumps(frame) for frame in frames)
        if timeout == BUSINESS_READBACK_TIMEOUT:
            offset = int(command[-1])
            return {"session_id": BUSINESS_SESSION, "raw_total": self.history_total,
                    "next_offset": None if offset + 25 >= self.history_total else offset + 25,
                    "messages": [{"role": "user", "content": BUSINESS_QUESTION, "created_at": self.turn_stamp},
                                 {"role": "assistant", "content": BUSINESS_ANSWER, "created_at": self.turn_stamp}]}
        return {"session_id": "sample-session", "access_token": "synthetic-secret"}


class BusinessTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.commands = discover(CLI)
        key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        cls.private = key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                                        serialization.NoEncryption()).decode()
        cls.public = key.public_key().public_bytes(serialization.Encoding.PEM,
                                                   serialization.PublicFormat.SubjectPublicKeyInfo).decode()

    def setUp(self):
        temporary = self.enterContext(tempfile.TemporaryDirectory())
        self.working = Path(temporary)

    def config(self, **options):
        return Config(state_root=self.working, public_keys={"verify": self.public}, identities={}, workspaces={},
                      verified_member_tools=(PILOT_TOOL,), allowed_hosts=("testserver",), **options)

    def test_catalog_matches_pinned_cli(self):
        self.assertEqual(len(self.commands), 330)
        roots = {command.path[0] for command in self.commands.values()}
        self.assertEqual(len(roots), 24)
        self.assertFalse(roots & MAINTENANCE)
        self.assertIn("zloop_chat_remote", self.commands)
        self.assertIn("zloop_caps_search", self.commands)
        self.assertIn("zloop_loop_update", self.commands)
        self.assertTrue(self.commands[PENDING].tool().annotations.readOnlyHint)
        self.assertFalse(self.commands[AGREE].tool().annotations.readOnlyHint)
        self.assertTrue(self.commands["zloop_loop_cancel_run"].tool().annotations.destructiveHint)
        self.assertIn("page-size", self.commands[PENDING].flags)

    def test_command_arguments_and_workspace_paths(self):
        command = self.commands["zloop_api"]
        self.assertEqual(argv(command, {"positionals": ["GET", "/api/v1/skills"], "flags": {"dry-run": True}}, self.working),
                         ("api", "--dry-run=true", "--format=json", "--", "GET", "/api/v1/skills"))
        for arguments in (
            {"positionals": ["GET", "/cli-auth/sessions"]},
            {"positionals": ["GET", "//outside.invalid/path"]},
            {"positionals": ["GET", "/items"], "flags": {"data": "@../private.json"}},
            {"positionals": ["GET", "/items"], "flags": {"header": ["Authorization: sample"]}},
            {"positionals": ["GET", "/items"], "flags": {"profile": "other"}},
        ):
            with self.subTest(arguments=arguments), self.assertRaises(ValueError):
                argv(command, arguments, self.working)
        self.assertEqual(argv(self.commands[AGREE], {"flags": {"task-id": "--update"}}, self.working),
                         ("oa", "approval", "+agree", "--task-id=--update"))
        finish = self.commands["zloop_caps_skill_trial_finish"]
        self.assertIn('--from={"observations":[]}', argv(finish, {"flags": {"from": '{"observations":[]}'}}, self.working))
        self.assertIn("--from=-", argv(finish, {"flags": {"from": "-"}}, self.working))

    def signed_client(self):
        runner = FakeRunner()
        config = self.config(execution_mode="mock")
        service = BusinessAdapter(config, LAUNCHER, runner=runner, commands=self.commands)
        self.enterContext(patch.object(server, "TOOLS", [*server.TOOLS, *(cmd.tool() for cmd in self.commands.values())]))
        client = self.enterContext(TestClient(server.create_app(config, service)))

        def rpc(method, params=None, user="alice", workspace="1", **claims):
            message = {"jsonrpc": "2.0", "id": uuid.uuid4().hex, "method": method}
            if params is not None:
                message["params"] = params
            body = json.dumps(message).encode()
            token = sign_request(self.private, "verify", {
                "iss": config.issuer, "aud": config.audience, "principal_type": "web_user",
                "connector_id": config.connector_id, "sub": user, "workspace_id": workspace,
                "operation": "mcp_protocol", "request_id": uuid.uuid4().hex, **claims,
            }, "POST", "/mcp", body)
            return client.post("/mcp", content=body, headers={
                "Authorization": f"Bearer {token}", "Accept": "application/json, text/event-stream",
                "Content-Type": "application/json", "MCP-Protocol-Version": "2025-06-18",
            })

        def call(tool, arguments, user, binding, workspace="1", **overrides):
            claims = {"workspace_member": True, "operation": "mcp_tool", "session_id": f"session-{user}",
                      "tool_call_id": uuid.uuid4().hex, "tool": tool, **binding, **overrides}
            response = rpc("tools/call", {"name": tool, "arguments": arguments}, user, workspace, **claims)
            self.assertEqual(response.status_code, 200, response.text)
            return response.json()["result"]["structuredContent"]

        return runner, service, rpc, call

    def bind_users(self, service):
        bindings = {}
        for user in USERS:
            _, attempt = service.store.begin_attempt(user, "1", f"uid-{user}")
            self.assertTrue(service.store.finish_attempt(attempt["attempt_id"], f"uid-{user}", "***"))
            state = service.store.get_binding(user)
            bindings[user] = {"binding_id": state["binding_id"], "binding_revision": state["revision"]}
        return bindings

    def test_signed_mcp_catalog_calls_and_isolated_files(self):
        runner, service, rpc, call = self.signed_client()
        self.assertEqual(rpc("tools/list").status_code, 403)
        response = rpc("tools/list", workspace_member=True)
        self.assertEqual(response.status_code, 200, response.text)
        self.assertEqual({tool["name"] for tool in response.json()["result"]["tools"]}, {*self.commands, PILOT_TOOL})
        self.assertLess(len(response.content), 1 << 20)

        bindings = self.bind_users(service)
        result = call(PENDING, {"flags": {"page-size": 12}, "files": {"sample.txt": "aGVsbG8="},
                               "read_files": ["sample.txt"]}, "alice", bindings["alice"])
        self.assertFalse(result["is_error"], result)
        self.assertEqual(result["data"], {"result": {"session_id": "sample-session"}, "files": {"sample.txt": "aGVsbG8="}})
        for actor, workspace in (("bob", "1"), ("alice", "2")):
            result = call(PENDING, {"read_files": ["sample.txt"]}, actor, bindings[actor], workspace)
            self.assertFalse(result["is_error"], result)
            self.assertEqual(result["data"]["files"], {})
        self.assertNotEqual(runner.calls[0][0], runner.calls[1][0])
        self.assertNotEqual(runner.calls[0][1], runner.calls[2][1])

        response = call(AGREE, {"flags": {"dry-run": True, "task-id": "synthetic"}}, "alice", bindings["alice"])
        self.assertFalse(response["is_error"], response)
        self.assertIn("--dry-run=true", runner.calls[-1][2])
        self.assertEqual(call(PENDING, {}, "bob", bindings["alice"])["error"]["code"], "STALE_BINDING")
        self.assertEqual(call(PENDING, {}, "alice", {})["error"]["code"], "TOOL_FORBIDDEN")
        self.assertEqual(len(runner.calls), 4)

    def test_remote_chat_uses_the_signed_workbench_session(self):
        runner, service, rpc, call = self.signed_client()
        bindings = self.bind_users(service)
        message = {"flags": {"business-id": "7", "message": "Test query", "format": "json"}}

        def session_key(tool, arguments, *, user="alice", workspace="1", session_id="test-chat"):
            response = call(tool, arguments, user, bindings[user], workspace=workspace, session_id=session_id)
            self.assertFalse(response["is_error"], response)
            command = runner.calls[-1][2]
            keys = [item.removeprefix(SESSION_KEY_PREFIX) for item in command if item.startswith(SESSION_KEY_PREFIX)]
            self.assertEqual(len(keys), 1, command)
            self.assertRegex(keys[0], r"^codex:[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
            return keys[0]

        first = session_key(REMOTE, message)
        self.assertEqual(runner.calls[-1][2][:2], ("chat", "remote"))
        self.assertIn("--business-id=7", runner.calls[-1][2])
        self.assertEqual(session_key(REMOTE, message), first)
        for operation, arguments in (
            ("resume", {}), ("cancel", {}), ("artifacts", {}), ("model", {}),
            ("answer", {"flags": {"request-id": "question-id", "answer": ["choice=yes"]}}),
            ("question_status", {"flags": {"request-id": "question-id"}}),
        ):
            with self.subTest(operation=operation):
                self.assertEqual(session_key(f"zloop_chat_{operation}", arguments), first)
        for scope in ({"user": "bob"}, {"workspace": "2"}, {"session_id": "other-chat"}):
            with self.subTest(scope=scope):
                self.assertNotEqual(session_key(REMOTE, message, **scope), first)

        tools = rpc("tools/list", workspace_member=True).json()["result"]["tools"]
        remote = next(tool for tool in tools if tool["name"] == REMOTE)
        self.assertNotIn("agent-session-key", remote["inputSchema"]["properties"]["flags"]["properties"])
        previous_calls = len(runner.calls)
        overridden = {"flags": {**message["flags"], "agent-session-key": first}}
        self.assertEqual(call(REMOTE, overridden, "alice", bindings["alice"])["error"]["code"], "INVALID_ARGUMENTS")
        self.assertEqual(len(runner.calls), previous_calls)

        listed = call("zloop_chat_remote_list", {}, "alice", bindings["alice"])
        self.assertFalse(listed["is_error"], listed)
        self.assertFalse(any(item.startswith(SESSION_KEY_PREFIX) for item in runner.calls[-1][2]))

    def test_real_cli_launches_inside_isolated_workspace(self):
        config = self.config(execution_mode="live", executable=CLI,
                             executable_sha256=hashlib.sha256(CLI.read_bytes()).hexdigest(),
                             authorize_origins=("https://auth.synthetic.invalid",))
        adapter = BusinessAdapter(config, LAUNCHER, commands=self.commands)
        self.addCleanup(adapter._state_lock.close)
        worker = self.working / "worker"
        workspace = worker / "workspaces" / "one"
        workspace.mkdir(parents=True)
        result = asyncio.run(adapter.business.invoke(worker, workspace, ("version",), None))
        self.assertEqual(result["version"], "0.0.110")

    def test_selected_business_timeout_only_applies_to_signed_scoped_call(self):
        runner, service, _, call = self.signed_client()
        binding = self.bind_users(service)["alice"]
        arguments = {"flags": {"business-id": "163", "message": BUSINESS_QUESTION, "format": "jsonl"}}
        for call_id, mode in ((BUSINESS_CHAT_CALL_PREFIX + "fixture", None), ("ordinary", None),
                              (BUSINESS_CHAT_CALL_PREFIX + "fixture", "default")):
            flags = dict(arguments["flags"])
            if mode is not None:
                flags["mode"] = mode
            result = call(REMOTE, {"flags": flags}, "alice", binding, tool_call_id=call_id)
            self.assertFalse(result["is_error"], result)
            if call_id.startswith(BUSINESS_CHAT_CALL_PREFIX) and mode is None:
                self.assertEqual(result["data"], {"answer": BUSINESS_ANSWER})
        self.assertEqual(runner.timeouts, [BUSINESS_CHAT_TIMEOUT, BUSINESS_READBACK_TIMEOUT, None, None])
        self.assertIn("--business-id=163", runner.calls[0][2])
        self.assertIn(f"--message={BUSINESS_QUESTION}", runner.calls[0][2])
        self.assertFalse(any(token.startswith("--mode=") for token in runner.calls[0][2]))
        self.assertEqual(runner.calls[1][2][:4], ("chat", "remote", "messages", BUSINESS_SESSION))

    def test_selected_business_checks_the_current_turn_and_never_resends(self):
        runner, service, _, call = self.signed_client()
        binding = self.bind_users(service)["alice"]
        arguments = {"flags": {"business-id": "163", "message": BUSINESS_QUESTION, "format": "jsonl"}}
        tool_call_id = BUSINESS_CHAT_CALL_PREFIX + "fixture"
        for business_id, terminal, expected in (
            ("7", BUSINESS_FINISH, "REMOTE_ROUTE_MISMATCH"),
            ("163", None, "REMOTE_INCOMPLETE"),
            ("163", {"type": "stream.event", "event": {"type": "error"}}, "REMOTE_FAILED"),
            ("163", {"type": "stream.event", "event": {"type": "tool-input-available",
                                                       "data": {"toolName": "AskUserQuestion"}}}, "REMOTE_NEEDS_INPUT"),
        ):
            with self.subTest(expected=expected):
                runner.business_id, runner.terminal = business_id, terminal
                start = len(runner.calls)
                result = call(REMOTE, arguments, "alice", binding, tool_call_id=tool_call_id)
                self.assertEqual(result["error"]["code"], expected)
                self.assertEqual(runner.timeouts[start:], [BUSINESS_CHAT_TIMEOUT])

        runner.terminal = BUSINESS_FINISH
        runner.timestamp = "2020-01-01T00:00:00Z"
        start = len(runner.calls)
        result = call(REMOTE, arguments, "alice", binding, tool_call_id=tool_call_id)
        self.assertEqual(result["error"]["code"], "REMOTE_READBACK_UNAVAILABLE")
        self.assertEqual(runner.timeouts[start:], [BUSINESS_CHAT_TIMEOUT, BUSINESS_READBACK_TIMEOUT])

        runner.timestamp = None
        runner.history_total = 28
        start = len(runner.calls)
        result = call(REMOTE, arguments, "alice", binding, tool_call_id=tool_call_id)
        self.assertEqual(result["data"], {"answer": BUSINESS_ANSWER})
        self.assertEqual(runner.timeouts[start:], [BUSINESS_CHAT_TIMEOUT, BUSINESS_READBACK_TIMEOUT, BUSINESS_READBACK_TIMEOUT])
        self.assertEqual(runner.calls[-1][2][-1], "3")

    def test_real_cli_business_arguments_inside_isolated_workspace(self):
        config = self.config(execution_mode="live", executable=CLI,
                             executable_sha256=hashlib.sha256(CLI.read_bytes()).hexdigest(),
                             authorize_origins=("https://auth.synthetic.invalid",))
        adapter = BusinessAdapter(config, LAUNCHER, commands=self.commands)
        self.addCleanup(adapter._state_lock.close)
        worker = self.working / "worker"
        workspace = worker / "workspaces" / "one"
        checkout = workspace / "checkout"
        checkout.mkdir(parents=True)
        (checkout / "sample.txt").write_text("fixture source", encoding="utf-8")
        (workspace / "params.json").write_text('{"cursor":2}', encoding="utf-8")

        async def run_cases():
            api = self.commands["zloop_api"]
            command = argv(api, {"positionals": ["POST", "/api/v1/demo"],
                                 "flags": {"params": "@params.json", "data": "-", "dry-run": True}}, workspace)
            result = await adapter.business.invoke(worker, workspace, command, '{"message":"fixture"}')
            self.assertEqual(result["request"]["params"], {"cursor": 2})
            self.assertEqual(result["request"]["body"], {"message": "fixture"})

            command = argv(api, {"positionals": ["POST", "/api/v1/demo"],
                                 "flags": {"form": ["item=one,two", "file=@params.json;type=application/json"],
                                           "dry-run": True}}, workspace)
            result = await adapter.business.invoke(worker, workspace, command, None)
            parts = result["request"]["multipart_form"]
            self.assertEqual(parts[0]["value"], "one,two")
            self.assertEqual(parts[1]["file_name"], "params.json")

            command = argv(self.commands["zloop_loop_update"], {"positionals": ["job-fixture"],
                           "flags": {"enabled": False, "dry-run": True}}, workspace)
            result = await adapter.business.invoke(worker, workspace, command, None)
            self.assertEqual(result["request"]["body"], {"enabled": False, "job_public_id": "job-fixture"})

            command = argv(self.commands["zloop_caps_search_probe"], {"flags": {
                "type": "source.read-window", "repo": "checkout", "file": "sample.txt", "line": 1,
            }}, workspace)
            result = await adapter.business.invoke(worker, workspace, command, None)
            self.assertEqual(result["evidence"][0]["summary"], "fixture source")

        asyncio.run(run_cases())


if __name__ == "__main__":
    unittest.main()
