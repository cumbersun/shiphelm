#!/usr/bin/env python3
"""
ShipHelm deterministic MultiCA Dispatcher engine (0-token plan + idempotent apply).

Modes:
  dispatch.py plan [--json]          Read-only deterministic snapshot & dispatch plan
  dispatch.py apply [--dry-run]      Execute planned recoveries, label syncs, and dispatches

Design invariants:
1. Full, non-truncated reads: lists GitHub `task-todo` numbers first, then fetches each
   candidate's complete body and comments; fetches MultiCA issues with `--include-closed`.
2. Single source of truth for prerequisites (never conflating PR merge with human UAT):
   - `DEPENDENCY_GATE: merged` (default): satisfied when a linked PR is `MERGED` into `main`
     (or the prerequisite GitHub issue is `CLOSED` with non-NOT_PLANNED reason / has `wbs-done`).
     PR merge unlocks downstream coding only; it does NOT represent human UAT closure.
   - `DEPENDENCY_GATE: accepted`: satisfied only when the prerequisite GitHub issue is
     `CLOSED` (completed) or carries `wbs-done`.
3. Fail-Closed metadata parsing: candidates missing explicit `DEPENDS_ON:` or `SHARED_LOCKS:`
   headers (in the latest `PLAN_SPEC_VERSION` comment, or in the issue body when no `PLAN_SPEC`
   comment exists) are held as `hold_missing_header` and NEVER guessed as dependency-free.
4. Strict separation from 5h quota recovery: quota/429 failures are deferred to
   `scripts/shiphelm/multica-quota-recover.py` and never consume crash recovery attempts.
5. Idempotent 3-step dispatch write order:
   (1) Create MultiCA issue in `todo` with `--no-start` (or reuse an existing `todo` issue);
   (2) Mutually-exclusively switch GitHub label `task-todo` -> `task-agent-doing`;
   (3) Transition MultiCA issue to `in_progress` to trigger `ShipHelm Worker`.
"""

from __future__ import annotations

import argparse
import datetime as dt
import fcntl
import hashlib
import json
import os
import pathlib
import re
import sys
from typing import Any

SCRIPT_DIR = pathlib.Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

from _multica_common import (  # noqa: E402
    ABNORMAL_RUN_STATUSES,
    ACTIVE_RUN_STATUSES,
    AUTO_MERGE_BLOCKED_RE,
    DEFAULT_PROJECT,
    DEFAULT_REPO,
    TASK_LABELS,
    daemon_is_running,
    extract_gh_issue_number,
    gh_bin,
    gh_json,
    has_verifier_pass_since_last_handover,
    is_quota_failure,
    list_all_project_issues,
    multica_json,
    pick_best_pr,
    pr_matches_issue,
    resolve_project_id,
    run_cmd,
    select_primary_mc_issue,
    strip_fenced_code_blocks,
    unwrap_list,
)

DEFAULT_WORKER_AGENT = os.environ.get("MULTICA_WORKER_AGENT", "ShipHelm Worker")
DEFAULT_VERIFIER_AGENT = os.environ.get("MULTICA_VERIFIER_AGENT", "ShipHelm Verifier")
DEFAULT_LOCK_FILE = os.environ.get(
    "SHIPHELM_DISPATCH_LOCK_FILE",
    "/data/home/.local/state/shiphelm-dispatch.lock",
)
DEFAULT_BASE_BRANCH = "main"
DEFAULT_LARK_EVENT_DIR = pathlib.Path("/data/home/.local/state/shiphelm-lark-events")
EMPTY_DISPATCH_DECISIONS = {
    "conflict_existing_blocked",
    "conflict_existing_done",
    "hold_missing_header",
    "cycle_detected",
    "waiting_deps",
    "need_quality_gate_block",
    "defer_shared_lock",
}

PLAN_SPEC_RE = re.compile(r"^\s*PLAN_SPEC_VERSION\s*:\s*(\d+)\b", re.IGNORECASE | re.MULTILINE)
HEADER_KV_RE = re.compile(
    r"^\s*(?:[-*]\s+)?(?:\*\*)?(DEPENDS_ON|DEPENDENCY_GATE|SHARED_LOCKS|TASK_TYPE|LANE)(?:\*\*)?\s*[:：]\s*(.*?)\s*$",
    re.IGNORECASE,
)
NONE_TOKENS = {"none", "无", "n/a", "na"}
VALID_GATES = {"merged", "accepted"}
DEP_HINT_RE = re.compile(r"(前置依赖|前置|依赖|等待|先完成|合入)")
ISSUE_REF_RE = re.compile(r"#(\d+)")

HIGH_CONTENTION_TOKENS = (
    "routes.go",
    "service_context.go",
    "go.mod",
    "go.sum",
    "pnpm-workspace.yaml",
    "pnpm-lock.yaml",
    "manifest.txt",
    "packages/",
    "makefile",
    "pr-checks.yml",
    "docker-compose.yml",
)

CANONICAL_LOCK_BASENAMES = {
    "routes.go",
    "service_context.go",
    "pnpm-workspace.yaml",
    "pnpm-lock.yaml",
    "manifest.txt",
    "pr-checks.yml",
    "docker-compose.yml",
}

GOAL_MARKERS = ("目标", "背景", "现象", "goal", "background", "WBS")
SCOPE_MARKERS = ("允许修改", "生效授权范围", "修改目录", "范围", "scope")
ACCEPTANCE_MARKERS = ("验收场景", "验收要点", "验收标准", "acceptance")


def utc_now() -> dt.datetime:
    return dt.datetime.now(dt.timezone.utc)


