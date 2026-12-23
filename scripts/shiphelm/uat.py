#!/usr/bin/env python3
"""
ShipHelm 0-token batch UAT & dual-system (GitHub + MultiCA) closure CLI.

Workflow (Plan A - merge PRs -> deploy main to dev -> batch verify & close):
  shiphelm-uat list               List task-reviewing issues grouped by PR state (MERGED vs OPEN)
  shiphelm-uat guide              Print beginner-friendly dev UAT steps for merged PRs
  shiphelm-uat close-merged       Batch close merged task-reviewing issues (wbs-done + GitHub close + MultiCA done)
  shiphelm-uat reject <N> <msg>   Reject a failed dev UAT issue back to Worker (GitHub + MultiCA in_progress)
  shiphelm-uat sync-closed        Sync already-closed GitHub issues to MultiCA done (0-token drift guard)
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
from typing import Any

DEFAULT_REPO = os.environ.get("SHIPHELM_GH_REPO", "cumbersun/shiphelm")
DEFAULT_PROJECT = os.environ.get("MULTICA_PROJECT", "ShipHelm")
TASK_LABELS = ("task-todo", "task-agent-doing", "task-reviewing", "task-blocked", "task-failed")
GH_ISSUE_NUM_RE = re.compile(r"(?:\[GH\s*#(\d+)\]|/issues/(\d+)(?!\d))")


def gh_bin() -> str:
    return "/usr/bin/gh" if os.path.exists("/usr/bin/gh") else "gh"


def run_cmd(cmd: list[str], check: bool = False) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, capture_output=True, text=True, check=check)


def gh_json(repo: str, args: list[str]) -> Any:
    proc = run_cmd([gh_bin(), "-R", repo, *args])
    if proc.returncode != 0:
        raise RuntimeError(f"gh {' '.join(args)} failed ({proc.returncode}): {proc.stderr.strip() or proc.stdout.strip()}")
    out = proc.stdout.strip()
    return json.loads(out) if out else None


def multica_json(args: list[str]) -> Any:
    proc = run_cmd(["multica", *args, "--output", "json"])
    if proc.returncode != 0:
        raise RuntimeError(f"multica {' '.join(args)} failed ({proc.returncode}): {proc.stderr.strip() or proc.stdout.strip()}")
    out = proc.stdout.strip()
    return json.loads(out) if out else None


def unwrap_list(data: Any, *keys: str) -> list[dict[str, Any]]:
    if isinstance(data, list):
        return [x for x in data if isinstance(x, dict)]
    if isinstance(data, dict):
        for k in keys:
            val = data.get(k)
            if isinstance(val, list):
                return [x for x in val if isinstance(x, dict)]
    return []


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
    return proj["id"]


def extract_gh_num_from_multica(mc_issue: dict[str, Any]) -> int | None:
    haystack = f"{mc_issue.get('title') or ''}\n{mc_issue.get('description') or ''}"
    m = GH_ISSUE_NUM_RE.search(haystack)
    if not m:
        return None
    raw = m.group(1) or m.group(2)
    return int(raw) if raw else None


def load_multica_issues_by_gh(project_id: str) -> dict[int, dict[str, Any]]:
    issues = unwrap_list(multica_json(["issue", "list", "--project", project_id]), "issues", "items")
    by_gh: dict[int, dict[str, Any]] = {}
    for item in issues:
        num = extract_gh_num_from_multica(item)
        if num is None:
            continue
        prev = by_gh.get(num)
        if not prev or (item.get("updated_at") or "") > (prev.get("updated_at") or ""):
            by_gh[num] = item
    return by_gh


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


def pick_best_pr(prs: list[dict[str, Any]], gh_num: int, mc_ident: str | None) -> dict[str, Any] | None:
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


def load_reviewing_records(repo: str, project_id: str) -> list[dict[str, Any]]:
    gh_issues = gh_json(
        repo,
        [
            "issue",
            "list",
            "--label",
            "task-reviewing",
            "--state",
            "open",
            "--limit",
            "100",
            "--json",
            "number,title,url,body,labels,updatedAt",
        ],
    ) or []
    prs = gh_json(
        repo,
        [
            "pr",
            "list",
            "--state",
            "all",
            "--limit",
            "100",
            "--json",
            "number,title,state,mergedAt,body,url,headRefName,headRefOid",
        ],
    ) or []
    mc_by_gh = load_multica_issues_by_gh(project_id)

    records: list[dict[str, Any]] = []
    for gi in sorted(gh_issues, key=lambda x: int(x["number"])):
        gh_num = int(gi["number"])
        mc = mc_by_gh.get(gh_num)
        mc_ident = mc.get("identifier") if mc else None
        pr = pick_best_pr(prs, gh_num, mc_ident)
        records.append({"gh": gi, "mc": mc, "pr": pr})
    return records


def extract_uat_steps_block(text: str) -> str | None:
    if not text:
        return None
    m = re.search(
        r"(#{2,4}\s*(?:🧭\s*)?(?:人类\s*dev\s*验收步骤|人类验收步骤|验收场景与步骤|验收场景)[^\n]*\n[\s\S]*?)(?=\n#{1,3}\s+[^\n]+|\Z)",
        text,
    )
    if m:
        return m.group(1).strip()
    return None


def cmd_list(args: argparse.Namespace) -> int:
    project_id = resolve_project_id(args.project)
    records = load_reviewing_records(args.repo, project_id)

    merged = [r for r in records if r["pr"] and r["pr"].get("state") == "MERGED"]
    open_prs = [r for r in records if r["pr"] and r["pr"].get("state") == "OPEN"]
    other = [r for r in records if r not in merged and r not in open_prs]

    print(f"=== ShipHelm 待验收总览 ({args.repo}) ===\n")

    print(f"📦 已合入 main，待 dev 批量验收（{len(merged)} 项）:")
    if not merged:
        print("  （无）")
    for r in merged:
        gi, mc, pr = r["gh"], r["mc"], r["pr"]
        mc_str = f"{mc['identifier']}({mc['status']})" if mc else "未关联MultiCA"
        print(f"  - GH #{gi['number']:<3} | {mc_str:<16} | PR #{pr['number']} (MERGED) | {gi['title']}")
        print(f"    PR: {pr['url']}")
    if merged:
        print("\n  👉 查看小白版验收手册: shiphelm-uat guide")
        print("  👉 dev 测完一键全收单: shiphelm-uat close-merged")

    print(f"\n🟡 Verifier 已通过，待合并 PR（{len(open_prs)} 项）:")
    if not open_prs:
        print("  （无）")
    for r in open_prs:
        gi, mc, pr = r["gh"], r["mc"], r["pr"]
        mc_str = f"{mc['identifier']}({mc['status']})" if mc else "未关联MultiCA"
        print(f"  - GH #{gi['number']:<3} | {mc_str:<16} | PR #{pr['number']} (OPEN)   | {gi['title']}")
        print(f"    PR（点此查看 Verifier 决策卡片并决定是否合并）: {pr['url']}")

    if other:
        print(f"\n⚠️  task-reviewing 但未匹配到 OPEN/MERGED PR（{len(other)} 项）:")
        for r in other:
            gi, mc = r["gh"], r["mc"]
            mc_str = f"{mc['identifier']}({mc['status']})" if mc else "未关联MultiCA"
            print(f"  - GH #{gi['number']:<3} | {mc_str:<16} | {gi['title']} ({gi['url']})")

    return 0


def cmd_guide(args: argparse.Namespace) -> int:
    project_id = resolve_project_id(args.project)
    records = load_reviewing_records(args.repo, project_id)
    wanted = set(args.issues or [])

    selected = []
    for r in records:
        gh_num = int(r["gh"]["number"])
        if wanted and gh_num not in wanted:
            continue
        pr_state = r["pr"].get("state") if r["pr"] else None
        if not wanted and not args.all and pr_state != "MERGED":
            continue
        selected.append(r)

    if not selected:
        print("当前没有符合条件的待 dev 验收任务（提示：可加 --all 查看未合并 PR 的验收步骤）。")
        return 0

    print(f"# 本次 dev 批量验收手册（共 {len(selected)} 项）\n")
    for idx, r in enumerate(selected, 1):
        gi, mc, pr = r["gh"], r["mc"], r["pr"]
        mc_str = f"{mc['identifier']} ({mc['status']})" if mc else "无"
        pr_str = f"PR #{pr['number']} ({pr['state']}) {pr['url']}" if pr else "无关联 PR"
        print(f"## {idx}. GH #{gi['number']} · {gi['title']}")
        print(f"- MultiCA: `{mc_str}` | {pr_str}")

        steps_text = None
        # 1. Prefer Verifier's latest decision card on PR comments
        if pr:
            pr_detail = gh_json(args.repo, ["pr", "view", str(pr["number"]), "--json", "comments,body"]) or {}
            comments = pr_detail.get("comments") or []
            for c in reversed(comments):
                body = str(c.get("body") or "")
                if "VERIFIER_RESULT:" in body:
                    steps_text = extract_uat_steps_block(body) or body.strip()
                    break
            if not steps_text:
                steps_text = extract_uat_steps_block(str(pr_detail.get("body") or ""))
        # 2. Fallback to MultiCA Verifier/Worker comments
        if not steps_text and mc:
            mc_comments = unwrap_list(multica_json(["issue", "comment", "list", mc["id"]]), "comments", "items")
            for c in reversed(mc_comments):
                body = str(c.get("content") or "")
                found = extract_uat_steps_block(body)
                if found:
                    steps_text = found
                    break
        # 3. Fallback to GitHub Issue body
        if not steps_text:
            steps_text = extract_uat_steps_block(str(gi.get("body") or "")) or "（未找到结构化验收步骤，请查看 PR 与 Issue 详情）"

        print("\n" + steps_text + "\n\n---\n")

    return 0


def close_single_issue(
    repo: str,
    gh_issue: dict[str, Any],
    mc_issue: dict[str, Any] | None,
    pr: dict[str, Any] | None,
    note: str | None,
    dry_run: bool,
) -> None:
    gh_num = str(gh_issue["number"])
    existing_labels = {l.get("name") for l in (gh_issue.get("labels") or []) if isinstance(l, dict)}
    to_remove = [lbl for lbl in TASK_LABELS if lbl in existing_labels]

    edit_cmd = [gh_bin(), "issue", "edit", gh_num, "--repo", repo, "--add-label", "wbs-done"]
    for lbl in to_remove:
        edit_cmd.extend(["--remove-label", lbl])

    pr_part = f"（关联已合并 PR #{pr['number']}）" if pr else ""
    comment_body = f"HUMAN_UAT_PASS: dev 验收通过{pr_part}，标记 `wbs-done` 并关闭 Issue。"
    if note:
        comment_body += f"\n\n验收备注：{note}"
    close_cmd = [gh_bin(), "issue", "close", gh_num, "--repo", repo, "--reason", "completed", "--comment", comment_body]

    if dry_run:
        print(f"[dry-run] GH #{gh_num}: {' '.join(edit_cmd)}")
        print(f"[dry-run] GH #{gh_num}: {' '.join(close_cmd)}")
    else:
        proc1 = run_cmd(edit_cmd)
        if proc1.returncode != 0:
            raise RuntimeError(f"Failed to update labels on GH #{gh_num}: {proc1.stderr.strip()}")
        proc2 = run_cmd(close_cmd)
        if proc2.returncode != 0:
            raise RuntimeError(f"Failed to close GH #{gh_num}: {proc2.stderr.strip()}")
        print(f"✅ GH #{gh_num} 已标 wbs-done 并关闭。")

    if mc_issue:
        mc_id = mc_issue["id"]
        mc_ident = mc_issue.get("identifier") or mc_id[:8]
        if mc_issue.get("status") == "done":
            print(f"ℹ️  MultiCA {mc_ident} 已经是 done，跳过状态变更。")
        elif dry_run:
            print(f"[dry-run] MultiCA {mc_ident}: multica issue status {mc_id} done")
        else:
            run_cmd(["multica", "issue", "comment", "add", mc_id, "--content", comment_body])
            proc3 = run_cmd(["multica", "issue", "status", mc_id, "done"])
            if proc3.returncode != 0:
                raise RuntimeError(f"Failed to mark MultiCA {mc_ident} done: {proc3.stderr.strip()}")
            print(f"✅ MultiCA {mc_ident} 已同步置为 done。")


def cmd_close_merged(args: argparse.Namespace) -> int:
    project_id = resolve_project_id(args.project)
    records = load_reviewing_records(args.repo, project_id)

    wanted = set(args.issues or [])
    excluded = set(args.exclude or [])

    targets = []
    skipped_unmerged = []
    for r in records:
        gh_num = int(r["gh"]["number"])
        if gh_num in excluded:
            continue
        if wanted and gh_num not in wanted:
            continue
        pr_state = r["pr"].get("state") if r["pr"] else None
        if pr_state != "MERGED" and not args.allow_unmerged:
            skipped_unmerged.append(r)
            continue
        targets.append(r)

    if skipped_unmerged and wanted:
        nums = ", ".join(f"#{r['gh']['number']}" for r in skipped_unmerged)
        print(f"⚠️  跳过尚未合并 PR 的 Issue: {nums}（如需强制关闭请显式传 --allow-unmerged）")

    if not targets:
        print("没有需要收单的已合并 task-reviewing Issue。")
        return 0

    print(f"准备批量收单 {len(targets)} 个 Issue" + (" [DRY-RUN]" if args.dry_run else "") + ":")
    for r in targets:
        close_single_issue(args.repo, r["gh"], r["mc"], r["pr"], args.note, args.dry_run)

    return 0


def cmd_reject(args: argparse.Namespace) -> int:
    gh_num = args.issue
    reason = args.reason.strip()
    if not reason:
        print("必须提供打回原因，例如: shiphelm-uat reject 5 \"登录按钮点击无响应\"", file=sys.stderr)
        return 1

    project_id = resolve_project_id(args.project)
    gi = gh_json(args.repo, ["issue", "view", str(gh_num), "--json", "number,title,state,labels,url"])
    mc_by_gh = load_multica_issues_by_gh(project_id)
    mc = mc_by_gh.get(gh_num)

    existing_labels = {l.get("name") for l in (gi.get("labels") or []) if isinstance(l, dict)}
    to_remove = [lbl for lbl in (*TASK_LABELS, "wbs-done") if lbl in existing_labels and lbl != "task-agent-doing"]

    comment = (
        f"HUMAN_UAT_REJECT: 人类在 dev 验收未通过，退回 Worker 修复并重走 Verifier 审验。\n\n"
        f"**问题与复现描述**：\n{reason}"
    )

    if args.dry_run:
        print(f"[dry-run] GH #{gh_num}: reopen if closed, labels -> task-agent-doing, post comment")
        if mc:
            print(f"[dry-run] MultiCA {mc['identifier']}: post comment & status -> in_progress")
        return 0

    if gi.get("state") == "CLOSED":
        run_cmd([gh_bin(), "issue", "reopen", str(gh_num), "--repo", args.repo], check=True)

    edit_cmd = [gh_bin(), "issue", "edit", str(gh_num), "--repo", args.repo, "--add-label", "task-agent-doing"]
    for lbl in to_remove:
        edit_cmd.extend(["--remove-label", lbl])
    run_cmd(edit_cmd, check=True)
    run_cmd([gh_bin(), "issue", "comment", str(gh_num), "--repo", args.repo, "--body", comment], check=True)
    print(f"↩️  GH #{gh_num} 已切回 task-agent-doing 并写入打回说明。")

    if mc:
        mc_id = mc["id"]
        mc_ident = mc.get("identifier") or mc_id[:8]
        run_cmd(["multica", "issue", "comment", "add", mc_id, "--content", comment], check=True)
        run_cmd(["multica", "issue", "status", mc_id, "in_progress"], check=True)
        print(f"↩️  MultiCA {mc_ident} 已退回 in_progress（触发 Worker 返工修复）。")
    else:
        print(f"⚠️  未找到关联 GH #{gh_num} 的 MultiCA Issue，请确认是否需要贴 task-todo 重新派单。")

    return 0


def cmd_sync_closed(args: argparse.Namespace) -> int:
    project_id = resolve_project_id(args.project)
    mc_issues = unwrap_list(multica_json(["issue", "list", "--project", project_id]), "issues", "items")
    synced = 0

    for mc in mc_issues:
        status = mc.get("status")
        if status in {"done", "cancelled"}:
            continue
        gh_num = extract_gh_num_from_multica(mc)
        if not gh_num:
            continue

        proc = run_cmd(
            [gh_bin(), "-R", args.repo, "issue", "view", str(gh_num), "--json", "number,state,stateReason,labels"]
        )
        if proc.returncode != 0:
            continue
        gi = json.loads(proc.stdout)
        labels = {l.get("name") for l in (gi.get("labels") or []) if isinstance(l, dict)}
        is_closed = gi.get("state") == "CLOSED"
        has_wbs_done = "wbs-done" in labels

        if not is_closed and not has_wbs_done:
            continue

        mc_id = mc["id"]
        mc_ident = mc.get("identifier") or mc_id[:8]
        target_status = "cancelled" if (is_closed and gi.get("stateReason") == "NOT_PLANNED" and not has_wbs_done) else "done"

        # If user closed the GitHub issue directly on web UI while still labeled task-reviewing, normalize to wbs-done
        if is_closed and target_status == "done" and ("task-reviewing" in labels or not has_wbs_done):
            rm = [lbl for lbl in TASK_LABELS if lbl in labels]
            edit_cmd = [gh_bin(), "issue", "edit", str(gh_num), "--repo", args.repo, "--add-label", "wbs-done"]
            for lbl in rm:
                edit_cmd.extend(["--remove-label", lbl])
            if args.dry_run:
                print(f"[dry-run] normalize GH #{gh_num} labels: {' '.join(edit_cmd)}")
            else:
                run_cmd(edit_cmd)

        if args.dry_run:
            print(f"[dry-run] sync MultiCA {mc_ident} ({status}) -> {target_status} (GH #{gh_num} state={gi.get('state')})")
        else:
            run_cmd(["multica", "issue", "status", mc_id, target_status], check=True)
            print(f"🔄 已同步 MultiCA {mc_ident}: {status} -> {target_status}（对齐已关闭的 GH #{gh_num}）")
        synced += 1

    if synced == 0:
        print("GitHub 与 MultiCA 完结状态已对齐，无需同步。")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(
        prog="shiphelm-uat",
        description="ShipHelm 0-token dev batch UAT & GitHub/MultiCA closure helper",
    )
    parser.add_argument("--repo", default=DEFAULT_REPO, help=f"GitHub owner/repo (default: {DEFAULT_REPO})")
    parser.add_argument("--project", default=DEFAULT_PROJECT, help=f"MultiCA project title or UUID (default: {DEFAULT_PROJECT})")

    sub = parser.add_subparsers(dest="command", required=True)

    p_list = sub.add_parser("list", help="列出待 dev 验收（PR 已合并）与待合并 PR 的任务")
    p_list.set_defaults(func=cmd_list)

    p_guide = sub.add_parser("guide", help="汇总打印小白版 dev 验收操作手册")
    p_guide.add_argument("--all", action="store_true", help="同时包含 PR 仍 OPEN 的 task-reviewing 任务")
    p_guide.add_argument("--issues", nargs="*", type=int, help="只查看指定 GitHub Issue 编号")
    p_guide.set_defaults(func=cmd_guide)

    p_close = sub.add_parser("close-merged", help="批量收单所有 PR 已合并的 task-reviewing 任务")
    p_close.add_argument("--issues", nargs="*", type=int, help="仅收单指定的 GitHub Issue 编号")
    p_close.add_argument("--exclude", nargs="*", type=int, help="排除验收未通过的 GitHub Issue 编号")
    p_close.add_argument("--note", default=None, help="附带写入的验收备注")
    p_close.add_argument("--allow-unmerged", action="store_true", help="强制允许关闭 PR 未合并的任务（谨慎）")
    p_close.add_argument("--dry-run", action="store_true", help="仅预览将执行的变更，不实际修改")
    p_close.set_defaults(func=cmd_close_merged)

    p_reject = sub.add_parser("reject", help="将 dev 验收未通过的单条 Issue 打回给 Worker")
    p_reject.add_argument("issue", type=int, help="GitHub Issue 编号")
    p_reject.add_argument("reason", help="具体现象与复现说明")
    p_reject.add_argument("--dry-run", action="store_true", help="仅预览不执行")
    p_reject.set_defaults(func=cmd_reject)

    p_sync = sub.add_parser("sync-closed", help="把 GitHub 已关闭/wbs-done 的 Issue 同步到 MultiCA done")
    p_sync.add_argument("--dry-run", action="store_true", help="仅预览不执行")
    p_sync.set_defaults(func=cmd_sync_closed)

    args = parser.parse_args()
    try:
        return args.func(args)
    except Exception as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
