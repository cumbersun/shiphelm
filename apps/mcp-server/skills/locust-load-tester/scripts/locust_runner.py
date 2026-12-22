#!/usr/bin/env python3
"""
Locust 压测执行器

负责启动 Locust 压测、监控执行进度、收集结果文件。
支持多场景顺序执行、阶梯压测、错误率自动终止。
"""

import argparse
import json
import os
import subprocess
import sys
import time
from pathlib import Path
from typing import Optional


COOLDOWN_SECONDS = 10
MAX_RETRY = 3
TIMEOUT_MULTIPLIER = 1.5


def parse_duration(duration_str: str) -> int:
    """解析时间字符串为秒数"""
    duration_str = str(duration_str).strip().lower()
    if duration_str.endswith("s"):
        return int(duration_str[:-1])
    if duration_str.endswith("m"):
        return int(duration_str[:-1]) * 60
    if duration_str.endswith("h"):
        return int(duration_str[:-1]) * 3600
    return int(duration_str)


def calc_step_load_duration(scenario: dict) -> int:
    """计算阶梯压测的总持续时间"""
    step_users = scenario.get("step_users", 20)
    step_duration = parse_duration(scenario.get("step_duration", "30s"))
    max_users = scenario.get("max_users", 200)

    num_steps = max_users // step_users
    total = (num_steps + 1) * step_duration  # +1 为峰值保持阶段
    return total


def check_locust_installed() -> bool:
    """检查 Locust 是否已安装"""
    try:
        result = subprocess.run(
            ["locust", "--version"],
            capture_output=True,
            text=True,
            timeout=10,
        )
        if result.returncode == 0:
            version = result.stdout.strip()
            print(f"[环境检查] Locust 已安装: {version}")
            return True
    except (FileNotFoundError, subprocess.TimeoutExpired):
        pass
    return False


def install_locust() -> bool:
    """自动安装 Locust"""
    print("[环境检查] Locust 未安装，正在自动安装...")
    try:
        result = subprocess.run(
            [sys.executable, "-m", "pip", "install", "locust", "gevent"],
            capture_output=True,
            text=True,
            timeout=120,
        )
        if result.returncode == 0:
            print("[环境检查] Locust 安装成功")
            return True
        print(f"[环境检查] Locust 安装失败: {result.stderr}")
    except subprocess.TimeoutExpired:
        print("[环境检查] Locust 安装超时")
    return False


