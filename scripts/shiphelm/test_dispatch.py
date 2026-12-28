#!/usr/bin/env python3
"""Unit tests for scripts/shiphelm/dispatch.py (deterministic, zero network/CLI calls)."""

from __future__ import annotations

import datetime as dt
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

SCRIPT_DIR = pathlib.Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

import _multica_common  # noqa: E402
import dispatch  # noqa: E402


def make_issue(
    number: int,
    *,
    title: str | None = None,
    state: str = "OPEN",
    state_reason: str = "",
    labels: list[str] | None = None,
    body: str | None = None,
    comments: list[dict] | None = None,
) -> dict:
    if body is None:
        body = (
            "### 目标\n实现测试目标\n\n"
            "### 允许修改目录\n`scripts/shiphelm/`\n\n"
            "### 验收场景\n1. 执行命令 -> 返回 exit 0\n"
        )
    return {
        "number": number,
        "title": title or f"[Task]: Test #{number}",
        "state": state,
        "stateReason": state_reason,
        "labels": [{"name": lbl} for lbl in (labels or ["task-todo"])],
        "body": body,
        "comments": comments or [],
        "url": f"https://github.com/cumbersun/shiphelm/issues/{number}",
    }


def make_spec_comment(
    version: int,
    *,
    depends_on: str | None = "NONE",
    dependency_gate: str | None = "merged",
    shared_locks: str | None = "NONE",
    created_at: str = "2026-12-24T01:00:00Z",
    extra_body: str = "## 1. 目标\n## 2. 生效授权范围\n## 4. 验收要点\n",
) -> dict:
    lines = [
        f"PLAN_SPEC_VERSION: {version}",
        "TASK_TYPE: feature",
        "LANE: 泳道 D · Infra",
    ]
    if depends_on is not None:
        lines.append(f"DEPENDS_ON: {depends_on}")
    if dependency_gate is not None:
        lines.append(f"DEPENDENCY_GATE: {dependency_gate}")
    if shared_locks is not None:
        lines.append(f"SHARED_LOCKS: {shared_locks}")
    lines.append("")
    lines.append(extra_body)
    return {"body": "\n".join(lines), "createdAt": created_at}


def make_pr(
    number: int,
    *,
    state: str = "MERGED",
    base: str = "main",
    refs_issue: int | None = None,
    mc_ident: str | None = None,
    merged_at: str = "2026-12-24T05:00:00Z",
) -> dict:
    body_parts = []
    if refs_issue is not None:
        body_parts.append(f"Refs #{refs_issue}")
    if mc_ident is not None:
        body_parts.append(f"MultiCA: {mc_ident}")
    return {
        "number": number,
        "title": f"PR #{number}",
        "state": state,
        "baseRefName": base,
        "headRefName": f"agent/shiphelm-worker/{(mc_ident or f'pr-{number}').lower()}",
        "body": "\n".join(body_parts),
        "mergedAt": merged_at if state == "MERGED" else None,
        "url": f"https://github.com/cumbersun/shiphelm/pull/{number}",
    }


def base_plan_kwargs(**overrides) -> dict:
    defaults = {
        "now": dt.datetime(2026, 12, 24, 6, 0, 0, tzinfo=dt.timezone.utc),
        "worker_agent": {"id": "worker-1", "name": "ShipHelm Worker", "max_concurrent_tasks": 2},
        "verifier_agent": {"id": "verifier-1", "name": "ShipHelm Verifier", "max_concurrent_tasks": 1},
        "worker_tasks": [],
        "verifier_tasks": [],
        "mc_issues": [],
        "mc_active_runs_by_issue": {},
        "mc_runs_by_issue": {},
        "mc_comments_by_issue": {},
        "todo_gh_issues": [],
        "gh_issues_by_num": {},
        "all_prs": [],
    }
    defaults.update(overrides)
    return defaults


