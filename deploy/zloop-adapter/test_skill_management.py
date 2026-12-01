import base64
import tempfile
import unittest
from pathlib import Path

from business import check_skill_package, skill_forge_error, work_files
from catalog import Command, argv


class SkillManagementTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.workspace = Path(self.temp.name)
        self.command = Command(("skill-forge", "package-check"), "Check", "zloop skill-forge package-check <package-dir>", {})

    def test_separate_calls_keep_complete_package_and_require_relative_paths(self):
        contents = {"SKILL.md": b"instructions", "skill.manifest.json": b"{}",
                    "references/guide.md": b"reference", "scripts/run.py": b"print('sample')"}
        arguments = {"positionals": ["skill_v5"], "files": {
            "skill_v5/" + name: base64.b64encode(body).decode() for name, body in contents.items()}}
        staged, _, _ = work_files(arguments, self.workspace, 65536)
        for path, body in staged:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
        # A later command sees the same files without resending any bytes.
        later = {"positionals": ["skill_v5"]}
        check_skill_package(self.command, later, self.workspace)
        self.assertEqual(argv(self.command, later, self.workspace)[-1], str(self.workspace / "skill_v5"))
        for name, body in contents.items():
            self.assertEqual((self.workspace / "skill_v5" / name).read_bytes(), body)
        (self.workspace / "SKILL.md").write_text("instructions")
        (self.workspace / "skill.manifest.json").write_text("{}")
        check_skill_package(self.command, {"positionals": ["."]}, self.workspace)
        with self.assertRaises(ValueError):
            argv(self.command, {"positionals": ["/workspace/v5"]}, self.workspace)

    def test_missing_package_files_have_actionable_errors(self):
        with self.assertRaisesRegex(ValueError, "目录不存在"):
            check_skill_package(self.command, {"positionals": ["missing"]}, self.workspace)
        directory = self.workspace / "partial"
        directory.mkdir()
        (directory / "SKILL.md").write_text("instructions")
        with self.assertRaisesRegex(ValueError, "skill.manifest.json"):
            check_skill_package(self.command, {"positionals": ["partial"]}, self.workspace)

    def test_cli_hint_is_bounded_and_credentials_are_redacted(self):
        error = skill_forge_error({"error": {"message": "missing manifest; token=sample-secret Bearer example-token"}})
        self.assertEqual(error.code, "SKILL_FORGE_FAILED")
        self.assertIn("missing manifest", error.message)
        self.assertNotIn("sample-secret", error.message)
        self.assertNotIn("example-token", error.message)
        self.assertLessEqual(len(skill_forge_error({"error": {"message": "x" * 3000}}).message), 1500)
