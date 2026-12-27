import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import arch_evolve


class ArchEvolveTests(unittest.TestCase):
    def test_baseline_fetches_latest_main_and_records_source_branch(self):
        def fake_git(*args):
            if args == ("branch", "--show-current"):
                return "main"
            if args == ("rev-parse", "refs/remotes/origin/main"):
                return "b" * 40
            raise AssertionError(args)

        with (
            patch.object(arch_evolve, "git", side_effect=fake_git),
            patch.object(arch_evolve.subprocess, "run", return_value=type("P", (), {"returncode": 0, "stderr": ""})()),
        ):
            baseline = arch_evolve.current_baseline()
        self.assertEqual(baseline["commit"], "b" * 40)
        self.assertEqual(baseline["source_branch"], "main")
        self.assertEqual(baseline["source_counts"], {})
        self.assertIn("go_test", baseline["checks"])

    def test_write_json_replaces_file(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            path = Path(temp_dir) / "state.json"
            arch_evolve.write_json(path, {"status": "running"})
            self.assertEqual(path.read_text(encoding="utf-8"), '{\n  "status": "running"\n}\n')

    def test_changed_paths_excludes_local_state(self):
        with patch.object(
            arch_evolve, "git", return_value=" M src/main.go\n?? .shiphelm-arch/state/run.json"
        ):
            self.assertEqual(arch_evolve.changed_paths(Path("/tmp/worktree")), ["src/main.go"])


if __name__ == "__main__":
    unittest.main()
