"""测试报告生成器：读取 Excel 结果 → 多维度分析 → 输出 Markdown 报告"""

import json
import statistics
import argparse
from datetime import datetime
from pathlib import Path
from collections import Counter, defaultdict
from openpyxl import load_workbook

class ExcelReader:
    """读取测试结果Excel文件，自动适配不同Sheet命名"""

    DETAIL_NAMES = ["测试结果明细", "测试结果"]
    PERF_NAMES = ["性能数据汇总", "测试统计"]
    SCORE_NAMES = ["评分分布统计", "测试统计"]

    def __init__(self, excel_path: str):
        self.wb = load_workbook(excel_path, read_only=True)
        self.excel_path = excel_path
        self.sheets = self.wb.sheetnames

    def _find_sheet(self, candidates: list[str]):
        for name in candidates:
            if name in self.sheets:
                return self.wb[name]
        return None

    def read_detail_sheet(self) -> list[dict]:
        ws = self._find_sheet(self.DETAIL_NAMES)
        if ws is None:
            ws = self.wb[self.sheets[0]]
        rows = list(ws.iter_rows(min_row=1, values_only=True))
        if len(rows) < 2:
            return []

        headers = [str(h) for h in rows[0]]
        results = []
        for row in rows[1:]:
            record = dict(zip(headers, row))
            results.append(record)
        return results

    def _read_kv_sheet(self, candidates: list[str]) -> dict:
        ws = self._find_sheet(candidates)
        if ws is None:
            return {}
        metrics = {}
        for row in ws.iter_rows(min_row=2, values_only=True):
            if row[0] and row[1] is not None:
                metrics[str(row[0])] = row[1]
        return metrics

    def read_performance_sheet(self) -> dict:
        return self._read_kv_sheet(self.PERF_NAMES)

    def read_score_sheet(self) -> dict:
        return self._read_kv_sheet(self.SCORE_NAMES)

    def close(self):
        self.wb.close()


