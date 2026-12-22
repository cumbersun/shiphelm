"""
发布辅助工具：Excel 自动检测、测试结果读取、Lark 通知发送
根据文档类型（测试方案 / 测试报告）生成不同的通知文案
"""
import json
import logging
from pathlib import Path
from typing import Optional

logger = logging.getLogger(__name__)


def auto_detect_excel(report_path: str) -> Optional[str]:
    """在报告同目录下自动查找 07_test_results.xlsx（或任意 .xlsx）"""
    report_dir = Path(report_path).parent
    excel_path = report_dir / "07_test_results.xlsx"
    if excel_path.exists():
        logger.info(f"自动检测到 Excel: {excel_path}")
        return str(excel_path)

    for xlsx in sorted(report_dir.glob("*.xlsx")):
        logger.info(f"自动检测到 Excel: {xlsx}")
        return str(xlsx)

    return None


def load_test_results(report_path: str) -> Optional[dict]:
    """从报告同目录的 09_timing.json 自动读取测试结果摘要"""
    timing_path = Path(report_path).parent / "09_timing.json"
    if not timing_path.exists():
        logger.info(f"未找到 09_timing.json: {timing_path}")
        return None
    try:
        with open(timing_path, "r", encoding="utf-8") as f:
            data = json.load(f)
        logger.info(f"已加载测试结果: {timing_path}")
        return data
    except Exception as e:
        logger.warning(f"读取 09_timing.json 失败: {e}")
        return None


def _format_duration(seconds: float) -> str:
    """将秒数格式化为可读时长"""
    if seconds < 60:
        return f"{int(seconds)}秒"
    minutes = int(seconds // 60)
    secs = int(seconds % 60)
    if minutes < 60:
        return f"{minutes}分{secs}秒" if secs else f"{minutes}分钟"
    hours = minutes // 60
    mins = minutes % 60
    return f"{hours}小时{mins}分" if mins else f"{hours}小时"


def _load_lark_notify_module():
    """动态加载 lark_notify 模块"""
    notify_script = (Path(__file__).resolve().parent.parent.parent
                     / "lark-notifier" / "scripts" / "lark_notify.py")
    if not notify_script.exists():
        logger.warning(f"找不到 lark_notify.py ({notify_script})，跳过通知")
        return None
    import importlib.util
    spec = importlib.util.spec_from_file_location("lark_notify", str(notify_script))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def _build_plan_notification(project_name: str, doc_url: Optional[str],
                             test_results: Optional[dict] = None) -> tuple:
    """构建测试方案的通知内容"""
    title = f"测试方案待审阅 - {project_name}"
    items = [f"已为项目「{project_name}」生成测试方案"]
    if doc_url:
        items.append(f"📋 测试方案文档: {doc_url}")
        items.append("请审阅后在 Cursor 中回复「通过」继续执行，或提出修改意见")
        items.append("⏳ 5 分钟内未回复将自动通过并继续执行")
    else:
        items.append("⚠️ 测试方案文档发布失败，请检查飞书配置")
    level = "action" if doc_url else "warning"
    return title, items, level


def _build_report_notification(project_name: str, doc_url: Optional[str],
                               excel_url: Optional[str],
                               test_results: Optional[dict] = None,
                               plan_url: str = "") -> tuple:
    """
    构建测试报告的通知内容，包含测试结果摘要。
    test_results 来自 09_timing.json 的 results 字段。
    """
    results = (test_results or {}).get("results", {})
    total_duration = (test_results or {}).get("total_duration_seconds", 0)

    total = results.get("total_cases", 0)
    passed = results.get("passed", 0)
    failed = results.get("failed", 0)
    pass_rate = results.get("pass_rate", 0)
    bug_count = results.get("bug_count", 0)
    p0_bugs = results.get("p0_bugs", 0)
    p1_bugs = results.get("p1_bugs", 0)
    p2_bugs = results.get("p2_bugs", 0)
    avg_latency = results.get("avg_latency_ms", 0)
    avg_score = results.get("avg_score", 0)

    is_pass = pass_rate >= 80 and p0_bugs == 0
    verdict = "✅ 通过" if is_pass else "❌ 未通过"

    title = f"测试完成 {verdict} - {project_name}"

    items = []

    if total > 0:
        rate_str = f"{pass_rate}%" if pass_rate else f"{round(passed / total * 100, 1)}%"
        items.append(f"📊 测试结果: {verdict}  |  通过率 **{rate_str}** ({passed}/{total})")
    else:
        items.append(f"📊 测试结果: {verdict}")

    if bug_count > 0:
        bug_detail = []
        if p0_bugs > 0:
            bug_detail.append(f"P0={p0_bugs}")
        if p1_bugs > 0:
            bug_detail.append(f"P1={p1_bugs}")
        if p2_bugs > 0:
            bug_detail.append(f"P2={p2_bugs}")
        items.append(f"🐛 发现 **{bug_count}** 个问题（{', '.join(bug_detail)}）")
    else:
        items.append("🐛 未发现问题")

    perf_parts = []
    if total_duration > 0:
        perf_parts.append(f"总耗时 {_format_duration(total_duration)}")
    if avg_latency > 0:
        perf_parts.append(f"平均延迟 {int(avg_latency)}ms")
    if avg_score > 0:
        perf_parts.append(f"平均评分 {avg_score}/5")
    if perf_parts:
        items.append(f"⏱️ {' | '.join(perf_parts)}")

    if plan_url:
        items.append(f"📋 测试方案: {plan_url}")
    if doc_url:
        items.append(f"📄 测试报告: {doc_url}")
    if excel_url:
        items.append(f"📊 测试数据: {excel_url}")

    if not doc_url and not excel_url:
        items.append("⚠️ 测试报告和测试数据均未成功发布")

    level = "success" if is_pass else "warning"
    return title, items, level


def send_publish_notification(config: dict, project_name: str,
                              doc_url: Optional[str],
                              excel_url: Optional[str],
                              doc_type: str = "report",
                              notify_phase: str = "飞书文档发布",
                              test_results: Optional[dict] = None,
                              plan_url: str = ""):
    """
    发布完成后自动发送 Lark 通知（复用 lark_notify 模块）

    Args:
        doc_type: "plan" 测试方案 / "report" 测试报告
        test_results: 09_timing.json 的完整内容（仅 report 时使用）
        plan_url: 测试方案飞书文档链接（仅 report 时使用）
    """
    mod = _load_lark_notify_module()
    if not mod:
        return

    if doc_type == "plan":
        title, items, level = _build_plan_notification(
            project_name, doc_url, test_results)
    else:
        title, items, level = _build_report_notification(
            project_name, doc_url, excel_url, test_results, plan_url)

    success = mod.send_notification(
        title=title, items=items, level=level,
        project_name=project_name, phase=notify_phase,
        config=config
    )
    if success:
        logger.info(f"发布通知发送成功: {title}")
    else:
        logger.warning(f"发布通知发送失败: {title}")
