"""
测试流程时间追踪与历史数据管理
功能：
  - start:   初始化一次新的测试运行
  - phase:   记录某个阶段的开始或结束
  - finish:  结束测试运行，写入最终结果摘要
  - stats:   输出历史统计分析（效率趋势、质量趋势等）
  - history: 列出所有历史测试运行

数据存储：
  - 当前运行：test_artifacts/{run_id}/09_timing.json
  - 历史汇总：test_artifacts/.history/test_runs.jsonl (一行一条记录)

使用：
  python test_tracker.py start --run-id xxx --project "项目名"
  python test_tracker.py phase --run-id xxx --phase requirement_analysis --action start
  python test_tracker.py phase --run-id xxx --phase requirement_analysis --action end
  python test_tracker.py finish --run-id xxx --total 50 --passed 38 --failed 12 ...
  python test_tracker.py stats [--last N]
  python test_tracker.py history [--last N]
"""

import json
import argparse
import sys
from datetime import datetime
from pathlib import Path

ARTIFACTS_DIR = Path("test_artifacts")
HISTORY_DIR = ARTIFACTS_DIR / ".history"
HISTORY_FILE = HISTORY_DIR / "test_runs.jsonl"

PHASE_LABELS = {
    "init": "初始化",
    "requirement_analysis": "需求解读",
    "test_planning": "测试规划",
    "query_generation": "Query生成",
    "judge_building": "裁判模型构建",
    "batch_execution": "批量执行",
    "report_analysis": "报告分析",
    "lark_publish": "飞书发布",
}


def _now_iso() -> str:
    return datetime.now().strftime("%Y-%m-%dT%H:%M:%S")


