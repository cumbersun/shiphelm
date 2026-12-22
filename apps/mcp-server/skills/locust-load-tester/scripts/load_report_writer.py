#!/usr/bin/env python3
"""
压测报告生成模块

负责将分析结果渲染为 Markdown 和 JSON 格式的压测报告。
从 load_report_analyzer.py 拆分出来，保持单文件不超过 700 行。
"""


def generate_markdown_report(
    scenario_analyses: list[dict],
    inflection: dict,
    exit_check: dict,
    recommendations: list[dict],
    metadata: dict,
) -> str:
    """生成 Markdown 格式的压测报告"""
    lines = []

    lines.append(f"# {metadata.get('project_name', '压测')} 压测报告\n")
    lines.append(f"## 1. 报告概要\n")
    lines.append(f"| 项目 | 值 |")
    lines.append(f"|------|-----|")
    lines.append(f"| 生成时间 | {metadata.get('generated_at', '')} |")
    lines.append(f"| 总执行时间 | {metadata.get('total_duration', 0):.1f}s |")
    lines.append(f"| 场景数量 | {len(scenario_analyses)} |")
    if exit_check.get("total"):
        lines.append(f"| 准出标准 | {exit_check['passed']}/{exit_check['total']} 项达标 |")
    lines.append("")

    _render_summary_table(lines, scenario_analyses)
    _render_scenario_details(lines, scenario_analyses)
    _render_inflection_analysis(lines, inflection)
    _render_exit_criteria(lines, exit_check)
    _render_recommendations(lines, recommendations)

    return "\n".join(lines)


def _render_summary_table(lines: list[str], scenario_analyses: list[dict]):
    """渲染场景结果汇总表"""
    lines.append(f"## 2. 场景结果汇总\n")
    lines.append("| 场景 | 并发数 | 持续时间 | 平均RPS | 峰值RPS | Avg RT | P95 RT | 错误率 |")
    lines.append("|------|--------|----------|---------|---------|--------|--------|--------|")
    for sa in scenario_analyses:
        name = sa["scenario_name"]
        cfg = sa.get("config", {})
        tp = sa.get("throughput", {})
        rt = sa.get("response_time", {})
        err = sa.get("errors", {})
        lines.append(
            f"| {name} | {cfg.get('users', '-')} | {cfg.get('duration', '-')}s "
            f"| {tp.get('avg_rps', 0):.1f} | {tp.get('peak_rps', 0):.1f} "
            f"| {rt.get('avg_ms', 0):.0f}ms | {rt.get('p95_ms', 0):.0f}ms "
            f"| {err.get('error_rate', 0)*100:.2f}% |"
        )
    lines.append("")


def _render_scenario_details(lines: list[str], scenario_analyses: list[dict]):
    """渲染每个场景的详细指标"""
    for sa in scenario_analyses:
        name = sa["scenario_name"]
        tp = sa.get("throughput", {})
        rt = sa.get("response_time", {})
        err = sa.get("errors", {})

        lines.append(f"## 3. 场景详情: {name}\n")

        lines.append(f"### 3.1 吞吐量\n")
        lines.append(f"| 指标 | 值 |")
        lines.append(f"|------|-----|")
        lines.append(f"| 总请求数 | {tp.get('total_requests', 0)} |")
        lines.append(f"| 总失败数 | {tp.get('total_failures', 0)} |")
        lines.append(f"| 平均 RPS | {tp.get('avg_rps', 0):.2f} |")
        lines.append(f"| 峰值 RPS | {tp.get('peak_rps', 0):.2f} |")
        if "stable_rps" in tp:
            lines.append(f"| 稳态 RPS | {tp['stable_rps']:.2f} |")
        lines.append("")

        lines.append(f"### 3.2 响应时间分布\n")
        lines.append(f"| 分位数 | 响应时间 |")
        lines.append(f"|--------|----------|")
        lines.append(f"| 最小值 | {rt.get('min_ms', 0):.0f}ms |")
        lines.append(f"| 平均值 | {rt.get('avg_ms', 0):.0f}ms |")
        lines.append(f"| 中位数 (P50) | {rt.get('median_ms', 0):.0f}ms |")
        lines.append(f"| P90 | {rt.get('p90_ms', 0):.0f}ms |")
        lines.append(f"| P95 | {rt.get('p95_ms', 0):.0f}ms |")
        lines.append(f"| P99 | {rt.get('p99_ms', 0):.0f}ms |")
        lines.append(f"| 最大值 | {rt.get('max_ms', 0):.0f}ms |")
        lines.append("")

        if err.get("error_distribution"):
            lines.append(f"### 3.3 错误分布\n")
            lines.append(f"| 错误类型 | 次数 |")
            lines.append(f"|----------|------|")
            for error_type, count in sorted(
                err["error_distribution"].items(), key=lambda x: -x[1]
            ):
                lines.append(f"| {error_type} | {count} |")
            lines.append("")


def _render_inflection_analysis(lines: list[str], inflection: dict):
    """渲染系统拐点分析"""
    if inflection.get("detected"):
        lines.append(f"## 4. 系统拐点分析\n")
        lines.append(f"> [!WARNING]")
        lines.append(f"> {inflection['description']}\n")
        lines.append(f"| 指标 | 值 |")
        lines.append(f"|------|-----|")
        lines.append(f"| 最大安全并发数 | {inflection['max_safe_users']} |")
        lines.append(f"| 拐点处 RPS | {inflection['rps_at_inflection']} |")
        lines.append(f"| 拐点处 P95 | {inflection['p95_at_inflection_ms']}ms |")
        lines.append("")
    else:
        lines.append(f"## 4. 系统拐点分析\n")
        lines.append(f"> [!NOTE]")
        lines.append(f"> {inflection['description']}\n")


def _render_exit_criteria(lines: list[str], exit_check: dict):
    """渲染准出标准对照"""
    if not exit_check.get("details"):
        return

    lines.append(f"## 5. 准出标准对照\n")
    lines.append(f"| 指标 | 阈值 | 实际值 | 结果 |")
    lines.append(f"|------|------|--------|------|")
    for d in exit_check["details"]:
        icon = "✅" if d["passed"] else "❌"
        op = d["operator"]
        lines.append(
            f"| {d['label']} | {op} {d['threshold']} | {d['actual']} | {icon} |"
        )
    lines.append("")
    total_icon = "✅" if exit_check["failed"] == 0 else "❌"
    lines.append(
        f"**总体判定**: {total_icon} {exit_check['passed']}/{exit_check['total']} 项达标\n"
    )


def _render_recommendations(lines: list[str], recommendations: list[dict]):
    """渲染性能优化建议"""
    lines.append(f"## 6. 性能优化建议\n")
    severity_icons = {"high": "🔴", "medium": "🟡", "low": "🟢"}
    for rec in recommendations:
        icon = severity_icons.get(rec["severity"], "⚪")
        lines.append(f"### {icon} [{rec['severity'].upper()}] {rec['finding']}\n")
        lines.append(f"- **场景**: {rec['scenario']}")
        lines.append(f"- **建议**: {rec['suggestion']}\n")


def generate_json_report(
    scenario_analyses: list[dict],
    inflection: dict,
    exit_check: dict,
    recommendations: list[dict],
    metadata: dict,
) -> dict:
    """生成结构化 JSON 报告"""
    return {
        "load_test_report": {
            "metadata": metadata,
            "scenarios": scenario_analyses,
            "inflection_point": inflection,
            "exit_criteria_check": exit_check,
            "recommendations": recommendations,
        }
    }
