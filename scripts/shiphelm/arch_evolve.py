#!/usr/bin/env python3
"""Run one isolated ShipHelm architecture optimization cycle."""

from __future__ import annotations

import argparse
import datetime as dt
import fcntl
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import time
import uuid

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
        body = (
            f"Parent issue: #{PARENT_ISSUE}\n\n"
            f"Architecture optimization cycle `{run_id}`.\n\n"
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
        description = (
            f"ARCH_CYCLE_ID: {run_id}\n"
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
    return True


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

    try:
        if resume_pending_handoff():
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
    if has_code_change and runner_exit_code == 0:
        try:
            handoff_cycle(state)
        except (OSError, RuntimeError) as exc:
            state["handoff_error"] = str(exc)
            state["status"] = "handoff_pending"
            state["exit_code"] = 1
            save_run_state(state)
            print(f"Verifier handoff pending: {exc}", file=sys.stderr)
            return 1
    print(f"Status: {state['status']}\nReport: {report_path}")
    return int(state["exit_code"])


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