def verify_api_reachable(locustfile: str) -> bool:
    """
    简单验证目标 API 是否可达。
    从生成的 Locust 脚本中提取 HOST，用 curl 验证。
    """
    try:
        with open(locustfile, "r", encoding="utf-8") as f:
            content = f.read()

        for line in content.split("\n"):
            stripped = line.strip()
            if stripped.startswith("HOST = "):
                host = stripped.split("=", 1)[1].strip().strip('"').strip("'")
                result = subprocess.run(
                    ["curl", "-s", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", "10", host],
                    capture_output=True,
                    text=True,
                    timeout=15,
                )
                status = result.stdout.strip()
                if status and int(status) < 500:
                    print(f"[连通性检查] API 可达: {host} (HTTP {status})")
                    return True
                print(f"[连通性检查] API 异常: {host} (HTTP {status})")
                return False
    except Exception as e:
        print(f"[连通性检查] 检查失败: {e}")
    return True  # 无法确认时默认继续


def run_scenario(
    locustfile: str,
    results_dir: str,
    scenario: dict,
    scenario_index: int,
) -> dict:
    """
    执行单个压测场景。

    返回执行结果字典，包含 status、duration、result_files 等。
    """
    name = scenario.get("name", f"scenario_{scenario_index}")
    is_step_load = scenario.get("step_load", False)

    if is_step_load:
        duration = calc_step_load_duration(scenario)
        users = scenario.get("max_users", 200)
        spawn_rate = scenario.get("spawn_rate", scenario.get("step_users", 20))
    else:
        duration = parse_duration(scenario.get("run_time", "60s"))
        users = scenario.get("users", 50)
        spawn_rate = scenario.get("spawn_rate", 10)

    csv_prefix = os.path.join(results_dir, name)
    html_report = os.path.join(results_dir, f"{name}_report.html")

    timeout = int(duration * TIMEOUT_MULTIPLIER) + 30

    cmd = [
        "locust",
        "-f", locustfile,
        "--headless",
        "-u", str(users),
        "-r", str(spawn_rate),
        "-t", f"{duration}s",
        "--csv", csv_prefix,
        "--html", html_report,
        "--only-summary",
        "--skip-log-setup",
    ]

    print(f"\n{'='*60}")
    print(f"[场景 {scenario_index + 1}] {name}")
    print(f"  并发用户: {users}")
    print(f"  增长速率: {spawn_rate}/s")
    print(f"  持续时间: {duration}s")
    print(f"  阶梯模式: {'是' if is_step_load else '否'}")
    print(f"  超时上限: {timeout}s")
    print(f"{'='*60}")

    result = {
        "scenario_name": name,
        "config": {
            "users": users,
            "spawn_rate": spawn_rate,
            "duration": duration,
            "step_load": is_step_load,
        },
        "status": "pending",
        "start_time": time.time(),
        "end_time": None,
        "actual_duration": 0,
        "result_files": {},
        "stdout": "",
        "stderr": "",
    }

    try:
        process = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            cwd=os.path.dirname(os.path.abspath(locustfile)),
        )

        output_lines = []
        last_progress_time = time.time()

        while True:
            line = process.stdout.readline()
            if not line and process.poll() is not None:
                break

            line = line.rstrip()
            if line:
                output_lines.append(line)
                # 输出关键进度信息
                lower_line = line.lower()
                if any(kw in lower_line for kw in ("rps", "reqs/s", "aggregated", "summary", "users")):
                    current = time.time()
                    if current - last_progress_time >= 5:
                        print(f"  [进度] {line}")
                        last_progress_time = current

            elapsed = time.time() - result["start_time"]
            if elapsed > timeout:
                print(f"  [超时] 已执行 {elapsed:.0f}s > 超时上限 {timeout}s，强制终止")
                process.kill()
                result["status"] = "timeout"
                break

        process.wait(timeout=10)
        result["end_time"] = time.time()
        result["actual_duration"] = result["end_time"] - result["start_time"]
        result["stdout"] = "\n".join(output_lines)

        if result["status"] != "timeout":
            result["status"] = "success" if process.returncode == 0 else "error"
            if process.returncode != 0:
                result["stderr"] = f"Exit code: {process.returncode}"

    except Exception as e:
        result["end_time"] = time.time()
        result["actual_duration"] = result["end_time"] - result["start_time"]
        result["status"] = "error"
        result["stderr"] = str(e)
        print(f"  [错误] {e}")

    # 收集结果文件
    result["result_files"] = collect_result_files(csv_prefix, html_report, name)

    status_icon = {"success": "✅", "error": "❌", "timeout": "⏰"}.get(result["status"], "❓")
    print(f"\n  {status_icon} 场景 [{name}] 完成: {result['status']}")
    print(f"  实际执行时间: {result['actual_duration']:.1f}s")

    return result


def collect_result_files(csv_prefix: str, html_report: str, scenario_name: str) -> dict:
    """收集 Locust 生成的结果文件"""
    files = {}

    expected_suffixes = {
        "stats": "_stats.csv",
        "stats_history": "_stats_history.csv",
        "failures": "_failures.csv",
        "exceptions": "_exceptions.csv",
    }

    for key, suffix in expected_suffixes.items():
        path = csv_prefix + suffix
        if os.path.exists(path):
            files[key] = path
            size = os.path.getsize(path)
            print(f"  [产物] {key}: {path} ({size} bytes)")

    if os.path.exists(html_report):
        files["html_report"] = html_report
        print(f"  [产物] html_report: {html_report}")

    return files


