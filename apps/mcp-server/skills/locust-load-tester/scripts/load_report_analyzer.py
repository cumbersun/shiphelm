#!/usr/bin/env python3
"""
Locust 压测报告分析器

解析 Locust 生成的 CSV 结果文件，结合测试方案中的准出标准，
生成包含吞吐量分析、响应时间分布、错误率分析、拐点识别、
准出标准对照和优化建议的结构化压测报告。
"""

import argparse
import csv
import json
import os
import sys
from collections import defaultdict
from datetime import datetime
from pathlib import Path
from typing import Optional


def _safe_float(value, default: float = 0.0) -> float:
    """安全地将值转换为 float，处理 N/A、空字符串等特殊值"""
    if value is None:
        return default
    try:
        return float(value)
    except (ValueError, TypeError):
        return default


# ──────────────────── CSV 解析 ────────────────────


def parse_stats_csv(filepath: str) -> list[dict]:
    """解析 Locust stats CSV 文件"""
    rows = []
    with open(filepath, "r", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        for row in reader:
            parsed = {}
            for k, v in row.items():
                k = k.strip()
                try:
                    if "." in v:
                        parsed[k] = float(v)
                    else:
                        parsed[k] = int(v)
                except (ValueError, TypeError):
                    parsed[k] = v
            rows.append(parsed)
    return rows


def parse_stats_history_csv(filepath: str) -> list[dict]:
    """解析 Locust stats_history CSV（时间序列数据）"""
    rows = []
    with open(filepath, "r", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        for row in reader:
            parsed = {}
            for k, v in row.items():
                k = k.strip()
                try:
                    parsed[k] = float(v)
                except (ValueError, TypeError):
                    parsed[k] = v
            rows.append(parsed)
    return rows


def parse_failures_csv(filepath: str) -> list[dict]:
    """解析 Locust failures CSV"""
    rows = []
    if not os.path.exists(filepath):
        return rows
    with open(filepath, "r", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        for row in reader:
            rows.append(dict(row))
    return rows


# ──────────────────── 指标提取 ────────────────────


def extract_aggregated_stats(stats: list[dict]) -> Optional[dict]:
    """从 stats 中提取 Aggregated 行的汇总数据"""
    for row in stats:
        name = row.get("Name", "")
        if "aggregated" in str(name).lower() or name == "Aggregated":
            return row
    if stats:
        return stats[-1]
    return None


def extract_scenario_metrics(results_dir: str, scenario_name: str) -> dict:
    """提取单个场景的全部指标"""
    prefix = os.path.join(results_dir, scenario_name)

    metrics = {
        "scenario_name": scenario_name,
        "stats": None,
        "history": [],
        "failures": [],
        "aggregated": None,
    }

    stats_file = f"{prefix}_stats.csv"
    if os.path.exists(stats_file):
        metrics["stats"] = parse_stats_csv(stats_file)
        metrics["aggregated"] = extract_aggregated_stats(metrics["stats"])

    history_file = f"{prefix}_stats_history.csv"
    if os.path.exists(history_file):
        metrics["history"] = parse_stats_history_csv(history_file)

    failures_file = f"{prefix}_failures.csv"
    if os.path.exists(failures_file):
        metrics["failures"] = parse_failures_csv(failures_file)

    return metrics


# ──────────────────── 分析引擎 ────────────────────


def analyze_throughput(aggregated: dict, history: list[dict]) -> dict:
    """吞吐量分析"""
    result = {
        "avg_rps": 0,
        "peak_rps": 0,
        "total_requests": 0,
        "total_failures": 0,
        "error_rate": 0,
    }

    if aggregated:
        result["total_requests"] = aggregated.get("Request Count", aggregated.get("# Requests", 0))
        result["total_failures"] = aggregated.get("Failure Count", aggregated.get("# Failures", 0))
        result["avg_rps"] = aggregated.get("Requests/s", 0)

        total = result["total_requests"]
        if total > 0:
            result["error_rate"] = round(result["total_failures"] / total, 4)

    if history:
        rps_key = None
        for key in ("Total Requests/s", "Requests/s", "requests/s"):
            if key in history[0]:
                rps_key = key
                break

        if rps_key:
            rps_values = [_safe_float(h.get(rps_key, 0)) for h in history if h.get(rps_key)]
            if rps_values:
                result["peak_rps"] = round(max(rps_values), 2)
                # 稳态 RPS：去掉前 20% 爬坡期的平均值
                stable_start = max(1, len(rps_values) // 5)
                stable_values = rps_values[stable_start:]
                if stable_values:
                    result["stable_rps"] = round(sum(stable_values) / len(stable_values), 2)

    return result


def analyze_response_time(aggregated: dict) -> dict:
    """响应时间分布分析"""
    result = {
        "avg_ms": 0,
        "min_ms": 0,
        "max_ms": 0,
        "median_ms": 0,
        "p90_ms": 0,
        "p95_ms": 0,
        "p99_ms": 0,
    }

    if not aggregated:
        return result

    key_mappings = {
        "avg_ms": ["Average Response Time", "Average response time", "avg"],
        "min_ms": ["Min Response Time", "Min response time", "min"],
        "max_ms": ["Max Response Time", "Max response time", "max"],
        "median_ms": ["50%", "Median Response Time", "median"],
        "p90_ms": ["90%"],
        "p95_ms": ["95%"],
        "p99_ms": ["99%"],
    }

    for metric_key, csv_keys in key_mappings.items():
        for csv_key in csv_keys:
            if csv_key in aggregated:
                val = aggregated[csv_key]
                if val and val != "N/A":
                    result[metric_key] = round(float(val), 1)
                    break

    return result


def analyze_errors(failures: list[dict], aggregated: dict) -> dict:
    """错误分析"""
    result = {
        "total_errors": 0,
        "error_rate": 0,
        "error_distribution": {},
    }

    if aggregated:
        result["total_errors"] = aggregated.get("Failure Count", aggregated.get("# Failures", 0))
        total = aggregated.get("Request Count", aggregated.get("# Requests", 0))
        if total > 0:
            result["error_rate"] = round(result["total_errors"] / total, 4)

    distribution = defaultdict(int)
    for f in failures:
        error_msg = f.get("Error", f.get("error", "Unknown"))
        occurrences = int(f.get("Occurrences", f.get("# Occurrences", 1)))
        error_type = _classify_error(error_msg)
        distribution[error_type] += occurrences

    result["error_distribution"] = dict(distribution)
    return result


def _classify_error(error_msg: str) -> str:
    """将错误消息分类为标准类别"""
    error_lower = str(error_msg).lower()

    if "timeout" in error_lower or "timed out" in error_lower:
        return "Timeout"
    if "connection" in error_lower:
        return "ConnectionError"
    if "500" in error_lower:
        return "HTTP 500"
    if "502" in error_lower:
        return "HTTP 502"
    if "503" in error_lower:
        return "HTTP 503"
    if "504" in error_lower:
        return "HTTP 504"
    if "429" in error_lower:
        return "HTTP 429 (Rate Limited)"
    if "404" in error_lower:
        return "HTTP 404"
    if "401" in error_lower or "403" in error_lower:
        return "Auth Error"

    return f"Other: {error_msg[:80]}"


def analyze_inflection_point(history: list[dict]) -> dict:
    """
    从时间序列数据中识别系统拐点。
    拐点定义：P95 响应时间增长率 > 50% 且 RPS 增长率开始下降的点。
    """
    result = {
        "detected": False,
        "max_safe_users": None,
        "rps_at_inflection": None,
        "p95_at_inflection_ms": None,
        "description": "在测试范围内未观察到明显拐点",
    }

    if len(history) < 5:
        return result

    users_key = None
    p95_key = None
    rps_key = None

    for key in ("User Count", "User count", "user_count"):
        if key in history[0]:
            users_key = key
            break

    for key in ("95%", "95th Percentile"):
        if key in history[0]:
            p95_key = key
            break

    for key in ("Total Requests/s", "Requests/s"):
        if key in history[0]:
            rps_key = key
            break

    if not (users_key and rps_key):
        return result

    # 按用户数分组，计算每个用户级别的平均指标
    user_level_metrics = defaultdict(lambda: {"p95_values": [], "rps_values": []})
    for h in history:
        users = int(_safe_float(h.get(users_key, 0)))
        rps = _safe_float(h.get(rps_key, 0))
        p95 = _safe_float(h.get(p95_key, 0)) if p95_key and h.get(p95_key) else 0

        if users > 0:
            user_level_metrics[users]["p95_values"].append(p95)
            user_level_metrics[users]["rps_values"].append(rps)

    if len(user_level_metrics) < 3:
        return result

    sorted_levels = sorted(user_level_metrics.keys())
    level_data = []
    for u in sorted_levels:
        m = user_level_metrics[u]
        avg_rps = sum(m["rps_values"]) / len(m["rps_values"]) if m["rps_values"] else 0
        avg_p95 = sum(m["p95_values"]) / len(m["p95_values"]) if m["p95_values"] else 0
        level_data.append({"users": u, "avg_rps": avg_rps, "avg_p95": avg_p95})

    # 检测拐点：RPS 增长率显著下降 或 P95 急剧上升
    for i in range(2, len(level_data)):
        prev = level_data[i - 1]
        curr = level_data[i]

        if prev["avg_rps"] > 0:
            rps_growth = (curr["avg_rps"] - prev["avg_rps"]) / prev["avg_rps"]
        else:
            rps_growth = 0

        if prev["avg_p95"] > 0:
            p95_growth = (curr["avg_p95"] - prev["avg_p95"]) / prev["avg_p95"]
        else:
            p95_growth = 0

        # 拐点条件：RPS 开始下降 或 P95 增长超过 50%
        if rps_growth < -0.1 or p95_growth > 0.5:
            result["detected"] = True
            result["max_safe_users"] = prev["users"]
            result["rps_at_inflection"] = round(prev["avg_rps"], 2)
            result["p95_at_inflection_ms"] = round(prev["avg_p95"], 1)
            result["description"] = (
                f"在并发用户数从 {prev['users']} 增加到 {curr['users']} 时，"
                f"{'RPS 下降' if rps_growth < -0.1 else 'P95 响应时间急剧上升'}"
                f"（RPS: {prev['avg_rps']:.1f} → {curr['avg_rps']:.1f}, "
                f"P95: {prev['avg_p95']:.0f}ms → {curr['avg_p95']:.0f}ms）"
            )
            break

    return result


def check_exit_criteria(
    scenario_results: list[dict],
    exit_criteria: dict,
) -> dict:
    """对照准出标准，逐项检查是否达标"""
    checks = {
        "total": 0,
        "passed": 0,
        "failed": 0,
        "details": [],
    }

    if not exit_criteria or not scenario_results:
        return checks

    # 取所有场景中最差的指标来对照
    worst_avg_rt = 0
    worst_p95 = 0
    worst_error_rate = 0
    best_rps = float("inf")

    for sr in scenario_results:
        rt = sr.get("response_time", {})
        tp = sr.get("throughput", {})
        err = sr.get("errors", {})

        worst_avg_rt = max(worst_avg_rt, rt.get("avg_ms", 0))
        worst_p95 = max(worst_p95, rt.get("p95_ms", 0))
        worst_error_rate = max(worst_error_rate, err.get("error_rate", 0))
        if tp.get("avg_rps", 0) > 0:
            best_rps = min(best_rps, tp.get("avg_rps", 0))

    if best_rps == float("inf"):
        best_rps = 0

    criteria_map = {
        "avg_response_time_ms": ("平均响应时间", worst_avg_rt, "<="),
        "p95_response_time_ms": ("P95 响应时间", worst_p95, "<="),
        "p99_response_time_ms": ("P99 响应时间", worst_p95, "<="),
        "error_rate": ("错误率", worst_error_rate, "<="),
        "min_rps": ("最小 RPS", best_rps, ">="),
    }

    for criterion_key, threshold in exit_criteria.items():
        if criterion_key not in criteria_map:
            continue

        label, actual, operator = criteria_map[criterion_key]
        if operator == "<=":
            passed = actual <= threshold
        else:
            passed = actual >= threshold

        checks["total"] += 1
        if passed:
            checks["passed"] += 1
        else:
            checks["failed"] += 1

        checks["details"].append({
            "criterion": criterion_key,
            "label": label,
            "threshold": threshold,
            "actual": round(actual, 4) if isinstance(actual, float) else actual,
            "operator": operator,
            "passed": passed,
        })

    return checks


def generate_recommendations(scenario_results: list[dict]) -> list[dict]:
    """基于分析数据生成性能优化建议"""
    recommendations = []

    for sr in scenario_results:
        name = sr.get("scenario_name", "")
        rt = sr.get("response_time", {})
        tp = sr.get("throughput", {})
        err = sr.get("errors", {})

        if rt.get("avg_ms", 0) > 5000:
            recommendations.append({
                "category": "response_time",
                "severity": "high",
                "scenario": name,
                "finding": f"平均响应时间 {rt['avg_ms']:.0f}ms 超过 5 秒",
                "suggestion": "建议排查后端处理逻辑，检查数据库查询、外部 API 调用是否存在阻塞",
            })
        elif rt.get("avg_ms", 0) > 3000:
            recommendations.append({
                "category": "response_time",
                "severity": "medium",
                "scenario": name,
                "finding": f"平均响应时间 {rt['avg_ms']:.0f}ms 偏高",
                "suggestion": "建议优化热点代码路径，考虑引入缓存机制",
            })

        if rt.get("p95_ms", 0) > 0 and rt.get("avg_ms", 0) > 0:
            ratio = rt["p95_ms"] / rt["avg_ms"]
            if ratio > 3:
                recommendations.append({
                    "category": "latency_distribution",
                    "severity": "medium",
                    "scenario": name,
                    "finding": f"P95/Avg 比值为 {ratio:.1f}，响应时间波动大",
                    "suggestion": "建议检查是否存在间歇性慢查询或 GC 停顿",
                })

        if err.get("error_rate", 0) > 0.05:
            recommendations.append({
                "category": "error_rate",
                "severity": "high",
                "scenario": name,
                "finding": f"错误率 {err['error_rate']*100:.1f}% 超过 5%",
                "suggestion": "建议检查连接池配置、限流策略和后端服务健康状况",
            })

        dist = err.get("error_distribution", {})
        if dist.get("HTTP 429 (Rate Limited)", 0) > 0:
            recommendations.append({
                "category": "rate_limit",
                "severity": "medium",
                "scenario": name,
                "finding": f"触发了 {dist['HTTP 429 (Rate Limited)']} 次限流",
                "suggestion": "建议与服务端确认限流配置，或调整压测参数避免超出限流阈值",
            })

        if dist.get("Timeout", 0) > 0:
            timeout_rate = dist["Timeout"] / max(tp.get("total_requests", 1), 1)
            if timeout_rate > 0.01:
                recommendations.append({
                    "category": "timeout",
                    "severity": "high",
                    "scenario": name,
                    "finding": f"超时请求占比 {timeout_rate*100:.1f}%",
                    "suggestion": "建议检查后端是否存在资源竞争或死锁，考虑增加超时配置或优化处理逻辑",
                })

    if not recommendations:
        recommendations.append({
            "category": "general",
            "severity": "low",
            "scenario": "all",
            "finding": "各项指标表现正常",
            "suggestion": "可考虑增大并发用户数进一步探索系统上限",
        })

    return recommendations


# ──────────────────── 报告生成（委托给 load_report_writer） ────────────────────

from load_report_writer import generate_markdown_report, generate_json_report


# ──────────────────── 主流程 ────────────────────


def analyze_all(
    results_dir: str,
    test_plan_path: Optional[str] = None,
) -> tuple:
    """分析所有场景结果"""

    # 加载执行摘要
    summary_path = os.path.join(results_dir, "execution_summary.json")
    scenarios_config = []
    if os.path.exists(summary_path):
        with open(summary_path, "r", encoding="utf-8") as f:
            summary = json.load(f)
        scenarios_config = summary.get("scenarios", [])
    else:
        # 扫描 CSV 文件推断场景
        for f in os.listdir(results_dir):
            if f.endswith("_stats.csv"):
                name = f.replace("_stats.csv", "")
                scenarios_config.append({"name": name, "config": {}})

    # 加载测试方案中的准出标准
    exit_criteria = {}
    if test_plan_path and os.path.exists(test_plan_path):
        with open(test_plan_path, "r", encoding="utf-8") as f:
            plan = json.load(f)
        load_test = plan.get("test_plan", {}).get("strategy", {}).get("load_test", {})
        if not load_test:
            load_test = plan.get("strategy", {}).get("load_test", {})
        exit_criteria = load_test.get("exit_criteria", {})

    scenario_analyses = []
    all_history = []

    for sc in scenarios_config:
        name = sc.get("name", "")
        config = sc.get("config", {})
        metrics = extract_scenario_metrics(results_dir, name)

        aggregated = metrics["aggregated"]
        history = metrics["history"]
        failures = metrics["failures"]

        throughput = analyze_throughput(aggregated, history)
        response_time = analyze_response_time(aggregated)
        errors = analyze_errors(failures, aggregated)

        scenario_analyses.append({
            "scenario_name": name,
            "config": config,
            "throughput": throughput,
            "response_time": response_time,
            "errors": errors,
        })

        all_history.extend(history)

    inflection = analyze_inflection_point(all_history)
    exit_check = check_exit_criteria(scenario_analyses, exit_criteria)
    recommendations = generate_recommendations(scenario_analyses)

    return scenario_analyses, inflection, exit_check, recommendations


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Locust 压测报告分析器")
    parser.add_argument("--results-dir", required=True, help="Locust 结果文件目录")
    parser.add_argument("--test-plan", default=None, help="测试方案 JSON 文件路径")
    parser.add_argument("--output-md", required=True, help="Markdown 报告输出路径")
    parser.add_argument("--output-json", required=True, help="JSON 报告输出路径")
    parser.add_argument("--project-name", default="压测", help="项目名称")
    return parser.parse_args()


def main():
    args = parse_args()

    if not os.path.exists(args.results_dir):
        print(f"[错误] 结果目录不存在: {args.results_dir}")
        sys.exit(1)

    scenario_analyses, inflection, exit_check, recommendations = analyze_all(
        args.results_dir,
        args.test_plan,
    )

    # 读取执行摘要获取总时长
    total_duration = 0
    summary_path = os.path.join(args.results_dir, "execution_summary.json")
    if os.path.exists(summary_path):
        with open(summary_path, "r", encoding="utf-8") as f:
            summary = json.load(f)
        total_duration = summary.get("total_duration_seconds", 0)

    metadata = {
        "project_name": args.project_name,
        "generated_at": datetime.now().strftime("%Y-%m-%d %H:%M:%S"),
        "total_duration": total_duration,
        "total_scenarios": len(scenario_analyses),
    }

    md_report = generate_markdown_report(
        scenario_analyses, inflection, exit_check, recommendations, metadata,
    )
    Path(args.output_md).parent.mkdir(parents=True, exist_ok=True)
    Path(args.output_md).write_text(md_report, encoding="utf-8")
    print(f"[产物] Markdown 报告: {args.output_md}")

    json_report = generate_json_report(
        scenario_analyses, inflection, exit_check, recommendations, metadata,
    )
    Path(args.output_json).parent.mkdir(parents=True, exist_ok=True)
    Path(args.output_json).write_text(
        json.dumps(json_report, ensure_ascii=False, indent=2),
        encoding="utf-8",
    )
    print(f"[产物] JSON 报告: {args.output_json}")

    if exit_check.get("total"):
        print(f"\n[准出标准] {exit_check['passed']}/{exit_check['total']} 项达标")
        for d in exit_check["details"]:
            icon = "✅" if d["passed"] else "❌"
            print(f"  {icon} {d['label']}: {d['operator']} {d['threshold']} → 实际 {d['actual']}")


if __name__ == "__main__":
    main()
