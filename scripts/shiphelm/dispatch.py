#!/usr/bin/env python3
"""
ShipHelm deterministic MultiCA Dispatcher engine (0-token plan + idempotent apply).

Modes:
  dispatch.py plan [--json]                    Read-only deterministic snapshot & dispatch plan
  dispatch.py apply [--dry-run]                Execute planned recoveries, unblocks, label syncs, and dispatches
  dispatch.py block-deps <N> [--dry-run]       Auditable writer for dependency-only task-blocked records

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

DEPENDENCY_BLOCK_RECORD_VERSION = "v1"
DEPENDENCY_BLOCK_REASON_ONLY = "unsatisfied_dependencies_only"
DEPENDENCY_BLOCK_WRITER = "shiphelm-dispatch/block-deps"
DEPENDENCY_UNBLOCK_WRITER = "shiphelm-dispatch/apply"
TRUSTED_GH_AUTHOR_ASSOCIATIONS = {"OWNER", "MEMBER", "COLLABORATOR"}

DEPENDENCY_BLOCK_RECORD_RE = re.compile(
    r"^\s*DEPENDENCY_BLOCK_RECORD\s*:\s*(v\d+)\b",
    re.IGNORECASE | re.MULTILINE,
)
DEPENDENCY_UNBLOCK_RECORD_RE = re.compile(
    r"^\s*DEPENDENCY_UNBLOCK_RECORD\s*:\s*(v\d+)\b",
    re.IGNORECASE | re.MULTILINE,
)
BLOCK_RECORD_KV_RE = re.compile(
    r"^\s*(?:[-*]\s+)?(?:\*\*)?(DEPENDENCY_BLOCK_RECORD|DEPENDENCY_UNBLOCK_RECORD|BLOCK_REASON|BLOCK_EVENT_ID|PLAN_SPEC_VERSION|DEPENDS_ON|DEPENDENCY_GATE|WRITER|UNBLOCKED_AT)(?:\*\*)?\s*[:：]\s*(.*?)\s*$",
    re.IGNORECASE,
)
OTHER_BLOCK_SIGNAL_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("plan_review_feedback", re.compile(r"^\s*(?:\*\*)?PLAN_REVIEW_FEEDBACK\b", re.IGNORECASE | re.MULTILINE)),
    ("verifier_blocked", re.compile(r"^\s*(?:\*\*)?VERIFIER_RESULT\s*:\s*BLOCKED\b", re.IGNORECASE | re.MULTILINE)),
    ("dispatcher_recovery_failed", re.compile(r"^\s*(?:\*\*)?DISPATCHER_RECOVERY_FAILED\b", re.IGNORECASE | re.MULTILINE)),
    ("auto_merge_blocked", AUTO_MERGE_BLOCKED_RE),
    ("quality_gate_blocked", re.compile(r"^\s*Quality gate blocked:", re.IGNORECASE | re.MULTILINE)),
    ("manual_block", re.compile(r"^\s*(?:\*\*)?MANUAL_BLOCK\s*[:：]", re.IGNORECASE | re.MULTILINE)),
    ("security_block", re.compile(r"^\s*(?:\*\*)?SECURITY_BLOCK\s*[:：]", re.IGNORECASE | re.MULTILINE)),
    ("quota_escalated", re.compile(r"(?:QUOTA_RECOVERY_ESCALATED|超过\s*6\s*小时.*(?:blocked|人工))", re.IGNORECASE)),
    ("human_uat_reject", re.compile(r"^\s*(?:\*\*)?HUMAN_UAT_REJECT\s*:", re.IGNORECASE | re.MULTILINE)),
)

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
        if DEPENDENCY_BLOCK_RECORD_RE.search(header_block) or DEPENDENCY_UNBLOCK_RECORD_RE.search(header_block):
            continue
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


def _strip_fenced_and_quoted(text: str) -> str:
    cleaned = strip_fenced_code_blocks(text)
    return "\n".join(line for line in cleaned.splitlines() if not line.lstrip().startswith(">"))


def _extract_block_record_headers(text: str) -> dict[str, str]:
    header_block = _top_header_block(text)
    headers: dict[str, str] = {}
    for line in header_block.splitlines():
        match = BLOCK_RECORD_KV_RE.match(line)
        if not match:
            continue
        key = match.group(1).upper()
        val = match.group(2).strip()
        if key not in headers:
            headers[key] = val
    return headers


def extract_latest_task_blocked_event(
    events: list[dict[str, Any]] | None,
) -> tuple[dict[str, Any] | None, str | None]:
    """
    Find the latest `labeled` (`task-blocked`) GitHub issue event and ensure no later
    `unlabeled` (`task-blocked`) event invalidated it. Fail-Closed on missing/ambiguous events.
    """
    if not events:
        return None, "missing_block_event"

    relevant: list[tuple[str, int, int, str, dict[str, Any]]] = []
    for idx, ev in enumerate(events):
        if not isinstance(ev, dict):
            continue
        ev_type = str(ev.get("event") or "").lower()
        if ev_type not in {"labeled", "unlabeled"}:
            continue
        label_obj = ev.get("label")
        label_name = str(label_obj.get("name") if isinstance(label_obj, dict) else label_obj or "")
        if label_name != "task-blocked":
            continue
        ev_id_raw = ev.get("id")
        try:
            ev_id = int(ev_id_raw)
        except (TypeError, ValueError):
            continue
        if ev_id <= 0:
            continue
        created_at = str(ev.get("created_at") or ev.get("createdAt") or "")
        relevant.append((created_at, ev_id, idx, ev_type, ev))

    if not relevant:
        return None, "missing_block_event"

    relevant.sort(key=lambda item: (item[0], item[1], item[2]))
    latest_created, latest_id, _, latest_type, latest_ev = relevant[-1]
    if latest_type != "labeled":
        return None, "inconsistent_block_event"

    actor_obj = latest_ev.get("actor")
    actor_login = str(actor_obj.get("login") if isinstance(actor_obj, dict) else actor_obj or "")
    return (
        {
            "id": latest_id,
            "created_at": latest_created,
            "actor": actor_login,
        },
        None,
    )


def parse_dependency_block_record_comment(
    comment: dict[str, Any],
    *,
    require_trusted_author: bool,
) -> dict[str, Any] | None:
    """Parse a structured DEPENDENCY_BLOCK_RECORD comment strictly (Fail-Closed)."""
    body = str(comment.get("body") or comment.get("content") or "")
    header_block = _top_header_block(body)
    ver_match = DEPENDENCY_BLOCK_RECORD_RE.search(header_block)
    if not ver_match:
        return None

    headers = _extract_block_record_headers(body)
    errors: list[str] = []

    version = ver_match.group(1).lower()
    if version != DEPENDENCY_BLOCK_RECORD_VERSION:
        errors.append(f"unsupported DEPENDENCY_BLOCK_RECORD version: {version!r}")

    assoc = str(comment.get("authorAssociation") or "").upper()
    author_obj = comment.get("author")
    author_login = str(author_obj.get("login") if isinstance(author_obj, dict) else author_obj or "")
    trusted = (assoc in TRUSTED_GH_AUTHOR_ASSOCIATIONS) if require_trusted_author else True

    block_reason = _normalize_scalar_token(headers.get("BLOCK_REASON", ""))
    if not block_reason:
        errors.append("missing BLOCK_REASON")

    block_event_id: int | None = None
    raw_event_id = _normalize_scalar_token(headers.get("BLOCK_EVENT_ID", ""))
    if not raw_event_id:
        errors.append("missing BLOCK_EVENT_ID")
    elif not raw_event_id.isdigit() or int(raw_event_id) <= 0:
        errors.append(f"invalid BLOCK_EVENT_ID: {headers.get('BLOCK_EVENT_ID')!r}")
    else:
        block_event_id = int(raw_event_id)

    plan_spec_version: int | None = None
    raw_spec_ver = _normalize_scalar_token(headers.get("PLAN_SPEC_VERSION", ""))
    if not raw_spec_ver:
        errors.append("missing PLAN_SPEC_VERSION")
    elif not raw_spec_ver.isdigit() or int(raw_spec_ver) <= 0:
        errors.append(f"invalid PLAN_SPEC_VERSION: {headers.get('PLAN_SPEC_VERSION')!r}")
    else:
        plan_spec_version = int(raw_spec_ver)

    depends_on: list[int] | None = None
    if "DEPENDS_ON" not in headers:
        errors.append("missing DEPENDS_ON")
    else:
        depends_on, err = parse_depends_on_value(headers["DEPENDS_ON"])
        if err:
            errors.append(err)
        elif not depends_on:
            errors.append("DEPENDS_ON in block record cannot be NONE/empty")

    dependency_gate: str | None = None
    raw_gate = _normalize_scalar_token(headers.get("DEPENDENCY_GATE", ""))
    if not raw_gate:
        errors.append("missing DEPENDENCY_GATE")
    elif raw_gate not in VALID_GATES:
        errors.append(f"invalid DEPENDENCY_GATE: {raw_gate!r}")
    else:
        dependency_gate = raw_gate

    writer = _strip_inline_comment(headers.get("WRITER", "")).strip("`'\" ")
    if not writer:
        errors.append("missing WRITER")

    return {
        "valid": not errors,
        "trusted": trusted,
        "errors": errors,
        "version": version,
        "block_reason": block_reason,
        "block_event_id": block_event_id,
        "plan_spec_version": plan_spec_version,
        "depends_on": depends_on or [],
        "dependency_gate": dependency_gate,
        "writer": writer,
        "comment_id": comment.get("id"),
        "author": author_login,
        "author_association": assoc,
        "created_at": str(comment.get("createdAt") or comment.get("created_at") or ""),
    }


def extract_latest_dependency_block_record(
    comments: list[dict[str, Any]],
    *,
    require_trusted_author: bool,
) -> dict[str, Any] | None:
    candidates: list[tuple[str, int, dict[str, Any]]] = []
    for idx, comment in enumerate(comments or []):
        parsed = parse_dependency_block_record_comment(
            comment,
            require_trusted_author=require_trusted_author,
        )
        if parsed is None:
            continue
        candidates.append((parsed["created_at"], idx, parsed))
    if not candidates:
        return None
    candidates.sort(key=lambda item: (item[0], item[1]))
    return candidates[-1][2]


def has_dependency_unblock_record_for_event(
    comments: list[dict[str, Any]],
    block_event_id: int,
) -> bool:
    for comment in comments or []:
        body = str(comment.get("body") or comment.get("content") or "")
        header_block = _top_header_block(body)
        if not DEPENDENCY_UNBLOCK_RECORD_RE.search(header_block):
            continue
        headers = _extract_block_record_headers(body)
        raw_id = _normalize_scalar_token(headers.get("BLOCK_EVENT_ID", ""))
        if raw_id.isdigit() and int(raw_id) == block_event_id:
            return True
    return False


def find_other_block_signals(
    comments: list[dict[str, Any]],
    *,
    since_ts: dt.datetime | None,
) -> list[dict[str, Any]]:
    """
    Detect non-dependency block signals (manual, security, PLAN_REVIEW_FEEDBACK,
    VERIFIER_RESULT: BLOCKED, DISPATCHER_RECOVERY_FAILED, AUTO_MERGE_BLOCKED, etc.)
    at or after `since_ts` (Fail-Closed when comment timestamp is missing).
    """
    found: list[dict[str, Any]] = []
    for comment in comments or []:
        created_raw = str(comment.get("createdAt") or comment.get("created_at") or "")
        created_dt = parse_iso(created_raw)
        if since_ts is not None and created_dt is not None and created_dt < since_ts:
            continue
        cleaned = _strip_fenced_and_quoted(str(comment.get("body") or comment.get("content") or ""))
        for sig_name, pattern in OTHER_BLOCK_SIGNAL_PATTERNS:
            if pattern.search(cleaned):
                found.append(
                    {
                        "signal": sig_name,
                        "created_at": created_raw,
                        "comment_id": comment.get("id"),
                    }
                )
    return found


def build_dependency_block_comment(
    *,
    block_event_id: int,
    plan_spec_version: int,
    depends_on: list[int],
    dependency_gate: str,
    unsatisfied_deps: list[dict[str, Any]],
) -> str:
    deps_str = ", ".join(f"#{n}" for n in depends_on)
    lines = [
        f"DEPENDENCY_BLOCK_RECORD: {DEPENDENCY_BLOCK_RECORD_VERSION}",
        f"BLOCK_REASON: {DEPENDENCY_BLOCK_REASON_ONLY}",
        f"BLOCK_EVENT_ID: {block_event_id}",
        f"PLAN_SPEC_VERSION: {plan_spec_version}",
        f"DEPENDS_ON: {deps_str}",
        f"DEPENDENCY_GATE: {dependency_gate}",
        f"WRITER: {DEPENDENCY_BLOCK_WRITER}",
        "",
        "<!-- DEPENDENCY_BLOCK_AUDIT -->",
        f"当前唯一阻塞原因为已批准方案（`PLAN_SPEC_VERSION: {plan_spec_version}`）的前置依赖未满足（gate=`{dependency_gate}`）：",
    ]
    for dep in unsatisfied_deps:
        lines.append(f"- #{dep['issue']}: {dep['reason']}")
    lines.append("")
    lines.append("当上述前置依赖全部满足各自门槛且无其他阻塞信号时，`dispatch.py` 会自动恢复至待派单队列（`task-todo`）。")
    return "\n".join(lines) + "\n"


def build_dependency_unblock_comment(
    *,
    block_event_id: int,
    plan_spec_version: int,
    depends_on: list[int],
    dependency_gate: str,
    dep_results: list[dict[str, Any]],
    now: dt.datetime,
) -> str:
    deps_str = ", ".join(f"#{n}" for n in depends_on)
    lines = [
        f"DEPENDENCY_UNBLOCK_RECORD: {DEPENDENCY_BLOCK_RECORD_VERSION}",
        f"BLOCK_EVENT_ID: {block_event_id}",
        f"PLAN_SPEC_VERSION: {plan_spec_version}",
        f"DEPENDS_ON: {deps_str}",
        f"DEPENDENCY_GATE: {dependency_gate}",
        f"UNBLOCKED_AT: {to_iso(now)}",
        f"WRITER: {DEPENDENCY_UNBLOCK_WRITER}",
        "",
        "<!-- DEPENDENCY_UNBLOCK_AUDIT -->",
        f"已批准方案（`PLAN_SPEC_VERSION: {plan_spec_version}`）的全部前置依赖已满足门槛，自动恢复至待派单队列（`task-todo`）：",
    ]
    for dep in dep_results:
        lines.append(f"- #{dep['issue']}: {dep['reason']}")
    return "\n".join(lines) + "\n"


def evaluate_blocked_issue_for_unblock(
    gh_issue: dict[str, Any],
    *,
    events: list[dict[str, Any]] | None,
    gh_issues_by_num: dict[int, dict[str, Any]],
    all_prs: list[dict[str, Any]],
    mc_by_gh: dict[int, list[dict[str, Any]]],
    mc_active_runs_by_issue: dict[str, list[dict[str, Any]]],
    mc_comments_by_issue: dict[str, list[dict[str, Any]]],
    cycles: dict[int, list[int]],
    base_branch: str = DEFAULT_BASE_BRANCH,
) -> dict[str, Any]:
    """
    Strictly Fail-Closed evaluation of a GitHub `task-blocked` issue for automatic
    restoration to the normal `task-todo` queue.
    """
    gh_num = int(gh_issue["number"])
    title = str(gh_issue.get("title") or "")
    gh_state = str(gh_issue.get("state") or "UNKNOWN").upper()
    gh_labels = sorted(
        str(lbl.get("name"))
        for lbl in (gh_issue.get("labels") or [])
        if isinstance(lbl, dict) and lbl.get("name")
    )
    label_set = set(gh_labels)

    def reject(decision: str, reason: str, evidence: dict[str, Any] | None = None) -> dict[str, Any]:
        return {
            "eligible": False,
            "gh_number": gh_num,
            "title": title,
            "decision": decision,
            "reason": reason,
            "evidence": evidence or {},
        }

    # 1. GitHub state and exclusive label hygiene
    if gh_state != "OPEN":
        return reject("issue_not_open", f"GitHub issue #{gh_num} state is {gh_state}, not OPEN", {"gh_state": gh_state})
    if "task-blocked" not in label_set:
        return reject("not_task_blocked", f"GitHub issue #{gh_num} does not carry task-blocked", {"gh_labels": gh_labels})
    conflicting_labels = sorted(label_set & ({"task-todo", "task-agent-doing", "task-reviewing", "task-failed", "wbs-done"}))
    if conflicting_labels:
        return reject(
            "conflicting_gh_labels",
            f"GitHub issue #{gh_num} has conflicting labels alongside task-blocked: {', '.join(conflicting_labels)}",
            {"gh_labels": gh_labels, "conflicting_labels": conflicting_labels},
        )

    # 2. Current `task-blocked` event binding
    block_event, event_err = extract_latest_task_blocked_event(events)
    if event_err or block_event is None:
        return reject(
            event_err or "missing_block_event",
            f"Cannot verify current task-blocked label event for GH #{gh_num} ({event_err})",
            {"gh_labels": gh_labels},
        )
    block_event_id = int(block_event["id"])
    block_event_at = str(block_event.get("created_at") or "")

    # 3. Trusted, valid, current DEPENDENCY_BLOCK_RECORD on GitHub
    gh_comments = list(gh_issue.get("comments") or [])
    record = extract_latest_dependency_block_record(gh_comments, require_trusted_author=True)
    if record is None:
        return reject(
            "missing_block_record",
            f"No structured DEPENDENCY_BLOCK_RECORD found on GH #{gh_num}; keep blocked for human review",
            {"block_event_id": block_event_id},
        )
    if not record["trusted"]:
        return reject(
            "untrusted_block_record",
            f"DEPENDENCY_BLOCK_RECORD on GH #{gh_num} authorAssociation={record['author_association']!r} is not trusted",
            {
                "block_event_id": block_event_id,
                "record_comment_id": record["comment_id"],
                "author": record["author"],
                "author_association": record["author_association"],
            },
        )
    if not record["valid"]:
        return reject(
            "invalid_block_record",
            f"DEPENDENCY_BLOCK_RECORD on GH #{gh_num} is invalid: {'; '.join(record['errors'])}",
            {"block_event_id": block_event_id, "record_errors": record["errors"]},
        )
    if record["block_reason"] != DEPENDENCY_BLOCK_REASON_ONLY:
        return reject(
            "non_dependency_block_reason",
            f"DEPENDENCY_BLOCK_RECORD BLOCK_REASON={record['block_reason']!r} is not dependency-only",
            {"block_event_id": block_event_id, "block_reason": record["block_reason"]},
        )
    if record["block_event_id"] != block_event_id:
        return reject(
            "stale_block_record",
            f"DEPENDENCY_BLOCK_RECORD BLOCK_EVENT_ID={record['block_event_id']} does not match current task-blocked event {block_event_id}",
            {
                "current_block_event_id": block_event_id,
                "record_block_event_id": record["block_event_id"],
                "record_comment_id": record["comment_id"],
            },
        )

    # 4. Current approved PLAN_SPEC alignment
    meta = parse_task_metadata(gh_issue)
    latest_spec = extract_latest_plan_spec(gh_comments)
    if latest_spec is None or meta["plan_spec_version"] is None:
        return reject(
            "missing_plan_spec",
            f"GH #{gh_num} lacks an approved PLAN_SPEC_VERSION comment",
            {"block_event_id": block_event_id, "metadata_source": meta["source"]},
        )
    if not meta["valid"]:
        return reject(
            "invalid_plan_metadata",
            f"Current PLAN_SPEC on GH #{gh_num} fails structured metadata validation",
            {
                "block_event_id": block_event_id,
                "plan_spec_version": meta["plan_spec_version"],
                "missing_fields": meta["missing_fields"],
                "parse_errors": meta["parse_errors"],
            },
        )
    if meta["plan_spec_version"] != record["plan_spec_version"]:
        return reject(
            "plan_spec_version_changed",
            f"Current PLAN_SPEC_VERSION is v{meta['plan_spec_version']} but block record binds to v{record['plan_spec_version']}",
            {
                "block_event_id": block_event_id,
                "current_plan_spec_version": meta["plan_spec_version"],
                "record_plan_spec_version": record["plan_spec_version"],
            },
        )
    if not meta["depends_on"] or sorted(meta["depends_on"]) != sorted(record["depends_on"]):
        return reject(
            "deps_mismatch",
            f"Current DEPENDS_ON {meta['depends_on']} does not match block record DEPENDS_ON {record['depends_on']}",
            {
                "block_event_id": block_event_id,
                "current_depends_on": meta["depends_on"],
                "record_depends_on": record["depends_on"],
            },
        )
    if meta["dependency_gate"] != record["dependency_gate"]:
        return reject(
            "gate_mismatch",
            f"Current DEPENDENCY_GATE {meta['dependency_gate']!r} does not match block record {record['dependency_gate']!r}",
            {
                "block_event_id": block_event_id,
                "current_dependency_gate": meta["dependency_gate"],
                "record_dependency_gate": record["dependency_gate"],
            },
        )

    # Compute earliest relevant baseline timestamp for non-dependency block signal scanning
    plan_spec_at = str(latest_spec[1].get("createdAt") or latest_spec[1].get("created_at") or "")
    candidate_ts = [
        ts
        for ts in (parse_iso(plan_spec_at), parse_iso(block_event_at), parse_iso(record["created_at"]))
        if ts is not None
    ]
    baseline_ts = min(candidate_ts) if candidate_ts else None

    # 5. Non-dependency block signals on GitHub
    gh_other_signals = find_other_block_signals(gh_comments, since_ts=baseline_ts)
    if gh_other_signals:
        return reject(
            "other_block_signal_present",
            f"Non-dependency block signal(s) found on GH #{gh_num}: {', '.join(s['signal'] for s in gh_other_signals)}",
            {"block_event_id": block_event_id, "other_signals": gh_other_signals},
        )

    # 6. MultiCA state, active run, and block-record consistency
    linked_mcs = [mc for mc in (mc_by_gh.get(gh_num) or []) if str(mc.get("status") or "") != "cancelled"]
    for mc in linked_mcs:
        mc_id_check = str(mc["id"])
        if mc_active_runs_by_issue.get(mc_id_check):
            return reject(
                "active_run_exists",
                f"Linked MultiCA {mc.get('identifier') or mc_id_check[:8]} has active run(s); refusing to unblock",
                {
                    "block_event_id": block_event_id,
                    "mc_id": mc_id_check,
                    "mc_identifier": mc.get("identifier"),
                    "mc_status": mc.get("status"),
                },
            )

    existing_mc = select_primary_mc_issue(linked_mcs)
    mc_id: str | None = None
    mc_ident: str | None = None
    mc_status: str | None = None
    mc_needs_transition = False

    if existing_mc is not None:
        mc_id = str(existing_mc["id"])
        mc_ident = str(existing_mc.get("identifier") or mc_id[:8])
        mc_status = str(existing_mc.get("status") or "")
        mc_comments = mc_comments_by_issue.get(mc_id) or []

        mc_other_signals = find_other_block_signals(mc_comments, since_ts=baseline_ts)
        if mc_other_signals:
            return reject(
                "other_block_signal_present",
                f"Non-dependency block signal(s) found on MultiCA {mc_ident}: {', '.join(s['signal'] for s in mc_other_signals)}",
                {
                    "block_event_id": block_event_id,
                    "mc_id": mc_id,
                    "mc_identifier": mc_ident,
                    "mc_status": mc_status,
                    "other_signals": mc_other_signals,
                },
            )

        if mc_status == "blocked":
            mc_record = extract_latest_dependency_block_record(mc_comments, require_trusted_author=False)
            mc_record_matches = bool(
                mc_record is not None
                and mc_record["valid"]
                and mc_record["block_reason"] == DEPENDENCY_BLOCK_REASON_ONLY
                and mc_record["block_event_id"] == block_event_id
                and mc_record["plan_spec_version"] == meta["plan_spec_version"]
                and sorted(mc_record["depends_on"]) == sorted(meta["depends_on"])
                and mc_record["dependency_gate"] == meta["dependency_gate"]
            )
            if not mc_record_matches:
                return reject(
                    "missing_or_mismatched_mc_block_record",
                    f"Linked MultiCA {mc_ident} is blocked without a matching DEPENDENCY_BLOCK_RECORD for event {block_event_id}",
                    {
                        "block_event_id": block_event_id,
                        "mc_id": mc_id,
                        "mc_identifier": mc_ident,
                        "mc_status": mc_status,
                        "mc_record": mc_record,
                    },
                )
            mc_needs_transition = True
        elif mc_status in {"todo", "backlog"}:
            # Partial-failure retry safe state: MultiCA is already in waiting-to-dispatch state with 0 active runs.
            mc_needs_transition = False
        else:
            return reject(
                "inconsistent_multica_status",
                f"Linked MultiCA {mc_ident} has inconsistent status {mc_status!r} while GH #{gh_num} is task-blocked",
                {
                    "block_event_id": block_event_id,
                    "mc_id": mc_id,
                    "mc_identifier": mc_ident,
                    "mc_status": mc_status,
                },
            )

    # 7. Dependency cycle check
    if gh_num in cycles:
        return reject(
            "cycle_detected",
            f"Dependency cycle detected: {' -> '.join('#' + str(x) for x in cycles[gh_num])}",
            {"block_event_id": block_event_id, "cycle": cycles[gh_num]},
        )

    # 8. Prerequisite gate verification (reusing evaluate_dependency merged/accepted semantics)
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
        return reject(
            "deps_unsatisfied",
            "; ".join(d["reason"] for d in unsatisfied),
            {
                "block_event_id": block_event_id,
                "plan_spec_version": meta["plan_spec_version"],
                "dependency_gate": meta["dependency_gate"],
                "unsatisfied_deps": unsatisfied,
            },
        )

    return {
        "eligible": True,
        "decision": "ready_to_unblock",
        "action": {
            "action": "unblock_dependency_blocked",
            "gh_number": gh_num,
            "title": title,
            "url": gh_issue.get("url"),
            "mc_id": mc_id,
            "mc_identifier": mc_ident,
            "mc_status": mc_status,
            "mc_needs_transition": mc_needs_transition,
            "block_event_id": block_event_id,
            "block_event_at": block_event_at,
            "block_record_comment_id": record["comment_id"],
            "block_record_author": record["author"],
            "block_record_author_association": record["author_association"],
            "plan_spec_version": meta["plan_spec_version"],
            "depends_on": meta["depends_on"],
            "dependency_gate": meta["dependency_gate"],
            "dep_verification": dep_results,
            "reason": (
                f"Dependency-only block event {block_event_id} (PLAN_SPEC v{meta['plan_spec_version']}, "
                f"gate={meta['dependency_gate']}) satisfied; restore to task-todo queue"
            ),
        },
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
    blocked_gh_issues: list[dict[str, Any]] | None = None,
    gh_events_by_num: dict[int, list[dict[str, Any]]] | None = None,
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

    # Phase B: Parse metadata & detect cycles across all open task-todo / task-blocked candidates and open deps
    all_gh_by_num = dict(gh_issues_by_num)
    for item in blocked_gh_issues or []:
        all_gh_by_num.setdefault(int(item["number"]), item)

    meta_by_num: dict[int, dict[str, Any]] = {}
    dep_graph: dict[int, list[int]] = {}
    for num, issue in all_gh_by_num.items():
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

    # Phase D: Evaluate open GitHub task-blocked candidates for dependency-only auto-unblock
    unblock_actions: list[dict[str, Any]] = []
    blocked_candidates: list[dict[str, Any]] = []
    events_map = gh_events_by_num or {}

    for gh_issue in sorted(blocked_gh_issues or [], key=lambda i: int(i["number"])):
        gh_num = int(gh_issue["number"])
        ev_res = evaluate_blocked_issue_for_unblock(
            gh_issue,
            events=events_map.get(gh_num),
            gh_issues_by_num=all_gh_by_num,
            all_prs=all_prs,
            mc_by_gh=mc_by_gh,
            mc_active_runs_by_issue=mc_active_runs_by_issue,
            mc_comments_by_issue=mc_comments_by_issue,
            cycles=cycles,
            base_branch=base_branch,
        )
        if ev_res["eligible"]:
            unblock_actions.append(ev_res["action"])
        else:
            blocked_candidates.append(
                {
                    "gh_number": ev_res["gh_number"],
                    "title": ev_res["title"],
                    "decision": ev_res["decision"],
                    "reason": ev_res["reason"],
                    "evidence": ev_res["evidence"],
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
        "unblock_actions": unblock_actions,
        "blocked_candidates": blocked_candidates,
        "dispatch_actions": dispatch_actions,
        "skipped_candidates": skipped_candidates,
    }


def fetch_gh_issue_events(repo: str, gh_num: int) -> list[dict[str, Any]]:
    """Fetch paginated GitHub issue timeline events (for immutable task-blocked event IDs)."""
    proc = run_cmd(
        [
            gh_bin(),
            "api",
            "--paginate",
            "--slurp",
            f"repos/{repo}/issues/{gh_num}/events",
        ]
    )
    if proc.returncode != 0:
        raise RuntimeError(
            f"gh api repos/{repo}/issues/{gh_num}/events failed ({proc.returncode}): "
            f"{proc.stderr.strip() or proc.stdout.strip()}"
        )
    out = proc.stdout.strip()
    if not out:
        return []
    parsed = json.loads(out)
    events: list[dict[str, Any]] = []
    if isinstance(parsed, list):
        for entry in parsed:
            if isinstance(entry, list):
                events.extend(ev for ev in entry if isinstance(ev, dict))
            elif isinstance(entry, dict):
                events.append(entry)
    return events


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

    blocked_stubs = gh_json(
        repo,
        [
            "issue",
            "list",
            "--label",
            "task-blocked",
            "--state",
            "open",
            "--limit",
            "200",
            "--json",
            "number,title,labels,url",
        ],
    ) or []

    todo_numbers: list[int] = [int(item["number"]) for item in todo_stubs]
    blocked_numbers: list[int] = [int(item["number"]) for item in blocked_stubs]
    blocked_number_set = set(blocked_numbers)

    mc_active_runs_by_issue: dict[str, list[dict[str, Any]]] = {}
    mc_runs_by_issue: dict[str, list[dict[str, Any]]] = {}
    mc_comments_by_issue: dict[str, list[dict[str, Any]]] = {}
    gh_numbers_to_fetch: set[int] = set(todo_numbers) | blocked_number_set

    for mc in mc_issues:
        status = str(mc.get("status") or "")
        mc_id = str(mc["id"])
        gh_num = extract_gh_issue_number(mc)
        is_linked_to_blocked = gh_num is not None and gh_num in blocked_number_set
        if status in {"in_progress", "in_review", "todo", "blocked"} or is_linked_to_blocked:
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
            if status in {"in_progress", "in_review", "blocked"} or is_linked_to_blocked:
                mc_comments_by_issue[mc_id] = unwrap_list(
                    multica_json(["issue", "comment", "list", mc_id]),
                    "comments",
                    "items",
                )
            if gh_num is not None:
                gh_numbers_to_fetch.add(gh_num)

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
    blocked_gh_issues = [gh_issues_by_num[n] for n in sorted(blocked_numbers) if n in gh_issues_by_num]

    gh_events_by_num: dict[int, list[dict[str, Any]]] = {}
    for blocked_num in sorted(blocked_numbers):
        try:
            gh_events_by_num[blocked_num] = fetch_gh_issue_events(repo, blocked_num)
        except RuntimeError:
            # Fail-Closed: missing event list causes evaluate_blocked_issue_for_unblock to keep blocked
            gh_events_by_num[blocked_num] = []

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
        "blocked_gh_issues": blocked_gh_issues,
        "gh_events_by_num": gh_events_by_num,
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


def reverify_unblock_candidate_live(
    item: dict[str, Any],
    *,
    repo: str,
    project_id: str,
    base_branch: str = DEFAULT_BASE_BRANCH,
) -> dict[str, Any]:
    """
    Re-read live GitHub issue, label events, prerequisites, PRs, and MultiCA state
    immediately before mutating an unblock candidate. Fail-Closed on any drift.
    """
    gh_num = int(item["gh_number"])
    fresh_issue = gh_json(
        repo,
        [
            "issue",
            "view",
            str(gh_num),
            "--json",
            "number,title,state,stateReason,labels,body,comments,url",
        ],
    )
    if not isinstance(fresh_issue, dict):
        return {
            "eligible": False,
            "decision": "live_reread_failed",
            "reason": f"Failed to re-read GH #{gh_num} before unblock",
            "fresh_issue": None,
            "fresh_mc_comments": [],
        }

    fresh_events = fetch_gh_issue_events(repo, gh_num)
    fresh_gh_by_num: dict[int, dict[str, Any]] = {gh_num: fresh_issue}

    # Transitively re-read declared prerequisites for fresh gate evaluation & cycle check
    queue: list[int] = list(parse_task_metadata(fresh_issue)["depends_on"])
    visited: set[int] = {gh_num}
    while queue:
        dep = queue.pop(0)
        if dep in visited:
            continue
        visited.add(dep)
        try:
            detail = gh_json(
                repo,
                [
                    "issue",
                    "view",
                    str(dep),
                    "--json",
                    "number,title,state,stateReason,labels,body,comments,url",
                ],
            )
        except RuntimeError:
            continue
        if isinstance(detail, dict):
            fresh_gh_by_num[dep] = detail
            for next_dep in parse_task_metadata(detail)["depends_on"]:
                if next_dep not in visited:
                    queue.append(next_dep)

    fresh_prs = gh_json(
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

    fresh_mc_issues = list_all_project_issues(project_id, include_closed=True)
    fresh_mc_by_gh: dict[int, list[dict[str, Any]]] = {}
    for mc in fresh_mc_issues:
        linked = extract_gh_issue_number(mc)
        if linked is not None:
            fresh_mc_by_gh.setdefault(linked, []).append(mc)

    fresh_active_runs: dict[str, list[dict[str, Any]]] = {}
    fresh_mc_comments: dict[str, list[dict[str, Any]]] = {}
    for mc in fresh_mc_by_gh.get(gh_num) or []:
        if str(mc.get("status") or "") == "cancelled":
            continue
        mc_id = str(mc["id"])
        fresh_active_runs[mc_id] = unwrap_list(
            multica_json(["issue", "runs", mc_id, "--active"]),
            "runs",
            "tasks",
            "items",
        )
        fresh_mc_comments[mc_id] = unwrap_list(
            multica_json(["issue", "comment", "list", mc_id]),
            "comments",
            "items",
        )

    dep_graph: dict[int, list[int]] = {}
    for num, issue in fresh_gh_by_num.items():
        if str(issue.get("state") or "").upper() != "OPEN":
            continue
        m = parse_task_metadata(issue)
        if m["valid"]:
            dep_graph[num] = list(m["depends_on"])
    fresh_cycles = detect_cycles(dep_graph)

    ev = evaluate_blocked_issue_for_unblock(
        fresh_issue,
        events=fresh_events,
        gh_issues_by_num=fresh_gh_by_num,
        all_prs=fresh_prs,
        mc_by_gh=fresh_mc_by_gh,
        mc_active_runs_by_issue=fresh_active_runs,
        mc_comments_by_issue=fresh_mc_comments,
        cycles=fresh_cycles,
        base_branch=base_branch,
    )
    if ev["eligible"]:
        fresh_act = ev["action"]
        if (
            fresh_act["block_event_id"] != item["block_event_id"]
            or fresh_act["plan_spec_version"] != item["plan_spec_version"]
        ):
            return {
                "eligible": False,
                "decision": "state_drifted_before_apply",
                "reason": (
                    f"GH #{gh_num} block_event_id/plan_spec_version changed between plan and apply "
                    f"(planned={item['block_event_id']}/v{item['plan_spec_version']}, "
                    f"live={fresh_act['block_event_id']}/v{fresh_act['plan_spec_version']})"
                ),
                "fresh_issue": fresh_issue,
                "fresh_mc_comments": fresh_mc_comments.get(str(fresh_act.get("mc_id") or ""), []),
            }
        ev["fresh_issue"] = fresh_issue
        ev["fresh_mc_comments"] = fresh_mc_comments.get(str(fresh_act.get("mc_id") or ""), [])
        return ev

    ev["fresh_issue"] = fresh_issue
    ev["fresh_mc_comments"] = []
    return ev


def block_issue_for_dependencies(
    gh_num: int,
    *,
    repo: str,
    project_arg: str,
    base_branch: str = DEFAULT_BASE_BRANCH,
    dry_run: bool = False,
) -> dict[str, Any]:
    """
    Canonical auditable writer for dependency-only `task-blocked` records.
    Validates approved PLAN_SPEC, unsatisfied dependencies, zero active runs, and absence of
    other block signals before writing GitHub label + DEPENDENCY_BLOCK_RECORD (+ MultiCA sync).
    """
    project_id = resolve_project_id(project_arg)
    gh_issue = gh_json(
        repo,
        [
            "issue",
            "view",
            str(gh_num),
            "--json",
            "number,title,state,stateReason,labels,body,comments,url",
        ],
    )
    if not isinstance(gh_issue, dict):
        raise RuntimeError(f"GitHub issue #{gh_num} not found")

    gh_state = str(gh_issue.get("state") or "").upper()
    if gh_state != "OPEN":
        raise RuntimeError(f"GH #{gh_num} is {gh_state}; only OPEN issues can be dependency-blocked")

    gh_labels = {
        str(l.get("name"))
        for l in (gh_issue.get("labels") or [])
        if isinstance(l, dict) and l.get("name")
    }
    forbidden_labels = sorted(gh_labels & {"wbs-done", "task-failed", "task-reviewing"})
    if forbidden_labels:
        raise RuntimeError(f"GH #{gh_num} has forbidden label(s) for block-deps: {', '.join(forbidden_labels)}")

    gh_comments = list(gh_issue.get("comments") or [])
    latest_spec = extract_latest_plan_spec(gh_comments)
    meta = parse_task_metadata(gh_issue)
    if latest_spec is None or meta["plan_spec_version"] is None or not meta["valid"]:
        raise RuntimeError(
            f"GH #{gh_num} requires a valid approved PLAN_SPEC_VERSION with DEPENDS_ON/SHARED_LOCKS before block-deps"
        )
    if not meta["depends_on"]:
        raise RuntimeError(f"GH #{gh_num} has DEPENDS_ON: NONE; cannot mark as dependency-blocked")

    plan_spec_at = parse_iso(str(latest_spec[1].get("createdAt") or latest_spec[1].get("created_at") or ""))
    gh_other_signals = find_other_block_signals(gh_comments, since_ts=plan_spec_at)
    if gh_other_signals:
        raise RuntimeError(
            f"GH #{gh_num} has non-dependency block signal(s): {', '.join(s['signal'] for s in gh_other_signals)}"
        )

    gh_issues_by_num: dict[int, dict[str, Any]] = {gh_num: gh_issue}
    for dep in meta["depends_on"]:
        try:
            detail = gh_json(
                repo,
                [
                    "issue",
                    "view",
                    str(dep),
                    "--json",
                    "number,title,state,stateReason,labels,body,comments,url",
                ],
            )
        except RuntimeError:
            continue
        if isinstance(detail, dict):
            gh_issues_by_num[dep] = detail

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

    mc_issues = list_all_project_issues(project_id, include_closed=True)
    mc_by_gh: dict[int, list[dict[str, Any]]] = {}
    for mc in mc_issues:
        linked = extract_gh_issue_number(mc)
        if linked is not None:
            mc_by_gh.setdefault(linked, []).append(mc)

    linked_mcs = [mc for mc in (mc_by_gh.get(gh_num) or []) if str(mc.get("status") or "") != "cancelled"]
    for mc in linked_mcs:
        mc_id_check = str(mc["id"])
        active = unwrap_list(multica_json(["issue", "runs", mc_id_check, "--active"]), "runs", "tasks", "items")
        if active:
            raise RuntimeError(f"Linked MultiCA {mc.get('identifier') or mc_id_check[:8]} has active run(s)")

    existing_mc = select_primary_mc_issue(linked_mcs)
    mc_id: str | None = None
    mc_ident: str | None = None
    mc_comments: list[dict[str, Any]] = []
    if existing_mc is not None:
        mc_id = str(existing_mc["id"])
        mc_ident = str(existing_mc.get("identifier") or mc_id[:8])
        ex_status = str(existing_mc.get("status") or "")
        if ex_status in {"in_review", "done"}:
            raise RuntimeError(f"Linked MultiCA {mc_ident} is in {ex_status}; cannot dependency-block")
        mc_comments = unwrap_list(multica_json(["issue", "comment", "list", mc_id]), "comments", "items")
        mc_other_signals = find_other_block_signals(mc_comments, since_ts=plan_spec_at)
        if mc_other_signals:
            raise RuntimeError(
                f"Linked MultiCA {mc_ident} has non-dependency block signal(s): "
                f"{', '.join(s['signal'] for s in mc_other_signals)}"
            )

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
    if not unsatisfied:
        raise RuntimeError(f"All dependencies of GH #{gh_num} are already satisfied; use task-todo instead of block-deps")

    if dry_run:
        set_exclusive_gh_task_label(repo, gh_num, "task-blocked", gh_labels, dry_run=True)
        print(f"[dry-run] gh -R {repo} issue comment {gh_num} --body <DEPENDENCY_BLOCK_RECORD>")
        if mc_id:
            print(f"[dry-run] multica issue status {mc_id} blocked --no-start")
            print(f"[dry-run] multica issue comment add {mc_id} --content <DEPENDENCY_BLOCK_RECORD>")
        return {
            "dry_run": True,
            "gh_number": gh_num,
            "mc_id": mc_id,
            "mc_identifier": mc_ident,
            "plan_spec_version": meta["plan_spec_version"],
            "depends_on": meta["depends_on"],
            "dependency_gate": meta["dependency_gate"],
            "unsatisfied_deps": unsatisfied,
        }

    # Step 1: Set GitHub label `task-blocked` (mutually exclusive, verified)
    set_exclusive_gh_task_label(repo, gh_num, "task-blocked", gh_labels, dry_run=False, verify_after_write=True)

    # Step 2: Read immutable GitHub `labeled` (`task-blocked`) event ID
    events = fetch_gh_issue_events(repo, gh_num)
    block_event, ev_err = extract_latest_task_blocked_event(events)
    if ev_err or block_event is None:
        raise RuntimeError(f"Could not confirm task-blocked label event on GH #{gh_num} ({ev_err})")
    block_event_id = int(block_event["id"])

    record_body = build_dependency_block_comment(
        block_event_id=block_event_id,
        plan_spec_version=int(meta["plan_spec_version"]),
        depends_on=meta["depends_on"],
        dependency_gate=meta["dependency_gate"],
        unsatisfied_deps=unsatisfied,
    )

    # Step 3: Post GitHub DEPENDENCY_BLOCK_RECORD comment (idempotent per block_event_id)
    existing_gh_rec = extract_latest_dependency_block_record(gh_comments, require_trusted_author=True)
    gh_rec_already_present = bool(
        existing_gh_rec
        and existing_gh_rec["valid"]
        and existing_gh_rec["trusted"]
        and existing_gh_rec["block_event_id"] == block_event_id
        and existing_gh_rec["plan_spec_version"] == meta["plan_spec_version"]
        and sorted(existing_gh_rec["depends_on"]) == sorted(meta["depends_on"])
        and existing_gh_rec["dependency_gate"] == meta["dependency_gate"]
    )
    if not gh_rec_already_present:
        proc = run_cmd([gh_bin(), "-R", repo, "issue", "comment", str(gh_num), "--body", record_body])
        if proc.returncode != 0:
            raise RuntimeError(
                f"Failed to post DEPENDENCY_BLOCK_RECORD on GH #{gh_num}: "
                f"{proc.stderr.strip() or proc.stdout.strip()}"
            )

    # Step 4: Sync linked MultiCA issue to `blocked --no-start` + matching record (idempotent)
    if mc_id:
        if str(existing_mc.get("status") or "") != "blocked":
            proc = run_cmd(["multica", "issue", "status", mc_id, "blocked", "--no-start"])
            if proc.returncode != 0:
                raise RuntimeError(
                    f"Failed to move MultiCA {mc_ident} ({mc_id}) to blocked: "
                    f"{proc.stderr.strip() or proc.stdout.strip()}"
                )
        existing_mc_rec = extract_latest_dependency_block_record(mc_comments, require_trusted_author=False)
        mc_rec_already_present = bool(
            existing_mc_rec
            and existing_mc_rec["valid"]
            and existing_mc_rec["block_event_id"] == block_event_id
            and existing_mc_rec["plan_spec_version"] == meta["plan_spec_version"]
            and sorted(existing_mc_rec["depends_on"]) == sorted(meta["depends_on"])
            and existing_mc_rec["dependency_gate"] == meta["dependency_gate"]
        )
        if not mc_rec_already_present:
            proc = run_cmd(["multica", "issue", "comment", "add", mc_id, "--content", record_body])
            if proc.returncode != 0:
                raise RuntimeError(
                    f"Failed to post DEPENDENCY_BLOCK_RECORD on MultiCA {mc_ident} ({mc_id}): "
                    f"{proc.stderr.strip() or proc.stdout.strip()}"
                )

    return {
        "dry_run": False,
        "gh_number": gh_num,
        "mc_id": mc_id,
        "mc_identifier": mc_ident,
        "block_event_id": block_event_id,
        "plan_spec_version": meta["plan_spec_version"],
        "depends_on": meta["depends_on"],
        "dependency_gate": meta["dependency_gate"],
        "unsatisfied_deps": unsatisfied,
        "ok": True,
    }


def apply_plan(
    plan: dict[str, Any],
    *,
    repo: str,
    project_id: str,
    gh_issues_by_num: dict[int, dict[str, Any]],
    dry_run: bool,
    event_dir: pathlib.Path | None = None,
    base_branch: str = DEFAULT_BASE_BRANCH,
    verify_unblock_fn: Any = None,
    now_fn: Any = None,
) -> list[dict[str, Any]]:
    """Execute planned mutations idempotently with strict 3-step dispatch ordering."""
    results: list[dict[str, Any]] = []
    reverify_fn = verify_unblock_fn or reverify_unblock_candidate_live
    get_now = now_fn or utc_now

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

    # 3. Dependency-only unblock restorations (re-read live state before write; restore to task-todo/todo only)
    for item in plan.get("unblock_actions") or []:
        gh_num = int(item["gh_number"])
        mc_id = item.get("mc_id")
        mc_ident = item.get("mc_identifier")
        block_event_id = int(item["block_event_id"])

        if dry_run:
            if mc_id and item.get("mc_needs_transition"):
                print(f"[dry-run] multica issue status {mc_id} todo --no-start")
            if mc_id:
                print(f"[dry-run] multica issue comment add {mc_id} --content <DEPENDENCY_UNBLOCK_RECORD>")
            set_exclusive_gh_task_label(repo, gh_num, "task-todo", labels_for(gh_num), dry_run=True)
            print(f"[dry-run] gh -R {repo} issue comment {gh_num} --body <DEPENDENCY_UNBLOCK_RECORD>")
            results.append(
                {
                    "action": item["action"],
                    "gh_number": gh_num,
                    "mc_id": mc_id,
                    "mc_identifier": mc_ident,
                    "block_event_id": block_event_id,
                    "ok": True,
                }
            )
            continue

        recheck = reverify_fn(
            item,
            repo=repo,
            project_id=project_id,
            base_branch=base_branch,
        )
        if not recheck.get("eligible"):
            results.append(
                {
                    "action": item["action"],
                    "gh_number": gh_num,
                    "mc_id": mc_id,
                    "mc_identifier": mc_ident,
                    "block_event_id": block_event_id,
                    "ok": False,
                    "aborted": True,
                    "decision": recheck.get("decision"),
                    "reason": recheck.get("reason"),
                }
            )
            continue

        fresh_act = recheck["action"]
        fresh_mc_id = fresh_act.get("mc_id")
        fresh_mc_ident = fresh_act.get("mc_identifier")
        fresh_issue = recheck.get("fresh_issue") or {}
        fresh_gh_labels = {
            str(l.get("name"))
            for l in (fresh_issue.get("labels") or [])
            if isinstance(l, dict) and l.get("name")
        }
        fresh_gh_comments = list(fresh_issue.get("comments") or [])
        fresh_mc_comments = list(recheck.get("fresh_mc_comments") or [])

        unblock_comment = build_dependency_unblock_comment(
            block_event_id=block_event_id,
            plan_spec_version=int(fresh_act["plan_spec_version"]),
            depends_on=list(fresh_act["depends_on"]),
            dependency_gate=str(fresh_act["dependency_gate"]),
            dep_results=list(fresh_act["dep_verification"]),
            now=get_now(),
        )

        # Write order for safe partial-failure retry:
        # Step 1: Move linked MultiCA blocked -> todo (--no-start, never starts Worker) + audit comment.
        # If Step 2 (GitHub) later fails, MultiCA stays safely in `todo` (0 active runs) and retry completes Step 2.
        if fresh_mc_id:
            if fresh_act.get("mc_needs_transition"):
                proc = run_cmd(["multica", "issue", "status", str(fresh_mc_id), "todo", "--no-start"])
                if proc.returncode != 0:
                    raise RuntimeError(
                        f"Failed to move MultiCA {fresh_mc_ident} ({fresh_mc_id}) blocked -> todo: "
                        f"{proc.stderr.strip() or proc.stdout.strip()}"
                    )
                confirmed = multica_json(["issue", "get", str(fresh_mc_id), "--compact"])
                if not isinstance(confirmed, dict) or str(confirmed.get("status") or "") != "todo":
                    raise RuntimeError(
                        f"MultiCA {fresh_mc_ident} ({fresh_mc_id}) status readback after unblock was not todo: "
                        f"{confirmed!r}"
                    )
            if not has_dependency_unblock_record_for_event(fresh_mc_comments, block_event_id):
                proc = run_cmd(["multica", "issue", "comment", "add", str(fresh_mc_id), "--content", unblock_comment])
                if proc.returncode != 0:
                    raise RuntimeError(
                        f"Failed to post DEPENDENCY_UNBLOCK_RECORD on MultiCA {fresh_mc_ident} ({fresh_mc_id}): "
                        f"{proc.stderr.strip() or proc.stdout.strip()}"
                    )

        # Step 2: Mutually-exclusively switch GitHub label task-blocked -> task-todo (verified) + audit comment.
        set_exclusive_gh_task_label(
            repo,
            gh_num,
            "task-todo",
            fresh_gh_labels,
            dry_run=False,
            verify_after_write=True,
        )
        if not has_dependency_unblock_record_for_event(fresh_gh_comments, block_event_id):
            proc = run_cmd([gh_bin(), "-R", repo, "issue", "comment", str(gh_num), "--body", unblock_comment])
            if proc.returncode != 0:
                raise RuntimeError(
                    f"Failed to post DEPENDENCY_UNBLOCK_RECORD on GH #{gh_num}: "
                    f"{proc.stderr.strip() or proc.stdout.strip()}"
                )

        results.append(
            {
                "action": item["action"],
                "gh_number": gh_num,
                "mc_id": fresh_mc_id,
                "mc_identifier": fresh_mc_ident,
                "block_event_id": block_event_id,
                "ok": True,
            }
        )

    # 4. 3-step atomic dispatch for ready candidates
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
    unblock_actions = plan.get("unblock_actions") or []
    lines.append(f"\nDependency unblock actions ({len(unblock_actions)}):")
    for item in unblock_actions:
        mc_info = f" <-> {item['mc_identifier']} ({item['mc_status']})" if item.get("mc_identifier") else ""
        lines.append(
            f"  - [{item['action']}] GH #{item['gh_number']}{mc_info} "
            f"(event={item['block_event_id']}, spec=v{item['plan_spec_version']}, "
            f"gate={item['dependency_gate']}, deps={item['depends_on']}): {item['reason']}"
        )
    blocked_candidates = plan.get("blocked_candidates") or []
    lines.append(f"\nBlocked candidates kept blocked ({len(blocked_candidates)}):")
    for item in blocked_candidates:
        lines.append(f"  - [{item['decision']}] GH #{item['gh_number']}: {item['reason']}")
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

    p_block = sub.add_parser(
        "block-deps",
        help="Auditable writer: mark an issue task-blocked solely for unsatisfied approved-plan dependencies",
    )
    p_block.add_argument("gh_number", type=int, help="GitHub issue number to mark as dependency-blocked")
    p_block.add_argument("--dry-run", action="store_true", help="Print mutations without executing")
    p_block.add_argument("--json", action="store_true", dest="as_json", help="Emit machine-readable JSON")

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

        if args.command == "block-deps":
            try:
                result = block_issue_for_dependencies(
                    args.gh_number,
                    repo=args.repo,
                    project_arg=args.project,
                    base_branch=args.base_branch,
                    dry_run=args.dry_run,
                )
            except RuntimeError as exc:
                print(f"Error: {exc}", file=sys.stderr)
                return 1
            if args.as_json:
                print(json.dumps(result, ensure_ascii=False, indent=2))
            else:
                print(f"Dependency block recorded for GH #{args.gh_number} (dry_run={args.dry_run}): {result}")
            return 0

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
                blocked_gh_issues=snapshot["blocked_gh_issues"],
                gh_events_by_num=snapshot["gh_events_by_num"],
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
                base_branch=args.base_branch,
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
