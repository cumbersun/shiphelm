"""Regression tests for the reviewed-commit export boundary."""

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


SCRIPT = Path(__file__).with_name("export-candidate.py")


class ExportCandidateTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.git("init", "-q")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.invalid")
        (self.repo / "source.txt").write_text("committed\n")
        self.git("add", "source.txt")
        self.git("commit", "-qm", "fixture")
        self.commit = self.git("rev-parse", "HEAD").strip()
        self.manifest = self.root / "manifest.txt"
        self.destination = self.root / "candidate"

    def git(self, *args):
        return subprocess.check_output(["git", "-C", str(self.repo), *args], text=True)

    def run_export(self, paths, header=None):
        self.manifest.write_text(f"commit {header or self.commit}\n{paths}\n")
        return subprocess.run(
            [sys.executable, str(SCRIPT), "--repo", str(self.repo), "--commit", self.commit,
             "--manifest", str(self.manifest), "--destination", str(self.destination)],
            text=True, capture_output=True,
        )

    def test_exports_committed_blob_not_dirty_worktree(self):
        (self.repo / "source.txt").write_text("uncommitted\n")
        result = self.run_export("source.txt")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.destination / "source.txt").read_text(), "committed\n")

    def test_rejects_mismatched_commit_and_unsafe_paths(self):
        for paths, header in [("source.txt", "0" * 40), ("../source.txt", None),
                              ("source.txt\nsource.txt", None), ("missing", None)]:
            with self.subTest(paths=paths, header=header):
                result = self.run_export(paths, header)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(self.destination.exists())


if __name__ == "__main__":
    unittest.main()
