#!/usr/bin/env python3
"""Durable GitHub and MultiCA notifications for a Lark custom bot."""

from __future__ import annotations

import argparse
import datetime as dt
import fcntl
import json
import os
import pathlib
import re
import subprocess
import sys
import urllib.error
import urllib.request
from zoneinfo import ZoneInfo
from typing import Any

REPO = "cumbersun/shiphelm"
STATE_DEFAULT = pathlib.Path("/data/home/.local/state/shiphelm-lark-notify.json")
EVENT_DEFAULT = pathlib.Path("/data/home/.local/state/shiphelm-lark-events")
TASK_LABELS = ("task-todo", "task-agent-doing", "task-reviewing", "task-blocked")
ISSUE_REF = re.compile(r"\b(?:Refs|Related|Issue)\s+#(\d+)\b", re.I)
BLOCKER = re.compile(r"^\s*BLOCKER:\s*(.+?)\s*$", re.I | re.M)
NEEDS_HUMAN = re.compile(r"^\s*NEEDS_HUMAN:\s*(.+?)\s*$", re.I | re.M)
BLOCKER_SECTION = re.compile(r"^#{1,6}\s+阻塞原因\s*$\n(.*?)(?=^#{1,6}\s|\Z)", re.I | re.M | re.S)
SECRET = re.compile(r"(?i)\b(token|secret|password|api[_ -]?key)\b\s*[:=]\s*[^\s,;]+")
TOKEN = re.compile(r"\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|awt_[A-Za-z0-9_-]{10,}|mat_[A-Za-z0-9_-]{16,})\b")
LOCAL_PATH = re.compile(r"(?<!\w)(?:/(?:data|home|root)/[^\s,;]+|[A-Za-z]:\\[^\s,;]+)")


def now_utc() -> dt.datetime:
    return dt.datetime.now(dt.timezone.utc)