def _duration_str(seconds: float) -> str:
    """将秒数格式化为人类可读字符串"""
    if seconds < 60:
        return f"{seconds:.0f}s"
    minutes = int(seconds // 60)
    secs = int(seconds % 60)
    if minutes < 60:
        return f"{minutes}m{secs}s"
    hours = int(minutes // 60)
    mins = minutes % 60
    return f"{hours}h{mins}m{secs}s"


def _timing_path(run_id: str) -> Path:
    return ARTIFACTS_DIR / run_id / "09_timing.json"


def _load_timing(run_id: str) -> dict:
    path = _timing_path(run_id)
    if not path.exists():
        print(f"错误: 运行记录 {run_id} 不存在 ({path})", file=sys.stderr)
        sys.exit(1)
    return json.loads(path.read_text(encoding="utf-8"))


def _save_timing(run_id: str, data: dict):
    path = _timing_path(run_id)
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")


def _append_history(record: dict):
    HISTORY_DIR.mkdir(parents=True, exist_ok=True)
    with open(HISTORY_FILE, "a", encoding="utf-8") as f:
        f.write(json.dumps(record, ensure_ascii=False) + "\n")


def _load_history() -> list[dict]:
    if not HISTORY_FILE.exists():
        return []
    records = []
    for line in HISTORY_FILE.read_text(encoding="utf-8").strip().split("\n"):
        if line.strip():
            records.append(json.loads(line))
    return records


# ============================================================
# 命令：start
# ============================================================

def cmd_start(args):
    """初始化一次新的测试运行"""
    run_id = args.run_id
    project = args.project
    now = _now_iso()

    run_dir = ARTIFACTS_DIR / run_id
    if not run_dir.exists():
        run_dir.mkdir(parents=True, exist_ok=True)

    data = {
        "run_id": run_id,
        "project_name": project,
        "start_time": now,
        "end_time": None,
        "total_duration_seconds": None,
        "status": "running",
        "phases": {},
        "results": None,
    }
    _save_timing(run_id, data)
    print(f"[Tracker] 测试运行已初始化: {run_id}")
    print(f"[Tracker] 项目: {project}")
    print(f"[Tracker] 开始时间: {now}")


# ============================================================
# 命令：phase
# ============================================================

def cmd_phase(args):
    """记录某个阶段的开始或结束"""
    data = _load_timing(args.run_id)
    phase = args.phase
    action = args.action
    now = _now_iso()

    if phase not in data["phases"]:
        data["phases"][phase] = {
            "label": PHASE_LABELS.get(phase, phase),
            "start_time": None,
            "end_time": None,
            "duration_seconds": None,
        }

    phase_data = data["phases"][phase]

    if action == "start":
        phase_data["start_time"] = now
        print(f"[Tracker] ▶ {PHASE_LABELS.get(phase, phase)} 开始 ({now})")
    elif action == "end":
        phase_data["end_time"] = now
        if phase_data["start_time"]:
            start = datetime.fromisoformat(phase_data["start_time"])
            end = datetime.fromisoformat(now)
            dur = (end - start).total_seconds()
            phase_data["duration_seconds"] = round(dur, 1)
            print(f"[Tracker] ■ {PHASE_LABELS.get(phase, phase)} "
                  f"完成 (耗时 {_duration_str(dur)})")
        else:
            print(f"[Tracker] ■ {PHASE_LABELS.get(phase, phase)} 完成 (无开始时间)")

    _save_timing(args.run_id, data)


# ============================================================
# 命令：finish
# ============================================================

def cmd_finish(args):
    """结束测试运行，写入结果摘要并追加到历史记录"""
    data = _load_timing(args.run_id)
    now = _now_iso()

    data["end_time"] = now
    data["status"] = "completed"

    start_dt = datetime.fromisoformat(data["start_time"])
    end_dt = datetime.fromisoformat(now)
    total_dur = (end_dt - start_dt).total_seconds()
    data["total_duration_seconds"] = round(total_dur, 1)

    total = args.total or 0
    passed = args.passed or 0
    failed = args.failed or 0
    pass_rate = round(passed / total * 100, 2) if total > 0 else 0

    data["results"] = {
        "total_cases": total,
        "passed": passed,
        "failed": failed,
        "pass_rate": pass_rate,
        "bug_count": args.bugs or failed,
        "p0_bugs": args.p0 or 0,
        "p1_bugs": args.p1 or 0,
        "p2_bugs": args.p2 or 0,
        "avg_latency_ms": args.avg_latency or 0,
        "avg_score": args.avg_score or 0,
        "judge_mode": args.judge_mode or "unknown",
    }

    _save_timing(args.run_id, data)

    history_record = {
        "run_id": data["run_id"],
        "project_name": data["project_name"],
        "start_time": data["start_time"],
        "end_time": data["end_time"],
        "total_duration_seconds": data["total_duration_seconds"],
        "phase_durations": {
            k: v.get("duration_seconds")
            for k, v in data["phases"].items()
            if v.get("duration_seconds") is not None
        },
        "results": data["results"],
    }
    _append_history(history_record)

    print(f"[Tracker] ✅ 测试运行完成: {args.run_id}")
    print(f"[Tracker] 总耗时: {_duration_str(total_dur)}")
    print(f"[Tracker] 通过率: {pass_rate}% ({passed}/{total})")
    print(f"[Tracker] 历史记录已追加到 {HISTORY_FILE}")


# ============================================================
# 命令：history
# ============================================================

def cmd_history(args):
    """列出所有历史测试运行"""
    records = _load_history()
    if not records:
        print("暂无历史测试记录。")
        return

    last_n = args.last or len(records)
    records = records[-last_n:]

    print(f"\n{'=' * 90}")
    print(f"{'序号':>4} | {'项目名称':<30} | {'日期':>10} | {'耗时':>8} | "
          f"{'通过率':>6} | {'Bug数':>5}")
    print(f"{'-' * 90}")

    for i, r in enumerate(records, 1):
        name = r.get("project_name", "")[:28]
        date = r.get("start_time", "")[:10]
        dur = _duration_str(r.get("total_duration_seconds", 0))
        res = r.get("results", {})
        rate = f"{res.get('pass_rate', 0)}%"
        bugs = str(res.get("bug_count", 0))
        print(f"{i:>4} | {name:<30} | {date:>10} | {dur:>8} | {rate:>6} | {bugs:>5}")

    print(f"{'=' * 90}")
    print(f"共 {len(records)} 条记录\n")


# ============================================================
# 命令：stats
# ============================================================

def cmd_stats(args):
    """输出历史统计分析 (Markdown 格式)"""
    records = _load_history()
    if not records:
        print("暂无历史测试记录，无法生成统计。")
        return

    last_n = args.last or len(records)
    subset = records[-last_n:]

    output_path = args.output
    lines = _build_stats_report(records, subset, last_n)
    report = "\n".join(lines)

    if output_path:
        Path(output_path).write_text(report, encoding="utf-8")
        print(f"统计报告已写入: {output_path}")
    else:
        print(report)


def _build_stats_report(all_records: list, subset: list, last_n: int) -> list[str]:
    """构建统计报告"""
    lines = [f"# AI 需求测试历史统计报告\n",
             f"> 生成时间：{_now_iso()}  |  记录范围：最近 {last_n} 次\n"]

    lines.append("## 1. 总览\n")
    lines.append(f"| 指标 | 值 |")
    lines.append(f"|------|-----|")
    lines.append(f"| 累计测试次数 | {len(all_records)} |")
    lines.append(f"| 统计范围 | 最近 {len(subset)} 次 |")

    durations = [r["total_duration_seconds"] for r in subset
                 if r.get("total_duration_seconds")]
    if durations:
        avg_dur = sum(durations) / len(durations)
        min_dur = min(durations)
        max_dur = max(durations)
        lines.append(f"| 平均总耗时 | {_duration_str(avg_dur)} |")
        lines.append(f"| 最短耗时 | {_duration_str(min_dur)} |")
        lines.append(f"| 最长耗时 | {_duration_str(max_dur)} |")

    rates = [r["results"]["pass_rate"] for r in subset
             if r.get("results", {}).get("pass_rate") is not None]
    if rates:
        lines.append(f"| 平均通过率 | {sum(rates) / len(rates):.1f}% |")

    bugs = [r["results"]["bug_count"] for r in subset
            if r.get("results", {}).get("bug_count") is not None]
    if bugs:
        lines.append(f"| 平均 Bug 数 | {sum(bugs) / len(bugs):.1f} |")

    lines.append(_build_run_table(subset))
    lines.append(_build_phase_analysis(subset))
    lines.append(_build_trend_analysis(subset))

    return lines


def _build_run_table(subset: list) -> str:
    """构建运行明细表"""
    lines = ["\n## 2. 运行明细\n",
             "| # | 项目 | 日期 | 总耗时 | 用例数 | 通过率 | Bug数 | 裁判模式 |",
             "|---|------|------|--------|--------|--------|-------|---------|"]

    for i, r in enumerate(subset, 1):
        res = r.get("results", {})
        lines.append(
            f"| {i} "
            f"| {r.get('project_name', '')[:20]} "
            f"| {r.get('start_time', '')[:10]} "
            f"| {_duration_str(r.get('total_duration_seconds', 0))} "
            f"| {res.get('total_cases', 0)} "
            f"| {res.get('pass_rate', 0)}% "
            f"| {res.get('bug_count', 0)} "
            f"| {res.get('judge_mode', '-')} |"
        )

    return "\n".join(lines)


def _build_phase_analysis(subset: list) -> str:
    """构建阶段耗时分析"""
    phase_totals = {}
    phase_counts = {}

    for r in subset:
        for phase, dur in r.get("phase_durations", {}).items():
            if dur is not None:
                phase_totals[phase] = phase_totals.get(phase, 0) + dur
                phase_counts[phase] = phase_counts.get(phase, 0) + 1

    if not phase_totals:
        return "\n## 3. 阶段耗时分析\n\n暂无阶段计时数据。"

    lines = ["\n## 3. 阶段耗时分析\n",
             "| 阶段 | 平均耗时 | 占比 | 执行次数 |",
             "|------|---------|------|---------|"]

    total_avg = sum(phase_totals.get(p, 0) / max(phase_counts.get(p, 1), 1)
                    for p in phase_totals)

    for phase in PHASE_LABELS:
        if phase not in phase_totals:
            continue
        avg = phase_totals[phase] / phase_counts[phase]
        pct = round(avg / total_avg * 100, 1) if total_avg > 0 else 0
        label = PHASE_LABELS.get(phase, phase)
        lines.append(f"| {label} | {_duration_str(avg)} | {pct}% | {phase_counts[phase]} |")

    return "\n".join(lines)


def _build_trend_analysis(subset: list) -> str:
    """构建趋势分析（至少需要 2 条记录）"""
    if len(subset) < 2:
        return "\n## 4. 效率趋势\n\n需要至少 2 条记录才能分析趋势。"

    lines = ["\n## 4. 效率趋势\n"]

    first = subset[0]
    last = subset[-1]

    first_dur = first.get("total_duration_seconds", 0)
    last_dur = last.get("total_duration_seconds", 0)
    if first_dur > 0 and last_dur > 0:
        change = round((last_dur - first_dur) / first_dur * 100, 1)
        direction = "缩短" if change < 0 else "增长"
        lines.append(f"**耗时趋势**: 从 {_duration_str(first_dur)} → "
                     f"{_duration_str(last_dur)} ({direction} {abs(change)}%)\n")

    first_rate = first.get("results", {}).get("pass_rate", 0)
    last_rate = last.get("results", {}).get("pass_rate", 0)
    if first_rate > 0 or last_rate > 0:
        change = round(last_rate - first_rate, 1)
        direction = "提升" if change > 0 else "下降"
        lines.append(f"**通过率趋势**: 从 {first_rate}% → "
                     f"{last_rate}% ({direction} {abs(change)} 个百分点)\n")

    if len(subset) >= 3:
        half = len(subset) // 2
        first_half_durs = [r["total_duration_seconds"] for r in subset[:half]
                           if r.get("total_duration_seconds")]
        second_half_durs = [r["total_duration_seconds"] for r in subset[half:]
                            if r.get("total_duration_seconds")]
        if first_half_durs and second_half_durs:
            avg_first = sum(first_half_durs) / len(first_half_durs)
            avg_second = sum(second_half_durs) / len(second_half_durs)
            improvement = round((avg_first - avg_second) / avg_first * 100, 1)
            if improvement > 0:
                lines.append(f"**效率提升**: 近期测试平均耗时比早期缩短 {improvement}%")
            else:
                lines.append(f"**效率提示**: 近期测试平均耗时比早期增长 {abs(improvement)}%")

    return "\n".join(lines)


# ============================================================
# CLI 入口
# ============================================================

def main():
    parser = argparse.ArgumentParser(description="AI测试流程时间追踪与历史数据管理")
    sub = parser.add_subparsers(dest="command", help="可用命令")

    p_start = sub.add_parser("start", help="初始化一次新的测试运行")
    p_start.add_argument("--run-id", required=True, help="运行ID (同产物目录名)")
    p_start.add_argument("--project", required=True, help="项目名称")

    p_phase = sub.add_parser("phase", help="记录阶段开始/结束")
    p_phase.add_argument("--run-id", required=True)
    p_phase.add_argument("--phase", required=True,
                         choices=list(PHASE_LABELS.keys()),
                         help="阶段名称")
    p_phase.add_argument("--action", required=True,
                         choices=["start", "end"], help="start 或 end")

    p_finish = sub.add_parser("finish", help="结束测试运行并写入结果")
    p_finish.add_argument("--run-id", required=True)
    p_finish.add_argument("--total", type=int, help="总用例数")
    p_finish.add_argument("--passed", type=int, help="通过数")
    p_finish.add_argument("--failed", type=int, help="失败数")
    p_finish.add_argument("--bugs", type=int, help="Bug总数")
    p_finish.add_argument("--p0", type=int, default=0, help="P0 Bug数")
    p_finish.add_argument("--p1", type=int, default=0, help="P1 Bug数")
    p_finish.add_argument("--p2", type=int, default=0, help="P2 Bug数")
    p_finish.add_argument("--avg-latency", type=float, help="平均延迟(ms)")
    p_finish.add_argument("--avg-score", type=float, help="平均评分")
    p_finish.add_argument("--judge-mode", help="裁判模式 (api/cursor)")

    p_stats = sub.add_parser("stats", help="输出历史统计分析")
    p_stats.add_argument("--last", type=int, help="仅统计最近 N 次")
    p_stats.add_argument("--output", "-o", help="输出文件路径")

    p_history = sub.add_parser("history", help="列出历史测试运行")
    p_history.add_argument("--last", type=int, help="仅显示最近 N 条")

    args = parser.parse_args()
    if not args.command:
        parser.print_help()
        return

    dispatch = {
        "start": cmd_start,
        "phase": cmd_phase,
        "finish": cmd_finish,
        "stats": cmd_stats,
        "history": cmd_history,
    }
    dispatch[args.command](args)


if __name__ == "__main__":
    main()