class ParseMetadataTests(unittest.TestCase):
    def test_latest_plan_spec_overrides_older_and_body(self) -> None:
        issue = make_issue(
            47,
            body="DEPENDS_ON: NONE\nSHARED_LOCKS: NONE\n",
            comments=[
                make_spec_comment(1, depends_on="#43", shared_locks="NONE", created_at="2026-12-24T01:00:00Z"),
                make_spec_comment(
                    2,
                    depends_on="#43 (S0-4a), #46 (S0-4c)  # 串行",
                    dependency_gate="merged",
                    shared_locks="routes.go, service_context.go",
                    created_at="2026-12-24T02:00:00Z",
                ),
            ],
        )
        meta = dispatch.parse_task_metadata(issue)
        self.assertTrue(meta["valid"])
        self.assertEqual(meta["plan_spec_version"], 2)
        self.assertEqual(meta["depends_on"], [43, 46])
        self.assertEqual(meta["dependency_gate"], "merged")
        self.assertEqual(meta["shared_locks"], ["routes.go", "service_context.go"])

    def test_missing_depends_on_fails_closed(self) -> None:
        # Even if body has prose mentioning dependencies, missing structured DEPENDS_ON must fail closed
        issue = make_issue(
            15,
            body="### 依赖\n- 前置依赖：#13、#14\n",
            comments=[make_spec_comment(1, depends_on=None, shared_locks="manifest.txt")],
        )
        meta = dispatch.parse_task_metadata(issue)
        self.assertFalse(meta["valid"])
        self.assertIn("DEPENDS_ON", meta["missing_fields"])
        self.assertTrue(meta["dep_hints"])

    def test_missing_shared_locks_fails_closed(self) -> None:
        issue = make_issue(
            20,
            comments=[make_spec_comment(1, depends_on="NONE", shared_locks=None)],
        )
        meta = dispatch.parse_task_metadata(issue)
        self.assertFalse(meta["valid"])
        self.assertIn("SHARED_LOCKS", meta["missing_fields"])

    def test_invalid_gate_and_garbage_depends_on_fail_closed(self) -> None:
        issue = make_issue(
            21,
            comments=[make_spec_comment(1, depends_on="NONE, #13", dependency_gate="done", shared_locks="NONE")],
        )
        meta = dispatch.parse_task_metadata(issue)
        self.assertFalse(meta["valid"])
        self.assertEqual(len(meta["parse_errors"]), 2)

    def test_inline_comment_after_none_is_allowed(self) -> None:
        issue = make_issue(
            22,
            comments=[make_spec_comment(1, depends_on="NONE  # 无前置", shared_locks="NONE  # 无共享文件")],
        )
        meta = dispatch.parse_task_metadata(issue)
        self.assertTrue(meta["valid"])
        self.assertEqual(meta["depends_on"], [])
        self.assertEqual(meta["shared_locks"], [])

    def test_backticks_and_parenthetical_notes_on_none_and_gate(self) -> None:
        issue = make_issue(
            23,
            comments=[
                make_spec_comment(
                    1,
                    depends_on="`NONE` (无前置)",
                    dependency_gate="`merged`",
                    shared_locks="`NONE` (无共享文件)",
                )
            ],
        )
        meta = dispatch.parse_task_metadata(issue)
        self.assertTrue(meta["valid"])
        self.assertEqual(meta["depends_on"], [])
        self.assertEqual(meta["dependency_gate"], "merged")
        self.assertEqual(meta["shared_locks"], [])

    def test_fenced_code_blocks_and_quotes_cannot_spoof_headers_or_hijack_plan_spec(self) -> None:
        # Body has fenced template example, NOT real headers -> must Fail-Closed
        spoofed_body = (
            "### 目标\n描述\n\n"
            "```markdown\nDEPENDS_ON: NONE\nSHARED_LOCKS: NONE\n```\n"
            "> DEPENDS_ON: NONE\n> SHARED_LOCKS: NONE\n"
        )
        issue_no_spec = make_issue(24, body=spoofed_body, comments=[])
        meta_no_spec = dispatch.parse_task_metadata(issue_no_spec)
        self.assertFalse(meta_no_spec["valid"])
        self.assertEqual(set(meta_no_spec["missing_fields"]), {"DEPENDS_ON", "SHARED_LOCKS"})

        # Discussion comment quoting PLAN_SPEC_VERSION: 2 inside fenced block or after heading must NOT hijack v1
        real_v1 = make_spec_comment(1, depends_on="#43", shared_locks="routes.go", created_at="2026-12-24T01:00:00Z")
        fake_v2_comment = {
            "body": "## 讨论\n示例模板如下：\n```yaml\nPLAN_SPEC_VERSION: 2\nDEPENDS_ON: NONE\nSHARED_LOCKS: NONE\n```\n",
            "createdAt": "2026-12-24T02:00:00Z",
        }
        issue_with_spec = make_issue(25, comments=[real_v1, fake_v2_comment])
        meta_spec = dispatch.parse_task_metadata(issue_with_spec)
        self.assertTrue(meta_spec["valid"])
        self.assertEqual(meta_spec["plan_spec_version"], 1)
        self.assertEqual(meta_spec["depends_on"], [43])

    def test_explicit_shared_locks_none_never_triggers_legacy_heuristic(self) -> None:
        # Body mentions routes.go on a shared-file prose line, but explicit SHARED_LOCKS: NONE must win
        issue = make_issue(
            26,
            body="### 范围\n- 涉及共享文件：仅只读引用 routes.go，不修改\n",
            comments=[make_spec_comment(1, depends_on="NONE", shared_locks="NONE")],
        )
        self.assertEqual(dispatch.extract_active_locks_for_issue(issue, None), set())

    def test_lock_path_canonicalization(self) -> None:
        locks, err = dispatch.parse_shared_locks_value(
            "apps/backend/internal/handler/routes.go, scripts/sql/shiphelm/manifest.txt"
        )
        self.assertIsNone(err)
        self.assertEqual(locks, ["routes.go", "manifest.txt"])