class TestAnalyzer:
    """测试结果分析器"""

    def __init__(self, detail_data: list[dict], perf_data: dict, score_data: dict):
        self.detail_data = detail_data
        self.perf_data = perf_data
        self.score_data = score_data

    @staticmethod
    def _safe_float(val, default=0.0) -> float:
        try:
            return float(val) if val else default
        except (ValueError, TypeError):
            return default

    def analyze_overview(self) -> dict:
        col = self._col
        total = len(self.detail_data)
        passed = len([r for r in self.detail_data
                      if col(r, "通过", "是否通过") in ("PASS", "通过")])
        failed = total - passed

        scores = [self._safe_float(col(r, "综合得分", "加权总分"))
                  for r in self.detail_data if col(r, "综合得分", "加权总分")]
        latencies = [self._safe_float(col(r, "延迟(ms)", "E2E延迟(ms)"))
                     for r in self.detail_data if col(r, "延迟(ms)", "E2E延迟(ms)")]

        return {
            "total": total,
            "passed": passed,
            "failed": failed,
            "pass_rate": round(passed / total * 100, 2) if total > 0 else 0,
            "avg_score": round(statistics.mean(scores), 2) if scores else 0,
            "avg_latency": round(statistics.mean(latencies), 2) if latencies else 0,
        }

    @staticmethod
    def _col(record: dict, *candidates, default=""):
        """按候选列名顺序查找字段值，兼容不同 Excel 列名约定"""
        for key in candidates:
            val = record.get(key)
            if val is not None:
                return val
        return default

    def analyze_failures(self) -> list[dict]:
        """分析所有失败用例，返回结构化 bug 信息列表"""
        col = self._col
        failures = [r for r in self.detail_data
                    if col(r, "通过", "是否通过") not in ("PASS", "通过")]
        categorized = []

        for f in failures:
            status = int(col(f, "状态码", default=200))
            response = str(col(f, "API Message", "响应文本", default=""))
            score = self._safe_float(col(f, "综合得分", "加权总分"))

            fail_types = []
            if not response or response in ("None", ""):
                fail_types.append("空响应")
            if status != 200:
                fail_types.append("接口错误")
            if score < 3:
                fail_types.append("严重偏差")
            elif score < 4:
                fail_types.append("质量不达标")
            if not fail_types:
                fail_types.append("综合评分不达标")

            severity = "P0" if score < 2 or status != 200 else ("P1" if score < 3 else "P2")

            d1_reason = str(col(f, "D1理由", default=""))
            d2_reason = str(col(f, "D2理由", default=""))
            d3_reason = str(col(f, "D3理由", default=""))
            judge_reason = str(col(f, "裁判评价", default=""))
            if not judge_reason and d1_reason:
                judge_reason = f"意图: {d1_reason}; 币种: {d2_reason}; 响应: {d3_reason}"

            categorized.append({
                "query_id": col(f, "Query ID"),
                "case_id": col(f, "Case ID"),
                "test_category": col(f, "分类", "Query类型", default="未分类"),
                "query_text": str(col(f, "Query", "Query文本")),
                "expected_intent": str(col(f, "预期Intent", default="")),
                "expected_coins": str(col(f, "预期Coins", default="")),
                "actual_intent": str(col(f, "实际Intent", default="")),
                "actual_coins": str(col(f, "实际Coins", default="")),
                "api_message": response,
                "fail_types": fail_types,
                "severity": severity,
                "score": score,
                "latency_ms": self._safe_float(col(f, "延迟(ms)", "E2E延迟(ms)")),
                "status_code": status,
                "judge_reason": judge_reason,
                "d1_score": self._safe_float(col(f, "D1:意图(40%)", "准确性")),
                "d2_score": self._safe_float(col(f, "D2:币种(40%)", "完整性")),
                "d3_score": self._safe_float(col(f, "D3:响应(20%)", "相关性")),
            })

        categorized.sort(key=lambda x: {"P0": 0, "P1": 1, "P2": 2}.get(x["severity"], 3))
        return categorized

    def analyze_failure_distribution(self, failures: list[dict]) -> dict:
        category_counts = Counter()
        severity_counts = Counter()
        for f in failures:
            for cat in f.get("fail_types", f.get("categories", [])):
                category_counts[cat] += 1
            severity_counts[f["severity"]] += 1

        return {
            "by_category": dict(category_counts.most_common()),
            "by_severity": dict(severity_counts),
        }

    @staticmethod
    def _calc_percentiles(sorted_vals: list) -> dict:
        n = len(sorted_vals)
        if n == 0:
            return {}
        return {
            "P50": round(sorted_vals[n // 2], 2),
            "P90": round(sorted_vals[int(n * 0.9)], 2),
            "P95": round(sorted_vals[int(n * 0.95)], 2),
            "P99": round(sorted_vals[min(int(n * 0.99), n - 1)], 2),
        }

    def _extract_col_values(self, *col_names) -> list[float]:
        col, sf = self._col, self._safe_float
        return [sf(col(r, *col_names)) for r in self.detail_data if sf(col(r, *col_names)) > 0]

    def analyze_performance(self) -> dict:
        sf = self._safe_float
        latencies = self._extract_col_values("延迟(ms)", "E2E延迟(ms)")
        if not latencies:
            return {"error": "无延迟数据"}

        ttfbs = self._extract_col_values("TTFT(ms)")
        itls = self._extract_col_values("ITL(ms)")
        tps_list = self._extract_col_values("Tokens/s")
        in_tokens = self._extract_col_values("输入Tokens")
        out_tokens = self._extract_col_values("输出Tokens")
        total_tokens = self._extract_col_values("总Tokens")

        sorted_lat = sorted(latencies)
        n = len(sorted_lat)

        thresholds = [(100, "0-100ms"), (500, "100-500ms"), (1000, "500-1000ms"),
                      (3000, "1-3s"), (10000, "3-10s")]
        buckets = {label: 0 for _, label in thresholds}
        buckets[">10s"] = 0
        for lat in latencies:
            placed = False
            for limit, label in thresholds:
                if lat <= limit:
                    buckets[label] += 1
                    placed = True
                    break
            if not placed:
                buckets[">10s"] += 1

        col = self._col
        mean_lat = statistics.mean(latencies)
        outliers = [r for r in self.detail_data
                    if sf(col(r, "延迟(ms)", "E2E延迟(ms)")) > mean_lat * 3]

        first_half = latencies[:n // 2]
        second_half = latencies[n // 2:]
        degradation = None
        if first_half and second_half:
            first_avg = statistics.mean(first_half)
            second_avg = statistics.mean(second_half)
            if first_avg > 0:
                degradation = round((second_avg - first_avg) / first_avg * 100, 2)

        result = {
            "e2e": {
                "mean": round(mean_lat, 2),
                "percentiles": self._calc_percentiles(sorted_lat),
                "max": round(max(latencies), 2),
                "min": round(min(latencies), 2),
            },
            "distribution": {k: f"{round(v / n * 100, 1)}%" for k, v in buckets.items()},
            "outlier_count": len(outliers),
            "degradation_pct": degradation,
        }

        for key, vals in [("ttft", ttfbs), ("itl", itls)]:
            if vals:
                sv = sorted(vals)
                result[key] = {
                    "mean": round(statistics.mean(vals), 2),
                    "percentiles": self._calc_percentiles(sv),
                    "max": round(max(vals), 2), "min": round(min(vals), 2),
                }

        if tps_list:
            result["tokens_per_second"] = {
                "mean": round(statistics.mean(tps_list), 2),
                "max": round(max(tps_list), 2),
                "min": round(min(tps_list), 2),
            }

        if total_tokens:
            result["token_usage"] = {
                "total_input": int(sum(in_tokens)),
                "total_output": int(sum(out_tokens)),
                "total": int(sum(total_tokens)),
                "avg_input": round(statistics.mean(in_tokens), 1) if in_tokens else 0,
                "avg_output": round(statistics.mean(out_tokens), 1) if out_tokens else 0,
                "avg_total": round(statistics.mean(total_tokens), 1),
            }

        return result

    def analyze_by_query_type(self) -> dict:
        col = self._col
        type_stats = defaultdict(lambda: {"total": 0, "passed": 0, "scores": []})
        for r in self.detail_data:
            qtype = col(r, "分类", "Query类型", default="unknown")
            type_stats[qtype]["total"] += 1
            if col(r, "通过", "是否通过") in ("PASS", "通过"):
                type_stats[qtype]["passed"] += 1
            score = self._safe_float(col(r, "综合得分", "加权总分"))
            if score > 0:
                type_stats[qtype]["scores"].append(score)

        result = {}
        for qtype, stats in type_stats.items():
            result[qtype] = {
                "total": stats["total"],
                "passed": stats["passed"],
                "pass_rate": round(stats["passed"] / stats["total"] * 100, 2) if stats["total"] else 0,
                "avg_score": round(statistics.mean(stats["scores"]), 2) if stats["scores"] else 0,
            }
        return result


class ReportGenerator:
    """Markdown测试报告生成器"""

    PHASE_LABELS = {
        "init": "初始化", "requirement_analysis": "需求解读",
        "test_planning": "测试规划", "query_generation": "Query生成",
        "judge_building": "裁判模型构建", "batch_execution": "批量执行",
        "report_analysis": "报告分析", "lark_publish": "飞书发布",
    }

    def __init__(self, analyzer: TestAnalyzer, excel_path: str):
        self.analyzer = analyzer
        self.excel_path = excel_path
        self.timing_data = self._load_timing()

    def _load_timing(self) -> dict | None:
        timing_path = Path(self.excel_path).parent / "09_timing.json"
        if timing_path.exists():
            return json.loads(timing_path.read_text(encoding="utf-8"))
        return None

    def generate(self) -> str:
        overview = self.analyzer.analyze_overview()
        failures = self.analyzer.analyze_failures()
        failure_dist = self.analyzer.analyze_failure_distribution(failures)
        performance = self.analyzer.analyze_performance()
        type_stats = self.analyzer.analyze_by_query_type()

        sections = [
            self._section_overview(overview),
            self._section_quality(overview, failure_dist),
            self._section_issues(failures),
            self._section_performance(performance),
            self._section_type_analysis(type_stats),
            self._section_timing(),
            self._section_suggestions(failures, performance, overview),
            self._section_conclusion(overview, failures),
        ]
        return "\n\n".join(s for s in sections if s)

    def _section_overview(self, overview: dict) -> str:
        ts = datetime.now().strftime("%Y-%m-%d %H:%M:%S")
        return f"""# AI Agent 测试报告

> 生成时间：{ts}  |  数据来源：{self.excel_path}

## 1. 测试概况

| 指标 | 值 |
|------|-----|
| 总用例数 | {overview['total']} |
| 通过数 | {overview['passed']} |
| 失败数 | {overview['failed']} |
| 通过率 | {overview['pass_rate']}% |
| 平均评分 | {overview['avg_score']}/10 |
| 平均延迟 | {overview['avg_latency']}ms |"""

    def _section_quality(self, overview: dict, failure_dist: dict) -> str:
        lines = ["""## 2. 质量评估

### 2.1 评分总览"""]

        score_data = self.analyzer.score_data
        if score_data:
            lines.append(f"""
| 维度 | 平均分 |
|------|--------|
| 准确性 | {score_data.get('准确性平均分', 'N/A')} |
| 完整性 | {score_data.get('完整性平均分', 'N/A')} |
| 相关性 | {score_data.get('相关性平均分', 'N/A')} |
| 可用性 | {score_data.get('可用性平均分', 'N/A')} |
| 安全性 | {score_data.get('安全性平均分', 'N/A')} |""")

        lines.append("\n### 2.2 失败类型分布\n")
        if failure_dist["by_category"]:
            lines.append("| 失败类型 | 数量 |")
            lines.append("|---------|------|")
            for cat, count in failure_dist["by_category"].items():
                lines.append(f"| {cat} | {count} |")
        else:
            lines.append("无失败用例")

        return "\n".join(lines)

    def _section_issues(self, failures: list[dict]) -> str:
        if not failures:
            return "## 3. Bug 清单\n\n本次测试未发现 Bug。"

        lines = ["## 3. Bug 清单"]
        p0 = [f for f in failures if f["severity"] == "P0"]
        p1 = [f for f in failures if f["severity"] == "P1"]
        p2 = [f for f in failures if f["severity"] == "P2"]

        lines.append(f"\n**Bug 统计**: 共 {len(failures)} 个 "
                     f"(P0: {len(p0)} | P1: {len(p1)} | P2: {len(p2)})\n")

        lines.append("### Bug 汇总表\n")
        lines.append("| Bug ID | 严重程度 | 分类 | Query 示例 | 核心问题 | 综合得分 |")
        lines.append("|--------|---------|------|-----------|---------|---------|")
        for idx, f in enumerate(failures, 1):
            raw_query = f["query_text"].strip() if f["query_text"].strip() else "(空字符串)"
            query_short = raw_query[:30] + ("..." if len(raw_query) > 30 else "")
            reason_short = f["judge_reason"].split(";")[0][:40] if f["judge_reason"] else ""
            lines.append(
                f"| BUG-{idx:03d} | {f['severity']} | {f['test_category']} "
                f"| {query_short} | {reason_short} | {f['score']}/5 |"
            )

        lines.append("\n---\n")
        lines.append("### Bug 详情\n")
        lines.append("> 以下每个 Bug 卡片包含完整的复现信息，可直接用于提交缺陷跟踪系统。\n")

        for idx, f in enumerate(failures, 1):
            display_query = f['query_text'].strip() if f['query_text'].strip() else "(空字符串)"
            title_query = display_query[:50]
            lines.append(f"#### BUG-{idx:03d} [{f['severity']}] {f['test_category']} - {title_query}\n")

            lines.append(f"| 属性 | 内容 |")
            lines.append(f"|------|------|")
            lines.append(f"| **Bug ID** | BUG-{idx:03d} |")
            lines.append(f"| **严重程度** | {f['severity']} |")
            lines.append(f"| **测试用例** | {f['query_id']} / {f['case_id']} |")
            lines.append(f"| **所属分类** | {f['test_category']} |")
            lines.append(f"| **状态码** | {f['status_code']} |")
            lines.append(f"| **响应延迟** | {f['latency_ms']}ms |")
            lines.append(f"| **综合得分** | {f['score']}/5.0 |")

            if f['query_text'].strip():
                lines.append(f"\n**复现步骤**:\n")
                lines.append(f"1. 调用搜索接口，传入 query: `{f['query_text']}`")
                lines.append(f"2. 观察返回的 intent 和 coins 字段\n")
            else:
                raw_repr = repr(f['query_text'])
                lines.append(f"\n**复现步骤**:\n")
                lines.append(f"1. 调用搜索接口，传入空/特殊 query（原始值: {raw_repr}）")
                lines.append(f"2. 观察返回的状态码和响应格式\n")

            lines.append(f"**预期结果**:\n")
            exp_parts = []
            if f["expected_intent"]:
                exp_parts.append(f"intent = `{f['expected_intent']}`")
            if f["expected_coins"]:
                exp_parts.append(f"coins = `{f['expected_coins']}`")
            lines.append(f"- {' , '.join(exp_parts) if exp_parts else '无明确预期'}\n")

            lines.append(f"**实际结果**:\n")
            act_parts = []
            if f["actual_intent"]:
                act_parts.append(f"intent = `{f['actual_intent']}`")
            if f["actual_coins"]:
                act_parts.append(f"coins = `{f['actual_coins']}`")
            lines.append(f"- {' , '.join(act_parts) if act_parts else '无返回'}")
            if f["api_message"]:
                lines.append(f"- API 响应: `{f['api_message']}`\n")

            lines.append(f"**裁判评价**:\n")
            lines.append(f"- {f['judge_reason']}\n")

            lines.append(f"**评分明细**: 意图={f['d1_score']}/5 | "
                         f"币种={f['d2_score']}/5 | 响应={f['d3_score']}/5\n")
            lines.append("---\n")

        return "\n".join(lines)

    def _section_performance(self, performance: dict) -> str:
        if "error" in performance:
            return "## 4. 性能分析\n\n无性能数据"

        lines = ["## 4. 性能分析"]

        e2e = performance["e2e"]
        lines.append("\n### 4.1 E2E 端到端延迟\n")
        lines.append("| 指标 | 值(ms) |")
        lines.append("|------|--------|")
        lines.append(f"| 平均值 | {e2e['mean']} |")
        for pct, val in e2e["percentiles"].items():
            lines.append(f"| {pct} | {val} |")
        lines.append(f"| 最大值 | {e2e['max']} |")
        lines.append(f"| 最小值 | {e2e['min']} |")

        for key, title, unit in [("ttft", "4.2 TTFT 首Token时间", "ms"),
                                   ("itl", "4.3 ITL Token间延迟", "ms")]:
            data = performance.get(key)
            if not data:
                continue
            lines.append(f"\n### {title}\n")
            lines.append(f"| 指标 | 值({unit}) |")
            lines.append("|------|--------|")
            lines.append(f"| 平均值 | {data['mean']} |")
            for pct, val in data["percentiles"].items():
                lines.append(f"| {pct} | {val} |")
            lines.append(f"| 最大值 | {data['max']} |")
            lines.append(f"| 最小值 | {data['min']} |")
            if key == "ttft" and e2e["mean"] > 0:
                lines.append(f"\n> TTFT 占 E2E 比例：{round(data['mean'] / e2e['mean'] * 100, 1)}%")

        tps = performance.get("tokens_per_second")
        tu = performance.get("token_usage")
        if tps or tu:
            lines.append("\n### 4.4 Token 统计\n")
            lines.append("| 指标 | 值 |")
            lines.append("|------|-----|")
            if tps:
                lines.append(f"| 生成速率（均/最大/最小） | {tps['mean']} / {tps['max']} / {tps['min']} Tokens/s |")
            if tu:
                lines.append(f"| 总消耗 (输入/输出/合计) | {tu['total_input']} / {tu['total_output']} / {tu['total']} |")
                lines.append(f"| 单请求均值 (输入/输出) | {tu['avg_input']} / {tu['avg_output']} |")

        lines.append("\n### 4.5 延迟分布\n")
        lines.append("| 区间 | 占比 |")
        lines.append("|------|------|")
        for bucket, pct in performance["distribution"].items():
            lines.append(f"| {bucket} | {pct} |")

        if performance["outlier_count"] > 0:
            lines.append(f"\n> 异常延迟请求数：{performance['outlier_count']}（超过均值3倍）")

        if performance["degradation_pct"] is not None:
            deg = performance["degradation_pct"]
            if abs(deg) > 10:
                trend = "上升" if deg > 0 else "下降"
                lines.append(f"\n> 性能趋势：后半程延迟相比前半程{trend} {abs(deg)}%")

        return "\n".join(lines)

    def _section_type_analysis(self, type_stats: dict) -> str:
        lines = ["""## 5. Query类型分析

| Query类型 | 总数 | 通过数 | 通过率 | 平均评分 |
|----------|------|--------|--------|---------|"""]

        for qtype, stats in type_stats.items():
            lines.append(
                f"| {qtype} | {stats['total']} | {stats['passed']} | {stats['pass_rate']}% | {stats['avg_score']} |"
            )

        return "\n".join(lines)

    def _section_suggestions(self, failures: list[dict], performance: dict, overview: dict) -> str:
        urgent = []
        important = []
        enhancement = []

        p0_failures = [f for f in failures if f["severity"] == "P0"]
        if p0_failures:
            cats = Counter()
            for f in p0_failures:
                cats[f.get("test_category", "未知")] += 1
            for cat, count in cats.most_common():
                urgent.append(f"修复「{cat}」类 Bug（{count} 个 P0 用例）")

        p1_failures = [f for f in failures if f["severity"] == "P1"]
        if p1_failures:
            cats = Counter()
            for f in p1_failures:
                cats[f.get("test_category", "未知")] += 1
            for cat, count in cats.most_common():
                important.append(f"优化「{cat}」类问题（{count} 个 P1 用例）")

        e2e_p95 = performance.get("e2e", {}).get("percentiles", {}).get("P95", 0)
        if e2e_p95 > 3000:
            important.append(f"优化响应速度，E2E P95延迟为{e2e_p95}ms")
        ttft_info = performance.get("ttft")
        if ttft_info and ttft_info.get("mean", 0) > 2000:
            important.append(f"优化首Token时间（TTFT），平均{ttft_info['mean']}ms，用户感知卡顿")
        tps_info = performance.get("tokens_per_second")
        if tps_info and tps_info.get("mean", 999) < 10:
            enhancement.append(f"Token生成速率偏低（{tps_info['mean']} Tokens/s），建议优化推理性能")

        if overview.get("pass_rate", 100) < 90:
            enhancement.append("提升整体质量，目标通过率 >= 90%")

        if performance.get("degradation_pct") and performance["degradation_pct"] > 20:
            enhancement.append("排查性能退化问题，后半程延迟显著上升")

        lines = ["## 7. 改进建议"]
        categories = [("紧急修复（建议本迭代内完成）", urgent),
                      ("重要优化（建议下个迭代完成）", important),
                      ("体验提升（建议后续规划）", enhancement)]
        has_any = False
        for title, items in categories:
            if items:
                has_any = True
                lines.append(f"\n### {title}")
                for i, s in enumerate(items, 1):
                    lines.append(f"{i}. {s}")
        if not has_any:
            lines.append("\n所有指标表现良好，暂无改进建议。")

        return "\n".join(lines)

    @staticmethod
    def _dur_str(seconds) -> str:
        if not seconds:
            return "-"
        s = float(seconds)
        if s < 60:
            return f"{s:.0f}s"
        m, sec = int(s // 60), int(s % 60)
        return f"{m}m{sec}s" if m < 60 else f"{m // 60}h{m % 60}m{sec}s"

    def _section_timing(self) -> str | None:
        td = self.timing_data
        if not td:
            return None

        lines = ["## 6. 测试执行耗时\n"]
        total = td.get("total_duration_seconds")
        if total:
            lines.append(f"**总耗时**: {self._dur_str(total)}\n")

        phases = td.get("phases", {})
        if phases:
            lines.append("| 阶段 | 耗时 |")
            lines.append("|------|------|")
            for key, info in phases.items():
                label = self.PHASE_LABELS.get(key, info.get("label", key))
                dur = info.get("duration_seconds")
                lines.append(f"| {label} | {self._dur_str(dur)} |")

        return "\n".join(lines)

    def _section_conclusion(self, overview: dict, failures: list[dict]) -> str:
        pass_rate = overview.get("pass_rate", 0)
        severe_count = len([f for f in failures if f["severity"] == "P0"])
        high_count = len([f for f in failures if f["severity"] == "P1"])

        if severe_count > 0:
            verdict = "不建议上线"
            reason = f"存在{severe_count}个严重问题，需修复后重新测试"
        elif pass_rate < 80:
            verdict = "不建议上线"
            reason = f"通过率仅{pass_rate}%，低于80%的上线标准"
        elif high_count > 5 or pass_rate < 90:
            verdict = "有条件上线"
            reason = f"存在{high_count}个重要问题，建议修复高优先级问题后上线"
        else:
            verdict = "建议上线"
            reason = f"通过率{pass_rate}%，质量达标"

        return f"""## 8. 结论

**上线建议：{verdict}**

{reason}

---
*报告由 AI Test Workflow 自动生成*"""


def main():
    parser = argparse.ArgumentParser(description="测试报告生成器")
    parser.add_argument("excel_path", help="Excel测试结果文件路径")
    parser.add_argument("--output", "-o", help="报告输出路径（默认: test_output/report_xxx.md）")
    args = parser.parse_args()

    reader = ExcelReader(args.excel_path)
    detail_data = reader.read_detail_sheet()
    perf_data = reader.read_performance_sheet()
    score_data = reader.read_score_sheet()
    reader.close()

    if not detail_data:
        print("Excel文件中无测试数据")
        return

    analyzer = TestAnalyzer(detail_data, perf_data, score_data)
    generator = ReportGenerator(analyzer, args.excel_path)
    report = generator.generate()

    output_path = args.output
    if not output_path:
        excel_dir = Path(args.excel_path).parent
        output_path = str(excel_dir / "08_test_report.md")

    Path(output_path).write_text(report, encoding="utf-8")
    print(f"测试报告已生成: {output_path}")
    print(f"报告长度: {len(report)} 字符")


if __name__ == "__main__":
    main()