def iso(value: dt.datetime) -> str:
    return value.astimezone(dt.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def parse_time(value: str | None) -> dt.datetime | None:
    if not value:
        return None
    try:
        parsed = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
        return parsed.replace(tzinfo=dt.timezone.utc) if parsed.tzinfo is None else parsed.astimezone(dt.timezone.utc)
    except ValueError:
        return None


def shown_time(value: str | None, zone: ZoneInfo) -> str:
    parsed = parse_time(value)
    return parsed.astimezone(zone).strftime("%Y-%m-%d %H:%M %Z") if parsed else "暂不可用"


def short(value: str, limit: int = 100) -> str:
    value = " ".join((value or "").split())
    return value if len(value) <= limit else value[: limit - 1] + "…"


def safe_summary(value: str) -> str:
    value = SECRET.sub(r"\1=[已隐藏]", value)
    value = TOKEN.sub("[凭据已隐藏]", value)
    value = LOCAL_PATH.sub("[本机路径已隐藏]", value)
    return short(value, 300)


def run_gh(args: list[str]) -> str:
    gh = os.environ.get("MULTICA_GH_PATH") or ("/usr/bin/gh" if pathlib.Path("/usr/bin/gh").exists() else "gh")
    cmd = [gh, *args] if args and args[0] == "api" else [gh, "-R", REPO, *args]
    proc = subprocess.run(cmd, capture_output=True, text=True)
    if proc.returncode:
        raise RuntimeError(f"GitHub 查询失败（{args[0]}，退出码 {proc.returncode}）")
    return proc.stdout


def gh_json(args: list[str]) -> Any:
    value = run_gh(args).strip()
    return json.loads(value) if value else None


def save_state(path: pathlib.Path, state: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_name(f".{path.name}.{os.getpid()}.tmp")
    temp.write_text(json.dumps(state, ensure_ascii=False, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    os.chmod(temp, 0o600)
    temp.replace(path)


def load_state(path: pathlib.Path) -> dict[str, Any]:
    if not path.exists():
        return {"initialized": False, "blocked_cursor": "", "merged_cursor": "", "outbox": {}, "sent": [], "daily_sent": []}
    state = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(state, dict):
        raise RuntimeError("通知状态文件格式无效")
    for key, default in (("initialized", False), ("blocked_cursor", ""), ("merged_cursor", ""), ("outbox", {}), ("sent", []), ("daily_sent", [])):
        state.setdefault(key, default)
    return state


def issue_detail(number: int) -> dict[str, Any]:
    return gh_json(["issue", "view", str(number), "--json", "number,title,url,body,labels,assignees,comments,createdAt,state"]) or {}


def event_pages(cursor: str) -> list[dict[str, Any]]:
    """Read recent repo issue events until reaching the persisted timestamp cursor."""
    result: list[dict[str, Any]] = []
    limit = 1 if not cursor else 1000
    for page in range(1, limit + 1):
        data = gh_json(["api", f"repos/{REPO}/issues/events?per_page=100&page={page}"])
        if not isinstance(data, list) or not data:
            return result
        result.extend(x for x in data if isinstance(x, dict))
        if not cursor or any(str(x.get("created_at") or "") <= cursor for x in data):
            return result
        if len(data) < 100:
            return result
    raise RuntimeError("GitHub 标签事件积压超过回溯上限；游标未推进")


def blocked_events(state: dict[str, Any]) -> tuple[list[dict[str, Any]], str]:
    cursor = str(state.get("blocked_cursor") or "")
    events = event_pages(cursor)
    newest = cursor
    found: list[dict[str, Any]] = []
    known = set(state["sent"]) | set(state["outbox"])
    for item in events:
        created = str(item.get("created_at") or "")
        newest = max(newest, created)
        if cursor and created <= cursor:
            continue
        label = item.get("label") if isinstance(item.get("label"), dict) else {}
        if item.get("event") != "labeled" or label.get("name") != "task-blocked":
            continue
        issue = item.get("issue") if isinstance(item.get("issue"), dict) else {}
        number = issue.get("number")
        event_id = f"gh-label-{item.get('id')}"
        if not number or event_id in known or not state["initialized"]:
            continue
        details = issue_detail(int(number))
        assignees = details.get("assignees") or []
        found.append({
            "event_id": event_id, "type": "blocked", "time": created, "number": int(number),
            "title": str(details.get("title") or issue.get("title") or ""),
            "assignee": ", ".join(str(a.get("login")) for a in assignees if isinstance(a, dict)) or "未指派",
            "body": str(details.get("body") or ""),
            "comments": details.get("comments") or [],
        })
    return found, newest


def merged_events(state: dict[str, Any]) -> tuple[list[dict[str, Any]], str]:
    cursor = str(state.get("merged_cursor") or "")
    date = (parse_time(cursor) or (now_utc() - dt.timedelta(days=1))).strftime("%Y-%m-%d")
    values = gh_json(["pr", "list", "--state", "merged", "--search", f"base:main merged:>={date}",
                      "--limit", "1000", "--json", "number,title,body,mergedAt,mergedBy,url,baseRefName"]) or []
    found: list[dict[str, Any]] = []
    newest = cursor
    known = set(state["sent"]) | set(state["outbox"])
    for pr in values if isinstance(values, list) else []:
        merged_at = str(pr.get("mergedAt") or "")
        newest = max(newest, merged_at)
        if not merged_at or (cursor and merged_at <= cursor) or pr.get("baseRefName") != "main":
            continue
        event_id = f"gh-pr-{pr['number']}-{merged_at}"
        if event_id in known or not state["initialized"]:
            continue
        match = ISSUE_REF.search(str(pr.get("body") or ""))
        issue_number = int(match.group(1)) if match else None
        issue_title = str(issue_detail(issue_number).get("title") or "") if issue_number else ""
        merger = (pr.get("mergedBy") or {}).get("login") if isinstance(pr.get("mergedBy"), dict) else "暂不可用"
        found.append({"event_id": event_id, "type": "pr_merged", "time": merged_at, "pr": int(pr["number"]),
                      "title": str(pr.get("title") or ""), "url": str(pr.get("url") or ""),
                      "merger": merger, "issue": issue_number, "issue_title": issue_title})
    return found, newest


def quota_events(state: dict[str, Any], directory: pathlib.Path) -> tuple[list[dict[str, Any]], list[pathlib.Path]]:
    found: list[dict[str, Any]] = []
    source_paths: list[pathlib.Path] = []
    if not directory.exists():
        return found, source_paths
    sent = set(state["sent"])
    for path in sorted(directory.glob("*.json")):
        event = json.loads(path.read_text(encoding="utf-8"))
        if event.get("event_type") == "quota_resume_intent":
            continue
        event_id = str(event.get("event_id") or path.stem)
        if event_id in sent:
            archive = directory / "sent"
            archive.mkdir(parents=True, exist_ok=True)
            os.chmod(archive, 0o700)
            path.replace(archive / path.name)
            continue
        source_paths.append(path)
        if event_id not in state["outbox"]:
            event["event_id"] = event_id
            event["type"] = event.get("event_type")
            event["time"] = event.get("occurred_at")
            found.append(event)
    return found, source_paths


def render_event(event: dict[str, Any], zone: ZoneInfo) -> str:
    typ = event["type"]
    at = shown_time(event.get("time"), zone)
    number = event.get("issue_number")
    if typ == "pr_merged":
        lines = ["✅ PR 已合并到 main", f"PR: #{event['pr']} · {short(event.get('title', ''))}"]
        if event.get("issue"):
            lines.append(f"关联任务: Issue #{event['issue']}（{short(event.get('issue_title', ''))}）")
        lines.extend([f"合并人: {event.get('merger') or '暂不可用'}", f"合并时间: {at}",
                      "下一步: 代码已进入 main；这不代表人类 dev 验收已完成。", f"查看 PR: {event['url']}"])
        if event.get("issue"):
            lines.append(f"查看任务: https://github.com/{REPO}/issues/{event['issue']}")
        return "\n".join(lines)
    if typ == "blocked":
        body = str(event.get("body") or "")
        blocker_match, action_match = BLOCKER.search(body), NEEDS_HUMAN.search(body)
        section = BLOCKER_SECTION.search(body)
        blocker_text = (blocker_match.group(1) if blocker_match else section.group(1).strip() if section else "")
        action_text = action_match.group(1) if action_match else ""
        for comment in reversed(event.get("comments", [])):
            body = str(comment.get("body") or "")
            blocker, action = BLOCKER.search(body), NEEDS_HUMAN.search(body)
            if (blocker and not blocker_text) or (action and not action_text):
                blocker_text = blocker.group(1) if blocker and not blocker_text else blocker_text
                action_text = action.group(1) if action and not action_text else action_text
            if blocker_text and action_text:
                break
        blocker_text = safe_summary(blocker_text) if blocker_text else "任务卡未提供结构化阻塞说明，请打开 Issue 查看"
        action_text = safe_summary(action_text) if action_text else "请打开 Issue 查看"
        return "\n".join(["⚠️ 任务曾进入阻塞阶段", f"Issue: #{number} · {short(event.get('title', ''))}",
                           "发生变化: 进入阻塞", f"原因摘要: {blocker_text}", f"需要补充/决定: {action_text}",
                           f"负责人线索: {event.get('assignee') or '未指派'}", f"发现时间: {at}",
                           "请打开任务确认当前状态和待处理事项。",
                           f"查看任务: https://github.com/{REPO}/issues/{number}"])
    if typ == "empty_dispatch":
        reason = safe_summary(str(event.get("reason") or "候选任务均未通过派单门禁"))
        return "\n".join(["ℹ️ 当前没有可分派任务", f"Issue: #{number} · {short(event.get('issue_title', ''))}",
                           f"拦截原因: {reason}", f"发现时间: {at}",
                           f"查看任务: https://github.com/{REPO}/issues/{number}"])
    target = (f"Issue #{number} · {short(event.get('issue_title', ''))}" if number
              else short(event.get("target", "Dispatcher Autopilot")))
    provider = event.get("provider", "暂不可用")
    run_id = str(event.get("run_id") or "")[:8]
    link = f"https://github.com/{REPO}/issues/{number}" if number else "在 MultiCA 中搜索 Dispatcher 任务"
    if typ == "quota_wait":
        return "\n".join(["⏳ Agent 暂停，等待额度/限流恢复", f"任务: {target}", f"Provider: {provider}",
                           f"受影响 Run: {run_id}", f"预计最早重试: {shown_time(event.get('next_retry_at'), zone)}",
                           "说明: 这是自动恢复等待，不计作代码审查打回；系统会按计划再次尝试。", f"查看任务: {link}"])
    if typ == "quota_resume_started":
        return "\n".join(["🔄 Agent 恢复尝试已启动", f"任务: {target}", f"Provider: {provider} · Run: {run_id}",
                           f"启动时间: {at}", "说明: 恢复 Run 已启动，任务尚未表示完成。", f"查看任务: {link}"])
    if typ == "quota_escalated":
        return "\n".join([f"🚨 Agent 等待额度/限流超过 {event.get('max_wait_hours', 6):g} 小时", f"任务: {target}",
                           f"Provider: {provider} · 等待开始: {shown_time(event.get('first_seen_at'), zone)}",
                           "发生变化: 已转为阻塞（task-blocked）",
                           "需要处理: 检查 Provider 可用性或决定是否手动恢复任务。", f"查看任务: {link}"])
    raise RuntimeError(f"未知通知类型: {typ}")


def daily_report(day: dt.date, zone: ZoneInfo, directory: pathlib.Path) -> dict[str, Any]:
    start = dt.datetime.combine(day, dt.time.min, zone).astimezone(dt.timezone.utc)
    end = start + dt.timedelta(days=1)
    day_key = day.isoformat()
    created = gh_json(["issue", "list", "--state", "all", "--search", f"created:{day_key}", "--limit", "1000",
                       "--json", "number,title,url,createdAt"]) or []
    merged = gh_json(["pr", "list", "--state", "merged", "--search", f"base:main merged:{day_key}", "--limit", "1000",
                      "--json", "number,title,url,mergedAt"]) or []
    timeline = event_pages(iso(start - dt.timedelta(seconds=1)))
    blocked = sum(1 for x in timeline if x.get("event") == "labeled"
                  and isinstance(x.get("label"), dict) and x["label"].get("name") == "task-blocked"
                  and start <= (parse_time(str(x.get("created_at") or "")) or start - dt.timedelta(days=2)) < end)
    statuses = {label: gh_json(["issue", "list", "--state", "open", "--label", label, "--limit", "1000",
                                "--json", "number,title,url"]) or [] for label in TASK_LABELS}
    quota_count = {"quota_wait": 0, "quota_resume_started": 0, "quota_escalated": 0}
    for path in [*directory.glob("*.json"), *directory.joinpath("sent").glob("*.json")] if directory.exists() else []:
        try:
            event = json.loads(path.read_text(encoding="utf-8"))
            occurred = parse_time(str(event.get("occurred_at") or ""))
            kind = event.get("event_type")
            if occurred and start <= occurred < end and kind in quota_count:
                quota_count[kind] += 1
        except (OSError, json.JSONDecodeError):
            continue
    quota_state = pathlib.Path("/data/home/.local/state/multica-quota-recover.json")
    waiting = 0
    if quota_state.exists():
        value = json.loads(quota_state.read_text(encoding="utf-8"))
        waiting = len(value.get("issues", {})) + len(value.get("autopilots", {}))
    return {"event_id": f"daily-{day_key}", "type": "daily", "day": day_key, "start": iso(start), "end": iso(end),
            "created": created if isinstance(created, list) else [], "merged": merged if isinstance(merged, list) else [],
            "blocked": blocked, "statuses": {k: len(v) for k, v in statuses.items()},
            "quota": quota_count, "waiting": waiting}


def render_daily(event: dict[str, Any], zone: ZoneInfo) -> str:
    quota = event["quota"]
    lines = [f"📊 ShipHelm 自动化日报 · {event['day']}（{zone.key}）",
             f"统计窗口: {shown_time(event['start'], zone)}–{shown_time(event['end'], zone)}", "",
             "窗口内发生", f"• 新建任务: {len(event['created'])}", f"• PR 合并到 main: {len(event['merged'])}",
             f"• 新增阻塞事件: {event['blocked']}",
             f"• 配额等待开始 / 恢复尝试 / 超时转人工: {quota['quota_wait']} / {quota['quota_resume_started']} / {quota['quota_escalated']}", "",
             "日报生成时仍开放（状态快照）"]
    for label, text in (("task-todo", "待派单"), ("task-agent-doing", "执行中"),
                        ("task-reviewing", "待审查、待合并或待人类 dev 验收"), ("task-blocked", "阻塞待处理")):
        lines.append(f"• {text}（{label}）: {event['statuses'][label]}")
    lines.extend([f"• 额度等待: {event['waiting']}", "",
                  "说明: PR 合并不等于人类验收完成；本摘要不统计“已完成”任务。"])
    detail = [*(f"PR #{p.get('number')} {p.get('title', '')} {p.get('url', '')}" for p in event["merged"]),
              *(f"Issue #{i.get('number')} {i.get('title', '')} {i.get('url', '')}" for i in event["created"])]
    if detail:
        lines.extend(["", "相关链接（最多 10 项）", *detail[:10]])
        if len(detail) > 10:
            lines.append(f"另有 {len(detail) - 10} 项")
    lines.append(f"查看开放任务: https://github.com/{REPO}/issues")
    return "\n".join(lines)


def send(webhook: str, message: str) -> None:
    body = json.dumps({"msg_type": "text", "content": {"text": "ShipHelm\n" + message}},
                      ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(webhook, data=body, headers={"Content-Type": "application/json"}, method="POST")
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            payload = json.loads(response.read().decode("utf-8"))
            code = payload.get("code", payload.get("StatusCode", 0))
            if response.status < 200 or response.status >= 300 or code not in (0, None):
                raise RuntimeError("Lark 返回业务失败")
    except urllib.error.HTTPError as error:
        raise RuntimeError(f"Lark HTTP 失败（{error.code}）") from None
    except (urllib.error.URLError, TimeoutError, json.JSONDecodeError):
        raise RuntimeError("Lark 网络或响应解析失败") from None


def main() -> int:
    parser = argparse.ArgumentParser(description="ShipHelm Lark automation notifications.")
    parser.add_argument("--dry-run", action="store_true")
    parser.add_argument("--test-message", action="store_true")
    parser.add_argument("--state-file", default=os.environ.get("SHIPHELM_LARK_STATE_FILE", str(STATE_DEFAULT)))
    parser.add_argument("--event-dir", default=os.environ.get("SHIPHELM_LARK_EVENT_DIR", str(EVENT_DEFAULT)))
    parser.add_argument("--timezone", default=os.environ.get("SHIPHELM_LARK_TIMEZONE", "UTC"))
    parser.add_argument("--daily-at", default=os.environ.get("SHIPHELM_LARK_DAILY_AT", "09:00"))
    args = parser.parse_args()
    state_path, event_dir = pathlib.Path(args.state_file), pathlib.Path(args.event_dir)
    zone = ZoneInfo(args.timezone)
    try:
        hour, minute = (int(x) for x in args.daily_at.split(":"))
        if not (0 <= hour <= 23 and 0 <= minute <= 59):
            raise ValueError
    except ValueError:
        parser.error("--daily-at 必须为 HH:MM")
    state_path.parent.mkdir(parents=True, exist_ok=True)
    with state_path.with_suffix(".lock").open("w", encoding="utf-8") as lock:
        try:
            fcntl.flock(lock.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            print("已有通知巡检正在运行；本轮跳过。")
            return 0
        if args.test_message:
            message = "✅ ShipHelm Lark 通知测试成功。此消息用于确认机器人连接；没有自动化事件被处理。"
            if args.dry_run:
                print(message)
                return 0
            webhook = os.environ.get("LARK_WEBHOOK_URL", "").strip()
            if not webhook.startswith("https://"):
                print("请配置 HTTPS 格式的 LARK_WEBHOOK_URL。", file=sys.stderr)
                return 2
            send(webhook, message)
            print("Lark test message sent.")
            return 0
        state = load_state(state_path)
        events, blocked_cursor = blocked_events(state)
        merged, merged_cursor = merged_events(state)
        quota, quota_paths = quota_events(state, event_dir)
        discoveries = [*events, *merged, *quota]
        if not state["initialized"]:
            state["initialized"] = True
            state["blocked_cursor"] = blocked_cursor or iso(now_utc())
            state["merged_cursor"] = merged_cursor or iso(now_utc())
            discoveries = quota
        for item in discoveries:
            state["outbox"].setdefault(item["event_id"], item)
        state["blocked_cursor"] = max(str(state.get("blocked_cursor") or ""), blocked_cursor)
        state["merged_cursor"] = max(str(state.get("merged_cursor") or ""), merged_cursor)
        current = now_utc().astimezone(zone)
        if (current.hour, current.minute) >= (hour, minute):
            report_day = current.date() - dt.timedelta(days=1)
            daily_id = f"daily-{report_day.isoformat()}"
            if report_day.isoformat() not in state["daily_sent"] and daily_id not in state["outbox"]:
                state["outbox"][daily_id] = daily_report(report_day, zone, event_dir)
        if args.dry_run:
            for event in sorted(state["outbox"].values(), key=lambda x: str(x.get("time") or x.get("day") or "")):
                message = render_daily(event, zone) if event["type"] == "daily" else render_event(event, zone)
                print(f"[dry-run event_id={event['event_id']}]\n{message}\n")
            return 0
        save_state(state_path, state)
        webhook = os.environ.get("LARK_WEBHOOK_URL", "").strip()
        if not webhook.startswith("https://"):
            print("LARK_WEBHOOK_URL 未配置 HTTPS 地址；事件保留在 outbox。", file=sys.stderr)
            return 2
        sent = 0
        for event_id, event in sorted(list(state["outbox"].items()), key=lambda pair: str(pair[1].get("time") or pair[1].get("day") or "")):
            if sent >= 20:
                break
            retry_at = parse_time(str(event.get("retry_at") or ""))
            if retry_at and retry_at > now_utc():
                continue
            try:
                message = render_daily(event, zone) if event["type"] == "daily" else render_event(event, zone)
                send(webhook, message)
            except Exception as error:
                event["attempts"] = int(event.get("attempts", 0)) + 1
                event["last_error"] = str(error)[:160]
                event["retry_at"] = iso(now_utc() + dt.timedelta(seconds=min(3600, 30 * (2 ** min(event["attempts"], 7)))))
                save_state(state_path, state)
                print(f"[{event_id}] send failed; event retained ({event['last_error']})", file=sys.stderr)
                continue
            state["outbox"].pop(event_id, None)
            state["sent"].append(event_id)
            state["sent"] = state["sent"][-5000:]
            if event["type"] == "daily":
                state["daily_sent"].append(event["day"])
                state["daily_sent"] = state["daily_sent"][-400:]
            save_state(state_path, state)
            for path in quota_paths:
                if path.stem == event_id and path.exists():
                    archive = event_dir / "sent"
                    archive.mkdir(parents=True, exist_ok=True)
                    os.chmod(archive, 0o700)
                    path.replace(archive / path.name)
            sent += 1
            print(f"[{event_id}] sent")
    return 0


if __name__ == "__main__":
    sys.exit(main())