class DependencyGateSemanticsTests(unittest.TestCase):
    def test_pr_merge_satisfies_merged_gate_but_not_accepted_gate(self) -> None:
        # #46 is OPEN + task-reviewing (NOT human accepted yet), PR #50 is MERGED into main
        issue46 = make_issue(46, state="OPEN", labels=["task-reviewing"])
        pr50 = make_pr(50, state="MERGED", base="main", refs_issue=46, mc_ident="SH-10")
        mc10 = {"id": "mc-10", "identifier": "SH-10", "status": "done", "title": "[GH #46] S0-4c"}

        # Candidate #47 with gate=merged should be unlocked
        issue47 = make_issue(47, comments=[make_spec_comment(2, depends_on="#46", dependency_gate="merged")])
        # Candidate #48 with gate=accepted must STILL wait for human UAT closure (wbs-done / CLOSED)
        issue48 = make_issue(48, comments=[make_spec_comment(1, depends_on="#46", dependency_gate="accepted")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                mc_issues=[mc10],
                todo_gh_issues=[issue47, issue48],
                gh_issues_by_num={46: issue46, 47: issue47, 48: issue48},
                all_prs=[pr50],
            )
        )
        self.assertEqual([a["gh_number"] for a in plan["dispatch_actions"]], [47])
        self.assertEqual(len(plan["skipped_candidates"]), 1)
        self.assertEqual(plan["skipped_candidates"][0]["gh_number"], 48)
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "waiting_deps")

    def test_multica_done_without_merged_pr_does_not_unlock(self) -> None:
        issue46 = make_issue(46, state="OPEN", labels=["task-reviewing"])
        mc10 = {"id": "mc-10", "identifier": "SH-10", "status": "done", "title": "[GH #46] S0-4c"}
        issue47 = make_issue(47, comments=[make_spec_comment(2, depends_on="#46", dependency_gate="merged")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                mc_issues=[mc10],
                todo_gh_issues=[issue47],
                gh_issues_by_num={46: issue46, 47: issue47},
                all_prs=[],
            )
        )
        self.assertEqual(plan["dispatch_actions"], [])
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "waiting_deps")

    def test_pr_merged_into_non_main_branch_does_not_unlock(self) -> None:
        issue46 = make_issue(46, state="OPEN", labels=["task-reviewing"])
        pr_dev = make_pr(51, state="MERGED", base="dev", refs_issue=46)
        issue47 = make_issue(47, comments=[make_spec_comment(1, depends_on="#46", dependency_gate="merged")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                todo_gh_issues=[issue47],
                gh_issues_by_num={46: issue46, 47: issue47},
                all_prs=[pr_dev],
            )
        )
        self.assertEqual(plan["dispatch_actions"], [])
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "waiting_deps")

    def test_missing_pr_base_branch_fails_closed(self) -> None:
        issue46 = make_issue(46, state="OPEN", labels=["task-reviewing"])
        pr_no_base = make_pr(52, state="MERGED", base="", refs_issue=46)
        pr_no_base["baseRefName"] = None
        issue47 = make_issue(47, comments=[make_spec_comment(1, depends_on="#46", dependency_gate="merged")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                todo_gh_issues=[issue47],
                gh_issues_by_num={46: issue46, 47: issue47},
                all_prs=[pr_no_base],
            )
        )
        self.assertEqual(plan["dispatch_actions"], [])
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "waiting_deps")

    def test_accepted_gate_unlocks_only_on_wbs_done_or_completed_close(self) -> None:
        issue46 = make_issue(46, state="CLOSED", state_reason="COMPLETED", labels=["wbs-done"])
        issue48 = make_issue(48, comments=[make_spec_comment(1, depends_on="#46", dependency_gate="accepted")])
        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                todo_gh_issues=[issue48],
                gh_issues_by_num={46: issue46, 48: issue48},
            )
        )
        self.assertEqual([a["gh_number"] for a in plan["dispatch_actions"]], [48])

    def test_not_planned_closed_dep_does_not_unlock(self) -> None:
        issue99 = make_issue(99, state="CLOSED", state_reason="NOT_PLANNED", labels=[])
        issue100 = make_issue(100, comments=[make_spec_comment(1, depends_on="#99", dependency_gate="merged")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                todo_gh_issues=[issue100],
                gh_issues_by_num={99: issue99, 100: issue100},
            )
        )
        self.assertEqual(plan["dispatch_actions"], [])
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "waiting_deps")
        self.assertIn("NOT_PLANNED", plan["skipped_candidates"][0]["reason"])


