#!/usr/bin/env python3

from __future__ import annotations

import copy
import io
import json
import pathlib
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from unittest import mock

SCRIPT_DIR = pathlib.Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

import automerge  # noqa: E402
import dispatch  # noqa: E402
from _multica_common import has_verifier_pass_since_last_handover  # noqa: E402

SHA = "a" * 40
SHA2 = "b" * 40


class FakeProc:
    def __init__(self, returncode=0, stdout="", stderr=""):
        self.returncode = returncode
        self.stdout = stdout
        self.stderr = stderr


def make_pr(**overrides):
    pr = {
        "number": 12,
        "title": "Fix widget",
        "state": "OPEN",
        "isDraft": False,
        "baseRefName": "main",
        "headRefOid": SHA,
        "headRefName": "task/7",
        "body": "Refs #7\n\nDetails",
        "mergeable": "MERGEABLE",
        "mergeStateStatus": "CLEAN",
        "statusCheckRollup": [{"name": "ci", "status": "COMPLETED", "conclusion": "FAILURE"}],
        "comments": [
            {
                "createdAt": "2026-12-20T10:00:00Z",
                "body": f"VERIFIER_RESULT: PASS\nVERIFIER_PR: 12\nVERIFIER_SHA: {SHA}",
            }
        ],
        "url": "https://github.com/cumbersun/shiphelm/pull/12",
    }
    pr.update(overrides)
    return pr


def make_gh_issue(**overrides):
    issue = {
        "number": 7,
        "state": "OPEN",
        "labels": [{"name": "task-reviewing"}],
        "comments": [],
    }
    issue.update(overrides)
    return issue


def make_mc_issue(**overrides):
    issue = {"id": "mc-1", "identifier": "SH-7", "status": "in_review"}
    issue.update(overrides)
    return issue


def evaluate(pr=None, gh_issue=None, mc_issue=None, active_runs=None):
    return automerge.evaluate_pr(
        pr or make_pr(),
        gh_issue=make_gh_issue() if gh_issue is None else gh_issue,
        mc_issue=make_mc_issue() if mc_issue is None else mc_issue,
        mc_active_runs=active_runs or [],
    )


