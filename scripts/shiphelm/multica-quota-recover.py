#!/usr/bin/env python3
"""
ShipHelm MultiCA 5h quota exhaustion 0-token recovery watcher.

Runs periodically via systemd --user timer (no LLM calls, 0 token cost):
1. Scans open `in_progress` and `in_review` issues in the target MultiCA project.
2. Skips issues with active runs or `in_review` issues that already passed verification.
3. Detects runs that failed due to provider 5h quota / rate-limit exhaustion
   (`agent_error.provider_capacity_or_rate_limit` or 429/quota error text).
4. Parses explicit reset time (+2m buffer) or applies stepped backoff (30m -> 60m).
5. Resumes at most 1 canary issue per provider per tick via `multica issue rerun-task`
   (without `--fresh` to preserve checkpoint/workdir; falls back to `--fresh` only if
   the original checkout is missing).
6. Escalates to `blocked` (+ GitHub `task-blocked`) only after waiting > max_wait_hours
   (default 6h) without recovery.
7. Also recovers the Dispatcher autopilot if its latest run failed due to quota exhaustion
   and GitHub still has open `task-todo` issues.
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
    ACTIVE_RUN_STATUSES as ACTIVE_STATUSES,
    TASK_LABELS,
    daemon_is_running,
    extract_gh_issue_number as _extract_gh_issue_num_int,
    gh_bin,
    has_verifier_pass_since_last_handover,
    is_quota_failure,
    list_all_project_issues,
    multica_json,
    resolve_project_id,
    run_cmd,
    unwrap_list,
)

DEFAULT_BACKOFF_MINUTES = [30, 60, 60, 60, 60, 60]
RESET_BUFFER_SECONDS = 120
DEFAULT_LARK_EVENT_DIR = pathlib.Path("/data/home/.local/state/shiphelm-lark-events")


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


def parse_reset_time(error_text: str, now: dt.datetime, attempts: int) -> dt.datetime:
    text = error_text or ""

    # 1. Explicit ISO / RFC3339 timestamp in error text
    iso_match = re.search(r"(20\d{2}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))", text)
    if iso_match:
        parsed = parse_iso(iso_match.group(1))
        if parsed and parsed > now:
            return parsed + dt.timedelta(seconds=RESET_BUFFER_SECONDS)

    # 2. Relative duration: e.g. "in 2h 15m", "in 45 minutes", "in 3 hours"
    hm = re.search(
        r"\bin\s+(?:(\d+)\s*(?:h|hr|hrs|hour|hours))?\s*(?:(\d+)\s*(?:m|min|mins|minute|minutes))?(?:\s*(\d+)\s*(?:s|sec|secs|second|seconds))?",
        text,
        re.IGNORECASE,
    )
    if hm and any(hm.groups()):
        hours = int(hm.group(1) or 0)
        mins = int(hm.group(2) or 0)
        secs = int(hm.group(3) or 0)
        delta = dt.timedelta(hours=hours, minutes=mins, seconds=secs)
        if delta.total_seconds() >= 60:
            return now + delta + dt.timedelta(seconds=RESET_BUFFER_SECONDS)

    # 3. Stepped backoff fallback (30m -> 60m -> 60m ...)
    idx = min(max(attempts, 0), len(DEFAULT_BACKOFF_MINUTES) - 1)
    return now + dt.timedelta(minutes=DEFAULT_BACKOFF_MINUTES[idx])


def extract_gh_issue_number(issue: dict[str, Any]) -> str | None:
    num = _extract_gh_issue_num_int(issue)
    return str(num) if num is not None else None


def load_state(path: pathlib.Path) -> dict[str, Any]:
    if not path.exists():
        return {"issues": {}, "autopilots": {}}
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(data, dict):
            data.setdefault("issues", {})
            data.setdefault("autopilots", {})
            return data
    except Exception:
        pass
    return {"issues": {}, "autopilots": {}}


def save_state(path: pathlib.Path, state: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(state, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    tmp.replace(path)


def emit_lark_event(
    event_dir: pathlib.Path,
    event_type: str,
    issue: dict[str, Any],
    entry: dict[str, Any],
    now: dt.datetime,
    max_wait_hours: float,
) -> None:
    """Write a deterministic event before quota state can be cleaned up."""
    run_id = str(entry.get("failed_run_id") or "unknown")
    attempt = int(entry.get("attempt", int(entry.get("attempts", 0)) + 1)) if event_type in {"quota_resume_intent", "quota_resume_started"} else 0
    event_id = hashlib.sha256(f"quota:{run_id}:{event_type}:{attempt}".encode()).hexdigest()[:24]
    gh_num = extract_gh_issue_number(issue)
    event = {
        "event_id": event_id,
        "event_type": event_type,
        "source": "multica-quota-recover",
        "occurred_at": to_iso(now),
        "issue_id": str(issue.get("id") or ""),
        "issue_identifier": str(issue.get("identifier") or ""),
        "target": str(issue.get("title") or issue.get("identifier") or "任务"),
        "issue_number": int(gh_num) if gh_num else None,
        "issue_title": str(issue.get("title") or ""),
        "provider": str(entry.get("provider") or "unknown"),
        "run_id": run_id,
        "attempt": attempt,
        "first_seen_at": str(entry.get("first_seen_at") or ""),
        "next_retry_at": str(entry.get("next_retry_at") or ""),
        "max_wait_hours": max_wait_hours,
    }
    event_dir.mkdir(parents=True, exist_ok=True)
    os.chmod(event_dir, 0o700)
    target = event_dir / f"{event_id}.json"
    if target.exists():
        return
    temp = event_dir / f".{event_id}.{os.getpid()}.tmp"
    temp.write_text(json.dumps(event, ensure_ascii=False, sort_keys=True) + "\n", encoding="utf-8")
    os.chmod(temp, 0o600)
    temp.replace(target)


def pending_resume_intent(event_dir: pathlib.Path, issue_id: str, run_id: str | None = None) -> pathlib.Path | None:
    if not event_dir.exists():
        return None
    for path in event_dir.glob("*.json"):
        try:
            item = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if (item.get("event_type") == "quota_resume_intent" and item.get("issue_id") == issue_id
                and (run_id is None or item.get("run_id") == run_id)):
            return path
    return None


def promote_resume_intent(path: pathlib.Path, now: dt.datetime) -> None:
    event = json.loads(path.read_text(encoding="utf-8"))
    event["event_type"] = "quota_resume_started"
    event["occurred_at"] = to_iso(now)
    event_id = hashlib.sha256(
        f"quota:{event.get('run_id', 'unknown')}:quota_resume_started:{int(event.get('attempt', 1))}".encode()
    ).hexdigest()[:24]
    event["event_id"] = event_id
    target = path.parent / f"{event_id}.json"
    temp = path.parent / f".{event_id}.{os.getpid()}.tmp"
    temp.write_text(json.dumps(event, ensure_ascii=False, sort_keys=True) + "\n", encoding="utf-8")
    os.chmod(temp, 0o600)
    temp.replace(target)
    if path != target:
        path.unlink(missing_ok=True)


def sync_github_blocked(repo: str, gh_num: str, dry_run: bool) -> None:
    cmd = [
        gh_bin(),
        "issue",
        "edit",
        gh_num,
        "--repo",
        repo,
        "--remove-label",
        "task-agent-doing",
        "--add-label",
        "task-blocked",
    ]
    if dry_run:
        print(f"[dry-run] would run: {' '.join(cmd)}")
        return
    run_cmd(cmd)


def has_open_gh_task_todo(repo: str) -> bool:
    proc = run_cmd([gh_bin(), "issue", "list", "--repo", repo, "--label", "task-todo", "--state", "open", "--limit", "1", "--json", "number"])
    if proc.returncode != 0:
        return False
    try:
        data = json.loads(proc.stdout or "[]")
        return isinstance(data, list) and len(data) > 0
    except json.JSONDecodeError:
        return False


def sync_closed_github_to_multica(repo: str, issues: list[dict[str, Any]], dry_run: bool, verbose: bool) -> None:
    """0-token drift guard: if a linked GitHub issue was closed / marked wbs-done, sync MultiCA to done/cancelled."""
    gh = gh_bin()
    for issue in issues:
        status = issue.get("status")
        if status in {"done", "cancelled"}:
            continue
        gh_num = extract_gh_issue_number(issue)
        if not gh_num:
            continue
        proc = run_cmd([gh, "-R", repo, "issue", "view", gh_num, "--json", "state,stateReason,labels"])
        if proc.returncode != 0:
            continue
        try:
            gi = json.loads(proc.stdout or "{}")
        except json.JSONDecodeError:
            continue
        labels = {l.get("name") for l in (gi.get("labels") or []) if isinstance(l, dict)}
        is_closed = gi.get("state") == "CLOSED"
        has_wbs_done = "wbs-done" in labels
        if not is_closed and not has_wbs_done:
            continue

        iid = issue["id"]
        ident = issue.get("identifier") or iid[:8]
        target = "cancelled" if (is_closed and gi.get("stateReason") == "NOT_PLANNED" and not has_wbs_done) else "done"

        if is_closed and target == "done" and ("task-reviewing" in labels or not has_wbs_done):
            rm = [lbl for lbl in TASK_LABELS if lbl in labels]
            edit_cmd = [gh, "issue", "edit", gh_num, "--repo", repo, "--add-label", "wbs-done"]
            for lbl in rm:
                edit_cmd.extend(["--remove-label", lbl])
            if dry_run:
                print(f"[dry-run] [{ident}] normalize GH #{gh_num} labels -> wbs-done")
            else:
                run_cmd(edit_cmd)

        if dry_run:
            print(f"[dry-run] [{ident}] sync MultiCA {status} -> {target} (GH #{gh_num} closed/wbs-done)")
        else:
            res = run_cmd(["multica", "issue", "status", iid, target])
            if res.returncode == 0:
                issue["status"] = target
                print(f"[{ident}] synced MultiCA {status} -> {target} from GitHub #{gh_num}")
            elif verbose:
                print(f"[{ident}] failed to sync MultiCA status: {res.stderr.strip()}", file=sys.stderr)


def main() -> int:
    parser = argparse.ArgumentParser(description="Recover MultiCA runs interrupted by 5h quota limits.")
    parser.add_argument("--project", default=os.environ.get("MULTICA_PROJECT", "ShipHelm"), help="Project title or UUID")
    parser.add_argument("--autopilot", default=os.environ.get("MULTICA_AUTOPILOT", "ShipHelm GitHub Dispatcher"), help="Dispatcher autopilot title or UUID")
    parser.add_argument("--repo", default=os.environ.get("SHIPHELM_GH_REPO", "cumbersun/shiphelm"), help="GitHub owner/repo")
    parser.add_argument("--state-file", default=os.environ.get("MULTICA_QUOTA_STATE_FILE", "/data/home/.local/state/multica-quota-recover.json"))
    parser.add_argument("--lark-event-dir", default=os.environ.get("SHIPHELM_LARK_EVENT_DIR", str(DEFAULT_LARK_EVENT_DIR)))
    parser.add_argument("--max-wait-hours", type=float, default=6.0)
    parser.add_argument("--dry-run", action="store_true")
    parser.add_argument("--verbose", action="store_true")
    args = parser.parse_args()

    state_path = pathlib.Path(args.state_file)
    state_path.parent.mkdir(parents=True, exist_ok=True)
    lock_path = state_path.with_suffix(".lock")

    with lock_path.open("w", encoding="utf-8") as lock_fp:
        try:
            fcntl.flock(lock_fp.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            if args.verbose:
                print("Another quota-recover instance is running; exiting.")
            return 0

        if not daemon_is_running():
            if args.verbose:
                print("multica daemon is not running; skipping.")
            return 0

        now = utc_now()
        state = load_state(state_path)

        # Resolve project ID
        try:
            project_id = resolve_project_id(args.project)
        except RuntimeError as exc:
            print(str(exc), file=sys.stderr)
            return 1

        # Map runtime_id -> provider, agent_id -> {name, max_concurrent_tasks, active_runs}
        runtimes = unwrap_list(multica_json(["runtime", "list"]), "runtimes", "items")
        runtime_provider = {r["id"]: r.get("provider", "unknown") for r in runtimes}

        agents = unwrap_list(multica_json(["agent", "list"]), "agents", "items")
        agent_info: dict[str, dict[str, Any]] = {}
        total_active_runs = 0
        for ag in agents:
            aid = ag["id"]
            tasks = unwrap_list(multica_json(["agent", "tasks", aid, "--limit", "20"]), "tasks", "runs", "items")
            active_cnt = sum(1 for t in tasks if t.get("status") in ACTIVE_STATUSES)
            total_active_runs += active_cnt
            agent_info[aid] = {
                "name": ag.get("name", aid),
                "max_concurrent": int(ag.get("max_concurrent_tasks") or 1),
                "active_runs": active_cnt,
                "provider": runtime_provider.get(ag.get("runtime_id", ""), "unknown"),
            }

        # Scan candidate issues in `in_progress` and `in_review` (paginated)
        issues = list_all_project_issues(project_id, include_closed=False)
        sync_closed_github_to_multica(args.repo, issues, dry_run=args.dry_run, verbose=args.verbose)
        active_issue_ids: set[str] = set()
        ready_by_provider: dict[str, list[tuple[dt.datetime, dict[str, Any], dict[str, Any]]]] = {}

        for issue in issues:
            iid = issue["id"]
            ident = issue.get("identifier") or iid[:8]
            status = issue.get("status")
            if status not in {"in_progress", "in_review"}:
                continue

            active_runs = unwrap_list(multica_json(["issue", "runs", iid, "--active"]), "runs", "tasks", "items")
            if active_runs:
                intent = pending_resume_intent(pathlib.Path(args.lark_event_dir), iid)
                if intent:
                    promote_resume_intent(intent, now)
                if args.verbose:
                    print(f"[{ident}] active run in flight; skip.")
                continue

            if status == "in_review":
                comments = unwrap_list(multica_json(["issue", "comment", "list", iid]), "comments", "items")
                if has_verifier_pass_since_last_handover(comments):
                    if args.verbose:
                        print(f"[{ident}] already VERIFIER_RESULT: PASS (awaiting human UAT); skip.")
                    continue

            runs = unwrap_list(multica_json(["issue", "runs", iid]), "runs", "tasks", "items")
            if not runs:
                continue
            latest = runs[0]
            intent = pending_resume_intent(pathlib.Path(args.lark_event_dir), iid)
            if intent:
                pending = json.loads(intent.read_text(encoding="utf-8"))
                if str(latest.get("id") or "") != str(pending.get("run_id") or ""):
                    promote_resume_intent(intent, now)
                elif now - dt.datetime.fromtimestamp(intent.stat().st_mtime, dt.timezone.utc) < dt.timedelta(minutes=10):
                    if args.verbose:
                        print(f"[{ident}] quota resume intent is awaiting reconciliation; skip duplicate rerun.")
                    continue
                else:
                    intent.unlink(missing_ok=True)
            if not is_quota_failure(latest):
                continue

            active_issue_ids.add(iid)
            provider = runtime_provider.get(latest.get("runtime_id", ""), "unknown")
            entry = state["issues"].get(iid)
            if not entry or entry.get("failed_run_id") != latest["id"]:
                attempts = (entry.get("attempts", 0) + 1) if entry else 0
                first_seen = parse_iso(entry.get("first_seen_at")) if entry else None
                first_seen = first_seen or parse_iso(latest.get("completed_at")) or now
                next_retry = parse_reset_time(str(latest.get("error") or ""), now, attempts)
                entry = {
                    "identifier": ident,
                    "issue_id": iid,
                    "failed_run_id": latest["id"],
                    "agent_id": latest.get("agent_id"),
                    "provider": provider,
                    "first_seen_at": to_iso(first_seen),
                    "next_retry_at": to_iso(next_retry),
                    "attempts": attempts,
                    "notified_wait": False,
                }
                state["issues"][iid] = entry
                print(f"[{ident}] detected 5h quota failure on provider={provider}, run={latest['id']}, next_retry_at={entry['next_retry_at']}")
                if not args.dry_run:
                    emit_lark_event(pathlib.Path(args.lark_event_dir), "quota_wait", issue, entry, now, args.max_wait_hours)

                if not args.dry_run and not entry.get("notified_wait"):
                    msg = (
                        f"QUOTA_WAIT: 检测到 `{provider}` 5h 额度/限流中断（Run `{latest['id'][:8]}`），"
                        f"不计入打回或崩溃次数。预计不早于 `{entry['next_retry_at']}` 自动断点续跑。"
                    )
                    run_cmd(["multica", "issue", "comment", "add", iid, "--content", msg])
                    entry["notified_wait"] = True

            first_seen_dt = parse_iso(entry.get("first_seen_at")) or now
            next_retry_dt = parse_iso(entry.get("next_retry_at")) or now

            # Escalate if waited longer than max_wait_hours
            if (now - first_seen_dt).total_seconds() >= args.max_wait_hours * 3600:
                print(f"[{ident}] exceeded max wait ({args.max_wait_hours}h); escalating to blocked.")
                if not args.dry_run:
                    emit_lark_event(pathlib.Path(args.lark_event_dir), "quota_escalated", issue, entry, now, args.max_wait_hours)
                    msg = (
                        f"QUOTA_RECOVERY_TIMEOUT: `{provider}` 额度等待已超过 {args.max_wait_hours:.1f} 小时"
                        f"（首次中断 `{entry['first_seen_at']}`，尝试 {entry['attempts']} 次）仍未恢复，转人工介入。"
                    )
                    run_cmd(["multica", "issue", "comment", "add", iid, "--content", msg])
                    run_cmd(["multica", "issue", "status", iid, "blocked"])
                    gh_num = extract_gh_issue_number(issue)
                    if gh_num:
                        sync_github_blocked(args.repo, gh_num, dry_run=False)
                    state["issues"].pop(iid, None)
                continue

            if now >= next_retry_dt:
                ready_by_provider.setdefault(provider, []).append((first_seen_dt, issue, entry))

        # Prune resolved issues from state
        for stale_id in list(state["issues"].keys()):
            if stale_id not in active_issue_ids:
                state["issues"].pop(stale_id, None)

        # Canary-first resume: at most 1 waiting issue per provider per tick
        for provider, items in ready_by_provider.items():
            items.sort(key=lambda x: x[0])
            _, issue, entry = items[0]
            ident = entry["identifier"]
            aid = entry.get("agent_id")
            ag = agent_info.get(aid or "", {})
            if total_active_runs >= 3 or (ag and ag["active_runs"] >= ag["max_concurrent"]):
                print(f"[{ident}] provider={provider} ready to resume, but concurrency slots full; deferring.")
                continue

            run_id = entry["failed_run_id"]
            print(f"[{ident}] canary resuming provider={provider} run={run_id} (checkpoint mode)")
            if not args.dry_run:
                attempt = int(entry.get("attempts", 0)) + 1
                entry["attempt"] = attempt
                emit_lark_event(pathlib.Path(args.lark_event_dir), "quota_resume_intent", issue, entry, now, args.max_wait_hours)
                proc = run_cmd(["multica", "issue", "rerun-task", run_id, "--output", "json"])
                if proc.returncode != 0 and any(k in (proc.stderr + proc.stdout).lower() for k in ("no such file", "missing", "not found", "corrupt")):
                    print(f"[{ident}] checkpoint workdir unavailable, falling back to --fresh")
                    proc = run_cmd(["multica", "issue", "rerun-task", run_id, "--fresh", "--output", "json"])
                if proc.returncode == 0:
                    intent = pending_resume_intent(pathlib.Path(args.lark_event_dir), iid, run_id)
                    if intent:
                        promote_resume_intent(intent, now)
                    entry["attempts"] = int(entry.get("attempts", 0)) + 1
                    entry["next_retry_at"] = to_iso(parse_reset_time("", now, entry["attempts"]))
                    total_active_runs += 1
                    if ag:
                        ag["active_runs"] += 1
                    print(f"[{ident}] rerun triggered successfully.")
                else:
                    print(f"[{ident}] rerun failed: {proc.stderr.strip() or proc.stdout.strip()}", file=sys.stderr)

        # Also check Dispatcher Autopilot quota failure
        ap_resp = multica_json(["autopilot", "list"]) or {}
        autopilots = ap_resp.get("autopilots", ap_resp if isinstance(ap_resp, list) else [])
        ap = next(
            (a for a in autopilots if a.get("id") == args.autopilot or a.get("title") == args.autopilot or str(a.get("id", "")).startswith(args.autopilot)),
            None,
        )
        if ap:
            ap_id = ap["id"]
            ap_runs_resp = multica_json(["autopilot", "runs", ap_id]) or {}
            ap_runs = ap_runs_resp.get("runs", ap_runs_resp if isinstance(ap_runs_resp, list) else [])
            if ap_runs:
                latest_ap = ap_runs[0]
                ap_intent = pending_resume_intent(pathlib.Path(args.lark_event_dir), f"autopilot:{ap_id}")
                if ap_intent:
                    pending = json.loads(ap_intent.read_text(encoding="utf-8"))
                    if (str(latest_ap.get("id") or "") != str(pending.get("run_id") or "")
                            or latest_ap.get("status") in ACTIVE_STATUSES):
                        promote_resume_intent(ap_intent, now)
                        ap_intent = None
                    elif now - dt.datetime.fromtimestamp(ap_intent.stat().st_mtime, dt.timezone.utc) >= dt.timedelta(minutes=10):
                        ap_intent.unlink(missing_ok=True)
                        ap_intent = None
                if latest_ap.get("status") == "failed" and is_quota_failure(latest_ap) and has_open_gh_task_todo(args.repo):
                    ap_entry = state["autopilots"].get(ap_id)
                    if not ap_entry or ap_entry.get("failed_run_id") != latest_ap["id"]:
                        attempts = (ap_entry.get("attempts", 0) + 1) if ap_entry else 0
                        next_retry = parse_reset_time(str(latest_ap.get("failure_reason") or latest_ap.get("error") or ""), now, attempts)
                        ap_entry = {
                            "failed_run_id": latest_ap["id"],
                            "next_retry_at": to_iso(next_retry),
                            "first_seen_at": to_iso(now),
                            "attempts": attempts,
                            "provider": "Dispatcher",
                        }
                        state["autopilots"][ap_id] = ap_entry
                        print(f"[autopilot:{ap.get('title')}] quota failure detected, next_retry_at={ap_entry['next_retry_at']}")
                        if not args.dry_run:
                            emit_lark_event(
                                pathlib.Path(args.lark_event_dir), "quota_wait",
                                {"id": f"autopilot:{ap_id}", "title": str(ap.get("title") or "Dispatcher Autopilot")},
                                ap_entry, now, args.max_wait_hours,
                            )
                    elif (not ap_intent and now >= (parse_iso(ap_entry.get("next_retry_at")) or now)
                          and total_active_runs < 3):
                        print(f"[autopilot:{ap.get('title')}] triggering quota recovery run")
                        if not args.dry_run:
                            ap_entry["attempt"] = int(ap_entry.get("attempts", 0)) + 1
                            emit_lark_event(
                                pathlib.Path(args.lark_event_dir), "quota_resume_intent",
                                {"id": f"autopilot:{ap_id}", "title": str(ap.get("title") or "Dispatcher Autopilot")},
                                ap_entry, now, args.max_wait_hours,
                            )
                            proc = run_cmd(["multica", "autopilot", "trigger", ap_id])
                            if proc.returncode == 0:
                                intent = pending_resume_intent(pathlib.Path(args.lark_event_dir), f"autopilot:{ap_id}")
                                if intent:
                                    promote_resume_intent(intent, now)
                                ap_entry["attempts"] = int(ap_entry.get("attempts", 0)) + 1
                                ap_entry["next_retry_at"] = to_iso(parse_reset_time("", now, ap_entry["attempts"]))
                else:
                    state["autopilots"].pop(ap_id, None)

        if not args.dry_run:
            save_state(state_path, state)
        elif args.verbose:
            print(f"[dry-run] state preview: {json.dumps(state, ensure_ascii=False)}")

    return 0


if __name__ == "__main__":
    sys.exit(main())