class CycleLockDedupAndOrphanTests(unittest.TestCase):
    def test_cycle_detection_blocks_self_loop_and_multi_hop_cycles(self) -> None:
        i0 = make_issue(100, comments=[make_spec_comment(1, depends_on="#100")])
        i1 = make_issue(101, comments=[make_spec_comment(1, depends_on="#102")])
        i2 = make_issue(102, comments=[make_spec_comment(1, depends_on="#104")])
        i4 = make_issue(104, comments=[make_spec_comment(1, depends_on="#101")])
        i3 = make_issue(103, comments=[make_spec_comment(1, depends_on="NONE")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                todo_gh_issues=[i0, i1, i2, i3, i4],
                gh_issues_by_num={100: i0, 101: i1, 102: i2, 103: i3, 104: i4},
            )
        )
        self.assertEqual([a["gh_number"] for a in plan["dispatch_actions"]], [103])
        decisions = {s["gh_number"]: s["decision"] for s in plan["skipped_candidates"]}
        self.assertEqual(decisions[100], "cycle_detected")
        self.assertEqual(decisions[101], "cycle_detected")
        self.assertEqual(decisions[102], "cycle_detected")
        self.assertEqual(decisions[104], "cycle_detected")

    def test_shared_locks_serialize_same_tick_and_active_workers(self) -> None:
        # Active running worker SH-5 holds routes.go; #11 (routes.go) must defer,
        # #15 & #16 both want manifest.txt -> only #15 dispatches (worker max=2, 1 active -> 1 free slot)
        mc_active = {"id": "mc-5", "identifier": "SH-5", "number": 5, "status": "in_progress", "title": "[GH #10] S1-1"}
        i10 = make_issue(10, labels=["task-agent-doing"], comments=[make_spec_comment(1, depends_on="NONE", shared_locks="apps/backend/internal/handler/routes.go")])
        i11 = make_issue(11, comments=[make_spec_comment(1, depends_on="NONE", shared_locks="routes.go")])
        i15 = make_issue(15, comments=[make_spec_comment(1, depends_on="NONE", shared_locks="manifest.txt")])
        i16 = make_issue(16, comments=[make_spec_comment(1, depends_on="NONE", shared_locks="manifest.txt")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                worker_tasks=[{"id": "run-5", "status": "running"}],
                mc_issues=[mc_active],
                mc_active_runs_by_issue={"mc-5": [{"id": "run-5", "status": "running"}]},
                todo_gh_issues=[i11, i15, i16],
                gh_issues_by_num={10: i10, 11: i11, 15: i15, 16: i16},
            )
        )
        self.assertEqual([a["gh_number"] for a in plan["dispatch_actions"]], [15])
        skipped = {s["gh_number"]: s["decision"] for s in plan["skipped_candidates"]}
        self.assertEqual(skipped[11], "defer_shared_lock")
        self.assertEqual(skipped[16], "defer_shared_lock")

    def test_phase_a_two_pass_orphan_and_quota_wait_shared_locks(self) -> None:
        # SH-1 (orphan, routes.go) has smaller number than SH-5 (running, routes.go) -> SH-1 must NOT rerun concurrently
        # SH-2 (quota-waiting, manifest.txt) -> keeps manifest.txt reserved so Phase C #15 (manifest.txt) defers!
        mc1 = {"id": "mc-1", "identifier": "SH-1", "number": 1, "status": "in_progress", "title": "[GH #11] orphan"}
        mc2 = {"id": "mc-2", "identifier": "SH-2", "number": 2, "status": "in_progress", "title": "[GH #12] quota"}
        mc5 = {"id": "mc-5", "identifier": "SH-5", "number": 5, "status": "in_progress", "title": "[GH #10] active"}

        gh10 = make_issue(10, labels=["task-agent-doing"], comments=[make_spec_comment(1, depends_on="NONE", shared_locks="routes.go")])
        gh11 = make_issue(11, labels=["task-agent-doing"], comments=[make_spec_comment(1, depends_on="NONE", shared_locks="routes.go")])
        gh12 = make_issue(12, labels=["task-agent-doing"], comments=[make_spec_comment(1, depends_on="NONE", shared_locks="manifest.txt")])
        gh15 = make_issue(15, labels=["task-todo"], comments=[make_spec_comment(1, depends_on="NONE", shared_locks="manifest.txt")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                worker_tasks=[{"id": "run-5", "status": "running"}],
                mc_issues=[mc1, mc2, mc5],
                mc_active_runs_by_issue={"mc-5": [{"id": "run-5", "status": "running"}]},
                mc_runs_by_issue={
                    "mc-1": [{"id": "r1", "status": "timed_out", "error": "timeout"}],
                    "mc-2": [{"id": "r2", "status": "failed", "failure_reason": "agent_error.provider_capacity_or_rate_limit"}],
                },
                todo_gh_issues=[gh15],
                gh_issues_by_num={10: gh10, 11: gh11, 12: gh12, 15: gh15},
            )
        )
        orphan_by_id = {a["mc_identifier"]: a["action"] for a in plan["orphan_actions"]}
        self.assertEqual(orphan_by_id["SH-1"], "defer_orphan_shared_lock")
        self.assertEqual(orphan_by_id["SH-2"], "defer_quota_recover")
        self.assertEqual(plan["dispatch_actions"], [])
        self.assertEqual(plan["skipped_candidates"][0]["gh_number"], 15)
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "defer_shared_lock")

    def test_step3_crash_half_dispatched_todo_recovers_idempotently(self) -> None:
        # GitHub #47 already switched to task-agent-doing in Step 2, MultiCA SH-11 remained todo because Step 3 crashed
        mc11 = {"id": "mc-11", "identifier": "SH-11", "number": 11, "status": "todo", "title": "[GH #47] S0-4d"}
        gh47 = make_issue(47, labels=["task-agent-doing"], comments=[make_spec_comment(1, depends_on="NONE", shared_locks="NONE")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                mc_issues=[mc11],
                mc_active_runs_by_issue={"mc-11": []},
                todo_gh_issues=[],
                gh_issues_by_num={47: gh47},
            )
        )
        self.assertEqual(len(plan["orphan_actions"]), 1)
        self.assertEqual(plan["orphan_actions"][0]["action"], "resume_half_dispatch")
        self.assertEqual(plan["orphan_actions"][0]["mc_identifier"], "SH-11")

        calls: list[list[str]] = []
        with mock.patch.object(
            dispatch,
            "run_cmd",
            side_effect=lambda cmd, **kw: (calls.append(cmd) or subprocess.CompletedProcess(cmd, 0, stdout="ok", stderr="")),
        ):
            results = dispatch.apply_plan(
                plan,
                repo="cumbersun/shiphelm",
                project_id="proj-1",
                gh_issues_by_num={47: gh47},
                dry_run=False,
            )
        self.assertEqual(results[0]["action"], "resume_half_dispatch")
        self.assertEqual(calls, [["multica", "issue", "status", "mc-11", "in_progress"]])

    def test_existing_blocked_multica_prevents_duplicate_and_todo_is_reused(self) -> None:
        i15 = make_issue(15, comments=[make_spec_comment(1, depends_on="NONE")])
        i16 = make_issue(16, comments=[make_spec_comment(1, depends_on="NONE")])
        i17 = make_issue(17, comments=[make_spec_comment(1, depends_on="NONE")])
        mc_blocked = {"id": "mc-12", "identifier": "SH-12", "number": 12, "status": "blocked", "title": "[GH #15] S1-6a"}
        mc_todo = {"id": "mc-13", "identifier": "SH-13", "number": 13, "status": "todo", "title": "[GH #16] S1-7"}
        mc_cancelled = {"id": "mc-14", "identifier": "SH-14", "number": 14, "status": "cancelled", "title": "[GH #17] old"}

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                mc_issues=[mc_blocked, mc_todo, mc_cancelled],
                todo_gh_issues=[i15, i16, i17],
                gh_issues_by_num={15: i15, 16: i16, 17: i17},
            )
        )
        self.assertEqual(
            [(a["gh_number"], a["action"], a["reuse_mc_id"]) for a in plan["dispatch_actions"]],
            [(16, "dispatch_resume_todo", "mc-13"), (17, "dispatch_new", None)],
        )
        self.assertEqual(plan["skipped_candidates"][0]["gh_number"], 15)
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "conflict_existing_blocked")

    def test_orphan_recovery_vs_quota_defer_vs_pass_label_sync(self) -> None:
        # SH-20: quota 429 failure -> must defer to multica-quota-recover.py (0 slot used)
        # SH-21: in_review with VERIFIER_RESULT: PASS & stale task-agent-doing -> sync_label_reviewing, NO rerun
        # SH-22: non-quota crash with 0 attempts -> rerun_orphan (consumes 1 worker slot)
        # SH-23: non-quota crash with 1 prior attempt -> escalate_recovery_failed
        mc20 = {"id": "mc-20", "identifier": "SH-20", "number": 20, "status": "in_progress", "title": "[GH #20] quota"}
        mc21 = {"id": "mc-21", "identifier": "SH-21", "number": 21, "status": "in_review", "title": "[GH #21] passed"}
        mc22 = {"id": "mc-22", "identifier": "SH-22", "number": 22, "status": "in_progress", "title": "[GH #22] crash1"}
        mc23 = {"id": "mc-23", "identifier": "SH-23", "number": 23, "status": "in_progress", "title": "[GH #23] crash2"}

        gh21 = make_issue(21, labels=["task-agent-doing"])
        gh24 = make_issue(24, comments=[make_spec_comment(1, depends_on="NONE")])
        gh25 = make_issue(25, comments=[make_spec_comment(1, depends_on="NONE")])

        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                mc_issues=[mc20, mc21, mc22, mc23],
                mc_runs_by_issue={
                    "mc-20": [{"id": "r20", "status": "failed", "failure_reason": "agent_error.provider_capacity_or_rate_limit"}],
                    "mc-21": [{"id": "r21", "status": "completed"}],
                    "mc-22": [{"id": "r22", "status": "timed_out", "error": "agent timeout"}],
                    "mc-23": [{"id": "r23", "status": "failed", "error": "segfault"}],
                },
                mc_comments_by_issue={
                    "mc-21": [{"created_at": "2026-12-24T05:00:00Z", "content": "VERIFIER_RESULT: PASS"}],
                    "mc-23": [
                        {
                            "created_at": "2026-12-24T04:00:00Z",
                            "content": "DISPATCHER_RECOVERY_ATTEMPT: 1/1 (rerun r23a, prev_status: in_progress)",
                        }
                    ],
                },
                todo_gh_issues=[gh24, gh25],
                gh_issues_by_num={21: gh21, 24: gh24, 25: gh25},
            )
        )
        orphan_by_id = {a["mc_identifier"]: a["action"] for a in plan["orphan_actions"]}
        self.assertEqual(orphan_by_id["SH-20"], "defer_quota_recover")
        self.assertEqual(orphan_by_id["SH-21"], "sync_label_reviewing")
        self.assertEqual(orphan_by_id["SH-22"], "rerun_orphan")
        self.assertEqual(orphan_by_id["SH-23"], "escalate_recovery_failed")

        # Worker max=2; SH-22 orphan rerun took 1 slot -> only #24 dispatched, #25 deferred on slot_full
        self.assertEqual([a["gh_number"] for a in plan["dispatch_actions"]], [24])
        self.assertEqual(plan["skipped_candidates"][0]["gh_number"], 25)
        self.assertEqual(plan["skipped_candidates"][0]["decision"], "defer_slot_full")