class EvaluationTests(unittest.TestCase):
    def test_pass_with_matching_sha_merges_even_with_failed_checks(self):
        result = evaluate()
        self.assertEqual(result["action"], "merge")
        self.assertEqual(result["reason"], "ok")

    def test_legacy_card_without_sha_skips(self):
        pr = make_pr(comments=[{"createdAt": "2026-12-20T10:00:00Z", "body": "VERIFIER_RESULT: PASS"}])
        self.assertEqual(evaluate(pr)["reason"], "legacy_no_sha")
        pr8 = make_pr(comments=[{"createdAt": "2026-12-20T10:00:00Z", "body": f"VERIFIER_RESULT: PASS\nVERIFIER_PR: 12\nVERIFIER_SHA: {SHA[:8]}"}])
        self.assertEqual(evaluate(pr8)["reason"], "legacy_no_sha")

    def test_mismatched_pr_or_sha_skips(self):
        bad_sha = make_pr(comments=[{"createdAt": "2026-12-20T10:00:00Z", "body": f"VERIFIER_RESULT: PASS\nVERIFIER_PR: 12\nVERIFIER_SHA: {SHA2}"}])
        self.assertEqual(evaluate(bad_sha)["reason"], "verifier_sha_mismatch")
        bad_pr = make_pr(comments=[{"createdAt": "2026-12-20T10:00:00Z", "body": f"VERIFIER_RESULT: PASS\nVERIFIER_PR: 13\nVERIFIER_SHA: {SHA}"}])
        self.assertEqual(evaluate(bad_pr)["reason"], "verifier_pr_mismatch")

    def test_reset_signals_after_pass(self):
        base_card = {"createdAt": "2026-12-20T10:00:00Z", "body": f"VERIFIER_RESULT: PASS\nVERIFIER_PR: 12\nVERIFIER_SHA: {SHA}"}
        for text in [
            "VERIFIER_RESULT: REJECT",
            "AUTO_MERGE_BLOCKED: dirty",
            "Worker handoff\nhead_sha: " + SHA + "\npr_number: 12",
        ]:
            pr = make_pr(comments=[base_card, {"createdAt": "2026-12-20T11:00:00Z", "body": text}])
            self.assertEqual(evaluate(pr)["reason"], "reset_after_pass")

    def test_fenced_code_block_cannot_spoof_pass_and_sha_suffix_rejected(self):
        spoof = make_pr(
            comments=[
                {
                    "createdAt": "2026-12-20T10:00:00Z",
                    "body": f"Example:\n```\nVERIFIER_RESULT: PASS\nVERIFIER_PR: 12\nVERIFIER_SHA: {SHA}\n```\n",
                }
            ]
        )
        self.assertEqual(evaluate(spoof)["reason"], "no_verifier_pass")
        dirty_sha = make_pr(
            comments=[
                {
                    "createdAt": "2026-12-20T10:00:00Z",
                    "body": f"VERIFIER_RESULT: PASS\nVERIFIER_PR: 12\nVERIFIER_SHA: {SHA}-dirty",
                }
            ]
        )
        self.assertEqual(evaluate(dirty_sha)["reason"], "legacy_no_sha")

    def test_human_uat_reject_after_pass(self):
        gh = make_gh_issue(comments=[{"createdAt": "2026-12-20T11:00:00Z", "body": "HUMAN_UAT_REJECT: broken"}])
        self.assertEqual(evaluate(gh_issue=gh)["reason"], "human_uat_reject_after_pass")
        same_sec = make_gh_issue(comments=[{"createdAt": "2026-12-20T10:00:00Z", "body": "HUMAN_UAT_REJECT: broken"}])
        self.assertEqual(evaluate(gh_issue=same_sec)["reason"], "human_uat_reject_after_pass")

    def test_auto_close_keyword_skips(self):
        for body in ["Closes #7", "Fixes owner/repo#7", "Resolves https://github.com/o/r/issues/7"]:
            self.assertEqual(evaluate(make_pr(body="Refs #7\n" + body))["reason"], "pr_body_auto_close")

    def test_checks_missing_or_pending_skip(self):
        self.assertEqual(evaluate(make_pr(statusCheckRollup=[]))["reason"], "no_checks")
        pending = [{"name": "ci", "status": "IN_PROGRESS", "conclusion": ""}, {"name": "ok", "status": "COMPLETED", "conclusion": "SUCCESS"}]
        self.assertEqual(evaluate(make_pr(statusCheckRollup=pending))["reason"], "checks_pending")

    def test_behind_merges_but_dirty_degrades(self):
        self.assertEqual(evaluate(make_pr(mergeStateStatus="BEHIND"))["action"], "merge")
        dirty = evaluate(make_pr(mergeStateStatus="DIRTY"))
        self.assertEqual(dirty["action"], "degrade")
        self.assertEqual(dirty["reason"], "dirty")

    def test_issue_and_multica_state_gates(self):
        self.assertEqual(evaluate(gh_issue=make_gh_issue(state="CLOSED"))["reason"], "issue_not_open")
        self.assertEqual(evaluate(gh_issue=make_gh_issue(labels=[{"name": "task-reviewing"}, {"name": "wbs-done"}]))["reason"], "issue_wbs_done")
        self.assertEqual(
            evaluate(gh_issue=make_gh_issue(labels=[{"name": "task-agent-doing"}]))["reason"],
            "issue_label_pending_reviewing",
        )
        self.assertEqual(evaluate(mc_issue=make_mc_issue(status="in_progress"))["reason"], "mc_not_in_review")
        self.assertEqual(evaluate(active_runs=[{"id": "run"}] )["reason"], "active_run")

    def test_shared_options_before_subcommand(self):
        args = automerge.build_parser().parse_args(
            automerge._normalize_argv(["--repo", "o/r", "plan", "--project", "P"])
        )
        self.assertEqual(args.command, "plan")
        self.assertEqual(args.repo, "o/r")
        self.assertEqual(args.project, "P")

    def test_resolve_issue_ref_unique_and_ambiguous(self):
        mc7 = make_mc_issue(description="[GH #7] task")
        mc5 = make_mc_issue(id="mc-5", identifier="SH-5", description="[GH #5] dep")
        self.assertEqual(automerge.resolve_gh_issue_number(make_pr(body="Refs #7"), [mc7]), (7, None))
        # Explicit Refs #7 wins even when body mentions an upstream MultiCA identifier SH-5
        self.assertEqual(
            automerge.resolve_gh_issue_number(make_pr(body="Refs #7\nDepends on SH-5"), [mc7, mc5]),
            (7, None),
        )
        self.assertEqual(automerge.resolve_gh_issue_number(make_pr(body="Refs #101\nRefs #91"), [mc7]), (101, None))
        self.assertEqual(automerge.resolve_gh_issue_number(make_pr(body="Refs #7\nRefs #7"), [mc7]), (7, None))
        self.assertEqual(automerge.resolve_gh_issue_number(make_pr(body="SH-7"), [mc7]), (7, None))
        self.assertEqual(automerge.resolve_gh_issue_number(make_pr(body="SH-7 SH-5"), [mc7, mc5]), (None, "ambiguous_issue_ref"))

    def test_multiple_refs_still_obey_merge_gates(self):
        pr = make_pr(body="Refs #7\nRefs #8")
        self.assertEqual(automerge.resolve_gh_issue_number(pr, []), (7, None))
        self.assertEqual(evaluate(pr)["action"], "merge")
        self.assertEqual(evaluate(make_pr(body="Refs #7\nRefs #8\nCloses #7"))["reason"], "pr_body_auto_close")


class StateAndApplyTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.state_path = pathlib.Path(self.tmp.name) / "state.json"
        self.state = {"pending_dispatch": {}, "failures": {}}

    def tearDown(self):
        self.tmp.cleanup()

    def test_handle_merge_exact_command_and_pending(self):
        ev = evaluate()
        calls = []

        def fake_cmd(cmd):
            calls.append(cmd)
            return FakeProc()

        with mock.patch.object(automerge, "run_cmd", side_effect=fake_cmd):
            outcome = automerge.handle_merge(ev, repo="cumbersun/shiphelm", state=self.state, state_path=self.state_path)
        self.assertEqual(outcome, "merged")
        self.assertIn("--merge", calls[0])
        self.assertIn("--match-head-commit", calls[0])
        self.assertIn(SHA, calls[0])
        pending = json.loads(self.state_path.read_text())["pending_dispatch"]["cumbersun/shiphelm#12"]
        self.assertTrue(pending["merged"])
        self.assertEqual(pending["mc_issue_id"], "mc-1")

    def test_multica_sync_retries_and_never_repeats_completed_transition(self):
        key = "cumbersun/shiphelm#12"
        self.state["pending_dispatch"][key] = {
            "repo": "cumbersun/shiphelm", "pr": 12, "sha": SHA, "merged": True,
            "comment_posted": True, "mc_issue_id": "mc-1", "mc_updated_at": "t1",
        }
        with mock.patch.object(automerge, "multica_json", side_effect=[RuntimeError("offline"), {"status": "in_review", "updated_at": "t1"}, []]), \
             mock.patch.object(automerge, "_run_checked") as command, \
             mock.patch.object(automerge, "run_dispatch_apply", side_effect=[(False, "busy"), (False, "busy"), (True, "ok")]):
            self.assertEqual(automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm"), [])
            self.assertEqual(automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm"), [])
            self.assertEqual(automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm"), [key])
        command.assert_called_once_with(["multica", "issue", "status", "mc-1", "done", "--no-start"])

    def test_multica_sync_preserves_later_changes(self):
        key = "cumbersun/shiphelm#12"
        self.state["pending_dispatch"][key] = {
            "repo": "cumbersun/shiphelm", "pr": 12, "sha": SHA, "merged": True,
            "comment_posted": True, "mc_issue_id": "mc-1", "mc_updated_at": "t1",
        }
        with mock.patch.object(automerge, "multica_json", return_value={"status": "in_review", "updated_at": "t2"}), \
             mock.patch.object(automerge, "run_dispatch_apply", return_value=(True, "ok")), \
             mock.patch.object(automerge, "_run_checked") as command:
            self.assertEqual(automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm"), [])
            command.assert_not_called()
            self.assertIn(key, self.state["pending_dispatch"])

    def test_handle_merge_error_recovers_if_actually_merged(self):
        ev = evaluate()
        with mock.patch.object(automerge, "run_cmd", return_value=FakeProc(returncode=1, stderr="unexpected EOF")), \
             mock.patch.object(automerge, "gh_json", return_value={"state": "MERGED", "headRefOid": SHA, "mergedAt": "2026-12-20T12:00:00Z"}), \
             mock.patch.object(automerge, "handle_degrade") as degrade_mock:
            outcome = automerge.handle_merge(ev, repo="cumbersun/shiphelm", state=self.state, state_path=self.state_path)
        self.assertEqual(outcome, "merged")
        degrade_mock.assert_not_called()
        pending = json.loads(self.state_path.read_text())["pending_dispatch"]["cumbersun/shiphelm#12"]
        self.assertTrue(pending["merged"])

    def test_handle_merge_error_skips_degrade_on_head_change_or_transient_error(self):
        ev = evaluate()
        # Head commit moved concurrently -> skip degrade
        with mock.patch.object(automerge, "run_cmd", return_value=FakeProc(returncode=1, stderr="head mismatch")), \
             mock.patch.object(automerge, "gh_json", return_value={"state": "OPEN", "headRefOid": SHA2}), \
             mock.patch.object(automerge, "handle_degrade") as degrade_mock:
            outcome = automerge.handle_merge(ev, repo="cumbersun/shiphelm", state=self.state, state_path=self.state_path)
        self.assertEqual(outcome, "merge_skipped_changed")
        degrade_mock.assert_not_called()

        # Transient 503 -> retry next tick without degrading
        with mock.patch.object(automerge, "run_cmd", return_value=FakeProc(returncode=1, stderr="HTTP 503 Service Unavailable")), \
             mock.patch.object(automerge, "gh_json", return_value={"state": "OPEN", "headRefOid": SHA}), \
             mock.patch.object(automerge, "handle_degrade") as degrade_mock:
            outcome = automerge.handle_merge(ev, repo="cumbersun/shiphelm", state=self.state, state_path=self.state_path)
        self.assertEqual(outcome, "merge_transient_retry")
        degrade_mock.assert_not_called()

    def test_merge_failure_degrades_first_then_second_escalates(self):
        ev = evaluate(make_pr(mergeStateStatus="DIRTY"))
        ev["action"] = "degrade"
        ev["reason"] = "dirty"
        calls = []
        with mock.patch.object(automerge, "run_cmd", side_effect=lambda cmd: (calls.append(cmd), FakeProc())[1]):
            first = automerge.handle_degrade(ev, repo="cumbersun/shiphelm", state=self.state, state_path=self.state_path)
            self.assertFalse(first["escalated"])
            self.assertEqual(first["count"], 1)
            # Order check: MultiCA comment -> GitHub label -> MultiCA status
            mc_comment_idx = next(i for i, c in enumerate(calls) if c[:4] == ["multica", "issue", "comment", "add"])
            gh_label_idx = next(i for i, c in enumerate(calls) if "task-agent-doing" in c)
            mc_status_idx = next(i for i, c in enumerate(calls) if c[:3] == ["multica", "issue", "status"] and "in_progress" in c)
            self.assertLess(mc_comment_idx, gh_label_idx)
            self.assertLess(gh_label_idx, mc_status_idx)

            second = automerge.handle_degrade(ev, repo="cumbersun/shiphelm", state=self.state, state_path=self.state_path)
            self.assertTrue(second["escalated"])
            self.assertEqual(second["count"], 2)
            self.assertTrue(any("blocked" in c and "--no-start" in c for c in calls))
            self.assertTrue(any("task-blocked" in c for c in calls))
        blocked = [c for c in calls if "comment" in c and "AUTO_MERGE_BLOCKED" in " ".join(c)]
        self.assertGreaterEqual(len(blocked), 2)

    def test_cmd_apply_preserves_failure_count_across_skip_tick_and_emits_pure_json(self):
        dirty_ev = evaluate(make_pr(mergeStateStatus="DIRTY"))
        skip_ev = evaluate(gh_issue=make_gh_issue(labels=[{"name": "task-agent-doing"}]))
        self.assertEqual(skip_ev["reason"], "issue_label_pending_reviewing")

        def run_tick(ev_obj):
            buf = io.StringIO()
            with mock.patch.object(automerge, "validate_environment"), \
                 mock.patch.object(automerge, "acquire_lock", return_value=mock.MagicMock()), \
                 mock.patch.object(
                     automerge,
                     "collect_evaluations",
                     return_value={
                         "project_id": "p",
                         "prs_scanned": 1,
                         "open_pr_numbers": {12},
                         "evaluations": [ev_obj],
                     },
                 ), \
                 mock.patch.object(automerge, "run_cmd", return_value=FakeProc()):
                with redirect_stdout(buf):
                    rc = automerge.main(["apply", "--repo", "cumbersun/shiphelm", "--state-file", str(self.state_path)])
            self.assertEqual(rc, 0)
            return json.loads(buf.getvalue())

        tick1 = run_tick(dirty_ev)
        self.assertEqual(tick1["evaluations"][0]["result"], "degraded")
        self.assertEqual(tick1["evaluations"][0]["attempt"], 1)

        # Intermediate skip tick must NOT wipe failure count
        run_tick(skip_ev)
        saved = json.loads(self.state_path.read_text())
        self.assertIn("cumbersun/shiphelm#12", saved["failures"])
        self.assertEqual(saved["failures"]["cumbersun/shiphelm#12"]["count"], 1)

        # Second failure for same handover escalates to blocked
        tick3 = run_tick(dirty_ev)
        self.assertEqual(tick3["evaluations"][0]["result"], "escalated")
        self.assertEqual(tick3["evaluations"][0]["attempt"], 2)

    def test_pending_dispatch_batches_single_dispatch_apply_per_repo(self):
        self.state["pending_dispatch"]["cumbersun/shiphelm#12"] = {
            "repo": "cumbersun/shiphelm", "pr": 12, "sha": SHA, "merged": True, "comment_posted": True,
        }
        self.state["pending_dispatch"]["cumbersun/shiphelm#13"] = {
            "repo": "cumbersun/shiphelm", "pr": 13, "sha": SHA2, "merged": True, "comment_posted": True,
        }
        with mock.patch.object(automerge, "run_dispatch_apply", return_value=(True, "ok")) as dispatch_mock:
            done = automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm")
        self.assertEqual(done, ["cumbersun/shiphelm#12", "cumbersun/shiphelm#13"])
        self.assertEqual(dispatch_mock.call_count, 1)

    def test_new_handover_resets_failure_count(self):
        ev = evaluate(make_pr(mergeStateStatus="DIRTY"))
        sig = automerge.failure_signature(ev)
        state = {"failures": {"repo#12": {**sig, "count": 1, "updated_at": "x"}}, "pending_dispatch": {}}
        pr2 = copy.deepcopy(ev["pr"])
        pr2["comments"] = pr2["comments"] + [{"createdAt": "2026-12-21T10:00:00Z", "body": "Worker handoff\nhead_sha: " + SHA + "\npr_number: 12"}]
        ev2 = {**ev, "pr": pr2}
        self.assertEqual(automerge.compute_failure_count(state, "repo#12", automerge.failure_signature(ev2)), 1)

    def test_pending_dispatch_skipped_retains_then_succeeds(self):
        key = "cumbersun/shiphelm#12"
        self.state["pending_dispatch"][key] = {
            "repo": "cumbersun/shiphelm", "pr": 12, "sha": SHA, "merged": True, "comment_posted": True,
        }
        with mock.patch.object(automerge, "run_dispatch_apply", return_value=(False, "skipped")):
            done = automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm")
        self.assertEqual(done, [])
        saved = json.loads(self.state_path.read_text())
        self.assertIn(key, saved["pending_dispatch"])
        with mock.patch.object(automerge, "run_dispatch_apply", return_value=(True, "ok")):
            done = automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm")
        self.assertEqual(done, [key])
        saved = json.loads(self.state_path.read_text())
        self.assertNotIn(key, saved["pending_dispatch"])

    def test_pending_posts_done_and_retries_after_dispatch_error(self):
        key = "cumbersun/shiphelm#12"
        self.state["pending_dispatch"][key] = {
            "repo": "cumbersun/shiphelm", "pr": 12, "sha": SHA, "merged": True, "comment_posted": False,
        }
        calls = []
        with mock.patch.object(automerge, "run_cmd", side_effect=lambda cmd: (calls.append(cmd), FakeProc())[1]), \
             mock.patch.object(automerge, "run_dispatch_apply", side_effect=[(False, "err"), (True, "ok")]):
            automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm")
            self.assertIn(key, json.loads(self.state_path.read_text())["pending_dispatch"])
            automerge.process_pending_dispatch(self.state, state_path=self.state_path, project="ShipHelm")
            self.assertNotIn(key, json.loads(self.state_path.read_text())["pending_dispatch"])
        self.assertTrue(any("AUTO_MERGE: done (sha=" in " ".join(c) for c in calls))
        self.assertEqual(sum(1 for c in calls if "comment" in c), 1)

    def test_dry_run_apply_has_no_side_effects(self):
        written = []
        with mock.patch.object(automerge, "validate_environment"), \
             mock.patch.object(automerge, "acquire_lock", return_value=mock.MagicMock()), \
             mock.patch.object(automerge, "collect_evaluations", return_value={"project_id": "p", "prs_scanned": 1, "evaluations": [evaluate()]}), \
             mock.patch.object(automerge, "save_state", side_effect=written.append), \
             mock.patch.object(automerge, "run_cmd", side_effect=AssertionError("no mutation allowed")):
            buf = io.StringIO()
            with redirect_stdout(buf):
                rc = automerge.main(["apply", "--dry-run", "--repo", "cumbersun/shiphelm", "--state-file", str(self.state_path)])
        self.assertEqual(rc, 0)
        self.assertEqual(written, [])
        self.assertIn("apply-dry-run", buf.getvalue())

    def test_auth_failure_is_nonzero(self):
        with mock.patch.object(automerge, "run_cmd", return_value=FakeProc(returncode=1, stderr="not logged in")):
            with self.assertRaises(RuntimeError):
                automerge.validate_environment()
        with mock.patch.object(automerge, "run_cmd", return_value=FakeProc(returncode=1, stderr="not logged in")):
            with self.assertRaises(RuntimeError):
                automerge.main(["plan"])

    def test_automerge_blocked_resets_verifier_pass(self):
        comments = [
            {"created_at": "2026-12-20T10:00:00Z", "content": "VERIFIER_RESULT: PASS"},
            {"created_at": "2026-12-20T11:00:00Z", "content": "AUTO_MERGE_BLOCKED: dirty"},
        ]
        self.assertFalse(has_verifier_pass_since_last_handover(comments))

    def test_dispatch_skips_orphan_rerun_during_recent_automerge_requeue(self):
        now = dispatch.dt.datetime(2026, 12, 20, 12, 0, tzinfo=dispatch.dt.timezone.utc)
        run = {"completed_at": "2026-12-20T11:50:00Z"}
        comments = [{"created_at": "2026-12-20T11:50:30Z", "content": "AUTO_MERGE_BLOCKED: dirty"}]
        self.assertTrue(dispatch.recent_automerge_requeue(comments, run, now))
        stale = [{"created_at": "2026-12-20T11:30:00Z", "content": "AUTO_MERGE_BLOCKED: dirty"}]
        self.assertFalse(dispatch.recent_automerge_requeue(stale, run, now))


if __name__ == "__main__":
    unittest.main()