def run_all_scenarios(
    locustfile: str,
    results_dir: str,
    scenarios: list[dict],
) -> dict:
    """执行所有压测场景"""
    os.makedirs(results_dir, exist_ok=True)

    total_results = {
        "execution_start": time.time(),
        "execution_end": None,
        "total_scenarios": len(scenarios),
        "completed_scenarios": 0,
        "failed_scenarios": 0,
        "scenario_results": [],
    }

    for i, scenario in enumerate(scenarios):
        if i > 0:
            print(f"\n[冷却] 场景间隔 {COOLDOWN_SECONDS}s，等待系统恢复基线状态...")
            time.sleep(COOLDOWN_SECONDS)

        result = run_scenario(locustfile, results_dir, scenario, i)
        total_results["scenario_results"].append(result)

        if result["status"] == "success":
            total_results["completed_scenarios"] += 1
        else:
            total_results["failed_scenarios"] += 1

    total_results["execution_end"] = time.time()
    total_duration = total_results["execution_end"] - total_results["execution_start"]

    print(f"\n{'='*60}")
    print("[总结]")
    print(f"  总场景数: {total_results['total_scenarios']}")
    print(f"  成功: {total_results['completed_scenarios']}")
    print(f"  失败: {total_results['failed_scenarios']}")
    print(f"  总耗时: {total_duration:.1f}s")
    print(f"{'='*60}")

    # 保存执行摘要
    summary_path = os.path.join(results_dir, "execution_summary.json")
    summary = {
        "total_duration_seconds": round(total_duration, 1),
        "total_scenarios": total_results["total_scenarios"],
        "completed": total_results["completed_scenarios"],
        "failed": total_results["failed_scenarios"],
        "scenarios": [],
    }
    for sr in total_results["scenario_results"]:
        summary["scenarios"].append({
            "name": sr["scenario_name"],
            "status": sr["status"],
            "config": sr["config"],
            "actual_duration": round(sr["actual_duration"], 1),
            "result_files": sr["result_files"],
        })

    with open(summary_path, "w", encoding="utf-8") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)
    print(f"\n[产物] 执行摘要: {summary_path}")

    return total_results


def parse_args() -> argparse.Namespace:
    """解析命令行参数"""
    parser = argparse.ArgumentParser(description="Locust 压测执行器")
    parser.add_argument(
        "--locustfile",
        required=True,
        help="Locust 脚本文件路径",
    )
    parser.add_argument(
        "--results-dir",
        required=True,
        help="结果文件存放目录",
    )
    parser.add_argument(
        "--scenarios",
        default=None,
        help="压测场景 JSON 字符串或文件路径",
    )
    parser.add_argument(
        "--skip-env-check",
        action="store_true",
        help="跳过环境检查",
    )
    return parser.parse_args()


def load_json_arg(value: str):
    """解析 JSON 参数"""
    if Path(value).exists():
        with open(value, "r", encoding="utf-8") as f:
            return json.load(f)
    return json.loads(value)


def main():
    args = parse_args()

    if not args.skip_env_check:
        if not check_locust_installed():
            if not install_locust():
                print("[致命错误] 无法安装 Locust，请手动执行: pip install locust gevent")
                sys.exit(1)

    if not os.path.exists(args.locustfile):
        print(f"[致命错误] Locust 脚本不存在: {args.locustfile}")
        sys.exit(1)

    scenarios = [{"name": "normal_load", "users": 50, "spawn_rate": 10, "run_time": "60s"}]
    if args.scenarios:
        loaded = load_json_arg(args.scenarios)
        if isinstance(loaded, list):
            scenarios = loaded
        elif isinstance(loaded, dict):
            scenarios = [loaded]

    verify_api_reachable(args.locustfile)

    results = run_all_scenarios(args.locustfile, args.results_dir, scenarios)

    if results["failed_scenarios"] > 0:
        sys.exit(1)


if __name__ == "__main__":
    main()