class ApplyAtomicityTests(unittest.TestCase):
    def test_empty_dispatch_event_is_deduplicated_by_issue_reason_and_five_minute_bucket(self) -> None:
        candidate = {
            "gh_number": 47,
            "title": "blocked candidate",
            "decision": "waiting_deps",
            "reason": "Issue #43 尚未合并",
        }
        with tempfile.TemporaryDirectory() as tmp:
            event_dir = pathlib.Path(tmp)
            first = dispatch.write_empty_dispatch_events(
                [candidate], event_dir=event_dir,
                now=dt.datetime(2026, 12, 27, 12, 3, 0, tzinfo=dt.timezone.utc),
            )
            second = dispatch.write_empty_dispatch_events(
                [candidate], event_dir=event_dir,
                now=dt.datetime(2026, 12, 27, 12, 4, 59, tzinfo=dt.timezone.utc),
            )
            third = dispatch.write_empty_dispatch_events(
                [candidate], event_dir=event_dir,
                now=dt.datetime(2026, 12, 27, 12, 5, 0, tzinfo=dt.timezone.utc),
            )
            self.assertEqual(first, second)
            self.assertNotEqual(first, third)
            self.assertEqual(len(list(event_dir.glob("*.json"))), 2)

    def test_empty_dispatch_does_not_notify_for_empty_or_capacity_only_candidates(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            event_dir = pathlib.Path(tmp)
            event_dir.mkdir(exist_ok=True)
            self.assertEqual(dispatch.write_empty_dispatch_events([], event_dir=event_dir), [])
            self.assertEqual(
                dispatch.write_empty_dispatch_events(
                    [{"gh_number": 47, "decision": "defer_slot_full", "reason": "No free slots"}],
                    event_dir=event_dir,
                ),
                [],
            )
            self.assertEqual(list(event_dir.iterdir()), [])
    def test_pass_label_sync_is_noop_when_reviewing_label_is_already_exclusive(self) -> None:
        with mock.patch.object(dispatch, "run_cmd", side_effect=AssertionError("label is already synchronized")), mock.patch.object(
            dispatch, "gh_json", side_effect=AssertionError("snapshot already confirms the label")
        ):
            verified = dispatch.set_exclusive_gh_task_label(
                "cumbersun/shiphelm",
                21,
                "task-reviewing",
                {"task-reviewing"},
                dry_run=False,
                verify_after_write=True,
            )

        self.assertTrue(verified)

    def test_pass_label_sync_reads_back_and_reports_confirmation(self) -> None:
        observed: list[list[str]] = []

        def fake_run_cmd(cmd: list[str], **_kwargs):
            observed.append(cmd)
            return subprocess.CompletedProcess(cmd, 0, stdout="ok", stderr="")

        with mock.patch.object(dispatch, "run_cmd", side_effect=fake_run_cmd), mock.patch.object(
            dispatch,
            "gh_json",
            return_value={"labels": [{"name": "task-reviewing"}]},
        ) as readback:
            verified = dispatch.set_exclusive_gh_task_label(
                "cumbersun/shiphelm",
                21,
                "task-reviewing",
                {"task-agent-doing"},
                dry_run=False,
                verify_after_write=True,
            )

        self.assertTrue(verified)
        self.assertEqual(len(observed), 1)
        readback.assert_called_once_with("cumbersun/shiphelm", ["issue", "view", "21", "--json", "labels"])

    def test_pass_label_sync_fails_when_readback_is_stale_or_conflicting(self) -> None:
        command = ["gh", "issue", "edit", "21"]
        with mock.patch.object(
            dispatch, "run_cmd", return_value=subprocess.CompletedProcess(command, 0, stdout="ok", stderr="")
        ), mock.patch.object(dispatch, "gh_json", return_value={"labels": [{"name": "task-agent-doing"}]}):
            with self.assertRaisesRegex(RuntimeError, "was not confirmed"):
                dispatch.set_exclusive_gh_task_label(
                    "cumbersun/shiphelm",
                    21,
                    "task-reviewing",
                    {"task-agent-doing"},
                    dry_run=False,
                    verify_after_write=True,
                )

    def test_apply_executes_three_step_atomic_order(self) -> None:
        gh47 = make_issue(47, labels=["task-todo"], comments=[make_spec_comment(1, depends_on="NONE")])
        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(todo_gh_issues=[gh47], gh_issues_by_num={47: gh47})
        )
        calls: list[list[str]] = []

        def fake_run_cmd(cmd: list[str], *, check: bool = False, input_text: str | None = None):
            calls.append(cmd)
            if cmd[:3] == ["multica", "issue", "create"]:
                return subprocess.CompletedProcess(cmd, 0, stdout='{"id":"mc-99","identifier":"SH-99"}', stderr="")
            return subprocess.CompletedProcess(cmd, 0, stdout="ok", stderr="")

        with mock.patch.object(dispatch, "run_cmd", side_effect=fake_run_cmd), mock.patch.object(
            dispatch,
            "multica_json",
            side_effect=lambda args, input_text=None: (
                calls.append(["multica", *args]) or {"id": "mc-99", "identifier": "SH-99"}
            ),
        ):
            results = dispatch.apply_plan(
                plan,
                repo="cumbersun/shiphelm",
                project_id="proj-1",
                gh_issues_by_num={47: gh47},
                dry_run=False,
            )

        self.assertEqual(len(results), 1)
        self.assertEqual(results[0]["mc_identifier"], "SH-99")
        self.assertEqual(len(calls), 3)
        # Step 1: create todo with --no-start (keep MultiCA default PR auto-complete behavior)
        self.assertEqual(calls[0][:3], ["multica", "issue", "create"])
        self.assertIn("--no-start", calls[0])
        self.assertIn("todo", calls[0])
        self.assertNotIn("--pr-auto-complete", calls[0])
        # Step 2: exclusive GitHub label switch
        self.assertIn("issue", calls[1])
        self.assertIn("--add-label", calls[1])
        self.assertIn("task-agent-doing", calls[1])
        self.assertIn("--remove-label", calls[1])
        self.assertIn("task-todo", calls[1])
        # Step 3: MultiCA status -> in_progress
        self.assertEqual(calls[2], ["multica", "issue", "status", "mc-99", "in_progress"])

    def test_apply_stops_before_in_progress_if_github_label_fails(self) -> None:
        gh47 = make_issue(47, labels=["task-todo"], comments=[make_spec_comment(1, depends_on="NONE")])
        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(todo_gh_issues=[gh47], gh_issues_by_num={47: gh47})
        )
        calls: list[list[str]] = []

        def fake_run_cmd(cmd: list[str], *, check: bool = False, input_text: str | None = None):
            calls.append(cmd)
            return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="gh api error")

        with mock.patch.object(dispatch, "run_cmd", side_effect=fake_run_cmd), mock.patch.object(
            dispatch,
            "multica_json",
            side_effect=lambda args, input_text=None: (
                calls.append(["multica", *args]) or {"id": "mc-99", "identifier": "SH-99"}
            ),
        ):
            with self.assertRaises(RuntimeError):
                dispatch.apply_plan(
                    plan,
                    repo="cumbersun/shiphelm",
                    project_id="proj-1",
                    gh_issues_by_num={47: gh47},
                    dry_run=False,
                )

        # Must stop after Step 2 failure; Step 3 (`in_progress`) is NEVER called
        self.assertEqual(len(calls), 2)
        self.assertFalse(any("in_progress" in c for c in calls))

    def test_apply_dry_run_performs_zero_mutations(self) -> None:
        gh47 = make_issue(47, labels=["task-todo"], comments=[make_spec_comment(1, depends_on="NONE")])
        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(todo_gh_issues=[gh47], gh_issues_by_num={47: gh47})
        )
        with mock.patch.object(dispatch, "run_cmd", side_effect=AssertionError("must not run")), mock.patch.object(
            dispatch, "multica_json", side_effect=AssertionError("must not run")
        ):
            results = dispatch.apply_plan(
                plan,
                repo="cumbersun/shiphelm",
                project_id="proj-1",
                gh_issues_by_num={47: gh47},
                dry_run=True,
            )
        self.assertEqual(len(results), 1)
        self.assertEqual(results[0]["mc_identifier"], "SH-DRY")


    def test_custom_repo_propagates_to_multica_description(self) -> None:
        gh47 = make_issue(47, labels=["task-todo"], comments=[make_spec_comment(1, depends_on="NONE")])
        plan = dispatch.compute_dispatch_plan(
            **base_plan_kwargs(
                todo_gh_issues=[gh47],
                gh_issues_by_num={47: gh47},
                repo="otherorg/shiphelm-fork",
            )
        )
        self.assertIn("issue view 47 --comments", plan["dispatch_actions"][0]["description"])
        self.assertIn("-R otherorg/shiphelm-fork", plan["dispatch_actions"][0]["description"])


