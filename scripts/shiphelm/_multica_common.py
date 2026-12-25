#!/usr/bin/env python3
"""
Shared CLI wrappers and GitHub <-> MultiCA matching helpers for ShipHelm automation scripts.

Used by:
- scripts/shiphelm/dispatch.py
- scripts/shiphelm/uat.py
- scripts/shiphelm/multica-quota-recover.py
"""

from __future__ import annotations

import json
import os
import re
import subprocess
from typing import Any

DEFAULT_REPO = os.environ.get("SHIPHELM_GH_REPO", "cumbersun/shiphelm")
DEFAULT_PROJECT = os.environ.get("MULTICA_PROJECT", "ShipHelm")

TASK_LABELS = (
    "task-todo",
    "task-agent-doing",
    "task-reviewing",
    "task-blocked",
    "task-failed",
)

ACTIVE_RUN_STATUSES = {
    "queued",
    "dispatched",
    "running",
    "waiting_local_directory",
}

ABNORMAL_RUN_STATUSES = {
    "failed",
    "timed_out",
    "cancelled",
    "error",
    "lost",
}

QUOTA_REASON = "agent_error.provider_capacity_or_rate_limit"
QUOTA_ERROR_RE = re.compile(
    r"(rate[\s_-]?limit|usage[\s_-]?limit|quota|too many requests|\b429\b|"
    r"resource_exhausted|capacity|resets?\s+(?:at|in)|try again in)",
    re.IGNORECASE,
)

GH_ISSUE_NUM_RE = re.compile(r"(?:\[GH\s*#(\d+)\]|/issues/(\d+)(?!\d))", re.IGNORECASE)
VERIFIER_DECISION_LINE_RE = re.compile(
    r"^\s*(?:\*\*)?VERIFIER_RESULT\s*:\s*(PASS|REJECT|BLOCKED)\b",
    re.IGNORECASE | re.MULTILINE,
)
HUMAN_UAT_REJECT_RE = re.compile(r"^\s*(?:\*\*)?HUMAN_UAT_REJECT\s*:", re.IGNORECASE | re.MULTILINE)
AUTO_MERGE_BLOCKED_RE = re.compile(r"^\s*(?:\*\*)?AUTO_MERGE_BLOCKED\b", re.IGNORECASE | re.MULTILINE)


def gh_bin() -> str:
    multica_gh = os.environ.get("MULTICA_GH_PATH", "").strip()
    if multica_gh and os.path.exists(multica_gh):
        return multica_gh
    return "/usr/bin/gh" if os.path.exists("/usr/bin/gh") else "gh"


def run_cmd(
    cmd: list[str],
    *,
    check: bool = False,
    input_text: str | None = None,
) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        cmd,
        input=input_text,
        capture_output=True,
        text=True,
        check=check,
    )


def gh_json(repo: str, args: list[str]) -> Any:
    proc = run_cmd([gh_bin(), "-R", repo, *args])
    if proc.returncode != 0:
        raise RuntimeError(
            f"gh {' '.join(args)} failed ({proc.returncode}): "
            f"{proc.stderr.strip() or proc.stdout.strip()}"
        )
    out = proc.stdout.strip()
    return json.loads(out) if out else None


def multica_json(args: list[str], *, input_text: str | None = None) -> Any:
    cmd = ["multica", *args]
    if "--output" not in args:
        cmd.extend(["--output", "json"])
    proc = run_cmd(cmd, input_text=input_text)
    if proc.returncode != 0:
        raise RuntimeError(
            f"multica {' '.join(args)} failed ({proc.returncode}): "
            f"{proc.stderr.strip() or proc.stdout.strip()}"
        )
    out = proc.stdout.strip()
    return json.loads(out) if out else None


def unwrap_list(data: Any, *keys: str) -> list[dict[str, Any]]:
    if isinstance(data, list):
        return [x for x in data if isinstance(x, dict)]
    if isinstance(data, dict):
        for key in keys:
            val = data.get(key)
            if isinstance(val, list):
                return [x for x in val if isinstance(x, dict)]
    return []


def daemon_is_running() -> bool:
    proc = run_cmd(["multica", "daemon", "status"])
    return proc.returncode == 0 and "running" in proc.stdout.lower()


def resolve_project_id(project_arg: str) -> str:
    projects = unwrap_list(multica_json(["project", "list"]), "projects", "items")
    proj = next(
        (
            p
            for p in projects
            if p.get("id") == project_arg
            or p.get("title") == project_arg
            or str(p.get("id", "")).startswith(project_arg)
        ),
        None,
    )
    if not proj:
        raise RuntimeError(f"MultiCA project not found: {project_arg}")
    return str(proj["id"])


