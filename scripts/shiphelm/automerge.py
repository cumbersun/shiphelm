#!/usr/bin/env python3
"""
ShipHelm 0-token PR AutoMerge gate (plan + apply).

Merges OPEN PRs targeting main only when every Fail-Closed gate passes:
- latest line-anchored VERIFIER_RESULT is PASS with VERIFIER_PR / VERIFIER_SHA
  matching the current PR number and headRefOid, with no later reset signal
- PR body has no auto-close keywords
- unique Refs #N / MultiCA identifier resolves to an OPEN task-reviewing GitHub
  issue whose linked MultiCA issue is in_review with no active runs
- statusCheckRollup has at least one check, all terminal, none pending
- mergeStateStatus != UNKNOWN (BEHIND allowed, checks need not be green)
- mergeable == MERGEABLE; DIRTY or merge failure degrades to Worker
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
    AUTO_MERGE_BLOCKED_RE,
    DEFAULT_PROJECT,
    DEFAULT_REPO,
    HUMAN_UAT_REJECT_RE,
    TASK_LABELS,
    VERIFIER_DECISION_LINE_RE,
    extract_gh_issue_number,
    gh_bin,
    gh_json,
    list_all_project_issues,
    multica_json,
    resolve_project_id,
    run_cmd,
    select_primary_mc_issue,
    strip_fenced_code_blocks,
    unwrap_list,
)

DEFAULT_LOCK_FILE = os.environ.get(
    "SHIPHELM_AUTOMERGE_LOCK_FILE",
    "/data/home/.local/state/shiphelm-automerge.lock",
)
DEFAULT_STATE_FILE = os.environ.get(
    "SHIPHELM_AUTOMERGE_STATE_FILE",
    os.path.expanduser("~/.local/state/shiphelm-automerge.json"),
)
DEFAULT_BASE_BRANCH = "main"

VERIFIER_RESULT_RE = VERIFIER_DECISION_LINE_RE
VERIFIER_PR_RE = re.compile(
    r"^\s*(?:\*\*)?VERIFIER_PR\s*:\s*#?(\d+)(?![0-9A-Za-z_-])",
    re.IGNORECASE | re.MULTILINE,
)
VERIFIER_SHA_RE = re.compile(
    r"^\s*(?:\*\*)?VERIFIER_SHA\s*:\s*([0-9A-Fa-f]+)(?![0-9A-Za-z_-])",
    re.IGNORECASE | re.MULTILINE,
)
AUTO_CLOSE_RE = re.compile(
    r"\b(?:closes?|closed|fixes?|fixed|resolves?|resolved)\s*:?\s+"
    r"(?:(?:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)?#\d+|https?://github\.com/\S+/issues/\d+)",
    re.IGNORECASE,
)
REFS_RE = re.compile(r"\bRefs?\s*:?\s*#(\d+)\b", re.IGNORECASE)
SHA40_RE = re.compile(r"^[0-9a-fA-F]{40}$")
TRANSIENT_MERGE_ERR_RE = re.compile(
    r"(timed?\s*out|timeout|connection\s+reset|temporary\s+failure|rate\s+limit|"
    r"secondary\s+rate\s+limit|\b50[234]\b|\b500\b|service\s+unavailable|bad\s+gateway|"
    r"tls\s+handshake|unexpected\s+eof)",
    re.IGNORECASE,
)

PENDING_CHECK_STATUSES = {
    "IN_PROGRESS",
    "QUEUED",
    "WAITING",
    "PENDING",
    "REQUESTED",
    "EXPECTED",
}
TERMINAL_CONTEXT_STATES = {"SUCCESS", "FAILURE", "ERROR", "NEUTRAL"}


def utc_now() -> dt.datetime:
    return dt.datetime.now(dt.timezone.utc)


def to_iso(ts: dt.datetime) -> str:
    return ts.astimezone(dt.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def parse_ts(value: str | None) -> dt.datetime | None:
    if not value:
        return None
    try:
        return dt.datetime.fromisoformat(value.replace("Z", "+00:00")).astimezone(dt.timezone.utc)
    except ValueError:
        return None


def _comment_body(comment: dict[str, Any]) -> str:
    if comment.get("body") is not None:
        return str(comment.get("body") or "")
    return str(comment.get("content") or "")


def _comment_ts(comment: dict[str, Any]) -> str:
    return str(comment.get("createdAt") or comment.get("created_at") or "")


def _ordered_comments(comments: list[dict[str, Any]] | None) -> list[dict[str, Any]]:
    indexed = list(enumerate(comments or []))
    indexed.sort(key=lambda pair: (_comment_ts(pair[1]), pair[0]))
    return [comment for _, comment in indexed]


def _is_worker_handover(content: str) -> bool:
    return ("head_sha" in content and "pr_number" in content) or "HEAD SHA" in content


def _label_names(obj: Any) -> set[str]:
    if not isinstance(obj, dict):
        return set()
    names: set[str] = set()
    for label in obj.get("labels") or []:
        if isinstance(label, dict) and label.get("name"):
            names.add(str(label["name"]))
        elif isinstance(label, str) and label:
            names.add(label)
    return names


def detect_verifier_pass(
    pr_number: int,
    head_sha: str,
    pr_comments: list[dict[str, Any]] | None,
    issue_comments: list[dict[str, Any]] | None,
) -> dict[str, Any]:
    ordered = _ordered_comments(pr_comments)
    last_pass: dict[str, Any] | None = None
    last_pass_idx = -1
    last_reset_idx = -1

    for idx, comment in enumerate(ordered):
        body = strip_fenced_code_blocks(_comment_body(comment))
        decisions = [m.group(1).upper() for m in VERIFIER_RESULT_RE.finditer(body)]
        if decisions:
            if decisions[-1] == "PASS":
                last_pass = {
                    "comment": comment,
                    "body": body,
                    "ts": _comment_ts(comment),
                    "idx": idx,
                }
                last_pass_idx = idx
            else:
                last_reset_idx = idx
            continue
        if (
            AUTO_MERGE_BLOCKED_RE.search(body)
            or HUMAN_UAT_REJECT_RE.search(body)
            or _is_worker_handover(body)
        ):
            last_reset_idx = idx

    if last_pass is None:
        return {"ok": False, "reason": "no_verifier_pass"}
    if last_reset_idx > last_pass_idx:
        return {"ok": False, "reason": "reset_after_pass"}

    body = str(last_pass["body"])
    pr_match = VERIFIER_PR_RE.search(body)
    sha_match = VERIFIER_SHA_RE.search(body)
    if not pr_match or not sha_match:
        return {"ok": False, "reason": "legacy_no_sha"}
    raw_sha = sha_match.group(1)
    if len(raw_sha) != 40 or not SHA40_RE.fullmatch(raw_sha):
        return {"ok": False, "reason": "legacy_no_sha"}

    verifier_pr = int(pr_match.group(1))
    if verifier_pr != int(pr_number):
        return {
            "ok": False,
            "reason": "verifier_pr_mismatch",
            "verifier_pr": verifier_pr,
        }
    verifier_sha = raw_sha.lower()
    if not head_sha or verifier_sha != head_sha.lower():
        return {
            "ok": False,
            "reason": "verifier_sha_mismatch",
            "verifier_sha": verifier_sha,
        }

    pass_dt = parse_ts(str(last_pass["ts"]))
    for comment in _ordered_comments(issue_comments):
        body2 = strip_fenced_code_blocks(_comment_body(comment))
        if not HUMAN_UAT_REJECT_RE.search(body2):
            continue
        reject_dt = parse_ts(_comment_ts(comment))
        if pass_dt is None or reject_dt is None or reject_dt >= pass_dt:
            return {"ok": False, "reason": "human_uat_reject_after_pass"}

    return {
        "ok": True,
        "reason": "ok",
        "verifier_pr": verifier_pr,
        "verifier_sha": verifier_sha,
        "pass_comment": last_pass["comment"],
    }


def evaluate_checks(rollup: Any) -> tuple[bool, str]:
    if not isinstance(rollup, list) or not rollup:
        return False, "no_checks"
    pending_names: list[str] = []
    for item in rollup:
        if not isinstance(item, dict):
            pending_names.append("invalid")
            continue
        name = str(item.get("name") or item.get("context") or item.get("typename") or "check")
        status = str(item.get("status") or "").upper()
        state = str(item.get("state") or "").upper()
        conclusion = str(item.get("conclusion") or "").upper()
        if status in PENDING_CHECK_STATUSES or state in PENDING_CHECK_STATUSES or conclusion in PENDING_CHECK_STATUSES:
            pending_names.append(name)
            continue
        if status:
            if status != "COMPLETED":
                pending_names.append(name)
            continue
        if state:
            if state not in TERMINAL_CONTEXT_STATES:
                pending_names.append(name)
            continue
        if conclusion:
            continue
        pending_names.append(name)
    if pending_names:
        return False, "checks_pending"
    return True, "checks_terminal"


def evaluate_pr(
    pr: dict[str, Any],
    *,
    gh_issue: dict[str, Any] | None,
    mc_issue: dict[str, Any] | None,
    mc_active_runs: list[dict[str, Any]] | None,
    base_branch: str = DEFAULT_BASE_BRANCH,
) -> dict[str, Any]:
    number = int(pr.get("number") or 0)
    head_sha = str(pr.get("headRefOid") or "")
    issue_labels = _label_names(gh_issue or {})
    base_result: dict[str, Any] = {
        "pr_number": number,
        "head_sha": head_sha,
        "gh_issue_number": int(gh_issue["number"]) if gh_issue and gh_issue.get("number") is not None else None,
        "mc_issue_id": str(mc_issue["id"]) if mc_issue and mc_issue.get("id") else None,
        "mc_identifier": str(mc_issue.get("identifier") or "") if mc_issue else None,
        "mc_updated_at": str(mc_issue.get("updated_at") or "") if mc_issue else "",
        "issue_labels": sorted(issue_labels),
        "pr": pr,
    }

    def skip(reason: str) -> dict[str, Any]:
        return {**base_result, "action": "skip", "reason": reason}

    if str(pr.get("state") or "OPEN").upper() != "OPEN":
        return skip("pr_not_open")
    if str(pr.get("baseRefName") or "") != base_branch:
        return skip("base_not_main")
    if pr.get("isDraft"):
        return skip("pr_draft")
    if not SHA40_RE.fullmatch(head_sha):
        return skip("head_sha_invalid")

    verifier = detect_verifier_pass(
        number,
        head_sha,
        pr.get("comments") or [],
        (gh_issue or {}).get("comments") or [],
    )
    if not verifier.get("ok"):
        return skip(str(verifier.get("reason") or "verifier_not_pass"))

    if AUTO_CLOSE_RE.search(strip_fenced_code_blocks(str(pr.get("body") or ""))):
        return skip("pr_body_auto_close")

    if not isinstance(gh_issue, dict):
        return skip("gh_issue_unavailable")
    if str(gh_issue.get("state") or "").upper() != "OPEN":
        return skip("issue_not_open")
    if "wbs-done" in issue_labels:
        return skip("issue_wbs_done")
    if "task-reviewing" not in issue_labels:
        return skip("issue_label_pending_reviewing")

    if not isinstance(mc_issue, dict):
        return skip("no_multica_issue")
    if str(mc_issue.get("status") or "") != "in_review":
        return skip("mc_not_in_review")
    if mc_active_runs:
        return skip("active_run")

    checks_ok, checks_reason = evaluate_checks(pr.get("statusCheckRollup"))
    if not checks_ok:
        return skip(checks_reason)

    merge_state = str(pr.get("mergeStateStatus") or "").upper()
    mergeable = str(pr.get("mergeable") or "").upper()
    if not merge_state or merge_state == "UNKNOWN":
        return skip("merge_state_unknown")
    if merge_state == "DIRTY":
        return {
            **base_result,
            "action": "degrade",
            "reason": "dirty",
            "merge_state": merge_state,
            "mergeable": mergeable,
        }
    if mergeable != "MERGEABLE":
        return skip(f"mergeable_{(mergeable or 'unknown').lower()}")

    return {
        **base_result,
        "action": "merge",
        "reason": "ok",
        "merge_state": merge_state,
        "mergeable": mergeable,
    }


def resolve_gh_issue_number(
    pr: dict[str, Any],
    mc_issues: list[dict[str, Any]],
) -> tuple[int | None, str | None]:
    body = strip_fenced_code_blocks(str(pr.get("body") or ""))
    refs = {int(match.group(1)) for match in REFS_RE.finditer(body)}
    if refs:
        if len(refs) > 1:
            return None, "ambiguous_issue_ref"
        return next(iter(refs)), None

    texts = "\n".join(
        [
            body,
            str(pr.get("title") or ""),
            str(pr.get("headRefName") or ""),
        ]
    )
    idents: dict[str, dict[str, Any]] = {}
    for mc in mc_issues:
        ident = str(mc.get("identifier") or "").strip()
        if ident:
            idents[ident.lower()] = mc

    ident_nums: set[int] = set()
    for ident_lower, mc in idents.items():
        pattern = rf"(?<![A-Za-z0-9]){re.escape(ident_lower)}(?![A-Za-z0-9])"
        if re.search(pattern, texts, re.IGNORECASE):
            gh_num = extract_gh_issue_number(mc)
            if gh_num is not None:
                ident_nums.add(int(gh_num))

    if not ident_nums:
        return None, "no_issue_ref"
    if len(ident_nums) > 1:
        return None, "ambiguous_issue_ref"
    return next(iter(ident_nums)), None


def latest_worker_handover(pr_comments: list[dict[str, Any]] | None) -> dict[str, str] | None:
    last: dict[str, str] | None = None
    for comment in _ordered_comments(pr_comments):
        body = strip_fenced_code_blocks(_comment_body(comment))
        if VERIFIER_RESULT_RE.search(body):
            continue
        if _is_worker_handover(body):
            last = {
                "created_at": _comment_ts(comment),
                "body_hash": hashlib.sha256(body.encode("utf-8")).hexdigest()[:16],
            }
    return last


def failure_signature(ev: dict[str, Any]) -> dict[str, str]:
    pr = ev.get("pr") or {}
    handover = latest_worker_handover(pr.get("comments") or [])
    return {
        "head_sha": str(pr.get("headRefOid") or ev.get("head_sha") or ""),
        "handover_at": handover["created_at"] if handover else "",
        "handover_hash": handover["body_hash"] if handover else "",
    }


def compute_failure_count(
    state: dict[str, Any],
    key: str,
    signature: dict[str, str],
) -> int:
    entry = (state.get("failures") or {}).get(key)
    if not isinstance(entry, dict):
        return 1
    if all(str(entry.get(k) or "") == str(v or "") for k, v in signature.items()):
        return int(entry.get("count") or 0) + 1
    return 1


def compact_evaluation(ev: dict[str, Any]) -> dict[str, Any]:
    keys = [
        "action",
        "reason",
        "pr_number",
        "head_sha",
        "gh_issue_number",
        "mc_issue_id",
        "mc_identifier",
        "merge_state",
        "mergeable",
        "url",
    ]
    return {k: ev.get(k) for k in keys if ev.get(k) is not None}


def load_state(path: pathlib.Path) -> dict[str, Any]:
    if not path.exists():
        return {"pending_dispatch": {}, "failures": {}}
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(data, dict):
            data.setdefault("pending_dispatch", {})
            data.setdefault("failures", {})
            return data
    except Exception:
        pass
    return {"pending_dispatch": {}, "failures": {}}


def save_state(path: pathlib.Path, state: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_text(json.dumps(state, ensure_ascii=False, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    tmp.replace(path)


def validate_environment() -> None:
    gh_proc = run_cmd([gh_bin(), "auth", "status"])
    if gh_proc.returncode != 0:
        detail = (gh_proc.stderr or gh_proc.stdout or "").strip()
        raise RuntimeError(f"gh auth status failed: {detail or 'not authenticated'}")
    mc_proc = run_cmd(["multica", "daemon", "status"])
    if mc_proc.returncode != 0:
        detail = (mc_proc.stderr or mc_proc.stdout or "").strip()
        raise RuntimeError(f"multica daemon status failed: {detail or 'unavailable'}")
    out = f"{mc_proc.stdout or ''}\n{mc_proc.stderr or ''}".lower()
    if "running" not in out:
        raise RuntimeError("multica daemon is not running")


def acquire_lock(path: pathlib.Path, *, shared: bool) -> Any | None:
    path.parent.mkdir(parents=True, exist_ok=True)
    fp = path.open("a+", encoding="utf-8")
    mode = fcntl.LOCK_SH if shared else fcntl.LOCK_EX
    try:
        fcntl.flock(fp.fileno(), mode | fcntl.LOCK_NB)
    except BlockingIOError:
        fp.close()
        return None
    return fp


def _run_checked(cmd: list[str]) -> Any:
    proc = run_cmd(cmd)
    if proc.returncode != 0:
        detail = (proc.stderr or proc.stdout or "").strip()
        raise RuntimeError(f"command failed ({proc.returncode}): {' '.join(cmd)}: {detail}")
    return proc


def post_pr_comment(repo: str, pr_num: int, body: str) -> None:
    _run_checked([gh_bin(), "pr", "comment", str(pr_num), "--repo", repo, "--body", body])


def post_issue_comment(repo: str, gh_num: int, body: str) -> None:
    _run_checked([gh_bin(), "issue", "comment", str(gh_num), "--repo", repo, "--body", body])


def post_multica_comment(mc_id: str, body: str) -> None:
    _run_checked(["multica", "issue", "comment", "add", mc_id, "--content", body])


def set_issue_task_label(
    repo: str,
    gh_num: int,
    target_label: str,
    *,
    existing_labels: set[str],
    dry_run: bool,
) -> None:
    if target_label not in TASK_LABELS:
        raise ValueError(f"Unsupported task label: {target_label}")
    to_remove = [lbl for lbl in TASK_LABELS if lbl in existing_labels and lbl != target_label]
    if target_label in existing_labels and not to_remove:
        return
    cmd = [gh_bin(), "issue", "edit", str(gh_num), "--repo", repo, "--add-label", target_label]
    for lbl in to_remove:
        cmd.extend(["--remove-label", lbl])
    if dry_run:
        print(f"[dry-run] {' '.join(cmd)}", file=sys.stderr)
        return
    _run_checked(cmd)


def run_dispatch_apply(repo: str, project: str) -> tuple[bool, str]:
    cmd = [
        "python3",
        str(SCRIPT_DIR / "dispatch.py"),
        "--repo",
        repo,
        "--project",
        project,
        "apply",
        "--json",
    ]
    try:
        proc = run_cmd(cmd)
    except Exception as exc:
        return False, f"dispatch exception: {exc}"
    out = f"{proc.stdout or ''}\n{proc.stderr or ''}".strip()
    skipped = False
    try:
        parsed = json.loads((proc.stdout or "").strip())
        if isinstance(parsed, dict) and parsed.get("skipped") is True:
            skipped = True
    except Exception:
        if re.search(r'"skipped"\s*:\s*true', out):
            skipped = True
    if skipped:
        return False, "skipped"
    if proc.returncode != 0:
        return False, f"exit {proc.returncode}: {out}"
    return True, out


def process_pending_dispatch(
    state: dict[str, Any],
    *,
    state_path: pathlib.Path,
    project: str,
    dry_run: bool = False,
) -> list[str]:
    completed: list[str] = []
    pending = state.setdefault("pending_dispatch", {})
    ready_by_repo: dict[str, list[str]] = {}

    for key in sorted(list(pending.keys())):
        entry = pending.get(key)
        if not isinstance(entry, dict):
            pending.pop(key, None)
            if not dry_run:
                save_state(state_path, state)
            continue
        ent_repo = str(entry.get("repo") or "")
        pr_num = int(entry.get("pr") or 0)
        sha = str(entry.get("sha") or "")
        if dry_run:
            print(
                f"[dry-run] pending dispatch {key}: would ensure AUTO_MERGE: done and run dispatch.py apply",
                file=sys.stderr,
            )
            continue
        if not entry.get("merged"):
            try:
                detail = gh_json(
                    ent_repo,
                    ["pr", "view", str(pr_num), "--json", "state,headRefOid,mergedAt"],
                )
            except Exception as exc:
                print(f"pending {key}: failed to inspect PR state: {exc}", file=sys.stderr)
                continue
            if not isinstance(detail, dict) or str(detail.get("state") or "").upper() != "MERGED":
                pending.pop(key, None)
                save_state(state_path, state)
                continue
            entry["merged"] = True
            entry["merged_at"] = str(detail.get("mergedAt") or entry.get("merged_at") or "")
            save_state(state_path, state)
        if not entry.get("comment_posted"):
            try:
                post_pr_comment(ent_repo, pr_num, f"AUTO_MERGE: done (sha={sha}, mode=merge)")
            except Exception as exc:
                print(f"pending {key}: failed to post done comment: {exc}", file=sys.stderr)
                save_state(state_path, state)
                continue
            entry["comment_posted"] = True
            save_state(state_path, state)
        mc_id = str(entry.get("mc_issue_id") or "")
        if mc_id and not entry.get("mc_sync_complete"):
            try:
                issue = multica_json(["issue", "get", mc_id, "--compact"])
                if not isinstance(issue, dict) or not issue.get("status"):
                    raise RuntimeError("invalid MultiCA issue response")
                status = str(issue["status"])
                if status == "in_review":
                    original_updated = str(entry.get("mc_updated_at") or "")
                    if not original_updated or str(issue.get("updated_at") or "") != original_updated:
                        raise RuntimeError("MultiCA issue changed since merge gate; manual review required")
                    runs = multica_json(["issue", "runs", mc_id, "--active"])
                    if not isinstance(runs, list):
                        raise RuntimeError("invalid active runs response")
                    if runs:
                        raise RuntimeError("MultiCA issue has active runs")
                    _run_checked(["multica", "issue", "status", mc_id, "done", "--no-start"])
                # Do not overwrite a later human or workflow transition.
                entry["mc_sync_complete"] = True
                save_state(state_path, state)
            except Exception as exc:
                print(f"pending {key}: MultiCA sync incomplete ({exc}); retain pending", file=sys.stderr)
        if not entry.get("dispatch_complete"):
            ready_by_repo.setdefault(ent_repo, []).append(key)
        elif not mc_id or entry.get("mc_sync_complete"):
            pending.pop(key, None)
            completed.append(key)
            save_state(state_path, state)

    for ent_repo, keys in sorted(ready_by_repo.items()):
        ok, detail = run_dispatch_apply(ent_repo, project)
        if not ok:
            print(
                f"pending {', '.join(keys)}: dispatch.py apply incomplete ({detail}); retain pending",
                file=sys.stderr,
            )
            save_state(state_path, state)
            continue
        for key in keys:
            entry = pending[key]
            entry["dispatch_complete"] = True
            if not entry.get("mc_issue_id") or entry.get("mc_sync_complete"):
                pending.pop(key, None)
                completed.append(key)
        save_state(state_path, state)

    return completed


def collect_evaluations(
    repo: str,
    project_arg: str,
    base_branch: str = DEFAULT_BASE_BRANCH,
) -> dict[str, Any]:
    project_id = resolve_project_id(project_arg)
    mc_issues = list_all_project_issues(project_id, include_closed=True)
    raw_prs = gh_json(
        repo,
        [
            "pr",
            "list",
            "--state",
            "open",
            "--base",
            base_branch,
            "--limit",
            "200",
            "--json",
            "number,title,state,isDraft,baseRefName,headRefOid,headRefName,url",
        ],
    ) or []

    mc_by_gh: dict[int, list[dict[str, Any]]] = {}
    for mc in mc_issues:
        gh_num = extract_gh_issue_number(mc)
        if gh_num is not None:
            mc_by_gh.setdefault(int(gh_num), []).append(mc)

    gh_issue_cache: dict[int, dict[str, Any] | None] = {}
    active_runs_cache: dict[str, list[dict[str, Any]]] = {}
    evaluations: list[dict[str, Any]] = []
    open_pr_numbers: set[int] = set()
    scanned = 0

    for summary in raw_prs:
        if not isinstance(summary, dict):
            continue
        number = int(summary.get("number") or 0)
        if number > 0:
            open_pr_numbers.add(number)
        if str(summary.get("state") or "OPEN").upper() != "OPEN":
            continue
        if str(summary.get("baseRefName") or base_branch) != base_branch:
            continue
        if summary.get("isDraft"):
            continue
        scanned += 1
        try:
            pr = gh_json(
                repo,
                [
                    "pr",
                    "view",
                    str(number),
                    "--json",
                    "number,title,state,isDraft,baseRefName,headRefOid,headRefName,body,"
                    "mergeable,mergeStateStatus,statusCheckRollup,comments,url",
                ],
            )
        except RuntimeError:
            evaluations.append(
                {
                    "pr_number": number,
                    "head_sha": str(summary.get("headRefOid") or ""),
                    "action": "skip",
                    "reason": "pr_view_failed",
                    "url": summary.get("url"),
                    "pr": summary,
                }
            )
            continue
        if not isinstance(pr, dict):
            evaluations.append(
                {
                    "pr_number": number,
                    "head_sha": str(summary.get("headRefOid") or ""),
                    "action": "skip",
                    "reason": "pr_view_failed",
                    "url": summary.get("url"),
                    "pr": summary,
                }
            )
            continue
        gh_num, err = resolve_gh_issue_number(pr, mc_issues)
        if err or gh_num is None:
            evaluations.append(
                {
                    "pr_number": number,
                    "head_sha": str(pr.get("headRefOid") or ""),
                    "action": "skip",
                    "reason": err or "no_issue_ref",
                    "url": pr.get("url"),
                    "pr": pr,
                }
            )
            continue
        if gh_num not in gh_issue_cache:
            try:
                gh_issue_cache[gh_num] = gh_json(
                    repo,
                    [
                        "issue",
                        "view",
                        str(gh_num),
                        "--json",
                        "number,title,state,stateReason,labels,body,comments,url",
                    ],
                )
            except RuntimeError:
                gh_issue_cache[gh_num] = None
        gh_issue = gh_issue_cache[gh_num]
        mc_issue = select_primary_mc_issue(mc_by_gh.get(gh_num) or [])
        active_runs: list[dict[str, Any]] = []
        if mc_issue is not None:
            mc_id = str(mc_issue["id"])
            if mc_id not in active_runs_cache:
                active_runs_cache[mc_id] = unwrap_list(
                    multica_json(["issue", "runs", mc_id, "--active"]),
                    "runs",
                    "tasks",
                    "items",
                )
            active_runs = active_runs_cache[mc_id]
        ev = evaluate_pr(
            pr,
            gh_issue=gh_issue,
            mc_issue=mc_issue,
            mc_active_runs=active_runs,
            base_branch=base_branch,
        )
        ev["url"] = pr.get("url")
        evaluations.append(ev)

    return {
        "project_id": project_id,
        "mc_issues": mc_issues,
        "prs_scanned": scanned,
        "open_pr_numbers": open_pr_numbers,
        "evaluations": evaluations,
    }


def _blocked_comment_lines(ev: dict[str, Any], count: int, *, escalated: bool) -> list[str]:
    sha = str(ev.get("head_sha") or "")
    reason = str(ev.get("reason") or "merge_failed")
    lines = [
        f"AUTO_MERGE_BLOCKED: pr=#{ev.get('pr_number')} sha={sha} reason={reason} attempt={count}",
        "",
        "The verified PR could not be merged automatically. Worker: rebase the same PR onto main,",
        "resolve conflicts, push the updated commit, and complete a fresh verification handoff.",
    ]
    if escalated:
        lines.extend(
            [
                "",
                "AUTO_MERGE_ESCALATED: two consecutive AutoMerge failures occurred for this PR/head.",
                "Automated recovery stopped; a human operator must resolve and requeue the task.",
            ]
        )
    return lines


def handle_merge(
    ev: dict[str, Any],
    *,
    repo: str,
    state: dict[str, Any],
    state_path: pathlib.Path,
) -> str:
    pr_num = int(ev["pr_number"])
    sha = str(ev["head_sha"])
    key = f"{repo}#{pr_num}"
    pending = state.setdefault("pending_dispatch", {})
    pending[key] = {
        "repo": repo,
        "pr": pr_num,
        "sha": sha,
        "mc_issue_id": str(ev.get("mc_issue_id") or ""),
        "mc_updated_at": str(ev.get("mc_updated_at") or ""),
        "merged": False,
        "comment_posted": False,
        "created_at": to_iso(utc_now()),
    }
    save_state(state_path, state)

    try:
        _run_checked(
            [
                gh_bin(),
                "pr",
                "merge",
                str(pr_num),
                "--repo",
                repo,
                "--merge",
                "--match-head-commit",
                sha,
            ]
        )
    except Exception as exc:
        print(f"PR #{pr_num}: merge command error: {exc}", file=sys.stderr)
        try:
            detail = gh_json(
                repo,
                ["pr", "view", str(pr_num), "--json", "state,headRefOid,mergedAt,mergeStateStatus,mergeable"],
            )
        except Exception as view_exc:
            # Keep pending entry (merged=False) so next tick can verify whether merge actually landed.
            print(
                f"PR #{pr_num}: unable to verify PR state after merge error ({view_exc}); deferring to next tick",
                file=sys.stderr,
            )
            return "deferred_verify"

        pr_state = str((detail or {}).get("state") or "").upper() if isinstance(detail, dict) else ""
        pr_head = str((detail or {}).get("headRefOid") or "") if isinstance(detail, dict) else ""
        if pr_state == "MERGED":
            pending[key]["merged"] = True
            pending[key]["merged_at"] = str(detail.get("mergedAt") or to_iso(utc_now()))
            save_state(state_path, state)
            print(f"PR #{pr_num}: confirmed merged {sha} after transient command error", file=sys.stderr)
            return "merged"

        pending.pop(key, None)
        save_state(state_path, state)

        if pr_state != "OPEN" or (pr_head and pr_head.lower() != sha.lower()):
            print(
                f"PR #{pr_num}: state={pr_state or 'unknown'} head={pr_head or 'unknown'} changed; skip degrade",
                file=sys.stderr,
            )
            return "merge_skipped_changed"

        if TRANSIENT_MERGE_ERR_RE.search(str(exc)):
            print(f"PR #{pr_num}: transient merge error; will retry next tick without degrading", file=sys.stderr)
            return "merge_transient_retry"

        degraded_ev = {**ev, "action": "degrade", "reason": "merge_failed"}
        handle_degrade(degraded_ev, repo=repo, state=state, state_path=state_path)
        return "merge_failed_degraded"

    pending[key]["merged"] = True
    pending[key]["merged_at"] = to_iso(utc_now())
    save_state(state_path, state)
    print(f"PR #{pr_num}: merged {sha}", file=sys.stderr)
    return "merged"


def handle_degrade(
    ev: dict[str, Any],
    *,
    repo: str,
    state: dict[str, Any],
    state_path: pathlib.Path,
) -> dict[str, Any]:
    pr_num = int(ev["pr_number"])
    key = f"{repo}#{pr_num}"
    signature = failure_signature(ev)
    count = compute_failure_count(state, key, signature)
    escalated = count >= 2
    failures = state.setdefault("failures", {})
    failures[key] = {**signature, "count": count, "updated_at": to_iso(utc_now())}
    save_state(state_path, state)

    comment = "\n".join(_blocked_comment_lines(ev, count, escalated=escalated))

    # 1) Post AUTO_MERGE_BLOCKED comments (MultiCA first so dispatch.py sees the requeue signal).
    for label, func in (
        ("MultiCA issue", lambda: post_multica_comment(str(ev["mc_issue_id"]), comment) if ev.get("mc_issue_id") else None),
        ("GitHub issue", lambda: post_issue_comment(repo, int(ev["gh_issue_number"]), comment) if ev.get("gh_issue_number") else None),
        ("PR", lambda: post_pr_comment(repo, pr_num, comment)),
    ):
        try:
            func()
            print(f"PR #{pr_num}: posted AUTO_MERGE_BLOCKED to {label}", file=sys.stderr)
        except Exception as exc:
            print(f"PR #{pr_num}: failed to post to {label}: {exc}", file=sys.stderr)

    # 2) Switch GitHub label BEFORE moving MultiCA status (matches dispatch.py atomic order).
    if ev.get("gh_issue_number"):
        target_label = "task-blocked" if escalated else "task-agent-doing"
        try:
            set_issue_task_label(
                repo,
                int(ev["gh_issue_number"]),
                target_label,
                existing_labels=set(ev.get("issue_labels") or []),
                dry_run=False,
            )
            print(f"PR #{pr_num}: GitHub issue #{ev['gh_issue_number']} -> {target_label}", file=sys.stderr)
        except Exception as exc:
            print(f"PR #{pr_num}: failed to set GitHub label {target_label}: {exc}", file=sys.stderr)

    # 3) Update MultiCA status (blocked uses --no-start; in_progress intentionally triggers Worker).
    target_mc = "blocked" if escalated else "in_progress"
    if ev.get("mc_issue_id"):
        mc_cmd = ["multica", "issue", "status", str(ev["mc_issue_id"]), target_mc]
        if escalated:
            mc_cmd.append("--no-start")
        try:
            _run_checked(mc_cmd)
            print(f"PR #{pr_num}: MultiCA {ev.get('mc_identifier') or ev['mc_issue_id']} -> {target_mc}", file=sys.stderr)
        except Exception as exc:
            print(f"PR #{pr_num}: failed to move MultiCA to {target_mc}: {exc}", file=sys.stderr)

    return {"escalated": escalated, "count": count}


def clear_failure_on_success(state: dict[str, Any], state_path: pathlib.Path, repo: str, pr_num: int) -> None:
    failures = state.setdefault("failures", {})
    key = f"{repo}#{pr_num}"
    if key in failures:
        failures.pop(key, None)
        save_state(state_path, state)


def prune_closed_pr_failures(
    state: dict[str, Any],
    state_path: pathlib.Path,
    repo: str,
    open_pr_numbers: set[int] | None,
) -> None:
    if open_pr_numbers is None:
        return
    failures = state.setdefault("failures", {})
    prefix = f"{repo}#"
    stale_keys = [
        k
        for k in list(failures.keys())
        if k.startswith(prefix) and k[len(prefix) :].isdigit() and int(k[len(prefix) :]) not in open_pr_numbers
    ]
    if stale_keys:
        for k in stale_keys:
            failures.pop(k, None)
        save_state(state_path, state)


def cmd_plan(args: argparse.Namespace) -> int:
    validate_environment()
    lock_fp = acquire_lock(pathlib.Path(args.lock_file), shared=True)
    if lock_fp is None:
        print(json.dumps({"skipped": True, "reason": "lock_busy"}))
        return 0
    try:
        data = collect_evaluations(args.repo, args.project, args.base)
    finally:
        lock_fp.close()
    compact = [compact_evaluation(ev) for ev in data["evaluations"]]
    print(
        json.dumps(
            {
                "mode": "plan",
                "repo": args.repo,
                "project_id": data["project_id"],
                "prs_scanned": data["prs_scanned"],
                "evaluations": compact,
            },
            ensure_ascii=False,
            indent=2,
        )
    )
    return 0


def cmd_apply(args: argparse.Namespace) -> int:
    validate_environment()
    lock_path = pathlib.Path(args.lock_file)
    state_path = pathlib.Path(args.state_file)
    lock_fp = acquire_lock(lock_path, shared=False)
    if lock_fp is None:
        print(json.dumps({"skipped": True, "reason": "lock_busy"}))
        return 0
    try:
        state = load_state(state_path)
        if args.dry_run:
            data = collect_evaluations(args.repo, args.project, args.base)
            actions = []
            for ev in data["evaluations"]:
                action = ev.get("action")
                item = compact_evaluation(ev)
                if action == "merge":
                    item["planned"] = (
                        f"gh pr merge {ev['pr_number']} --merge --match-head-commit {ev['head_sha']}, "
                        "then AUTO_MERGE: done and dispatch.py apply"
                    )
                elif action == "degrade":
                    sig = failure_signature(ev)
                    count = compute_failure_count(state, f"{args.repo}#{int(ev['pr_number'])}", sig)
                    item["planned"] = (
                        f"AUTO_MERGE_BLOCKED ({'escalate task-blocked/blocked' if count >= 2 else 'return to task-agent-doing/in_progress'})"
                    )
                actions.append(item)
            if state.get("pending_dispatch"):
                print(
                    f"[dry-run] pending dispatch keys: {sorted(state['pending_dispatch'])}",
                    file=sys.stderr,
                )
            print(
                json.dumps(
                    {
                        "mode": "apply-dry-run",
                        "repo": args.repo,
                        "project_id": data["project_id"],
                        "prs_scanned": data["prs_scanned"],
                        "evaluations": actions,
                    },
                    ensure_ascii=False,
                    indent=2,
                )
            )
            return 0

        processed: list[str] = []
        if state.get("pending_dispatch"):
            processed = process_pending_dispatch(state, state_path=state_path, project=args.project)

        data = collect_evaluations(args.repo, args.project, args.base)
        prune_closed_pr_failures(state, state_path, args.repo, data.get("open_pr_numbers"))
        results: list[dict[str, Any]] = []
        for ev in data["evaluations"]:
            action = ev.get("action")
            item = compact_evaluation(ev)
            if action == "merge":
                merge_outcome = handle_merge(ev, repo=args.repo, state=state, state_path=state_path)
                if merge_outcome == "merged":
                    clear_failure_on_success(state, state_path, args.repo, int(ev["pr_number"]))
                item["result"] = merge_outcome
            elif action == "degrade":
                outcome = handle_degrade(ev, repo=args.repo, state=state, state_path=state_path)
                item["result"] = "escalated" if outcome["escalated"] else "degraded"
                item["attempt"] = outcome["count"]
            results.append(item)

        if state.get("pending_dispatch"):
            more = process_pending_dispatch(state, state_path=state_path, project=args.project)
            processed.extend(more)

        print(
            json.dumps(
                {
                    "mode": "apply",
                    "repo": args.repo,
                    "project_id": data["project_id"],
                    "prs_scanned": data["prs_scanned"],
                    "pending_dispatch_processed": processed,
                    "evaluations": results,
                },
                ensure_ascii=False,
                indent=2,
            )
        )
        return 0
    finally:
        lock_fp.close()


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="ShipHelm 0-token AutoMerge gate")
    sub = parser.add_subparsers(dest="command", required=True)

    def add_common(p: argparse.ArgumentParser) -> None:
        p.add_argument("--repo", default=DEFAULT_REPO, help="GitHub repo owner/name")
        p.add_argument("--project", default=DEFAULT_PROJECT, help="MultiCA project title or id")
        p.add_argument("--base", default=DEFAULT_BASE_BRANCH, help="Base branch")
        p.add_argument("--lock-file", default=DEFAULT_LOCK_FILE)
        p.add_argument("--state-file", default=DEFAULT_STATE_FILE)

    p_plan = sub.add_parser("plan", help="Read-only gate evaluation")
    add_common(p_plan)

    p_apply = sub.add_parser("apply", help="Evaluate and merge eligible PRs")
    add_common(p_apply)
    p_apply.add_argument("--dry-run", action="store_true", help="Report actions without mutating anything")
    return parser


def _normalize_argv(argv: list[str]) -> list[str]:
    """Allow shared options before or after the subcommand."""
    tokens = list(argv)
    for idx, token in enumerate(tokens):
        if token in {"plan", "apply"}:
            if idx == 0:
                return tokens
            return [token, *tokens[:idx], *tokens[idx + 1 :]]
    return tokens


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    raw = list(sys.argv[1:] if argv is None else argv)
    args = parser.parse_args(_normalize_argv(raw))
    if args.command == "plan":
        return cmd_plan(args)
    if args.command == "apply":
        return cmd_apply(args)
    parser.error("unknown command")
    return 2


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except RuntimeError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise SystemExit(1)


