#!/usr/bin/env python3
"""Run one isolated ShipHelm architecture optimization cycle."""

from __future__ import annotations

import argparse
import contextlib
import datetime as dt
import fcntl
import hashlib
import json
import os
import pathlib
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import uuid
from collections.abc import Iterator

from _multica_common import (
    DEFAULT_PROJECT,
    DEFAULT_REPO,
    TASK_LABELS,
    has_verifier_pass_since_last_handover,
    multica_json,
    resolve_project_id,
    unwrap_list,
)

ROOT = pathlib.Path(__file__).resolve().parents[2]
STATE_DIR = ROOT / ".shiphelm-arch" / "state"
LOG_DIR = ROOT / ".shiphelm-arch" / "logs"
REPORT_DIR = ROOT / ".shiphelm-arch" / "reports"
WORKTREES_DIR = ROOT / ".shiphelm-arch" / "worktrees"
LOCK_PATH = STATE_DIR / "lock.json"
EVENTS_PATH = STATE_DIR / "events.json"
EVENTS_LOCK_PATH = STATE_DIR / "events.lock"
EVENT_SOURCES = ("ci-failure", "new-warning")
EVENT_AUDIT_LIMIT = 500
SANDBOX_STRIP_PREFIXES = (
    "GH_",
    "GITHUB_",
    "MULTICA_",
    "GIT_CONFIG_KEY_",
    "GIT_CONFIG_VALUE_",
)
SANDBOX_STRIP_EXACT = {
    "GH_TOKEN",
    "GITHUB_TOKEN",
    "GH_ENTERPRISE_TOKEN",
    "GITHUB_ENTERPRISE_TOKEN",
    "GH_HOST",
    "GH_CONFIG_DIR",
    "GIT_ASKPASS",
    "GIT_CONFIG_PARAMETERS",
    "GIT_CONFIG_COUNT",
    "GIT_CREDENTIAL_HELPER",
    "GIT_SSH",
    "GIT_SSH_COMMAND",
    "SSH_AUTH_SOCK",
    "SSH_AGENT_PID",
    "NETRC",
}
AGENT = "shiphelm-arch-evolve"
MODEL = os.environ.get(
    "SHIPHELM_ARCH_MODEL",
    "magpie/nvidia/nvidia/nemotron-3.5-super-vl-120b-a12b",
)
PARENT_ISSUE = int(os.environ.get("SHIPHELM_ARCH_PARENT_ISSUE", "89"))
AGENT_RESULT_FIELDS = {
    "metrics",
    "checks",
    "changes",
    "dimensions",
    "candidates",
    "selected_candidate",
    "evidence",
    "roi",
    "blockers",
    "next_action",
    "summary",
    "report_path",
}


def now() -> dt.datetime:
    return dt.datetime.now(dt.timezone.utc)


def iso(value: dt.datetime) -> str:
    return value.replace(microsecond=0).isoformat().replace("+00:00", "Z")


def git(*args: str, cwd: pathlib.Path = ROOT, check: bool = True) -> str:
    proc = subprocess.run(
        ["git", *args], cwd=cwd, text=True, capture_output=True, check=False
    )
    if check and proc.returncode:
        raise RuntimeError(proc.stderr.strip() or f"git {' '.join(args)} failed")
    return proc.stdout.strip()


def source_counts(repo: pathlib.Path) -> dict[str, int]:
    tracked = git("ls-files", "-z", cwd=repo).split("\0")
    counts = {"go_files": 0, "go_lines": 0, "ts_files": 0, "ts_lines": 0}
    for rel in tracked:
        if not rel:
            continue
        path = repo / rel
        if not path.is_file():
            continue
        if path.suffix == ".go":
            key = "go"
        elif path.suffix in {".ts", ".tsx"}:
            key = "ts"
        else:
            continue
        try:
            with path.open("rb") as source:
                lines = sum(1 for _ in source)
        except OSError:
            continue
        counts[f"{key}_files"] += 1
        counts[f"{key}_lines"] += lines
    return counts


def current_baseline() -> dict[str, object]:
    source_branch = git("branch", "--show-current")
    if not source_branch:
        source_branch = "detached"
    fetch = subprocess.run(
        ["git", "fetch", "origin", "main"], cwd=ROOT, text=True, capture_output=True, check=False
    )
    if fetch.returncode:
        raise RuntimeError(fetch.stderr.strip() or "无法更新 origin/main。")
    origin_main = git("rev-parse", "refs/remotes/origin/main")
    return {
        "captured_at": iso(now()),
        "source_branch": source_branch,
        "commit": origin_main,
        "source_counts": {},
        "checks": {
            "go_vet": {"status": "not_run", "reason": "由候选分析阶段测量"},
            "go_build": {"status": "not_run", "reason": "由候选分析阶段测量"},
            "go_test": {"status": "not_run", "reason": "由候选分析阶段测量"},
            "typescript": {"status": "not_run", "reason": "由候选分析阶段测量"},
        },
    }


def write_json(path: pathlib.Path, value: object) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_suffix(path.suffix + ".tmp")
    temp.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    temp.replace(path)


def command_status() -> int:
    last_path = STATE_DIR / "last-run.json"
    if not last_path.exists():
        print("尚无优化运行记录。")
        return 0
    print(last_path.read_text(encoding="utf-8"), end="")
    return 0


def changed_paths(repo: pathlib.Path) -> list[str]:
    status = git("status", "--porcelain", "--untracked-files=all", cwd=repo)
    paths: list[str] = []
    for line in status.splitlines():
        if len(line) < 4:
            continue
        path = line[3:].split(" -> ")[-1]
        if not path.startswith(".shiphelm-arch/"):
            paths.append(path)
    return paths