def list_all_project_issues(
    project_id: str,
    *,
    include_closed: bool = True,
    page_size: int = 100,
    max_pages: int = 50,
) -> list[dict[str, Any]]:
    """Page through all issues in a MultiCA project (server caps --limit at 100)."""
    limit = max(1, min(int(page_size), 100))
    offset = 0
    collected: list[dict[str, Any]] = []
    seen_ids: set[str] = set()
    for _ in range(max_pages):
        args = ["issue", "list", "--project", project_id, "--limit", str(limit), "--offset", str(offset)]
        if include_closed:
            args.append("--include-closed")
        resp = multica_json(args)
        page = unwrap_list(resp, "issues", "items")
        if not page:
            break
        added = 0
        for item in page:
            iid = str(item.get("id") or "")
            if iid and iid in seen_ids:
                continue
            if iid:
                seen_ids.add(iid)
            collected.append(item)
            added += 1
        # Guard against servers ignoring --offset and repeating the same page
        if added == 0:
            break
        if isinstance(resp, dict) and "has_more" in resp:
            if not resp.get("has_more"):
                break
        elif len(page) < limit:
            break
        offset += len(page)
    return collected


def select_primary_mc_issue(issues: list[dict[str, Any]]) -> dict[str, Any] | None:
    """Choose the most relevant non-cancelled MultiCA issue linked to a GitHub issue."""
    non_cancelled = [i for i in issues if i.get("status") != "cancelled"]
    if not non_cancelled:
        return None
    priority = {
        "in_progress": 5,
        "in_review": 4,
        "blocked": 3,
        "todo": 2,
        "backlog": 1,
        "done": 0,
    }
    non_cancelled.sort(
        key=lambda i: (
            priority.get(str(i.get("status") or ""), -1),
            str(i.get("updated_at") or ""),
            int(i.get("number") or 0),
        ),
        reverse=True,
    )
    return non_cancelled[0]


def extract_gh_issue_number(mc_issue: dict[str, Any]) -> int | None:
    haystack = f"{mc_issue.get('title') or ''}\n{mc_issue.get('description') or ''}"
    match = GH_ISSUE_NUM_RE.search(haystack)
    if not match:
        return None
    raw = match.group(1) or match.group(2)
    return int(raw) if raw else None


def pr_matches_issue(pr: dict[str, Any], gh_num: int, mc_ident: str | None) -> bool:
    body = str(pr.get("body") or "")
    head = str(pr.get("headRefName") or "")
    if re.search(rf"(?:Refs?|Closes?|Fixes?|Resolves?|GH)\s*#{gh_num}(?!\d)", body, re.IGNORECASE):
        return True
    if re.search(rf"/issues/{gh_num}(?!\d)", body):
        return True
    if mc_ident:
        if re.search(rf"\b{re.escape(mc_ident)}\b", body, re.IGNORECASE):
            return True
        if re.search(rf"(?:^|[/\-_]){re.escape(mc_ident.lower())}(?:$|[/\-_])", head.lower()):
            return True
    return False


def pick_best_pr(
    prs: list[dict[str, Any]],
    gh_num: int,
    mc_ident: str | None,
) -> dict[str, Any] | None:
    matched = [p for p in prs if pr_matches_issue(p, gh_num, mc_ident)]
    if not matched:
        return None
    rank = {"MERGED": 3, "OPEN": 2, "CLOSED": 1}
    matched.sort(
        key=lambda p: (
            rank.get(str(p.get("state") or ""), 0),
            str(p.get("mergedAt") or ""),
            int(p.get("number") or 0),
        ),
        reverse=True,
    )
    return matched[0]


def is_quota_failure(run: dict[str, Any]) -> bool:
    if run.get("status") != "failed":
        return False
    if run.get("failure_reason") == QUOTA_REASON:
        return True
    err = str(run.get("error") or "")
    return bool(err and QUOTA_ERROR_RE.search(err))


def strip_fenced_code_blocks(text: str) -> str:
    """Remove Markdown fenced code blocks (``` or ~~~) so examples never spoof headers."""
    out_lines: list[str] = []
    fence_char: str | None = None
    fence_len = 0
    for line in (text or "").splitlines():
        stripped = line.lstrip()
        if fence_char is None:
            match = re.match(r"^(`{3,}|~{3,})", stripped)
            if match:
                fence_char = match.group(1)[0]
                fence_len = len(match.group(1))
                continue
            out_lines.append(line)
        else:
            close_match = re.match(rf"^{re.escape(fence_char)}{{{fence_len},}}\s*$", stripped)
            if close_match:
                fence_char = None
                fence_len = 0
    return "\n".join(out_lines)


def has_verifier_pass_since_last_handover(comments: list[dict[str, Any]]) -> bool:
    """Return True if the latest line-anchored verification decision is PASS after any later handover/reject."""
    ordered = sorted(comments, key=lambda c: c.get("created_at") or "")
    last_pass_idx = -1
    last_reset_idx = -1
    for idx, comment in enumerate(ordered):
        content = str(comment.get("content") or "")
        decisions = [m.group(1).upper() for m in VERIFIER_DECISION_LINE_RE.finditer(content)]
        if decisions:
            if decisions[-1] == "PASS":
                last_pass_idx = idx
            else:
                last_reset_idx = idx
        elif (
            HUMAN_UAT_REJECT_RE.search(content)
            or AUTO_MERGE_BLOCKED_RE.search(content)
            or ("head_sha" in content and "pr_number" in content)
            or "HEAD SHA" in content
        ):
            last_reset_idx = idx
    return last_pass_idx >= 0 and last_pass_idx > last_reset_idx
