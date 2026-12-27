import io
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import arch_evolve


class ArchEvolveTests(unittest.TestCase):
    def test_baseline_rejects_dirty_worktree(self):
        with patch.object(arch_evolve, "git", return_value=" M changed.go"):
            with self.assertRaisesRegex(RuntimeError, "工作区不干净"):
                arch_evolve.current_baseline()

    def test_baseline_requires_arch_branch(self):
        def fake_git(*args):
            if args == ("status", "--porcelain"):
                return ""
            if args == ("branch", "--show-current"):
                return "main"
            raise AssertionError(args)

        with patch.object(arch_evolve, "git", side_effect=fake_git):
            with self.assertRaisesRegex(RuntimeError, r"arch/\*"):
                arch_evolve.current_baseline()

    def test_baseline_records_commit_and_source_counts(self):
        def fake_git(*args):
            if args == ("status", "--porcelain"):
                return ""
            if args == ("branch", "--show-current"):
                return "arch/example"
            if args == ("rev-parse", "refs/remotes/origin/main"):
                return "b" * 40
            if args == ("merge-base", "HEAD", "b" * 40):
                return "b" * 40
            if args == ("rev-parse", "HEAD"):
                return "a" * 40
            raise AssertionError(args)

        expected_counts = {"go_files": 2, "go_lines": 20, "ts_files": 1, "ts_lines": 5}
        with (
            patch.object(arch_evolve, "git", side_effect=fake_git),
            patch.object(arch_evolve, "source_counts", return_value=expected_counts),
        ):
            baseline = arch_evolve.current_baseline()
        self.assertEqual(baseline["commit"], "a" * 40)
        self.assertEqual(baseline["source_counts"], expected_counts)
        self.assertIn("go_test", baseline["checks"])

    def test_write_json_replaces_file(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            path = Path(temp_dir) / "state.json"
            arch_evolve.write_json(path, {"status": "running"})
            self.assertEqual(path.read_text(encoding="utf-8"), '{\n  "status": "running"\n}\n')

    def test_run_requires_interactive_terminal(self):
        with (
            patch.object(arch_evolve.sys, "stdin", io.StringIO("")),
            patch.object(arch_evolve.sys, "stdout", io.StringIO()),
        ):
            self.assertEqual(arch_evolve.command_run(), 2)


if __name__ == "__main__":
    unittest.main()
