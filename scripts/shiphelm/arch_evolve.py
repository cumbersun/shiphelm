#!/usr/bin/env python3
"""Run one guarded ShipHelm architecture optimization cycle."""

from __future__ import annotations

import argparse
import datetime as dt
import fcntl
import json
import os
import pathlib
import shlex
import shutil
import subprocess
import sys
import time
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[2]
STATE_DIR = ROOT / ".shiphelm-arch" / "state"
LOG_DIR = ROOT / ".shiphelm-arch" / "logs"
REPORT_DIR = ROOT / ".shiphelm-arch" / "reports"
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


def git(*args: str) -> str:
    proc = subprocess.run(
        ["git", *args], cwd=ROOT, text=True, capture_output=True, check=False
    )
    if proc.returncode:
        raise RuntimeError(proc.stderr.strip() or f"git {' '.join(args)} failed")
    return proc.stdout.strip()


def source_counts() -> dict[str, int]:
    tracked = git("ls-files", "-z").split("\0")
    counts = {"go_files": 0, "go_lines": 0, "ts_files": 0, "ts_lines": 0}
    for rel in tracked:
        if not rel:
            continue
        path = ROOT / rel
        if not path.is_file():
            continue
        if path.suffix == ".go":
            key = "go"
        elif path.suffix in {".ts", ".tsx"}:
            key = "ts"
        else:
            continue
        try:
            lines = sum(1 for _ in path.open("rb"))
        except OSError:
            continue
        counts[f"{key}_files"] += 1
        counts[f"{key}_lines"] += lines
    return counts


def current_baseline() -> dict[str, object]:
    status = git("status", "--porcelain")
    if status:
        raise RuntimeError("工作区不干净；请先提交或移除本次任务以外的改动。")
    branch = git("branch", "--show-current")
    if not branch.startswith("arch/"):
        raise RuntimeError(f"必须在 arch/* 隔离分支运行，当前分支为 {branch!r}。")
    origin_main = git("rev-parse", "refs/remotes/origin/main")
    if git("merge-base", "HEAD", origin_main) != origin_main:
        raise RuntimeError("当前分支未基于最新 origin/main；请先更新 origin/main 并 rebase。")
    return {
        "captured_at": iso(now()),
        "commit": git("rev-parse", "HEAD"),
        "origin_main_commit": origin_main,
        "branch": branch,
        "source_counts": source_counts(),
        "checks": {
            "go_vet": {"status": "not_run", "reason": "按选定候选范围执行"},
            "go_build": {"status": "not_run", "reason": "按选定候选范围执行"},
            "go_test": {"status": "not_run", "reason": "按选定候选范围执行"},
            "typescript": {"status": "not_run", "reason": "按选定候选范围执行"},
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


def command_run() -> int:
    if not sys.stdin.isatty() or not sys.stdout.isatty():
        print("run 需要交互式终端，以便逐次审批 Agent 的 Shell 命令。", file=sys.stderr)
        return 2
    if shutil.which("script") is None:
        print("缺少 script 命令，无法保留交互审批与运行日志。", file=sys.stderr)
        return 2
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    LOG_DIR.mkdir(parents=True, exist_ok=True)
    REPORT_DIR.mkdir(parents=True, exist_ok=True)
    lock_fp = LOCK_PATH.open("a+", encoding="utf-8")
    try:
        fcntl.flock(lock_fp.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        print("已有架构优化循环运行中。", file=sys.stderr)
        return 2

    baseline = current_baseline()
    run_id = "arch-" + now().strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6]
    started = now()
    log_path = LOG_DIR / f"{run_id}.log"
    report_path = REPORT_DIR / f"{run_id}.md"
    state = {
        "loop_id": run_id,
        "status": "running",
        "started_at": iso(started),
        "baseline_commit": baseline["commit"],
        "branch": baseline["branch"],
        "baseline": baseline,
        "log": str(log_path.relative_to(ROOT)),
        "report": str(report_path.relative_to(ROOT)),
    }
    write_json(STATE_DIR / "baseline.json", baseline)
    backlog_path = STATE_DIR / "backlog.json"
    decisions_path = STATE_DIR / "decisions.json"
    if not backlog_path.exists():
        write_json(backlog_path, {"updated_at": iso(started), "candidates": []})
    if not decisions_path.exists():
        write_json(decisions_path, {"updated_at": iso(started), "decisions": []})
    write_json(STATE_DIR / "last-run.json", state)

    prompt = (
        f"Run one bounded ShipHelm architecture optimization cycle for {run_id}. "
        f"Baseline commit: {baseline['commit']}. Read the agent instructions and "
        "repository AGENTS.md rules. Record the report and state. Do not start "
        "another cycle."
    )
    cmd = ["opencode", "run", "--interactive", "--dir", str(ROOT), "--agent", AGENT, "--model", MODEL, prompt]
    terminal_cmd = [
        "script",
        "--quiet",
        "--flush",
        "--return",
        "--command",
        shlex.join(cmd),
        str(log_path),
    ]
    print(f"Run: {run_id}\nBranch: {baseline['branch']}\nLog: {log_path}")
    started_clock = time.monotonic()
    runner_exit_code = 127
    try:
        proc = subprocess.run(terminal_cmd, cwd=ROOT, check=False)
        runner_exit_code = proc.returncode
    except KeyboardInterrupt:
        runner_exit_code = 130
    except OSError as exc:
        runner_exit_code = 127
        state["error"] = str(exc)
    try:
        agent_state = json.loads((STATE_DIR / "last-run.json").read_text(encoding="utf-8"))
        if isinstance(agent_state, dict):
            state.update(agent_state)
    except (OSError, json.JSONDecodeError):
        pass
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
    args = parser.parse_args()
    try:
        return command_run() if args.command == "run" else command_status()
    except (OSError, RuntimeError) as exc:
        print(f"arch-evolve: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