def cleanup_no_code_worktree(repo: pathlib.Path, branch: str) -> None:
    """Remove only this run's fresh worktree when it has no source changes."""
    resolved = repo.resolve()
    parent = WORKTREES_DIR.resolve()
    if resolved.parent != parent:
        raise RuntimeError(f"拒绝清理非 runner worktree: {resolved}")
    git("worktree", "remove", "--force", str(resolved))
    git("branch", "-D", branch)


def external(
    args: list[str], *, cwd: pathlib.Path = ROOT, input_text: str | None = None
) -> str:
    proc = subprocess.run(args, cwd=cwd, text=True, input=input_text, capture_output=True, check=False)
    if proc.returncode:
        raise RuntimeError(proc.stderr.strip() or proc.stdout.strip() or f"{args[0]} failed")
    return proc.stdout.strip()


def save_run_state(state: dict[str, object]) -> None:
    write_json(STATE_DIR / "last-run.json", state)


def build_event_record(
    *,
    source: str,
    event_id: str = "",
    fingerprint: str = "",
    workflow: str = "",
    commit: str = "",
    warning_key: str = "",
    summary: str = "",
    metadata_json: str = "",
) -> dict[str, object]:
    if source not in EVENT_SOURCES:
        raise RuntimeError(f"不支持的事件来源: {source!r}（允许: {', '.join(EVENT_SOURCES)}）")
    norm_event_id = event_id.strip()
    norm_fingerprint = fingerprint.strip()
    norm_workflow = workflow.strip()
    norm_commit = commit.strip()
    norm_warning_key = warning_key.strip()
    norm_summary = summary.strip()

    metadata: dict[str, object] = {}
    if metadata_json.strip():
        try:
            parsed = json.loads(metadata_json)
        except json.JSONDecodeError as exc:
            raise RuntimeError(f"事件 metadata 不是合法 JSON: {exc}") from exc
        if not isinstance(parsed, dict):
            raise RuntimeError("事件 metadata 必须是 JSON 对象")
        metadata = parsed

    if not norm_fingerprint:
        if not any((norm_event_id, norm_workflow, norm_commit, norm_warning_key, norm_summary)):
            raise RuntimeError(
                "事件触发必须提供 --fingerprint，或至少提供 --event-id/--workflow/--commit/--warning-key/--summary 之一。"
            )
        canonical = json.dumps(
            {
                "source": source,
                "event_id": norm_event_id,
                "workflow": norm_workflow,
                "commit": norm_commit,
                "warning_key": norm_warning_key,
                "summary": norm_summary if not (norm_event_id or norm_warning_key) else "",
            },
            sort_keys=True,
            ensure_ascii=False,
            separators=(",", ":"),
        )
        digest = hashlib.sha256(canonical.encode("utf-8")).hexdigest()[:24]
        norm_fingerprint = f"{source}:{digest}"

    return {
        "source": source,
        "fingerprint": norm_fingerprint,
        "event_id": norm_event_id,
        "workflow": norm_workflow,
        "commit": norm_commit,
        "warning_key": norm_warning_key,
        "summary": norm_summary,
        "metadata": metadata,
    }


