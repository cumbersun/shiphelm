import contextlib
import fcntl
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import arch_evolve


@contextlib.contextmanager
def patched_arch_paths(temp_root: Path):
    state_dir = temp_root / ".shiphelm-arch" / "state"
    log_dir = temp_root / ".shiphelm-arch" / "logs"
    report_dir = temp_root / ".shiphelm-arch" / "reports"
    worktrees_dir = temp_root / ".shiphelm-arch" / "worktrees"
    with (
        patch.object(arch_evolve, "ROOT", temp_root),
        patch.object(arch_evolve, "STATE_DIR", state_dir),
        patch.object(arch_evolve, "LOG_DIR", log_dir),
        patch.object(arch_evolve, "REPORT_DIR", report_dir),
        patch.object(arch_evolve, "WORKTREES_DIR", worktrees_dir),
        patch.object(arch_evolve, "LOCK_PATH", state_dir / "lock.json"),
        patch.object(arch_evolve, "EVENTS_PATH", state_dir / "events.json"),
        patch.object(arch_evolve, "EVENTS_LOCK_PATH", state_dir / "events.lock"),
    ):
        yield {
            "root": temp_root,
            "state_dir": state_dir,
            "log_dir": log_dir,
            "report_dir": report_dir,
            "worktrees_dir": worktrees_dir,
            "lock_path": state_dir / "lock.json",
            "events_path": state_dir / "events.json",
        }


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
            patch.object(
                arch_evolve.subprocess,
                "run",
                return_value=type("P", (), {"returncode": 0, "stderr": ""})(),
            ),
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

    def test_build_event_record_validates_and_normalizes_fingerprint(self):
        ev1 = arch_evolve.build_event_record(
            source="ci-failure",
            event_id="run-12345",
            workflow="PR Checks",
            commit="a" * 40,
            summary="backend test failed",
        )
        ev2 = arch_evolve.build_event_record(
            source="ci-failure",
            event_id="run-12345",
            workflow="PR Checks",
            commit="a" * 40,
            summary="slightly different retry summary",
        )
        self.assertEqual(ev1["fingerprint"], ev2["fingerprint"])
        self.assertTrue(str(ev1["fingerprint"]).startswith("ci-failure:"))

        explicit = arch_evolve.build_event_record(
            source="new-warning",
            fingerprint="warn-custom-001",
            metadata_json='{"linter": "staticcheck"}',
        )
        self.assertEqual(explicit["fingerprint"], "warn-custom-001")
        self.assertEqual(explicit["metadata"], {"linter": "staticcheck"})

        with self.assertRaises(RuntimeError):
            arch_evolve.build_event_record(source="unknown-source", event_id="1")
        with self.assertRaises(RuntimeError):
            arch_evolve.build_event_record(source="ci-failure")
        with self.assertRaises(RuntimeError):
            arch_evolve.build_event_record(
                source="new-warning", warning_key="w1", metadata_json='["not-an-object"]'
            )

    def test_event_trigger_deduplicates_and_records_audit(self):
        with tempfile.TemporaryDirectory() as temp_dir, patched_arch_paths(Path(temp_dir)) as paths:
            baseline_sha = "1" * 40
            launched_envs: list[dict[str, str]] = []
            created_worktrees: list[Path] = []

            def fake_baseline():
                return {
                    "captured_at": "2026-12-31T00:00:00Z",
                    "source_branch": "main",
                    "commit": baseline_sha,
                    "source_counts": {},
                    "checks": {},
                }

            def fake_git(*args, cwd=arch_evolve.ROOT, check=True):
                if args[:2] == ("worktree", "add"):
                    wt = Path(args[4])
                    wt.mkdir(parents=True, exist_ok=True)
                    created_worktrees.append(wt)
                    return ""
                if args == ("ls-files", "-z"):
                    return ""
                if args[:2] == ("status", "--porcelain"):
                    return ""
                if args == ("rev-parse", "HEAD"):
                    return baseline_sha
                if args[:2] == ("worktree", "remove"):
                    return ""
                if args[:2] == ("branch", "-D"):
                    return ""
                raise AssertionError((args, cwd))

            def fake_run(cmd, cwd=None, env=None, stdout=None, stderr=None, check=False):
                launched_envs.append(dict(env or {}))
                return type("P", (), {"returncode": 0})()

            with (
                patch.object(arch_evolve, "current_baseline", side_effect=fake_baseline),
                patch.object(arch_evolve, "git", side_effect=fake_git),
                patch.object(arch_evolve.subprocess, "run", side_effect=fake_run),
            ):
                rc1 = arch_evolve.main(
                    [
                        "event",
                        "--source",
                        "ci-failure",
                        "--event-id",
                        "gh-run-42",
                        "--workflow",
                        "PR Checks",
                        "--commit",
                        baseline_sha,
                        "--summary",
                        "hygiene failed",
                    ]
                )
                self.assertEqual(rc1, 0)
                self.assertEqual(len(launched_envs), 1)
                self.assertEqual(launched_envs[0].get("SHIPHELM_ARCH_SANDBOX"), "1")

                # Duplicate delivery must skip without starting a second cycle.
                rc2 = arch_evolve.main(
                    [
                        "event",
                        "--source",
                        "ci-failure",
                        "--event-id",
                        "gh-run-42",
                        "--workflow",
                        "PR Checks",
                        "--commit",
                        baseline_sha,
                    ]
                )
                self.assertEqual(rc2, 0)
                self.assertEqual(len(launched_envs), 1)
                self.assertEqual(len(created_worktrees), 1)

                # Distinct warning event starts an independent cycle.
                rc3 = arch_evolve.main(
                    [
                        "run",
                        "--trigger",
                        "event",
                        "--source",
                        "new-warning",
                        "--warning-key",
                        "govet:apps/backend/internal/foo.go:12",
                    ]
                )
                self.assertEqual(rc3, 0)
                self.assertEqual(len(launched_envs), 2)
                self.assertEqual(len(created_worktrees), 2)

            ledger = json.loads(paths["events_path"].read_text(encoding="utf-8"))
            self.assertEqual(len(ledger["fingerprints"]), 2)
            decisions = [entry["decision"] for entry in ledger["audit"]]
            self.assertEqual(decisions, ["accepted", "duplicate_skipped", "accepted"])

            ci_fp = ledger["audit"][0]["fingerprint"]
            self.assertEqual(ledger["fingerprints"][ci_fp]["delivery_count"], 2)
            self.assertEqual(ledger["fingerprints"][ci_fp]["duplicate_count"], 1)
            self.assertEqual(
                ledger["audit"][1]["loop_id"], ledger["fingerprints"][ci_fp]["loop_id"]
            )

    def test_overlapping_event_and_scheduled_runs_respect_lock_without_overwriting(self):
        with tempfile.TemporaryDirectory() as temp_dir, patched_arch_paths(Path(temp_dir)) as paths:
            paths["state_dir"].mkdir(parents=True, exist_ok=True)
            active_state = {
                "loop_id": "arch-active-001",
                "status": "running",
                "trigger": "scheduled",
                "branch": "arch/active-001",
                "worktree": str(paths["worktrees_dir"] / "arch-active-001"),
            }
            arch_evolve.write_json(paths["state_dir"] / "last-run.json", active_state)

            with paths["lock_path"].open("a+", encoding="utf-8") as lock_fp:
                fcntl.flock(lock_fp.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
                try:
                    rc_event = arch_evolve.main(
                        [
                            "event",
                            "--source",
                            "ci-failure",
                            "--event-id",
                            "gh-run-busy-1",
                        ]
                    )
                    rc_sched = arch_evolve.main(["run", "--trigger", "scheduled"])
                finally:
                    fcntl.flock(lock_fp.fileno(), fcntl.LOCK_UN)

            self.assertEqual(rc_event, 2)
            self.assertEqual(rc_sched, 2)
            # Active cycle's last-run.json must remain untouched.
            preserved = json.loads((paths["state_dir"] / "last-run.json").read_text(encoding="utf-8"))
            self.assertEqual(preserved, active_state)

            # Busy event is audited as skipped_busy and NOT consumed as already processed.
            ledger = json.loads(paths["events_path"].read_text(encoding="utf-8"))
            self.assertEqual(ledger["fingerprints"], {})
            self.assertEqual(len(ledger["audit"]), 1)
            self.assertEqual(ledger["audit"][0]["decision"], "skipped_busy")

    def test_event_trigger_skips_when_prior_handoff_is_intervened(self):
        with tempfile.TemporaryDirectory() as temp_dir, patched_arch_paths(Path(temp_dir)) as paths:
            paths["state_dir"].mkdir(parents=True, exist_ok=True)
            arch_evolve.write_json(
                paths["state_dir"] / "last-run.json",
                {
                    "loop_id": "arch-prev-1",
                    "status": "handoff_intervened",
                    "handoff": {"multica_id": "mc-123"},
                },
            )
            with (
                patch.object(
                    arch_evolve,
                    "multica_json",
                    return_value={"id": "mc-123", "status": "in_progress"},
                ),
                patch.object(arch_evolve, "current_baseline") as mock_baseline,
            ):
                rc = arch_evolve.main(
                    ["event", "--source", "new-warning", "--warning-key", "warn-pending-1"]
                )
            self.assertEqual(rc, 0)
            mock_baseline.assert_not_called()
            ledger = json.loads(paths["events_path"].read_text(encoding="utf-8"))
            self.assertEqual(ledger["fingerprints"], {})
            self.assertEqual(ledger["audit"][0]["decision"], "skipped_pending_handoff")

    def test_event_trigger_changed_cycle_triggers_controller_handoff_and_records_outcome(self):
        with tempfile.TemporaryDirectory() as temp_dir, patched_arch_paths(Path(temp_dir)) as paths:
            baseline_sha = "2" * 40
            head_sha = "3" * 40
            handoff_calls: list[dict[str, object]] = []

            def fake_baseline():
                return {
                    "captured_at": "2026-12-31T00:00:00Z",
                    "source_branch": "main",
                    "commit": baseline_sha,
                    "source_counts": {},
                    "checks": {},
                }

            def fake_git(*args, cwd=arch_evolve.ROOT, check=True):
                if args[:2] == ("worktree", "add"):
                    Path(args[4]).mkdir(parents=True, exist_ok=True)
                    return ""
                if args == ("ls-files", "-z"):
                    return ""
                if args[:2] == ("status", "--porcelain"):
                    return " M scripts/shiphelm/arch_evolve.py"
                if args == ("rev-parse", "HEAD"):
                    return head_sha
                raise AssertionError((args, cwd))

            def fake_run(cmd, cwd=None, env=None, stdout=None, stderr=None, check=False):
                return type("P", (), {"returncode": 0})()

            def fake_handoff(state: dict[str, object]) -> None:
                handoff_calls.append(dict(state))
                state["handoff"] = {
                    "status": "in_review",
                    "github_issue_number": 101,
                    "pr_number": 102,
                    "pr_url": "https://github.com/cumbersun/shiphelm/pull/102",
                    "multica_id": "mc-101",
                }
                state["status"] = "completed"
                arch_evolve.save_run_state(state)

            with (
                patch.object(arch_evolve, "current_baseline", side_effect=fake_baseline),
                patch.object(arch_evolve, "git", side_effect=fake_git),
                patch.object(arch_evolve.subprocess, "run", side_effect=fake_run),
                patch.object(arch_evolve, "handoff_cycle", side_effect=fake_handoff),
            ):
                rc = arch_evolve.main(
                    [
                        "event",
                        "--source",
                        "ci-failure",
                        "--fingerprint",
                        "ci:run-777",
                        "--summary",
                        "unit test regression",
                    ]
                )

            self.assertEqual(rc, 0)
            self.assertEqual(len(handoff_calls), 1)
            last_run = json.loads((paths["state_dir"] / "last-run.json").read_text(encoding="utf-8"))
            self.assertEqual(last_run["trigger"], "event")
            self.assertEqual(last_run["trigger_event"]["fingerprint"], "ci:run-777")
            self.assertEqual(last_run["status"], "completed")

            ledger = json.loads(paths["events_path"].read_text(encoding="utf-8"))
            record = ledger["fingerprints"]["ci:run-777"]
            self.assertEqual(record["status"], "completed")
            self.assertEqual(record["head_commit"], head_sha)
            self.assertEqual(record["handoff"]["pr_number"], 102)
            self.assertEqual(record["handoff"]["status"], "in_review")

    def test_agent_execution_env_strips_credentials_and_isolates_home(self):
        with tempfile.TemporaryDirectory() as fake_host_home:
            host_home = Path(fake_host_home)
            gh_cfg = host_home / ".config" / "gh"
            gh_cfg.mkdir(parents=True)
            (gh_cfg / "hosts.yml").write_text("github.com:\n  oauth_token: dummy-host-secret\n", encoding="utf-8")
            (host_home / ".git-credentials").write_text("https://user:dummy@github.com\n", encoding="utf-8")

            fake_env = {
                "PATH": os.environ.get("PATH", os.defpath),
                "HOME": str(host_home),
                "XDG_CONFIG_HOME": str(host_home / ".config"),
                "GH_TOKEN": "dummy-gh-token-for-test",
                "GITHUB_TOKEN": "dummy-github-token-for-test",
                "MULTICA_CLI_PATH": "/usr/local/bin/multica",
                "MULTICA_GH_PATH": "/usr/local/bin/multica-gh",
                "SSH_AUTH_SOCK": "/tmp/fake-ssh.sock",
                "KEEP_ME": "visible",
            }

            with arch_evolve.agent_execution_env("arch-sandbox-env", base_env=fake_env) as sandbox_env:
                probe = subprocess.run(
                    [
                        sys.executable,
                        "-c",
                        (
                            "import json, os, pathlib; "
                            "print(json.dumps({"
                            "'env_keys': sorted(os.environ.keys()), "
                            "'home': os.environ['HOME'], "
                            "'xdg': os.environ['XDG_CONFIG_HOME'], "
                            "'gh_dir': os.environ['GH_CONFIG_DIR'], "
                            "'gitconfig': os.environ['GIT_CONFIG_GLOBAL'], "
                            "'has_host_gh': (pathlib.Path(os.environ['XDG_CONFIG_HOME']) / 'gh' / 'hosts.yml').exists(), "
                            "'has_host_gitcreds': (pathlib.Path(os.environ['HOME']) / '.git-credentials').exists(), "
                            "'keep_me': os.environ.get('KEEP_ME'), "
                            "'git_prompt': os.environ.get('GIT_TERMINAL_PROMPT'), "
                            "'git_ssh': os.environ.get('GIT_SSH_COMMAND'), "
                            "}))"
                        ),
                    ],
                    env=sandbox_env,
                    text=True,
                    capture_output=True,
                    check=True,
                )
                data = json.loads(probe.stdout)
                for forbidden in (
                    "GH_TOKEN",
                    "GITHUB_TOKEN",
                    "MULTICA_CLI_PATH",
                    "MULTICA_GH_PATH",
                    "SSH_AUTH_SOCK",
                ):
                    self.assertNotIn(forbidden, data["env_keys"])
                self.assertNotEqual(data["home"], str(host_home))
                self.assertFalse(data["has_host_gh"])
                self.assertFalse(data["has_host_gitcreds"])
                self.assertEqual(data["keep_me"], "visible")
                self.assertEqual(data["git_prompt"], "0")
                self.assertEqual(data["git_ssh"], "/bin/false")

    def test_agent_execution_env_blocks_remote_writes_and_allows_local_git_commits(self):
        with tempfile.TemporaryDirectory() as repo_dir:
            repo = Path(repo_dir)
            subprocess.run(["git", "init", "-q"], cwd=repo, check=True)
            (repo / "sample.txt").write_text("initial\n", encoding="utf-8")

            with arch_evolve.agent_execution_env("arch-sandbox-cmd") as sandbox_env:
                blocked_commands = [
                    ["gh", "pr", "merge", "1"],
                    ["gh", "issue", "edit", "97", "--add-label", "task-reviewing"],
                    ["multica", "issue", "status", "SH-55", "done"],
                    ["git", "push", "origin", "main"],
                    ["git", "-C", str(repo), "push"],
                    ["git", "-c", "credential.helper=store", "status"],
                    ["git", "remote", "set-url", "origin", "https://example.com/repo.git"],
                    ["git", "credential", "fill"],
                    ["git", "reset", "--hard"],
                    ["git", "clean", "-fd"],
                    ["git", "config", "--global", "credential.helper", "store"],
                ]
                for cmd in blocked_commands:
                    proc = subprocess.run(
                        cmd, cwd=repo, env=sandbox_env, text=True, capture_output=True, check=False
                    )
                    self.assertEqual(
                        proc.returncode,
                        126,
                        msg=f"expected exit 126 for {cmd}, got {proc.returncode}: {proc.stderr}",
                    )
                    self.assertIn("arch-evolve sandbox", proc.stderr)

                # Local reversible operations in the worktree must continue to work.
                for local_cmd in (
                    ["git", "status", "--porcelain"],
                    ["git", "add", "sample.txt"],
                    ["git", "commit", "-m", "test: local sandbox commit"],
                    ["git", "rev-parse", "HEAD"],
                ):
                    proc = subprocess.run(
                        local_cmd,
                        cwd=repo,
                        env=sandbox_env,
                        text=True,
                        capture_output=True,
                        check=False,
                    )
                    self.assertEqual(
                        proc.returncode,
                        0,
                        msg=f"expected exit 0 for {local_cmd}, got {proc.returncode}: {proc.stderr}",
                    )

                cred_helper = subprocess.run(
                    ["git", "config", "--get", "credential.helper"],
                    cwd=repo,
                    env=sandbox_env,
                    text=True,
                    capture_output=True,
                    check=False,
                )
                self.assertEqual(cred_helper.stdout.strip(), "")


if __name__ == "__main__":
    unittest.main()
