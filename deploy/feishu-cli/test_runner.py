"""隔离执行器的身份、确认与文件边界回归，不调用真实飞书。"""
import base64
import os
from pathlib import Path
import tempfile
import unittest
import runner


class RunnerTests(unittest.TestCase):
    def test_identity_and_confirmation_cannot_be_supplied_by_model(self):
        for key in ("as", "yes", "profile", "format", "jq"):
            with self.assertRaises(ValueError):
                runner.argv_for({"command": ["docs", "+fetch"], "arguments": {key: "bot"}})
        argv = runner.argv_for({"command": ["drive", "+delete"], "risk": "high-risk-write", "confirmed": True})
        self.assertEqual(argv[-3:], ["--as", "user", "--yes"])
        self.assertNotIn("--yes", runner.argv_for({"command": ["docs", "+update"], "risk": "write", "confirmed": True}))

    def test_management_and_auth_endpoints_are_not_business_commands(self):
        for command in (["auth", "status"], ["config", "init"], ["whoami"], ["docs", "--as", "bot"],
                        ["api", "POST", "/open-apis/auth/v3/tenant_access_token/internal"]):
            with self.assertRaises(ValueError):
                runner.command_path(command)

    def test_upload_download_and_symlink_isolation(self):
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as outside:
            with runner.open_file(root, "images/example.bin", write=True) as output:
                output.write(bytes([0, 1, 255]))
            result = runner.execute({"mode": "download", "path": "images/example.bin"}, root)
            self.assertEqual(base64.b64decode(result["file"]), bytes([0, 1, 255]))
            Path(outside, "private.txt").write_text("private")
            os.symlink(outside, Path(root, "other-user"))
            for name in ("../private.txt", "/etc/passwd", ".config/token", "other-user/private.txt"):
                with self.assertRaises((ValueError, OSError)):
                    runner.open_file(root, name)
            self.assertEqual([f["path"] for f in runner.workspace_files(root)], ["images/example.bin"])


if __name__ == "__main__":
    unittest.main()