@contextlib.contextmanager
def events_ledger_lock() -> Iterator[None]:
    EVENTS_LOCK_PATH.parent.mkdir(parents=True, exist_ok=True)
    with EVENTS_LOCK_PATH.open("a+", encoding="utf-8") as fp:
        fcntl.flock(fp.fileno(), fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(fp.fileno(), fcntl.LOCK_UN)


def load_events_ledger() -> dict[str, object]:
    if not EVENTS_PATH.is_file():
        return {"updated_at": None, "fingerprints": {}, "audit": []}
    try:
        raw = json.loads(EVENTS_PATH.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        raise RuntimeError(f"事件审计账本损坏 ({EVENTS_PATH}): {exc}") from exc
    if not isinstance(raw, dict):
        raise RuntimeError(f"事件审计账本格式非法 ({EVENTS_PATH})")
    fingerprints = raw.get("fingerprints")
    audit = raw.get("audit")
    return {
        "updated_at": raw.get("updated_at"),
        "fingerprints": fingerprints if isinstance(fingerprints, dict) else {},
        "audit": audit if isinstance(audit, list) else [],
    }


def save_events_ledger(ledger: dict[str, object]) -> None:
    audit = ledger.get("audit")
    if isinstance(audit, list) and len(audit) > EVENT_AUDIT_LIMIT:
        ledger["audit"] = audit[-EVENT_AUDIT_LIMIT:]
    ledger["updated_at"] = iso(now())
    write_json(EVENTS_PATH, ledger)


def append_event_audit(
    ledger: dict[str, object],
    event: dict[str, object],
    *,
    decision: str,
    reason: str,
    loop_id: str | None = None,
    branch: str | None = None,
) -> None:
    audit = ledger.setdefault("audit", [])
    if not isinstance(audit, list):
        audit = []
        ledger["audit"] = audit
    audit.append(
        {
            "recorded_at": iso(now()),
            "source": event["source"],
            "fingerprint": event["fingerprint"],
            "event_id": event.get("event_id", ""),
            "workflow": event.get("workflow", ""),
            "commit": event.get("commit", ""),
            "warning_key": event.get("warning_key", ""),
            "summary": event.get("summary", ""),
            "decision": decision,
            "reason": reason,
            "loop_id": loop_id,
            "branch": branch,
        }
    )


def record_event_busy(event: dict[str, object]) -> bool:
    """Record an event received while another cycle holds the lock.

    Returns True if the event fingerprint was already processed (duplicate).
    """
    with events_ledger_lock():
        ledger = load_events_ledger()
        fingerprints = ledger["fingerprints"]
        assert isinstance(fingerprints, dict)
        fp = str(event["fingerprint"])
        existing = fingerprints.get(fp)
        if isinstance(existing, dict):
            existing["delivery_count"] = int(existing.get("delivery_count", 1)) + 1
            existing["duplicate_count"] = int(existing.get("duplicate_count", 0)) + 1
            existing["last_seen_at"] = iso(now())
            append_event_audit(
                ledger,
                event,
                decision="duplicate_skipped",
                reason="duplicate event received while another optimization cycle is running",
                loop_id=str(existing.get("loop_id")) if existing.get("loop_id") else None,
                branch=str(existing.get("branch")) if existing.get("branch") else None,
            )
            save_events_ledger(ledger)
            return True
        append_event_audit(
            ledger,
            event,
            decision="skipped_busy",
            reason="another optimization cycle is currently running",
        )
        save_events_ledger(ledger)
        return False


def check_and_record_duplicate_event(event: dict[str, object]) -> dict[str, object] | None:
    with events_ledger_lock():
        ledger = load_events_ledger()
        fingerprints = ledger["fingerprints"]
        assert isinstance(fingerprints, dict)
        fp = str(event["fingerprint"])
        existing = fingerprints.get(fp)
        if not isinstance(existing, dict):
            return None
        existing["delivery_count"] = int(existing.get("delivery_count", 1)) + 1
        existing["duplicate_count"] = int(existing.get("duplicate_count", 0)) + 1
        existing["last_seen_at"] = iso(now())
        append_event_audit(
            ledger,
            event,
            decision="duplicate_skipped",
            reason=f"duplicate fingerprint already handled by {existing.get('loop_id')}",
            loop_id=str(existing.get("loop_id")) if existing.get("loop_id") else None,
            branch=str(existing.get("branch")) if existing.get("branch") else None,
        )
        save_events_ledger(ledger)
        return dict(existing)


def record_event_skipped_handoff(event: dict[str, object], reason: str) -> None:
    with events_ledger_lock():
        ledger = load_events_ledger()
        append_event_audit(
            ledger,
            event,
            decision="skipped_pending_handoff",
            reason=reason,
        )
        save_events_ledger(ledger)


def record_event_accepted(
    event: dict[str, object], *, run_id: str, branch: str, baseline_commit: str
) -> None:
    ts = iso(now())
    with events_ledger_lock():
        ledger = load_events_ledger()
        fingerprints = ledger["fingerprints"]
        assert isinstance(fingerprints, dict)
        fp = str(event["fingerprint"])
        fingerprints[fp] = {
            **event,
            "first_seen_at": ts,
            "last_seen_at": ts,
            "delivery_count": 1,
            "duplicate_count": 0,
            "status": "running",
            "loop_id": run_id,
            "branch": branch,
            "baseline_commit": baseline_commit,
            "head_commit": None,
            "code_changed": False,
            "handoff": None,
        }
        append_event_audit(
            ledger,
            event,
            decision="accepted",
            reason="started isolated optimization cycle",
            loop_id=run_id,
            branch=branch,
        )
        save_events_ledger(ledger)


def update_event_outcome(event: dict[str, object] | None, state: dict[str, object]) -> None:
    if not event:
        return
    with events_ledger_lock():
        ledger = load_events_ledger()
        fingerprints = ledger["fingerprints"]
        assert isinstance(fingerprints, dict)
        fp = str(event["fingerprint"])
        entry = fingerprints.get(fp)
        if not isinstance(entry, dict):
            return
        entry["status"] = state.get("status")
        entry["branch"] = state.get("branch")
        entry["head_commit"] = state.get("head_commit")
        entry["code_changed"] = bool(state.get("code_changed"))
        entry["exit_code"] = state.get("exit_code")
        entry["handoff"] = state.get("handoff")
        entry["finished_at"] = state.get("finished_at")
        entry["last_seen_at"] = iso(now())
        save_events_ledger(ledger)


def _write_executable(path: pathlib.Path, content: str) -> None:
    path.write_text(content, encoding="utf-8")
    path.chmod(stat.S_IRWXU | stat.S_IRGRP | stat.S_IXGRP | stat.S_IROTH | stat.S_IXOTH)


def _build_blocked_tool_shim(tool_name: str, reason: str) -> str:
    return (
        "#!/bin/sh\n"
        f"printf '%s\\n' 'arch-evolve sandbox: {tool_name} is blocked ({reason}).' >&2\n"
        "exit 126\n"
    )


def _build_git_shim(real_git: str) -> str:
    return f"""#!{sys.executable}
import os
import sys

REAL_GIT = {real_git!r}
BLOCKED_SUBCOMMANDS = {{
    "push",
    "send-email",
    "credential",
    "credential-store",
    "credential-cache",
    "credential-osxkeychain",
    "credential-manager",
    "clean",
}}
BLOCKED_REMOTE_ACTIONS = {{
    "add",
    "rename",
    "remove",
    "rm",
    "set-head",
    "set-branches",
    "set-url",
    "prune",
    "update",
}}
BLOCKED_CONFIG_PREFIXES = (
    "credential.",
    "core.sshcommand",
    "core.askpass",
    "http.",
    "url.",
)
OPTS_WITH_ARG = {{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env"}}


def deny(reason: str) -> None:
    sys.stderr.write(f"arch-evolve sandbox: git blocked ({{reason}}).\\n")
    raise SystemExit(126)


def check_config_override(expr: str) -> None:
    key = expr.split("=", 1)[0].strip().lower()
    if any(key.startswith(prefix) for prefix in BLOCKED_CONFIG_PREFIXES):
        deny(f"disallowed git -c override: {{key}}")


args = sys.argv[1:]
idx = 0
subcmd = None
subcmd_args = []
while idx < len(args):
    tok = args[idx]
    if tok == "--":
        idx += 1
        break
    if tok in OPTS_WITH_ARG:
        if idx + 1 < len(args):
            if tok == "-c":
                check_config_override(args[idx + 1])
            idx += 2
            continue
        idx += 1
        continue
    if tok.startswith("-c") and len(tok) > 2:
        check_config_override(tok[2:])
        idx += 1
        continue
    if tok.startswith("-C") and len(tok) > 2:
        idx += 1
        continue
    if tok.startswith("--") and "=" in tok:
        idx += 1
        continue
    if tok.startswith("-"):
        idx += 1
        continue
    subcmd = tok
    subcmd_args = args[idx + 1 :]
    break

if subcmd in BLOCKED_SUBCOMMANDS:
    deny(f"subcommand {{subcmd!r}} is prohibited in unattended agent sessions")
if subcmd == "remote":
    non_flags = [a for a in subcmd_args if not a.startswith("-")]
    if non_flags and non_flags[0] in BLOCKED_REMOTE_ACTIONS:
        deny(f"remote mutation {{non_flags[0]!r}} is prohibited in unattended agent sessions")
if subcmd == "reset" and "--hard" in subcmd_args:
    deny("destructive 'git reset --hard' is prohibited in unattended agent sessions")
if subcmd == "config":
    if any(flag in subcmd_args for flag in ("--global", "--system")):
        deny("modifying global/system git config is prohibited in unattended agent sessions")

os.execv(REAL_GIT, [REAL_GIT, *args])
"""


@contextlib.contextmanager
def agent_execution_env(
    run_id: str, *, base_env: dict[str, str] | None = None
) -> Iterator[dict[str, str]]:
    """Build a credential-stripped, fail-closed execution environment for the agent subprocess."""
    real_git = shutil.which("git")
    if not real_git:
        raise RuntimeError("找不到宿主 git 可执行文件，无法构建受限执行边界。")
    source_env = dict(os.environ if base_env is None else base_env)

    with tempfile.TemporaryDirectory(prefix=f"shiphelm-arch-sandbox-{run_id}-") as tmp_dir:
        sandbox_root = pathlib.Path(tmp_dir)
        sandbox_home = sandbox_root / "home"
        sandbox_xdg_config = sandbox_root / "xdg-config"
        sandbox_xdg_state = sandbox_root / "xdg-state"
        sandbox_bin = sandbox_root / "bin"
        sandbox_gitconfig = sandbox_root / "gitconfig"

        for directory in (sandbox_home, sandbox_xdg_config, sandbox_xdg_state, sandbox_bin):
            directory.mkdir(parents=True, exist_ok=True)
            directory.chmod(0o700)

        sandbox_gitconfig.write_text(
            "[user]\n"
            "\tname = ShipHelm Arch Evolve\n"
            "\temail = arch-evolve@shiphelm.local\n"
            "[credential]\n"
            "\thelper =\n"
            "[core]\n"
            "\tsshCommand = /bin/false\n",
            encoding="utf-8",
        )

        _write_executable(
            sandbox_bin / "gh",
            _build_blocked_tool_shim(
                "gh",
                "remote GitHub operations are owned by the outer controller",
            ),
        )
        _write_executable(
            sandbox_bin / "multica",
            _build_blocked_tool_shim(
                "multica",
                "MultiCA handoff is owned by the outer controller",
            ),
        )
        _write_executable(sandbox_bin / "git", _build_git_shim(real_git))

        sanitized: dict[str, str] = {}
        for key, value in source_env.items():
            upper = key.upper()
            if upper in SANDBOX_STRIP_EXACT or any(
                upper.startswith(prefix) for prefix in SANDBOX_STRIP_PREFIXES
            ):
                continue
            sanitized[key] = value

        existing_path = sanitized.get("PATH", os.defpath)
        sanitized.update(
            {
                "HOME": str(sandbox_home),
                "XDG_CONFIG_HOME": str(sandbox_xdg_config),
                "XDG_STATE_HOME": str(sandbox_xdg_state),
                "GH_CONFIG_DIR": str(sandbox_xdg_config / "gh"),
                "GIT_CONFIG_GLOBAL": str(sandbox_gitconfig),
                "GIT_CONFIG_NOSYSTEM": "1",
                "GIT_TERMINAL_PROMPT": "0",
                "GIT_ASKPASS": "/bin/false",
                "SSH_ASKPASS": "/bin/false",
                "GIT_SSH_COMMAND": "/bin/false",
                "PATH": f"{sandbox_bin}{os.pathsep}{existing_path}",
                "SHIPHELM_ARCH_SANDBOX": "1",
            }
        )
        yield sanitized


def find_or_create_issue(run_id: str, report: str, state: dict[str, object]) -> int:
    title = f"Architecture optimization cycle {run_id}"
    recorded = state.get("handoff")
    handoff = recorded if isinstance(recorded, dict) else {}
    if handoff.get("issue_number"):
        return int(handoff["issue_number"])

    matches = json.loads(
        external(
            [
                "gh", "-R", DEFAULT_REPO, "issue", "list", "--state", "all",
                "--search", f'in:title "{run_id}"', "--json", "number,title,state", "--limit", "20",
            ]
        )
        or "[]"
    )
    exact = [item for item in matches if item.get("title") == title]
    if len(exact) > 1:
        raise RuntimeError(f"发现多个同名优化 Issue，拒绝继续: {title}")
    if exact:
        if exact[0].get("state") != "OPEN":
            raise RuntimeError(f"优化 Issue 已关闭，拒绝复用: #{exact[0]['number']}")
        issue_number = int(exact[0]["number"])
    else:
        trigger_line = f"Trigger: `{state.get('trigger', 'manual')}`\n"
        trigger_event = state.get("trigger_event")
        if isinstance(trigger_event, dict):
            trigger_line = (
                f"Trigger: `event` (`{trigger_event.get('source', '')}`, "
                f"fingerprint=`{trigger_event.get('fingerprint', '')}`)\n"
            )
        body = (
            f"Parent issue: #{PARENT_ISSUE}\n\n"
            f"Architecture optimization cycle `{run_id}`.\n\n"
            f"{trigger_line}"
            f"Baseline commit: `{state['baseline_commit']}`\n"
            f"Candidate branch: `{state['branch']}`\n"
            f"Candidate head: `{state['head_commit']}`\n\n"
            "## Cycle report\n\n"
            f"{report}\n"
        )
        url = external(
            [
                "gh", "-R", DEFAULT_REPO, "issue", "create", "--title", title,
                "--parent", str(PARENT_ISSUE), "--label", "enhancement", "--body-file", "-",
            ],
            input_text=body,
        )
        match = re.search(r"/issues/(\d+)(?:$|[?#])", url)
        if not match:
            raise RuntimeError(f"无法解析优化子 Issue 编号: {url}")
        issue_number = int(match.group(1))
    handoff["issue_number"] = issue_number
    state["handoff"] = handoff
    save_run_state(state)
    return issue_number


def find_or_create_pr(run_id: str, branch: str, issue_number: int, state: dict[str, object]) -> dict[str, object]:
    handoff = state.get("handoff")
    if not isinstance(handoff, dict):
        handoff = {}
    if handoff.get("pr_number"):
        pr: dict[str, object] = {
            "number": int(handoff["pr_number"]),
            "url": str(handoff.get("pr_url") or ""),
        }
    else:
        prs = json.loads(
            external(
                [
                    "gh", "-R", DEFAULT_REPO, "pr", "list", "--state", "open", "--head", branch,
                    "--json", "number,url,headRefOid", "--limit", "20",
                ]
            )
            or "[]"
        )
        if len(prs) > 1:
            raise RuntimeError(f"分支 {branch} 对应多个 OPEN PR，拒绝继续")
        if prs:
            pr = prs[0]
        else:
            pr_title = f"Architecture optimization {run_id.removeprefix('arch-')}"
            body = (
                f"Refs #{issue_number}\n\n"
                f"Automated bounded architecture optimization cycle `{run_id}`.\n"
                "The linked issue contains the cycle report, baseline, changed paths, and verification evidence.\n\n"
                "## Human acceptance steps\n"
                "1. Review the linked issue's cycle report and the PR diff.\n"
                "2. Confirm the listed checks and GitHub PR checks pass.\n"
                "3. Verify the behavior described by the candidate-specific acceptance evidence in the linked issue.\n"
            )
            url = external(
                [
                    "gh", "-R", DEFAULT_REPO, "pr", "create", "--base", "main", "--head", branch,
                    "--title", pr_title, "--body-file", "-",
                ],
                input_text=body,
            )
            pr_num = re.search(r"/pull/(\d+)(?:$|[?#])", url)
            if not pr_num:
                raise RuntimeError(f"无法解析优化 PR 编号: {url}")
            pr = {"number": int(pr_num.group(1)), "url": url}

    detail = json.loads(
        external(
            [
                "gh", "-R", DEFAULT_REPO, "pr", "view", str(pr["number"]),
                "--json", "number,url,headRefName,headRefOid,baseRefName,isDraft,state",
            ]
        )
    )
    expected_head = str(state["head_commit"]).lower()
    if (
        str(detail.get("headRefOid", "")).lower() != expected_head
        or detail.get("headRefName") != branch
        or detail.get("baseRefName") != "main"
        or detail.get("isDraft")
        or detail.get("state") != "OPEN"
    ):
        raise RuntimeError(f"优化 PR 与交接 SHA/base/state 不一致: {detail!r}")
    handoff.update({"pr_number": int(detail["number"]), "pr_url": str(detail["url"])})
    state["handoff"] = handoff
    save_run_state(state)
    return handoff


def find_or_create_multica(issue_number: int, run_id: str, report: str, state: dict[str, object]) -> str:
    handoff = state.get("handoff")
    if not isinstance(handoff, dict):
        handoff = {}
    if handoff.get("multica_id"):
        return str(handoff["multica_id"])

    project_id = resolve_project_id(DEFAULT_PROJECT)
    matches = unwrap_list(
        multica_json(["issue", "search", run_id, "--project", project_id, "--limit", "20"]),
        "issues", "items",
    )
    exact = [item for item in matches if f"ARCH_CYCLE_ID: {run_id}" in str(item.get("description") or "")]
    if len(exact) > 1:
        raise RuntimeError(f"MultiCA 中发现多个同 cycle_id 的任务: {run_id}")
    if exact:
        issue = exact[0]
    else:
        trigger_line = f"Trigger: {state.get('trigger', 'manual')}\n"
        trigger_event = state.get("trigger_event")
        if isinstance(trigger_event, dict):
            trigger_line = (
                f"Trigger: event (source={trigger_event.get('source', '')}, "
                f"fingerprint={trigger_event.get('fingerprint', '')})\n"
            )
        description = (
            f"ARCH_CYCLE_ID: {run_id}\n"
            f"{trigger_line}"
            f"GitHub issue: https://github.com/{DEFAULT_REPO}/issues/{issue_number}\n"
            f"PR: {handoff['pr_url']}\n"
            f"Branch: {state['branch']}\n"
            f"BASE_SHA: {state['baseline_commit']}\n"
            f"HEAD_SHA: {state['head_commit']}\n\n"
            "## Cycle report\n\n"
            f"{report}\n"
        )
        issue = multica_json(
            [
                "issue", "create", "--project", project_id,
                "--title", f"[GH #{issue_number}] Architecture optimization {run_id}",
                "--description-stdin", "--status", "backlog", "--no-start", "--output", "json",
            ],
            input_text=description,
        )
    if not isinstance(issue, dict) or not issue.get("id"):
        raise RuntimeError(f"MultiCA 未返回任务 ID: {issue!r}")
    handoff["multica_id"] = str(issue["id"])
    handoff["multica_identifier"] = str(issue.get("identifier") or issue["id"])
    state["handoff"] = handoff
    save_run_state(state)
    return str(issue["id"])


def ensure_gh_task_label(issue_number: int, target: str) -> None:
    issue = json.loads(
        external(
            [
                "gh", "-R", DEFAULT_REPO, "issue", "view", str(issue_number),
                "--json", "state,labels",
            ]
        )
    )
    if issue.get("state") != "OPEN":
        raise RuntimeError(f"优化子 Issue 已关闭，无法设置交接标签: #{issue_number}")
    existing = {
        str(label.get("name"))
        for label in issue.get("labels", [])
        if isinstance(label, dict) and label.get("name")
    }
    if target not in TASK_LABELS:
        raise RuntimeError(f"非法 task label: {target}")
    final_labels = sorted((existing - set(TASK_LABELS)) | {target})
    if final_labels == sorted(existing):
        return
    args = [
        "gh", "-R", DEFAULT_REPO, "api", "--method", "PATCH",
        f"repos/{DEFAULT_REPO}/issues/{issue_number}",
    ]
    for label in final_labels:
        args.extend(["-f", f"labels[]={label}"])
    external(args)


def handoff_cycle(state: dict[str, object]) -> None:
    run_id = str(state["loop_id"])
    worktree = pathlib.Path(str(state["worktree"]))
    branch = str(state["branch"])
    if not worktree.is_dir():
        raise RuntimeError(f"优化 worktree 不存在，无法发布交接: {worktree}")
    if git("branch", "--show-current", cwd=worktree) != branch:
        raise RuntimeError(f"优化 worktree 分支漂移: {branch}")

    report_path = REPORT_DIR / f"{run_id}.md"
    report = report_path.read_text(encoding="utf-8") if report_path.is_file() else ""
    if not report.strip():
        raise RuntimeError("优化周期缺少报告，拒绝创建远端交接")

    handoff = state.get("handoff")
    if not isinstance(handoff, dict):
        handoff = {}
        state["handoff"] = handoff

    if not handoff.get("commit_ready"):
        git("add", "-A", cwd=worktree)
        staged = git("diff", "--cached", "--name-only", cwd=worktree)
        if staged:
            git("commit", "-m", f"refactor: architecture optimization cycle {run_id.removeprefix('arch-')}", cwd=worktree)
        head = git("rev-parse", "HEAD", cwd=worktree)
        if head == str(state["baseline_commit"]):
            raise RuntimeError("检测到源码改动但没有可发布提交")
        state["head_commit"] = head
        handoff["commit_ready"] = True
        save_run_state(state)

    if not handoff.get("hygiene_passed"):
        external(
            [
                sys.executable,
                "scripts/shiphelm/check-hygiene.py",
                "--base",
                str(state["baseline_commit"]),
                "--head",
                str(state["head_commit"]),
            ],
            cwd=worktree,
        )
        external(
            [sys.executable, "scripts/shiphelm/check-hygiene.py", "--files", f".shiphelm-arch/reports/{run_id}.md"],
            cwd=worktree,
        )
        handoff["hygiene_passed"] = True
        save_run_state(state)

    if not handoff.get("branch_pushed"):
        external(["git", "push", "-u", "origin", branch], cwd=worktree)
        handoff["branch_pushed"] = True
        save_run_state(state)

    issue_number = find_or_create_issue(run_id, report, state)
    issue_detail = json.loads(
        external(["gh", "-R", DEFAULT_REPO, "issue", "view", str(issue_number), "--json", "state"])
    )
    if issue_detail.get("state") != "OPEN":
        raise RuntimeError(f"优化子 Issue 已关闭，停止 Verifier handoff: #{issue_number}")
    pr = find_or_create_pr(run_id, branch, issue_number, state)
    multica_id = find_or_create_multica(issue_number, run_id, report, state)

    mc_state = multica_json(["issue", "get", multica_id, "--fields", "id,status"])
    if not isinstance(mc_state, dict):
        raise RuntimeError(f"无法读取 MultiCA handoff 状态: {multica_id}")
    comments = unwrap_list(
        multica_json(["issue", "comment", "list", multica_id]), "comments", "items"
    )
    mc_status = str(mc_state.get("status") or "")
    if mc_status not in {"backlog", "in_review"}:
        handoff["status"] = "intervened"
        handoff["observed_multica_status"] = mc_status
        handoff["intervened_at"] = iso(now())
        state["handoff"] = handoff
        state["status"] = "handoff_intervened"
        save_run_state(state)
        print(
            f"Verifier handoff stopped: MultiCA status is {mc_status!r}; preserving the review/rework decision.",
            file=sys.stderr,
        )
        return

    passed_before_resume = mc_status == "in_review" and has_verifier_pass_since_last_handover(comments)
    active_before_resume = (
        unwrap_list(
            multica_json(["issue", "runs", multica_id, "--active"]), "runs", "tasks", "items"
        )
        if passed_before_resume
        else []
    )
    if not passed_before_resume:
        ensure_gh_task_label(issue_number, "task-agent-doing")
    elif not active_before_resume:
        ensure_gh_task_label(issue_number, "task-reviewing")

    comment = (
        f"ARCH_OPTIMIZER_HANDOFF: cycle={run_id}\n"
        f"PR: #{pr['number']} ({pr['url']})\n"
        f"base_sha: {state['baseline_commit']}\n"
        f"head_sha: {state['head_commit']}\n"
        f"pr_number: #{pr['number']}\n"
        f"branch: {branch}\n"
        "The MultiCA issue is entering `in_review`; the GitHub label remains `task-agent-doing` while Verifier runs.\n"
        "Verifier PASS is responsible for moving it to `task-reviewing`."
    )
    handoff_key = f"shiphelm-arch-evolve:{run_id}:verifier-handoff"
    external(
        ["multica", "issue", "comment", "add", multica_id, "--content-stdin", "--idempotency-key", handoff_key],
        input_text=comment,
    )
    mc_state = multica_json(["issue", "get", multica_id, "--fields", "id,status"])
    if not isinstance(mc_state, dict):
        raise RuntimeError(f"无法读取 MultiCA handoff 状态: {multica_id}")
    mc_status = str(mc_state.get("status") or "")
    if mc_status == "backlog":
        external(["multica", "issue", "status", multica_id, "in_review"])
        mc_state = multica_json(["issue", "get", multica_id, "--fields", "id,status"])
        mc_status = str(mc_state.get("status") or "") if isinstance(mc_state, dict) else "unknown"
    if mc_status != "in_review":
        handoff["status"] = "intervened"
        handoff["observed_multica_status"] = mc_status
        handoff["intervened_at"] = iso(now())
        state["handoff"] = handoff
        state["status"] = "handoff_intervened"
        save_run_state(state)
        print(
            f"Verifier handoff stopped: MultiCA status changed to {mc_status!r}; preserving the review/rework decision.",
            file=sys.stderr,
        )
        return
    comments = unwrap_list(
        multica_json(["issue", "comment", "list", multica_id]), "comments", "items"
    )
    if has_verifier_pass_since_last_handover(comments):
        active = unwrap_list(
            multica_json(["issue", "runs", multica_id, "--active"]), "runs", "tasks", "items"
        )
        if not active:
            ensure_gh_task_label(issue_number, "task-reviewing")
    handoff["status"] = "in_review"
    handoff["github_issue_number"] = issue_number
    handoff["pr_number"] = pr["number"]
    handoff["pr_url"] = pr["url"]
    handoff["multica_id"] = multica_id
    handoff["completed_at"] = iso(now())
    state["handoff"] = handoff
    state["status"] = "completed"
    save_run_state(state)


def resume_pending_handoff() -> bool:
    last_path = STATE_DIR / "last-run.json"
    if not last_path.is_file():
        return False
    try:
        state = json.loads(last_path.read_text(encoding="utf-8"))
    except json.JSONDecodeError:
        return False
    if not isinstance(state, dict):
        return False
    if state.get("status") == "handoff_intervened":
        handoff = state.get("handoff")
        multica_id = handoff.get("multica_id") if isinstance(handoff, dict) else None
        if not multica_id:
            raise RuntimeError("上轮 handoff 被人工/Verifier 接管，但缺少 MultiCA ID；先人工核对状态。")
        issue = multica_json(["issue", "get", str(multica_id), "--fields", "id,status"])
        status = str(issue.get("status") or "") if isinstance(issue, dict) else "unknown"
        if status not in {"done", "cancelled"}:
            print(f"上轮优化仍由 Verifier/维护者处理（MultiCA: {status}）；本轮跳过新优化。")
            return True
        print("上轮优化 Issue 已收口；继续启动新的优化周期。")
        return False
    if state.get("status") != "handoff_pending":
        return False
    print(f"Resuming verifier handoff for {state.get('loop_id')}")
    handoff_cycle(state)
    trigger_event = state.get("trigger_event")
    if isinstance(trigger_event, dict):
        update_event_outcome(trigger_event, state)
    return True


def command_run(trigger: str, event: dict[str, object] | None = None) -> int:
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    LOG_DIR.mkdir(parents=True, exist_ok=True)
    REPORT_DIR.mkdir(parents=True, exist_ok=True)
    WORKTREES_DIR.mkdir(parents=True, exist_ok=True)
    with LOCK_PATH.open("a+", encoding="utf-8") as lock_fp:
        try:
            fcntl.flock(lock_fp.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            if event is not None:
                is_dup = record_event_busy(event)
                if is_dup:
                    print(f"重复事件已忽略（已有优化循环运行中）: {event['fingerprint']}", file=sys.stderr)
                    return 0
            print("已有架构优化循环运行中。", file=sys.stderr)
            return 2

        try:
            if event is not None:
                existing = check_and_record_duplicate_event(event)
                if existing is not None:
                    print(
                        f"重复事件已跳过: {event['fingerprint']} (既有周期: {existing.get('loop_id')})"
                    )
                    return 0

            try:
                if resume_pending_handoff():
                    if event is not None:
                        record_event_skipped_handoff(
                            event, "prior cycle handoff is pending or intervened"
                        )
                    return 0
            except (OSError, RuntimeError) as exc:
                print(f"arch-evolve: verifier handoff recovery failed: {exc}", file=sys.stderr)
                return 2

            baseline = current_baseline()
            started = now()
            run_id = "arch-" + started.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6]
            branch = run_id.replace("arch-", "arch/", 1)
            run_root = WORKTREES_DIR / run_id
            log_path = LOG_DIR / f"{run_id}.log"
            report_path = REPORT_DIR / f"{run_id}.md"
            baseline_commit = str(baseline["commit"])

            if run_root.exists():
                raise RuntimeError(f"runner worktree path already exists: {run_root}")
            git("worktree", "add", "-b", branch, str(run_root), baseline_commit)
            baseline["branch"] = branch
            baseline["worktree"] = str(run_root)
            baseline["source_counts"] = source_counts(run_root)
            run_state_dir = run_root / ".shiphelm-arch" / "state"
            write_json(run_state_dir / "baseline.json", baseline)
            write_json(run_state_dir / "backlog.json", {"updated_at": iso(started), "candidates": []})
            write_json(run_state_dir / "decisions.json", {"updated_at": iso(started), "decisions": []})

            state: dict[str, object] = {
                "loop_id": run_id,
                "status": "running",
                "trigger": trigger,
                "started_at": iso(started),
                "baseline_commit": baseline_commit,
                "source_branch": baseline["source_branch"],
                "branch": branch,
                "worktree": str(run_root),
                "baseline": baseline,
                "log": str(log_path.relative_to(ROOT)),
                "report": str(report_path.relative_to(ROOT)),
            }
            if event is not None:
                state["trigger_event"] = event
                record_event_accepted(
                    event, run_id=run_id, branch=branch, baseline_commit=baseline_commit
                )
            write_json(STATE_DIR / "baseline.json", baseline)
            write_json(STATE_DIR / "last-run.json", state)

            event_context = ""
            if event is not None:
                event_context = (
                    f" Event source: {event['source']}. Event fingerprint: {event['fingerprint']}."
                )
                if event.get("summary"):
                    event_context += f" Event summary: {event['summary']}."
            prompt = (
                f"Run one bounded ShipHelm architecture optimization cycle for {run_id}. "
                f"Baseline commit: {baseline_commit}. Trigger: {trigger}.{event_context} Read the agent "
                "instructions and repository AGENTS.md rules. Record the report and state. "
                "Do not start another cycle."
            )
            cmd = ["opencode", "run", "--auto", "--dir", str(run_root), "--agent", AGENT, "--model", MODEL, prompt]
            print(f"Run: {run_id}\nBranch: {branch}\nWorktree: {run_root}\nLog: {log_path}")
            started_clock = time.monotonic()
            runner_exit_code = 127
            try:
                with agent_execution_env(run_id) as sandbox_env, log_path.open("w", encoding="utf-8") as log:
                    proc = subprocess.run(
                        cmd,
                        cwd=run_root,
                        env=sandbox_env,
                        stdout=log,
                        stderr=subprocess.STDOUT,
                        check=False,
                    )
                runner_exit_code = proc.returncode
            except KeyboardInterrupt:
                runner_exit_code = 130
            except OSError as exc:
                state["error"] = str(exc)
            try:
                agent_state = json.loads((run_state_dir / "last-run.json").read_text(encoding="utf-8"))
                if isinstance(agent_state, dict):
                    result = {key: agent_state[key] for key in AGENT_RESULT_FIELDS if key in agent_state}
                    if "status" in agent_state:
                        result["agent_status"] = agent_state["status"]
                    state["agent_result"] = result
            except (OSError, json.JSONDecodeError):
                pass

            report_in_worktree = run_root / ".shiphelm-arch" / "reports" / f"{run_id}.md"
            if report_in_worktree.is_file():
                shutil.copy2(report_in_worktree, report_path)
            changed = changed_paths(run_root)
            head = git("rev-parse", "HEAD", cwd=run_root)
            has_code_change = head != baseline_commit or bool(changed)
            state["changed_paths"] = changed
            state["code_changed"] = has_code_change
            state["head_commit"] = head

            if not has_code_change and runner_exit_code == 0:
                try:
                    cleanup_no_code_worktree(run_root, branch)
                    state["worktree"] = None
                    state["branch"] = None
                except (OSError, RuntimeError) as exc:
                    state["cleanup_error"] = str(exc)

            state["exit_code"] = runner_exit_code
            state["status"] = (
                "handoff_pending"
                if has_code_change and runner_exit_code == 0
                else "completed" if runner_exit_code == 0 else "interrupted" if runner_exit_code == 130 else "failed"
            )
            state["duration_seconds"] = round(time.monotonic() - started_clock, 3)
            state["finished_at"] = iso(now())
            save_run_state(state)
            update_event_outcome(event, state)
            if has_code_change and runner_exit_code == 0:
                try:
                    handoff_cycle(state)
                    update_event_outcome(event, state)
                except (OSError, RuntimeError) as exc:
                    state["handoff_error"] = str(exc)
                    state["status"] = "handoff_pending"
                    state["exit_code"] = 1
                    save_run_state(state)
                    update_event_outcome(event, state)
                    print(f"Verifier handoff pending: {exc}", file=sys.stderr)
                    return 1
            print(f"Status: {state['status']}\nReport: {report_path}")
            return int(state["exit_code"])
        finally:
            fcntl.flock(lock_fp.fileno(), fcntl.LOCK_UN)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("run", "event", "status"))
    parser.add_argument("--trigger", choices=("manual", "scheduled", "event"), default="manual")
    parser.add_argument("--source", choices=EVENT_SOURCES, default="")
    parser.add_argument("--event-id", default="")
    parser.add_argument("--fingerprint", default="")
    parser.add_argument("--workflow", default="")
    parser.add_argument("--commit", default="")
    parser.add_argument("--warning-key", default="")
    parser.add_argument("--summary", default="")
    parser.add_argument("--metadata", default="")
    args = parser.parse_args(argv)
    try:
        if args.command == "status":
            return command_status()
        trigger = "event" if args.command == "event" else args.trigger
        event: dict[str, object] | None = None
        if trigger == "event":
            if not args.source:
                raise RuntimeError("事件触发必须指定 --source (ci-failure 或 new-warning)。")
            event = build_event_record(
                source=args.source,
                event_id=args.event_id,
                fingerprint=args.fingerprint,
                workflow=args.workflow,
                commit=args.commit,
                warning_key=args.warning_key,
                summary=args.summary,
                metadata_json=args.metadata,
            )
        return command_run(trigger, event=event)
    except (OSError, RuntimeError) as exc:
        print(f"arch-evolve: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