class CommonHelpersTests(unittest.TestCase):
    def test_list_all_project_issues_pages_and_stops_on_duplicate_page(self) -> None:
        page1 = {"issues": [{"id": "a"}, {"id": "b"}], "has_more": True}
        page2 = {"issues": [{"id": "c"}], "has_more": False}
        with mock.patch.object(_multica_common, "multica_json", side_effect=[page1, page2]) as m:
            res = _multica_common.list_all_project_issues("proj-1", page_size=2)
        self.assertEqual([x["id"] for x in res], ["a", "b", "c"])
        self.assertEqual(m.call_count, 2)

        # Duplicate page returned repeatedly must terminate immediately instead of infinite loop
        dup = {"issues": [{"id": "a"}, {"id": "b"}], "has_more": True}
        with mock.patch.object(_multica_common, "multica_json", side_effect=[dup, dup, dup]) as m2:
            res2 = _multica_common.list_all_project_issues("proj-1", page_size=2)
        self.assertEqual([x["id"] for x in res2], ["a", "b"])
        self.assertEqual(m2.call_count, 2)

    def test_verifier_pass_ignores_prose_mentions_and_resets_on_human_reject(self) -> None:
        prose_only = [{"created_at": "2026-12-24T01:00:00Z", "content": "当前尚未满足 VERIFIER_RESULT: PASS 条件"}]
        self.assertFalse(_multica_common.has_verifier_pass_since_last_handover(prose_only))

        passed_then_rejected = [
            {"created_at": "2026-12-24T01:00:00Z", "content": "VERIFIER_RESULT: PASS\n通过"},
            {"created_at": "2026-12-24T02:00:00Z", "content": "HUMAN_UAT_REJECT: dev 验收失败"},
        ]
        self.assertFalse(_multica_common.has_verifier_pass_since_last_handover(passed_then_rejected))

        passed_then_blocked = [
            {"created_at": "2026-12-24T01:00:00Z", "content": "VERIFIER_RESULT: PASS"},
            {"created_at": "2026-12-24T02:00:00Z", "content": "VERIFIER_RESULT: BLOCKED"},
        ]
        self.assertFalse(_multica_common.has_verifier_pass_since_last_handover(passed_then_blocked))

    def test_gh_bin_prefers_multica_gh_path_when_present(self) -> None:
        with tempfile.NamedTemporaryFile() as tmp:
            with mock.patch.dict(os.environ, {"MULTICA_GH_PATH": tmp.name}, clear=False):
                self.assertEqual(_multica_common.gh_bin(), tmp.name)
        with mock.patch.dict(os.environ, {"MULTICA_GH_PATH": "/nonexistent/multica-gh-shim"}, clear=False):
            self.assertNotEqual(_multica_common.gh_bin(), "/nonexistent/multica-gh-shim")

    def test_select_primary_mc_issue_ignores_newer_cancelled(self) -> None:
        items = [
            {"id": "mc-1", "status": "done", "updated_at": "2026-12-24T01:00:00Z", "number": 1},
            {"id": "mc-2", "status": "cancelled", "updated_at": "2026-12-24T05:00:00Z", "number": 2},
        ]
        self.assertEqual(_multica_common.select_primary_mc_issue(items)["id"], "mc-1")


if __name__ == "__main__":
    unittest.main()