def to_iso(ts: dt.datetime) -> str:
    return ts.astimezone(dt.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def parse_iso(value: str | None) -> dt.datetime | None:
    if not value:
        return None
    try:
        return dt.datetime.fromisoformat(value.replace("Z", "+00:00")).astimezone(dt.timezone.utc)
    except ValueError:
        return None


def recent_automerge_requeue(
    comments: list[dict[str, Any]],
    latest_run: dict[str, Any],
    now: dt.datetime,
    grace_seconds: int = 600,
) -> bool:
    """Detect a just-requeued Worker whose workflow has not registered an active run yet."""
    latest_completed = parse_iso(str(latest_run.get("completed_at") or ""))
    if latest_completed is None:
        return False
    for comment in comments or []:
        content = str(comment.get("content") or comment.get("body") or "")
        if not AUTO_MERGE_BLOCKED_RE.search(content):
            continue
        created = parse_iso(str(comment.get("created_at") or comment.get("createdAt") or ""))
        if created is None:
            continue
        if created + dt.timedelta(seconds=2) < latest_completed:
            continue
        if (now - created).total_seconds() <= grace_seconds and created <= now + dt.timedelta(seconds=5):
            return True
    return False


def _top_header_block(text: str) -> str:
    """Return lines before the first Markdown heading (# ...) after stripping fenced code blocks."""
    cleaned = strip_fenced_code_blocks(text)
    head_lines: list[str] = []
    for line in cleaned.splitlines():
        if re.match(r"^\s*#{1,6}\s+", line):
            break
        if line.lstrip().startswith(">"):
            continue
        head_lines.append(line)
    return "\n".join(head_lines)


def extract_latest_plan_spec(comments: list[dict[str, Any]]) -> tuple[int, dict[str, Any]] | None:
    """Return (version, comment) for the latest PLAN_SPEC_VERSION comment, or None."""
    candidates: list[tuple[int, str, int, dict[str, Any]]] = []
    for idx, comment in enumerate(comments or []):
        header_block = _top_header_block(str(comment.get("body") or ""))
        match = PLAN_SPEC_RE.search(header_block)
        if not match:
            continue
        version = int(match.group(1))
        created = str(comment.get("createdAt") or comment.get("created_at") or "")
        candidates.append((version, created, idx, comment))
    if not candidates:
        return None
    candidates.sort(key=lambda item: (item[0], item[1], item[2]))
    best = candidates[-1]
    return best[0], best[3]


def _extract_header_map(text: str, *, stop_at_heading: bool) -> dict[str, str]:
    cleaned = strip_fenced_code_blocks(text)
    headers: dict[str, str] = {}
    for line in cleaned.splitlines():
        if stop_at_heading and re.match(r"^\s*#{1,6}\s+", line):
            break
        if line.lstrip().startswith(">"):
            continue
        match = HEADER_KV_RE.match(line)
        if not match:
            continue
        key = match.group(1).upper()
        val = match.group(2).strip()
        if key not in headers:
            headers[key] = val
    return headers


def _strip_inline_comment(value: str) -> str:
    # Remove trailing shell-style comment ("# ...") only when preceded by whitespace and not "#<digits>"
    return re.sub(r"\s+#(?!\d).*$", "", value).strip()


def _normalize_scalar_token(value: str) -> str:
    cleaned = _strip_inline_comment(value)
    cleaned = re.sub(r"[（(][^）)]*[）)]", "", cleaned).strip()
    cleaned = cleaned.strip("`'\" ").strip()
    return cleaned.lower()


def parse_depends_on_value(raw: str) -> tuple[list[int] | None, str | None]:
    """Parse DEPENDS_ON header strictly. Returns (dep_numbers, error_message)."""
    cleaned = _strip_inline_comment(raw)
    if not cleaned:
        return None, "DEPENDS_ON value is empty"
    if _normalize_scalar_token(cleaned) in NONE_TOKENS:
        return [], None

    tokens = [tok.strip() for tok in re.split(r"[,，、;；]+", cleaned) if tok.strip()]
    if not tokens:
        return None, "DEPENDS_ON contains no valid entries"

    deps: list[int] = []
    seen: set[int] = set()
    for token in tokens:
        no_paren = re.sub(r"[（(][^）)]*[）)]", "", token).strip().strip("`'\" ")
        if no_paren.lower() in NONE_TOKENS:
            return None, f"DEPENDS_ON mixes NONE with other entries: {raw!r}"
        refs = ISSUE_REF_RE.findall(no_paren)
        if not refs:
            return None, f"DEPENDS_ON entry lacks #<number>: {token!r}"
        remainder = ISSUE_REF_RE.sub("", no_paren)
        remainder = re.sub(r"[\s/`'\"·\-+]+", "", remainder)
        if remainder:
            return None, f"DEPENDS_ON entry has unparseable text {remainder!r} in {token!r}"
        for ref in refs:
            num = int(ref)
            if num not in seen:
                seen.add(num)
                deps.append(num)
    return deps, None


def normalize_lock_token(token: str) -> str:
    tok = re.sub(r"[（(][^）)]*[）)]", "", token).strip().strip("`'\" ").lower()
    tok = tok.lstrip("./")
    basename = tok.rsplit("/", 1)[-1]
    if basename in CANONICAL_LOCK_BASENAMES:
        return basename
    return tok


def parse_shared_locks_value(raw: str) -> tuple[list[str] | None, str | None]:
    """Parse SHARED_LOCKS header strictly. Returns (normalized_locks, error_message)."""
    cleaned = _strip_inline_comment(raw)
    if not cleaned:
        return None, "SHARED_LOCKS value is empty"
    if _normalize_scalar_token(cleaned) in NONE_TOKENS:
        return [], None

    tokens = [normalize_lock_token(tok) for tok in re.split(r"[,，、;；]+", cleaned)]
    tokens = [tok for tok in tokens if tok]
    if not tokens:
        return None, "SHARED_LOCKS contains no valid entries"
    if any(tok in NONE_TOKENS for tok in tokens):
        return None, f"SHARED_LOCKS mixes NONE with other entries: {raw!r}"

    deduped: list[str] = []
    seen: set[str] = set()
    for tok in tokens:
        if tok not in seen:
            seen.add(tok)
            deduped.append(tok)
    return deduped, None


def extract_dep_hints(body: str, comments: list[dict[str, Any]]) -> list[str]:
    hints: list[str] = []
    sources = [body]
    latest_spec = extract_latest_plan_spec(comments)
    if latest_spec:
        sources.append(str(latest_spec[1].get("body") or ""))
    for src in sources:
        for line in (src or "").splitlines():
            stripped = line.strip()
            if stripped and DEP_HINT_RE.search(stripped) and "#" in stripped:
                hints.append(stripped[:160])
                if len(hints) >= 5:
                    return hints
    return hints


def parse_task_metadata(gh_issue: dict[str, Any]) -> dict[str, Any]:
    """
    Parse structured dispatch metadata from latest PLAN_SPEC comment (preferred)
    or issue body (when no PLAN_SPEC comment exists). Strictly Fail-Closed.
    """
    body = str(gh_issue.get("body") or "")
    comments = list(gh_issue.get("comments") or [])
    latest_spec = extract_latest_plan_spec(comments)

    if latest_spec is not None:
        spec_version, spec_comment = latest_spec
        source = f"PLAN_SPEC_VERSION:{spec_version}"
        headers = _extract_header_map(str(spec_comment.get("body") or ""), stop_at_heading=True)
    else:
        spec_version = None
        source = "issue_body"
        headers = _extract_header_map(body, stop_at_heading=False)

    missing_fields: list[str] = []
    parse_errors: list[str] = []

    depends_on: list[int] | None = None
    if "DEPENDS_ON" not in headers:
        missing_fields.append("DEPENDS_ON")
    else:
        depends_on, err = parse_depends_on_value(headers["DEPENDS_ON"])
        if err:
            parse_errors.append(err)

    shared_locks: list[str] | None = None
    if "SHARED_LOCKS" not in headers:
        missing_fields.append("SHARED_LOCKS")
    else:
        shared_locks, err = parse_shared_locks_value(headers["SHARED_LOCKS"])
        if err:
            parse_errors.append(err)

    gate_raw = _normalize_scalar_token(headers.get("DEPENDENCY_GATE", "merged"))
    if not gate_raw:
        gate_raw = "merged"
    if gate_raw not in VALID_GATES:
        parse_errors.append(f"DEPENDENCY_GATE must be one of {sorted(VALID_GATES)}, got {gate_raw!r}")
        dependency_gate = None
    else:
        dependency_gate = gate_raw

    valid = not missing_fields and not parse_errors and depends_on is not None and shared_locks is not None
    return {
        "valid": valid,
        "source": source,
        "plan_spec_version": spec_version,
        "task_type": headers.get("TASK_TYPE"),
        "lane": headers.get("LANE"),
        "depends_on": depends_on if depends_on is not None else [],
        "dependency_gate": dependency_gate or "merged",
        "shared_locks": shared_locks if shared_locks is not None else [],
        "missing_fields": missing_fields,
        "parse_errors": parse_errors,
        "dep_hints": [] if valid else extract_dep_hints(body, comments),
    }


def extract_active_locks_for_issue(
    gh_issue: dict[str, Any] | None,
    mc_issue: dict[str, Any] | None,
) -> set[str]:
    """
    Determine shared locks held by an actively running MultiCA issue.
    Prefer explicit SHARED_LOCKS header; fall back to known high-contention filenames
    mentioned on explicit shared-file lines for legacy in-flight issues.
    """
    locks: set[str] = set()
    if gh_issue:
        meta = parse_task_metadata(gh_issue)
        if "SHARED_LOCKS" not in meta["missing_fields"] and not any(
            "SHARED_LOCKS" in err for err in meta["parse_errors"]
        ):
            return set(meta["shared_locks"])

    # Fallback for legacy running issues without SHARED_LOCKS header
    texts: list[str] = []
    if gh_issue:
        latest_spec = extract_latest_plan_spec(list(gh_issue.get("comments") or []))
        if latest_spec:
            texts.append(str(latest_spec[1].get("body") or ""))
        texts.append(str(gh_issue.get("body") or ""))
    if mc_issue:
        texts.append(str(mc_issue.get("description") or ""))

    for text in texts:
        for line in text.splitlines():
            low = line.lower()
            if "涉及" in line and "共享" in line:
                if any(neg in line for neg in ("无计划", "：无", ":无", "：无。", ": 无")):
                    continue
                for token in HIGH_CONTENTION_TOKENS:
                    if token in low:
                        locks.add(token)
    return locks


def check_quality_gate(gh_issue: dict[str, Any]) -> list[str]:
    """Verify minimum required sections (goal, scope, acceptance) exist."""
    body = str(gh_issue.get("body") or "")
    latest_spec = extract_latest_plan_spec(list(gh_issue.get("comments") or []))
    spec_body = str(latest_spec[1].get("body") or "") if latest_spec else ""
    combined = f"{body}\n{spec_body}"
    low = combined.lower()

    missing: list[str] = []
    if not any(m.lower() in low for m in GOAL_MARKERS):
        missing.append("goal")
    if not any(m.lower() in low for m in SCOPE_MARKERS):
        missing.append("scope")
    if not any(m.lower() in low for m in ACCEPTANCE_MARKERS):
        missing.append("acceptance")
    return missing


def evaluate_dependency(
    dep_num: int,
    gate: str,
    gh_issues_by_num: dict[int, dict[str, Any]],
    all_prs: list[dict[str, Any]],
    mc_by_gh: dict[int, list[dict[str, Any]]],
    base_branch: str = DEFAULT_BASE_BRANCH,
) -> dict[str, Any]:
    """
    Evaluate whether prerequisite GitHub issue `#dep_num` satisfies `gate`.

    - `merged`: linked PR is MERGED into `base_branch`, OR GitHub issue is CLOSED (completed) / has `wbs-done`.
      PR merge unlocks downstream code dependency ONLY and never implies human UAT closure.
    - `accepted`: GitHub issue is CLOSED (completed) OR has `wbs-done`.
    """
    dep_issue = gh_issues_by_num.get(dep_num)
    if dep_issue is None:
        return {
            "issue": dep_num,
            "gate": gate,
            "satisfied": False,
            "gh_state": "UNKNOWN",
            "gh_labels": [],
            "merged_pr": None,
            "reason": f"prerequisite GitHub issue #{dep_num} not found",
        }

    gh_state = str(dep_issue.get("state") or "UNKNOWN").upper()
    state_reason = str(dep_issue.get("stateReason") or "").upper()
    labels = sorted(
        str(lbl.get("name"))
        for lbl in (dep_issue.get("labels") or [])
        if isinstance(lbl, dict) and lbl.get("name")
    )
    label_set = set(labels)
    has_wbs_done = "wbs-done" in label_set
    is_closed_completed = gh_state == "CLOSED" and state_reason != "NOT_PLANNED"
    is_accepted = has_wbs_done or is_closed_completed

    mc_idents = [
        str(item.get("identifier"))
        for item in (mc_by_gh.get(dep_num) or [])
        if item.get("identifier")
    ]
    merged_prs: list[dict[str, Any]] = []
    for pr in all_prs:
        if str(pr.get("state") or "").upper() != "MERGED":
            continue
        pr_base = str(pr.get("baseRefName") or "")
        if pr_base != base_branch:
            continue
        matched = pr_matches_issue(pr, dep_num, None) or any(
            pr_matches_issue(pr, dep_num, ident) for ident in mc_idents
        )
        if matched:
            merged_prs.append(pr)

    merged_prs.sort(key=lambda p: (str(p.get("mergedAt") or ""), int(p.get("number") or 0)), reverse=True)
    merged_pr_num = int(merged_prs[0]["number"]) if merged_prs else None

    if gh_state == "CLOSED" and state_reason == "NOT_PLANNED" and not has_wbs_done:
        return {
            "issue": dep_num,
            "gate": gate,
            "satisfied": False,
            "gh_state": gh_state,
            "gh_labels": labels,
            "merged_pr": merged_pr_num,
            "reason": f"prerequisite #{dep_num} closed as NOT_PLANNED",
        }

    if gate == "accepted":
        satisfied = is_accepted
        reason = (
            f"#{dep_num} human-accepted (state={gh_state}, wbs-done={has_wbs_done})"
            if satisfied
            else f"#{dep_num} awaits human acceptance (state={gh_state}, labels={labels}, merged_pr={merged_pr_num})"
        )
    else:
        satisfied = bool(merged_pr_num is not None or is_accepted)
        if merged_pr_num is not None:
            reason = f"#{dep_num} PR #{merged_pr_num} MERGED into {base_branch}"
        elif is_accepted:
            reason = f"#{dep_num} closed/wbs-done (state={gh_state})"
        else:
            reason = f"#{dep_num} not merged into {base_branch} yet (state={gh_state}, labels={labels})"

    return {
        "issue": dep_num,
        "gate": gate,
        "satisfied": satisfied,
        "gh_state": gh_state,
        "gh_labels": labels,
        "merged_pr": merged_pr_num,
        "reason": reason,
    }


def detect_cycles(dep_graph: dict[int, list[int]]) -> dict[int, list[int]]:
    """
    Detect cycles in a directed dependency graph `node -> [deps]`.
    Returns mapping of `node -> cycle_path` for every node in or reaching a cycle.
    """
    state: dict[int, int] = {}  # 0=unvisited, 1=visiting, 2=visited
    stack: list[int] = []
    stack_pos: dict[int, int] = {}
    cycle_info: dict[int, list[int]] = {}

    def dfs(node: int) -> list[int] | None:
        if node in cycle_info:
            return cycle_info[node]
        st = state.get(node, 0)
        if st == 2:
            return None
        if st == 1:
            idx = stack_pos[node]
            return stack[idx:] + [node]

        state[node] = 1
        stack_pos[node] = len(stack)
        stack.append(node)

        found_cycle: list[int] | None = None
        for dep in dep_graph.get(node, []):
            res = dfs(dep)
            if res is not None:
                found_cycle = res
                break

        stack.pop()
        stack_pos.pop(node, None)
        state[node] = 2
        if found_cycle is not None:
            cycle_info[node] = found_cycle
        return found_cycle

    for n in sorted(dep_graph.keys()):
        if state.get(n, 0) == 0:
            dfs(n)
    return cycle_info


def count_recovery_attempts_in_current_phase(comments: list[dict[str, Any]], current_status: str) -> int:
    """Count DISPATCHER_RECOVERY_ATTEMPT comments since the last stage transition/handover."""
    ordered = sorted(comments or [], key=lambda c: str(c.get("created_at") or ""))
    attempts = 0
    for comment in ordered:
        content = str(comment.get("content") or "")
        # Reset phase counter when a new handover or verifier decision occurs
        if (
            "VERIFIER_RESULT:" in content
            or "HUMAN_UAT_REJECT:" in content
            or ("head_sha" in content and "pr_number" in content)
        ):
            attempts = 0
        if "DISPATCHER_RECOVERY_ATTEMPT:" in content:
            if f"prev_status: {current_status}" in content or "prev_status:" not in content:
                attempts += 1
    return attempts


def build_multica_description(
    gh_issue: dict[str, Any],
    meta: dict[str, Any],
    dep_results: list[dict[str, Any]],
    *,
    repo: str = DEFAULT_REPO,
) -> str:
    gh_num = gh_issue["number"]
    gh_url = gh_issue.get("url") or f"https://github.com/{repo}/issues/{gh_num}"
    title = gh_issue.get("title") or ""

    if dep_results:
        dep_summary = ", ".join(
            f"#{d['issue']}({('PR#' + str(d['merged_pr']) + ' MERGED') if d['merged_pr'] else d['gh_state']})"
            for d in dep_results
        )
    else:
        dep_summary = "NONE"

    locks_summary = ", ".join(meta["shared_locks"]) if meta["shared_locks"] else "NONE"
    spec_str = f"v{meta['plan_spec_version']}" if meta["plan_spec_version"] is not None else "none (issue_body)"

    audit_lines = [
        f"GitHub Issue: {gh_url}",
        "",
        "<!-- DISPATCH_AUDIT -->",
        f"- `DISPATCH_AUDIT`: `plan_spec={spec_str}` | `gate={meta['dependency_gate']}` | `deps=[{dep_summary}]` | `shared_locks=[{locks_summary}]`",
        "",
        "## 执行要求（Worker 必读）",
        f"1. 先运行 `\"${{MULTICA_GH_PATH:-/usr/bin/gh}}\" -R {repo} issue view {gh_num} --comments` 读取完整正文与最新 `PLAN_SPEC_VERSION` 评论（若存在，以最新 `PLAN_SPEC` 的 `TASK_TYPE`、生效授权范围与 WBS 为基准）。",
        "2. 按实际改动路径先阅读仓库根 `AGENTS.md`、`.codex/rules/doc-rule.md`、`.codex/rules/code-rule.md` 及命中模块 `AGENTS.md`。",
        f"3. 推送分支并创建/更新指向 `main` 的 PR，正文写 `Refs #{gh_num}`（严禁写 `Closes/Fixes/Resolves` 自动关单）。",
        "4. 在 PR 正文与 MultiCA 交接评论中提供「小白可直接照做」的人类验收步骤（前置准备、可复制命令/操作路径、预期结果）。",
        "",
        f"## 原始任务摘要（GH #{gh_num}: {title}）",
        str(gh_issue.get("body") or "").strip(),
    ]
    return "\n".join(audit_lines).strip() + "\n"


def compute_dispatch_plan(
    *,
    now: dt.datetime,
    worker_agent: dict[str, Any],
    verifier_agent: dict[str, Any],
    worker_tasks: list[dict[str, Any]],
    verifier_tasks: list[dict[str, Any]],
    mc_issues: list[dict[str, Any]],
    mc_active_runs_by_issue: dict[str, list[dict[str, Any]]],
    mc_runs_by_issue: dict[str, list[dict[str, Any]]],
    mc_comments_by_issue: dict[str, list[dict[str, Any]]],
    todo_gh_issues: list[dict[str, Any]],
    gh_issues_by_num: dict[int, dict[str, Any]],
    all_prs: list[dict[str, Any]],
    repo: str = DEFAULT_REPO,
    base_branch: str = DEFAULT_BASE_BRANCH,
    completed_grace_seconds: int = 120,
) -> dict[str, Any]:
    """
    Pure, deterministic scheduling computation over an already-fetched snapshot.
    Zero external I/O so it is 100% reproducible and unit-testable.
    """
    worker_max = int(worker_agent.get("max_concurrent_tasks") or 2)
    verifier_max = int(verifier_agent.get("max_concurrent_tasks") or 1)
    active_worker_runs = sum(1 for t in worker_tasks if t.get("status") in ACTIVE_RUN_STATUSES)
    active_verifier_runs = sum(1 for t in verifier_tasks if t.get("status") in ACTIVE_RUN_STATUSES)

    free_worker_slots = max(0, worker_max - active_worker_runs)
    free_verifier_slots = max(0, verifier_max - active_verifier_runs)

    # Index MultiCA issues by linked GitHub issue number
    mc_by_gh: dict[int, list[dict[str, Any]]] = {}
    for mc in mc_issues:
        gh_num = extract_gh_issue_number(mc)
        if gh_num is not None:
            mc_by_gh.setdefault(gh_num, []).append(mc)

    # Phase A (Two-pass):
    # Pass 1: collect shared locks held by all in-flight / quota-waiting / grace-period workers
    #         and identify orphan recoveries + half-dispatched `todo` issues (Step 3 crash recovery).
    orphan_actions: list[dict[str, Any]] = []
    active_locks: set[str] = set()
    pending_worker_recoveries: list[dict[str, Any]] = []
    pending_half_dispatches: list[dict[str, Any]] = []

    for mc in sorted(mc_issues, key=lambda x: int(x.get("number") or 0)):
        status = str(mc.get("status") or "")
        if status not in {"in_progress", "in_review", "todo"}:
            continue
        mc_id = str(mc["id"])
        ident = str(mc.get("identifier") or mc_id[:8])
        gh_num = extract_gh_issue_number(mc)
        gh_issue = gh_issues_by_num.get(gh_num) if gh_num is not None else None
        active_runs = mc_active_runs_by_issue.get(mc_id) or []

        if status == "todo":
            # Detect half-dispatched tasks where Step 2 switched GitHub -> task-agent-doing
            # but Step 3 (MultiCA -> in_progress) crashed before completing.
            if active_runs or gh_issue is None:
                continue
            gh_state = str(gh_issue.get("state") or "").upper()
            gh_labels = {
                str(l.get("name"))
                for l in (gh_issue.get("labels") or [])
                if isinstance(l, dict) and l.get("name")
            }
            if gh_state == "OPEN" and "task-agent-doing" in gh_labels:
                pending_half_dispatches.append(
                    {
                        "mc_id": mc_id,
                        "mc_identifier": ident,
                        "gh_number": gh_num,
                        "locks": extract_active_locks_for_issue(gh_issue, mc),
                    }
                )
            continue

        if status == "in_progress" and active_runs:
            active_locks.update(extract_active_locks_for_issue(gh_issue, mc))
            continue

        if active_runs:
            continue

        comments = mc_comments_by_issue.get(mc_id) or []
        if status == "in_review" and has_verifier_pass_since_last_handover(comments):
            if gh_issue is not None:
                gh_labels = {
                    str(l.get("name"))
                    for l in (gh_issue.get("labels") or [])
                    if isinstance(l, dict) and l.get("name")
                }
                if "task-agent-doing" in gh_labels and "task-reviewing" not in gh_labels and "wbs-done" not in gh_labels:
                    orphan_actions.append(
                        {
                            "action": "sync_label_reviewing",
                            "mc_id": mc_id,
                            "mc_identifier": ident,
                            "gh_number": gh_num,
                            "reason": "VERIFIER_RESULT: PASS already present; sync GitHub task-agent-doing -> task-reviewing",
                        }
                    )
            continue

        runs = mc_runs_by_issue.get(mc_id) or []
        if not runs:
            if status == "in_progress":
                active_locks.update(extract_active_locks_for_issue(gh_issue, mc))
            orphan_actions.append(
                {
                    "action": "orphan_no_runs",
                    "mc_id": mc_id,
                    "mc_identifier": ident,
                    "gh_number": gh_num,
                    "status": status,
                    "reason": "Issue is in_progress/in_review with zero runs recorded",
                }
            )
            continue

        latest_run = runs[0]
        latest_status = str(latest_run.get("status") or "")
        if is_quota_failure(latest_run):
            if status == "in_progress":
                # Keep shared locks reserved while quota-recover waits to resume this Worker
                active_locks.update(extract_active_locks_for_issue(gh_issue, mc))
            orphan_actions.append(
                {
                    "action": "defer_quota_recover",
                    "mc_id": mc_id,
                    "mc_identifier": ident,
                    "gh_number": gh_num,
                    "run_id": latest_run.get("id"),
                    "reason": "5h quota/rate-limit failure; handled exclusively by multica-quota-recover.py",
                }
            )
            continue

        is_abnormal = latest_status in ABNORMAL_RUN_STATUSES
        if not is_abnormal and latest_status == "completed":
            completed_dt = parse_iso(latest_run.get("completed_at"))
            if completed_dt is not None and (now - completed_dt).total_seconds() >= completed_grace_seconds:
                is_abnormal = True
            elif status == "in_progress":
                # Still within workflow handoff grace period; keep locks reserved
                active_locks.update(extract_active_locks_for_issue(gh_issue, mc))

        if (
            is_abnormal
            and status == "in_progress"
            and latest_status == "completed"
            and recent_automerge_requeue(comments, latest_run, now)
        ):
            # AutoMerge just returned this issue to in_progress; avoid spawning a
            # second Worker while the workflow's new run is still being registered.
            active_locks.update(extract_active_locks_for_issue(gh_issue, mc))
            continue

        if not is_abnormal:
            continue

        attempts = count_recovery_attempts_in_current_phase(comments, status)
        role = "worker" if status == "in_progress" else "verifier"
        if attempts < 1:
            if role == "worker":
                pending_worker_recoveries.append(
                    {
                        "mc_id": mc_id,
                        "mc_identifier": ident,
                        "gh_number": gh_num,
                        "status": status,
                        "run_id": latest_run.get("id"),
                        "latest_run_status": latest_status,
                        "locks": extract_active_locks_for_issue(gh_issue, mc),
                    }
                )
            elif free_verifier_slots > 0:
                free_verifier_slots -= 1
                orphan_actions.append(
                    {
                        "action": "rerun_orphan",
                        "mc_id": mc_id,
                        "mc_identifier": ident,
                        "gh_number": gh_num,
                        "status": status,
                        "role": role,
                        "run_id": latest_run.get("id"),
                        "latest_run_status": latest_status,
                        "attempt": "1/1",
                        "reason": f"Orphan {status} issue with no active run (latest run {latest_status})",
                    }
                )
            else:
                orphan_actions.append(
                    {
                        "action": "defer_orphan_slot_full",
                        "mc_id": mc_id,
                        "mc_identifier": ident,
                        "gh_number": gh_num,
                        "status": status,
                        "role": role,
                        "run_id": latest_run.get("id"),
                        "reason": f"No free {role} slot available for orphan recovery",
                    }
                )
        else:
            orphan_actions.append(
                {
                    "action": "escalate_recovery_failed",
                    "mc_id": mc_id,
                    "mc_identifier": ident,
                    "gh_number": gh_num,
                    "status": status,
                    "role": role,
                    "run_id": latest_run.get("id"),
                    "latest_run_status": latest_status,
                    "gh_target_label": "task-failed",
                    "reason": f"Automatic recovery already attempted ({attempts}/1) and latest run ended as {latest_status}",
                }
            )

    # Pass 2: Enforce shared-lock & slot discipline for Worker orphan reruns and half-dispatches
    deferred_worker_locks: set[str] = set()
    for item in pending_half_dispatches:
        cand_locks = item["locks"]
        conflicts = sorted(cand_locks & active_locks)
        if conflicts:
            deferred_worker_locks.update(cand_locks)
            orphan_actions.append(
                {
                    "action": "defer_half_dispatch_lock",
                    "mc_id": item["mc_id"],
                    "mc_identifier": item["mc_identifier"],
                    "gh_number": item["gh_number"],
                    "conflicting_locks": conflicts,
                    "reason": f"Half-dispatched todo issue awaits shared locks: {', '.join(conflicts)}",
                }
            )
        elif free_worker_slots <= 0:
            deferred_worker_locks.update(cand_locks)
            orphan_actions.append(
                {
                    "action": "defer_half_dispatch_slot_full",
                    "mc_id": item["mc_id"],
                    "mc_identifier": item["mc_identifier"],
                    "gh_number": item["gh_number"],
                    "reason": "Half-dispatched todo issue awaits free worker slot",
                }
            )
        else:
            free_worker_slots -= 1
            active_locks.update(cand_locks)
            orphan_actions.append(
                {
                    "action": "resume_half_dispatch",
                    "mc_id": item["mc_id"],
                    "mc_identifier": item["mc_identifier"],
                    "gh_number": item["gh_number"],
                    "reason": "GitHub is task-agent-doing while MultiCA remained todo; completing Step 3 -> in_progress",
                }
            )

    for item in pending_worker_recoveries:
        cand_locks = item["locks"]
        conflicts = sorted(cand_locks & active_locks)
        if conflicts:
            deferred_worker_locks.update(cand_locks)
            orphan_actions.append(
                {
                    "action": "defer_orphan_shared_lock",
                    "mc_id": item["mc_id"],
                    "mc_identifier": item["mc_identifier"],
                    "gh_number": item["gh_number"],
                    "status": item["status"],
                    "role": "worker",
                    "run_id": item["run_id"],
                    "conflicting_locks": conflicts,
                    "reason": f"Orphan worker recovery deferred by shared locks: {', '.join(conflicts)}",
                }
            )
        elif free_worker_slots <= 0:
            deferred_worker_locks.update(cand_locks)
            orphan_actions.append(
                {
                    "action": "defer_orphan_slot_full",
                    "mc_id": item["mc_id"],
                    "mc_identifier": item["mc_identifier"],
                    "gh_number": item["gh_number"],
                    "status": item["status"],
                    "role": "worker",
                    "run_id": item["run_id"],
                    "reason": "No free worker slot available for orphan recovery",
                }
            )
        else:
            free_worker_slots -= 1
            active_locks.update(cand_locks)
            orphan_actions.append(
                {
                    "action": "rerun_orphan",
                    "mc_id": item["mc_id"],
                    "mc_identifier": item["mc_identifier"],
                    "gh_number": item["gh_number"],
                    "status": item["status"],
                    "role": "worker",
                    "run_id": item["run_id"],
                    "latest_run_status": item["latest_run_status"],
                    "attempt": "1/1",
                    "reason": f"Orphan {item['status']} issue with no active run (latest run {item['latest_run_status']})",
                }
            )

    # Reserve locks of deferred in-flight/half-dispatched workers so Phase C cannot jump ahead on same lock
    active_locks.update(deferred_worker_locks)

    # Phase B: Parse metadata & detect cycles across all open task-todo candidates and open deps
    meta_by_num: dict[int, dict[str, Any]] = {}
    dep_graph: dict[int, list[int]] = {}
    for num, issue in gh_issues_by_num.items():
        if str(issue.get("state") or "").upper() != "OPEN":
            continue
        meta = parse_task_metadata(issue)
        meta_by_num[num] = meta
        if meta["valid"]:
            dep_graph[num] = list(meta["depends_on"])

    cycles = detect_cycles(dep_graph)

    # Phase C: Evaluate each open GitHub task-todo candidate deterministically
    dispatch_actions: list[dict[str, Any]] = []
    reconcile_actions: list[dict[str, Any]] = []
    skipped_candidates: list[dict[str, Any]] = []

    for gh_issue in sorted(todo_gh_issues, key=lambda i: int(i["number"])):
        gh_num = int(gh_issue["number"])
        title = str(gh_issue.get("title") or "")
        meta = meta_by_num.get(gh_num) or parse_task_metadata(gh_issue)

        # 1. Existing MultiCA issue deduplication
        existing_mc = select_primary_mc_issue(mc_by_gh.get(gh_num) or [])
        reuse_mc_id: str | None = None
        reuse_mc_ident: str | None = None

        if existing_mc is not None:
            ex_status = str(existing_mc.get("status") or "")
            ex_id = str(existing_mc["id"])
            ex_ident = str(existing_mc.get("identifier") or ex_id[:8])
            if ex_status in {"in_progress", "in_review"}:
                mc_comments = mc_comments_by_issue.get(ex_id) or []
                target_label = (
                    "task-reviewing"
                    if ex_status == "in_review" and has_verifier_pass_since_last_handover(mc_comments)
                    else "task-agent-doing"
                )
                reconcile_actions.append(
                    {
                        "action": "reconcile_existing_label",
                        "gh_number": gh_num,
                        "mc_id": ex_id,
                        "mc_identifier": ex_ident,
                        "mc_status": ex_status,
                        "gh_target_label": target_label,
                        "reason": f"Linked MultiCA {ex_ident} already in {ex_status}; reconcile GitHub label without creating duplicate",
                    }
                )
                continue
            if ex_status == "blocked":
                skipped_candidates.append(
                    {
                        "gh_number": gh_num,
                        "title": title,
                        "decision": "conflict_existing_blocked",
                        "mc_identifier": ex_ident,
                        "reason": f"Existing MultiCA issue {ex_ident} is blocked; requires human resolution before re-dispatch",
                    }
                )
                continue
            if ex_status == "done":
                skipped_candidates.append(
                    {
                        "gh_number": gh_num,
                        "title": title,
                        "decision": "conflict_existing_done",
                        "mc_identifier": ex_ident,
                        "reason": f"Existing MultiCA issue {ex_ident} is already done; inspect before re-dispatching",
                    }
                )
                continue
            if ex_status in {"todo", "backlog"}:
                reuse_mc_id = ex_id
                reuse_mc_ident = ex_ident

        # 2. Fail-Closed structured header check
        if not meta["valid"]:
            skipped_candidates.append(
                {
                    "gh_number": gh_num,
                    "title": title,
                    "decision": "hold_missing_header",
                    "metadata_source": meta["source"],
                    "missing_fields": meta["missing_fields"],
                    "parse_errors": meta["parse_errors"],
                    "dep_hints": meta["dep_hints"],
                    "reason": "Fail-Closed: missing or invalid DEPENDS_ON / SHARED_LOCKS / DEPENDENCY_GATE structured header",
                }
            )
            continue

        # 3. Cycle detection check
        if gh_num in cycles:
            skipped_candidates.append(
                {
                    "gh_number": gh_num,
                    "title": title,
                    "decision": "cycle_detected",
                    "cycle": cycles[gh_num],
                    "reason": f"Dependency cycle detected: {' -> '.join('#' + str(x) for x in cycles[gh_num])}",
                }
            )
            continue

        # 4. Prerequisite evaluation (PR MERGED for `merged`, wbs-done/CLOSED for `accepted`)
        dep_results = [
            evaluate_dependency(
                dep_num,
                meta["dependency_gate"],
                gh_issues_by_num,
                all_prs,
                mc_by_gh,
                base_branch=base_branch,
            )
            for dep_num in meta["depends_on"]
        ]
        unsatisfied = [d for d in dep_results if not d["satisfied"]]
        if unsatisfied:
            skipped_candidates.append(
                {
                    "gh_number": gh_num,
                    "title": title,
                    "decision": "waiting_deps",
                    "dependency_gate": meta["dependency_gate"],
                    "unsatisfied_deps": unsatisfied,
                    "reason": "; ".join(d["reason"] for d in unsatisfied),
                }
            )
            continue

        # 5. Minimum quality gate check
        missing_sections = check_quality_gate(gh_issue)
        if missing_sections:
            skipped_candidates.append(
                {
                    "gh_number": gh_num,
                    "title": title,
                    "decision": "need_quality_gate_block",
                    "missing_sections": missing_sections,
                    "reason": f"Issue lacks minimum task sections: {', '.join(missing_sections)}",
                }
            )
            continue

        # 6. Shared lock conflict check
        cand_locks = set(meta["shared_locks"])
        conflicting_locks = sorted(cand_locks & active_locks)
        if conflicting_locks:
            skipped_candidates.append(
                {
                    "gh_number": gh_num,
                    "title": title,
                    "decision": "defer_shared_lock",
                    "conflicting_locks": conflicting_locks,
                    "reason": f"Shared locks currently held by active/selected worker: {', '.join(conflicting_locks)}",
                }
            )
            continue

        # 7. Worker concurrency slot check
        if free_worker_slots <= 0:
            skipped_candidates.append(
                {
                    "gh_number": gh_num,
                    "title": title,
                    "decision": "defer_slot_full",
                    "reason": "Worker concurrency limit reached (free_worker_slots == 0)",
                }
            )
            continue

        # Selected for dispatch!
        free_worker_slots -= 1
        active_locks.update(cand_locks)
        dispatch_actions.append(
            {
                "action": "dispatch_resume_todo" if reuse_mc_id else "dispatch_new",
                "gh_number": gh_num,
                "title": title,
                "url": gh_issue.get("url"),
                "reuse_mc_id": reuse_mc_id,
                "reuse_mc_identifier": reuse_mc_ident,
                "metadata_source": meta["source"],
                "plan_spec_version": meta["plan_spec_version"],
                "dependency_gate": meta["dependency_gate"],
                "depends_on": meta["depends_on"],
                "dep_verification": dep_results,
                "shared_locks": meta["shared_locks"],
                "description": build_multica_description(gh_issue, meta, dep_results, repo=repo),
            }
        )

    return {
        "generated_at": to_iso(now),
        "capacity": {
            "worker_active": active_worker_runs,
            "worker_max": worker_max,
            "worker_free_after_plan": free_worker_slots,
            "verifier_active": active_verifier_runs,
            "verifier_max": verifier_max,
            "verifier_free_after_plan": free_verifier_slots,
        },
        "active_shared_locks": sorted(active_locks),
        "orphan_actions": orphan_actions,
        "reconcile_actions": reconcile_actions,
        "dispatch_actions": dispatch_actions,
        "skipped_candidates": skipped_candidates,
    }


def fetch_live_snapshot(
    repo: str,
    project_arg: str,
    worker_name: str,
    verifier_name: str,
) -> dict[str, Any]:
    project_id = resolve_project_id(project_arg)
    agents = unwrap_list(multica_json(["agent", "list"]), "agents", "items")
    worker_agent = next((a for a in agents if a.get("name") == worker_name), None)
    verifier_agent = next((a for a in agents if a.get("name") == verifier_name), None)
    if not worker_agent:
        raise RuntimeError(f"MultiCA agent not found: {worker_name}")
    if not verifier_agent:
        raise RuntimeError(f"MultiCA agent not found: {verifier_name}")

    worker_tasks = unwrap_list(
        multica_json(["agent", "tasks", str(worker_agent["id"]), "--limit", "50"]),
        "tasks",
        "runs",
        "items",
    )
    verifier_tasks = unwrap_list(
        multica_json(["agent", "tasks", str(verifier_agent["id"]), "--limit", "50"]),
        "tasks",
        "runs",
        "items",
    )

    mc_issues = list_all_project_issues(project_id, include_closed=True)

    mc_active_runs_by_issue: dict[str, list[dict[str, Any]]] = {}
    mc_runs_by_issue: dict[str, list[dict[str, Any]]] = {}
    mc_comments_by_issue: dict[str, list[dict[str, Any]]] = {}
    gh_numbers_to_fetch: set[int] = set()

    for mc in mc_issues:
        status = str(mc.get("status") or "")
        mc_id = str(mc["id"])
        if status in {"in_progress", "in_review", "todo"}:
            mc_active_runs_by_issue[mc_id] = unwrap_list(
                multica_json(["issue", "runs", mc_id, "--active"]),
                "runs",
                "tasks",
                "items",
            )
            if status in {"in_progress", "in_review"}:
                mc_runs_by_issue[mc_id] = unwrap_list(
                    multica_json(["issue", "runs", mc_id]),
                    "runs",
                    "tasks",
                    "items",
                )
                mc_comments_by_issue[mc_id] = unwrap_list(
                    multica_json(["issue", "comment", "list", mc_id]),
                    "comments",
                    "items",
                )
            gh_num = extract_gh_issue_number(mc)
            if gh_num is not None:
                gh_numbers_to_fetch.add(gh_num)

    # Two-stage GitHub fetch: lightweight list first, then full issue view per number (never truncated)
    todo_stubs = gh_json(
        repo,
        [
            "issue",
            "list",
            "--label",
            "task-todo",
            "--state",
            "open",
            "--limit",
            "200",
            "--json",
            "number,title,labels,url",
        ],
    ) or []

    todo_numbers: list[int] = [int(item["number"]) for item in todo_stubs]
    gh_numbers_to_fetch.update(todo_numbers)

    gh_issues_by_num: dict[int, dict[str, Any]] = {}

    def ensure_gh_issue(num: int) -> dict[str, Any] | None:
        if num in gh_issues_by_num:
            return gh_issues_by_num[num]
        try:
            detail = gh_json(
                repo,
                [
                    "issue",
                    "view",
                    str(num),
                    "--json",
                    "number,title,state,stateReason,labels,body,comments,url",
                ],
            )
        except RuntimeError:
            return None
        if isinstance(detail, dict):
            gh_issues_by_num[num] = detail
            return detail
        return None

    # Fetch initial queue + transitively fetch any declared prerequisites (for evaluation & cycle checks)
    queue = sorted(gh_numbers_to_fetch)
    visited: set[int] = set()
    while queue:
        current = queue.pop(0)
        if current in visited:
            continue
        visited.add(current)
        detail = ensure_gh_issue(current)
        if detail is None:
            continue
        meta = parse_task_metadata(detail)
        for dep in meta["depends_on"]:
            if dep not in visited:
                queue.append(dep)

    todo_gh_issues = [gh_issues_by_num[n] for n in sorted(todo_numbers) if n in gh_issues_by_num]

    all_prs = gh_json(
        repo,
        [
            "pr",
            "list",
            "--state",
            "all",
            "--limit",
            "200",
            "--json",
            "number,title,state,baseRefName,headRefName,body,mergedAt,url",
        ],
    ) or []

    return {
        "project_id": project_id,
        "worker_agent": worker_agent,
        "verifier_agent": verifier_agent,
        "worker_tasks": worker_tasks,
        "verifier_tasks": verifier_tasks,
        "mc_issues": mc_issues,
        "mc_active_runs_by_issue": mc_active_runs_by_issue,
        "mc_runs_by_issue": mc_runs_by_issue,
        "mc_comments_by_issue": mc_comments_by_issue,
        "todo_gh_issues": todo_gh_issues,
        "gh_issues_by_num": gh_issues_by_num,
        "all_prs": all_prs,
    }


def set_exclusive_gh_task_label(
    repo: str,
    gh_num: int,
    target_label: str,
    existing_labels: set[str] | None,
    *,
    dry_run: bool,
    verify_after_write: bool = False,
) -> bool:
    if target_label not in TASK_LABELS:
        raise ValueError(f"Unsupported task label: {target_label}")

    if existing_labels is None:
        gi = gh_json(repo, ["issue", "view", str(gh_num), "--json", "labels"]) or {}
        existing_labels = {
            str(l.get("name"))
            for l in (gi.get("labels") or [])
            if isinstance(l, dict) and l.get("name")
        }

    to_remove = [lbl for lbl in TASK_LABELS if lbl in existing_labels and lbl != target_label]
    if target_label in existing_labels and not to_remove:
        return True

    cmd = [gh_bin(), "issue", "edit", str(gh_num), "--repo", repo, "--add-label", target_label]
    for lbl in to_remove:
        cmd.extend(["--remove-label", lbl])
    if dry_run:
        print(f"[dry-run] {' '.join(cmd)}")
        return False
    proc = run_cmd(cmd)
    if proc.returncode != 0:
        raise RuntimeError(
            f"Failed to set label {target_label} on GH #{gh_num}: "
            f"{proc.stderr.strip() or proc.stdout.strip()}"
        )
    if verify_after_write:
        issue = gh_json(repo, ["issue", "view", str(gh_num), "--json", "labels"]) or {}
        confirmed_labels = {
            str(label.get("name"))
            for label in (issue.get("labels") or [])
            if isinstance(label, dict) and label.get("name")
        }
        conflicting_labels = (confirmed_labels & set(TASK_LABELS)) - {target_label}
        if target_label not in confirmed_labels or conflicting_labels:
            raise RuntimeError(
                f"GitHub label write for #{gh_num} was not confirmed: "
                f"expected only {target_label}; observed {sorted(confirmed_labels & set(TASK_LABELS))}"
            )
    return True


def create_multica_todo_issue(
    project_id: str,
    title: str,
    description: str,
    *,
    dry_run: bool,
) -> dict[str, Any]:
    args = [
        "issue",
        "create",
        "--project",
        project_id,
        "--title",
        title,
        "--status",
        "todo",
        "--no-start",
        "--description-stdin",
        "--output",
        "json",
    ]
    if dry_run:
        print(f"[dry-run] multica {' '.join(args)}")
        return {"id": "dry-run-id", "identifier": "SH-DRY"}

    created = multica_json(args, input_text=description)
    if not isinstance(created, dict) or not created.get("id"):
        raise RuntimeError(f"Unexpected multica issue create response: {created!r}")
    return created


def apply_plan(
    plan: dict[str, Any],
    *,
    repo: str,
    project_id: str,
    gh_issues_by_num: dict[int, dict[str, Any]],
    dry_run: bool,
    event_dir: pathlib.Path | None = None,
) -> list[dict[str, Any]]:
    """Execute planned mutations idempotently with strict 3-step dispatch ordering."""
    results: list[dict[str, Any]] = []

    def labels_for(gh_num: int | None) -> set[str] | None:
        if gh_num is None or gh_num not in gh_issues_by_num:
            return None
        return {
            str(l.get("name"))
            for l in (gh_issues_by_num[gh_num].get("labels") or [])
            if isinstance(l, dict) and l.get("name")
        }

    # 1. Orphan recoveries and PASS label syncs
    for item in plan.get("orphan_actions") or []:
        action = item["action"]
        mc_id = item["mc_id"]
        ident = item["mc_identifier"]
        gh_num = item.get("gh_number")

        if action == "sync_label_reviewing" and gh_num is not None:
            label_verified = set_exclusive_gh_task_label(
                repo,
                gh_num,
                "task-reviewing",
                labels_for(gh_num),
                dry_run=dry_run,
                verify_after_write=True,
            )
            results.append(
                {
                    "action": action,
                    "gh_number": gh_num,
                    "mc_identifier": ident,
                    "ok": True,
                    "label_verified": label_verified,
                }
            )

        elif action == "resume_half_dispatch":
            if dry_run:
                print(f"[dry-run] multica issue status {mc_id} in_progress")
            else:
                proc = run_cmd(["multica", "issue", "status", mc_id, "in_progress"])
                if proc.returncode != 0:
                    raise RuntimeError(
                        f"Failed to resume half-dispatched {ident} ({mc_id}) -> in_progress: "
                        f"{proc.stderr.strip() or proc.stdout.strip()}"
                    )
            results.append({"action": action, "gh_number": gh_num, "mc_id": mc_id, "mc_identifier": ident, "ok": True})

        elif action == "rerun_orphan":
            run_id = str(item["run_id"])
            comment = (
                f"DISPATCHER_RECOVERY_ATTEMPT: 1/1 "
                f"(rerun {run_id}, prev_status: {item['status']})"
            )
            if dry_run:
                print(f"[dry-run] multica issue comment add {mc_id} --content {comment!r}")
                print(f"[dry-run] multica issue rerun-task {run_id} --output json")
            else:
                run_cmd(["multica", "issue", "comment", "add", mc_id, "--content", comment], check=True)
                proc = run_cmd(["multica", "issue", "rerun-task", run_id, "--output", "json"])
                if proc.returncode != 0 and any(
                    k in (proc.stderr + proc.stdout).lower()
                    for k in ("no such file", "missing", "not found", "corrupt")
                ):
                    proc = run_cmd(["multica", "issue", "rerun-task", run_id, "--fresh", "--output", "json"])
                if proc.returncode != 0:
                    raise RuntimeError(f"Failed to rerun {run_id} for {ident}: {proc.stderr.strip() or proc.stdout.strip()}")
            results.append({"action": action, "mc_identifier": ident, "run_id": run_id, "ok": True})

        elif action == "escalate_recovery_failed":
            run_id = str(item["run_id"])
            comment = (
                f"DISPATCHER_RECOVERY_FAILED: 自动恢复 1 次后仍异常终止"
                f"（run `{run_id}`, status `{item['latest_run_status']}`, phase `{item['status']}`），转人工介入。"
            )
            if dry_run:
                print(f"[dry-run] multica issue comment add {mc_id} --content {comment!r}")
                print(f"[dry-run] multica issue status {mc_id} blocked --no-start")
            else:
                run_cmd(["multica", "issue", "comment", "add", mc_id, "--content", comment], check=True)
                run_cmd(["multica", "issue", "status", mc_id, "blocked", "--no-start"], check=True)
            if gh_num is not None:
                set_exclusive_gh_task_label(
                    repo,
                    gh_num,
                    str(item.get("gh_target_label") or "task-failed"),
                    labels_for(gh_num),
                    dry_run=dry_run,
                )
            results.append({"action": action, "mc_identifier": ident, "gh_number": gh_num, "ok": True})

    # 2. Reconcile labels for existing active MultiCA issues
    for item in plan.get("reconcile_actions") or []:
        gh_num = int(item["gh_number"])
        target_label = str(item["gh_target_label"])
        set_exclusive_gh_task_label(repo, gh_num, target_label, labels_for(gh_num), dry_run=dry_run)
        results.append(
            {
                "action": item["action"],
                "gh_number": gh_num,
                "mc_identifier": item["mc_identifier"],
                "gh_target_label": target_label,
                "ok": True,
            }
        )

    # 3. 3-step atomic dispatch for ready candidates
    for item in plan.get("dispatch_actions") or []:
        gh_num = int(item["gh_number"])
        mc_id = item.get("reuse_mc_id")
        mc_ident = item.get("reuse_mc_identifier")

        # Step 1: Create MultiCA issue in `todo` (no-start) unless reusing an existing `todo` issue
        if not mc_id:
            mc_title = f"[GH #{gh_num}] {item['title']}"
            created = create_multica_todo_issue(
                project_id,
                mc_title,
                str(item["description"]),
                dry_run=dry_run,
            )
            mc_id = str(created["id"])
            mc_ident = str(created.get("identifier") or mc_id[:8])

        # Step 2: Mutually-exclusively switch GitHub label task-todo -> task-agent-doing
        # If this raises, we STOP before Step 3 so no orphan Worker run starts while GitHub stays task-todo.
        set_exclusive_gh_task_label(repo, gh_num, "task-agent-doing", labels_for(gh_num), dry_run=dry_run)

        # Step 3: Transition MultiCA issue to in_progress (triggers ShipHelm Worker via Workflow)
        if dry_run:
            print(f"[dry-run] multica issue status {mc_id} in_progress")
        else:
            proc = run_cmd(["multica", "issue", "status", mc_id, "in_progress"])
            if proc.returncode != 0:
                raise RuntimeError(
                    f"Failed to move MultiCA {mc_ident} ({mc_id}) to in_progress: "
                    f"{proc.stderr.strip() or proc.stdout.strip()}"
                )

        results.append(
            {
                "action": item["action"],
                "gh_number": gh_num,
                "mc_id": mc_id,
                "mc_identifier": mc_ident,
                "ok": True,
            }
        )

    if not dry_run and not plan.get("dispatch_actions"):
        write_empty_dispatch_events(plan.get("skipped_candidates") or [], event_dir=event_dir)

    return results


def write_empty_dispatch_events(
    skipped_candidates: list[dict[str, Any]],
    *,
    event_dir: pathlib.Path | None = None,
    now: dt.datetime | None = None,
) -> list[str]:
    """Persist one retryable notice per blocked task-todo issue, deduped for five minutes."""
    eligible = [item for item in skipped_candidates if item.get("decision") in EMPTY_DISPATCH_DECISIONS]
    if not eligible:
        return []
    directory = event_dir or pathlib.Path(os.environ.get("SHIPHELM_LARK_EVENT_DIR", str(DEFAULT_LARK_EVENT_DIR)))
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    os.chmod(directory, 0o700)
    occurred = (now or utc_now()).astimezone(dt.timezone.utc)
    bucket = occurred.replace(minute=(occurred.minute // 5) * 5, second=0, microsecond=0)
    written: list[str] = []
    for item in eligible:
        issue_number = int(item["gh_number"])
        reason = str(item.get("reason") or item.get("decision") or "派单门禁未通过")
        fingerprint = hashlib.sha256(reason.encode("utf-8")).hexdigest()[:12]
        event_id = f"empty-dispatch-{issue_number}-{fingerprint}-{bucket.strftime('%Y%m%d%H%M')}"
        event = {
            "event_id": event_id,
            "event_type": "empty_dispatch",
            "occurred_at": to_iso(occurred),
            "issue_number": issue_number,
            "issue_title": str(item.get("title") or ""),
            "reason": reason,
        }
        path = directory / f"{event_id}.json"
        temporary = path.with_name(f".{path.name}.{os.getpid()}.tmp")
        temporary.write_text(json.dumps(event, ensure_ascii=False) + "\n", encoding="utf-8")
        os.chmod(temporary, 0o600)
        temporary.replace(path)
        written.append(event_id)
    return written


def format_human_summary(plan: dict[str, Any]) -> str:
    cap = plan["capacity"]
    lines = [
        f"=== ShipHelm Dispatch Plan ({plan['generated_at']}) ===",
        f"Capacity: Worker active={cap['worker_active']}/{cap['worker_max']} (free_after={cap['worker_free_after_plan']}), "
        f"Verifier active={cap['verifier_active']}/{cap['verifier_max']} (free_after={cap['verifier_free_after_plan']})",
        f"Active shared locks: {', '.join(plan['active_shared_locks']) or 'NONE'}",
        "",
        f"Orphan/Sync actions ({len(plan['orphan_actions'])}):",
    ]
    for item in plan["orphan_actions"]:
        lines.append(f"  - [{item['action']}] {item.get('mc_identifier')} (GH #{item.get('gh_number')}): {item['reason']}")
    lines.append(f"\nReconcile actions ({len(plan['reconcile_actions'])}):")
    for item in plan["reconcile_actions"]:
        lines.append(
            f"  - [{item['action']}] GH #{item['gh_number']} <-> {item['mc_identifier']} -> {item['gh_target_label']}"
        )
    lines.append(f"\nReady to dispatch ({len(plan['dispatch_actions'])}):")
    for item in plan["dispatch_actions"]:
        lines.append(
            f"  - [{item['action']}] GH #{item['gh_number']} | {item['title']} "
            f"(source={item['metadata_source']}, deps={item['depends_on']}, locks={item['shared_locks']})"
        )
    lines.append(f"\nSkipped candidates ({len(plan['skipped_candidates'])}):")
    for item in plan["skipped_candidates"]:
        extra = ""
        if item.get("missing_fields"):
            extra = f" missing={item['missing_fields']}"
        elif item.get("parse_errors"):
            extra = f" errors={item['parse_errors']}"
        lines.append(f"  - [{item['decision']}] GH #{item['gh_number']}{extra}: {item['reason']}")
    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser(
        prog="dispatch.py",
        description="ShipHelm deterministic MultiCA Dispatcher engine (plan / apply)",
    )
    parser.add_argument("--repo", default=DEFAULT_REPO, help=f"GitHub owner/repo (default: {DEFAULT_REPO})")
    parser.add_argument("--project", default=DEFAULT_PROJECT, help=f"MultiCA project title/UUID (default: {DEFAULT_PROJECT})")
    parser.add_argument("--worker-agent", default=DEFAULT_WORKER_AGENT)
    parser.add_argument("--verifier-agent", default=DEFAULT_VERIFIER_AGENT)
    parser.add_argument("--base-branch", default=DEFAULT_BASE_BRANCH)
    parser.add_argument("--lock-file", default=DEFAULT_LOCK_FILE)

    sub = parser.add_subparsers(dest="command", required=True)

    p_plan = sub.add_parser("plan", help="Read-only deterministic scheduling plan")
    p_plan.add_argument("--json", action="store_true", dest="as_json", help="Emit machine-readable JSON")
    p_plan.add_argument(
        "--include-descriptions",
        action="store_true",
        help="Include full MultiCA issue descriptions inside JSON output",
    )

    p_apply = sub.add_parser("apply", help="Execute planned actions idempotently")
    p_apply.add_argument("--dry-run", action="store_true", help="Print mutations without executing")
    p_apply.add_argument("--json", action="store_true", dest="as_json", help="Emit machine-readable JSON")

    args = parser.parse_args()

    lock_path = pathlib.Path(args.lock_file)
    lock_path.parent.mkdir(parents=True, exist_ok=True)

    lock_mode = fcntl.LOCK_SH if args.command == "plan" else fcntl.LOCK_EX
    with lock_path.open("a+", encoding="utf-8") as lock_fp:
        try:
            fcntl.flock(lock_fp.fileno(), lock_mode | fcntl.LOCK_NB)
        except BlockingIOError:
            payload = {"skipped": True, "reason": "Another dispatch instance holds the lock"}
            if args.as_json:
                print(json.dumps(payload, ensure_ascii=False, indent=2))
            else:
                print(payload["reason"])
            return 0

        if not daemon_is_running():
            print("Error: multica daemon is not running", file=sys.stderr)
            return 1

        try:
            snapshot = fetch_live_snapshot(
                args.repo,
                args.project,
                args.worker_agent,
                args.verifier_agent,
            )
            plan = compute_dispatch_plan(
                now=utc_now(),
                worker_agent=snapshot["worker_agent"],
                verifier_agent=snapshot["verifier_agent"],
                worker_tasks=snapshot["worker_tasks"],
                verifier_tasks=snapshot["verifier_tasks"],
                mc_issues=snapshot["mc_issues"],
                mc_active_runs_by_issue=snapshot["mc_active_runs_by_issue"],
                mc_runs_by_issue=snapshot["mc_runs_by_issue"],
                mc_comments_by_issue=snapshot["mc_comments_by_issue"],
                todo_gh_issues=snapshot["todo_gh_issues"],
                gh_issues_by_num=snapshot["gh_issues_by_num"],
                all_prs=snapshot["all_prs"],
                repo=args.repo,
                base_branch=args.base_branch,
            )

            if args.command == "plan":
                out_plan = plan
                if not args.include_descriptions:
                    out_plan = {
                        **plan,
                        "dispatch_actions": [
                            {k: v for k, v in act.items() if k != "description"}
                            for act in plan["dispatch_actions"]
                        ],
                    }
                if args.as_json:
                    print(json.dumps(out_plan, ensure_ascii=False, indent=2))
                else:
                    print(format_human_summary(out_plan))
                return 0

            applied = apply_plan(
                plan,
                repo=args.repo,
                project_id=snapshot["project_id"],
                gh_issues_by_num=snapshot["gh_issues_by_num"],
                dry_run=args.dry_run,
            )
        except RuntimeError as exc:
            print(f"Error: {exc}", file=sys.stderr)
            return 1
        compact_plan = {
            **plan,
            "dispatch_actions": [
                {k: v for k, v in act.items() if k != "description"}
                for act in plan["dispatch_actions"]
            ],
        }
        output = {"dry_run": args.dry_run, "plan": compact_plan, "applied": applied}
        if args.as_json:
            print(json.dumps(output, ensure_ascii=False, indent=2))
        else:
            print(format_human_summary(compact_plan))
            print(f"\nApplied actions ({len(applied)}, dry_run={args.dry_run}):")
            for act in applied:
                print(f"  - {act}")
        return 0


if __name__ == "__main__":
    sys.exit(main())
