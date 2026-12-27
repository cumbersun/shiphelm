#!/usr/bin/env python3
"""Run one isolated ShipHelm architecture optimization cycle."""

from __future__ import annotations

import argparse
import datetime as dt
import fcntl
import json
import os
import pathlib
import shutil
import subprocess
import sys
import time
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[2]
STATE_DIR = ROOT / ".shiphelm-arch" / "state"
LOG_DIR = ROOT / ".shiphelm-arch" / "logs"
REPORT_DIR = ROOT / ".shiphelm-arch" / "reports"
WORKTREES_DIR = ROOT / ".shiphelm-arch" / "worktrees"
LOCK_PATH = STATE_DIR / "lock.json"
AGENT = "shiphelm-arch-evolve"
MODEL = os.environ.get(
    "SHIPHELM_ARCH_MODEL",
    "magpie/nvidia/nvidia/nemotron-3.5-super-vl-120b-a12b",
)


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


def command_run(trigger: str) -> int:
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    LOG_DIR.mkdir(parents=True, exist_ok=True)
    REPORT_DIR.mkdir(parents=True, exist_ok=True)
    WORKTREES_DIR.mkdir(parents=True, exist_ok=True)
    lock_fp = LOCK_PATH.open("a+", encoding="utf-8")
    try:
        fcntl.flock(lock_fp.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        print("已有架构优化循环运行中。", file=sys.stderr)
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
    write_json(STATE_DIR / "baseline.json", baseline)
    write_json(STATE_DIR / "last-run.json", state)

    prompt = (
        f"Run one bounded ShipHelm architecture optimization cycle for {run_id}. "
        f"Baseline commit: {baseline_commit}. Trigger: {trigger}. Read the agent "
        "instructions and repository AGENTS.md rules. Record the report and state. "
        "Do not start another cycle."
    )
    cmd = ["opencode", "run", "--auto", "--dir", str(run_root), "--agent", AGENT, "--model", MODEL, prompt]
    print(f"Run: {run_id}\nBranch: {branch}\nWorktree: {run_root}\nLog: {log_path}")
    started_clock = time.monotonic()
    runner_exit_code = 127
    try:
        with log_path.open("w", encoding="utf-8") as log:
            proc = subprocess.run(cmd, cwd=run_root, stdout=log, stderr=subprocess.STDOUT, check=False)
        runner_exit_code = proc.returncode
    except KeyboardInterrupt:
        runner_exit_code = 130
    except OSError as exc:
        state["error"] = str(exc)
    try:
        agent_state = json.loads((run_state_dir / "last-run.json").read_text(encoding="utf-8"))
        if isinstance(agent_state, dict):
            state.update(agent_state)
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
        "completed" if runner_exit_code == 0 else "interrupted" if runner_exit_code == 130 else "failed"
    )
    state["duration_seconds"] = round(time.monotonic() - started_clock, 3)
    state["finished_at"] = iso(now())
    write_json(STATE_DIR / "last-run.json", state)
    print(f"Status: {state['status']}\nReport: {report_path}")
    return runner_exit_code


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("run", "status"))
    parser.add_argument("--trigger", choices=("manual", "scheduled", "event"), default="manual")
    args = parser.parse_args()
    try:
        return command_run(args.trigger) if args.command == "run" else command_status()
    except (OSError, RuntimeError) as exc:
        print(f"arch-evolve: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
