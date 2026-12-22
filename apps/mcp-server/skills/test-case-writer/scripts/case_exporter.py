"""
测试用例导出工具：将 03_test_cases.json 转换为 Excel (.xlsx) 和 XMind (.xmind) 格式。

适用于所有需求类型（business/api/skills/ai_agent/performance/optimization），
使用统一 JSON Schema 输入，各策略类型的 strategy_fields 和 expected_result
扩展字段均被完整提取到导出产物中。

单格式导出失败不阻塞其他格式，保证主流程不受影响。

用法:
  python case_exporter.py <03_test_cases.json> [output_dir]

产物列表:
  - {base_name}.xlsx                 Excel 格式用例（多步骤跨行展示）
  - {base_name}_by_category.xmind    XMind 按功能分类视图
  - {base_name}_by_priority.xmind    XMind 按优先级视图

依赖: openpyxl (pip install openpyxl)
"""

import json
import os
import sys
import traceback
import uuid
import zipfile
from io import BytesIO
from typing import Any


def _ensure_openpyxl():
    """检查 openpyxl 依赖，缺失时尝试自动安装。"""
    try:
        import openpyxl  # noqa: F401
        return True
    except ImportError:
        print("openpyxl 未安装，正在自动安装...")
        import subprocess
        result = subprocess.run(
            [sys.executable, "-m", "pip", "install", "openpyxl", "-q"],
            capture_output=True, text=True,
        )
        if result.returncode != 0:
            print(f"自动安装 openpyxl 失败: {result.stderr}")
            print("请手动执行: pip install openpyxl")
            return False
        print("openpyxl 安装成功")
        return True


if not _ensure_openpyxl():
    sys.exit(1)

from openpyxl import Workbook
from openpyxl.styles import Alignment, Border, Font, PatternFill, Side


# ──────────────────────────────────────────────
# 预期结果提取（兼容所有策略类型）
# ──────────────────────────────────────────────

def _extract_full_expected_text(expected: Any) -> str:
    """
    从 expected_result 中提取完整的预期结果文本，兼容所有策略类型的字段结构。

    支持的字段（按优先级拼接）：
    - description: 基础描述（所有策略通用）
    - trigger_expectation: 触发预期（skills 策略）
    - action_expectation: 执行动作预期（skills 策略）
    - must_contain: 必须包含项（所有策略）
    - must_not_contain: 禁止包含项（ai_agent/skills 策略）
    - format_rules: 格式校验规则（api/skills 策略）
    - value_assertions: 数值断言（api/performance 策略）
    """
    if isinstance(expected, str):
        return expected
    if not isinstance(expected, dict):
        return str(expected) if expected else ""

    parts: list[str] = []

    desc = expected.get("description", "")
    if desc:
        parts.append(desc)

    trigger = expected.get("trigger_expectation", "")
    if trigger:
        parts.append(f"[触发预期] {trigger}")

    action = expected.get("action_expectation", "")
    if action:
        parts.append(f"[执行预期] {action}")

    must_contain = expected.get("must_contain", [])
    if must_contain:
        items = must_contain if isinstance(must_contain, list) else [must_contain]
        parts.append(f"[必须包含] {'; '.join(str(x) for x in items)}")

    must_not = expected.get("must_not_contain", [])
    if must_not:
        items = must_not if isinstance(must_not, list) else [must_not]
        parts.append(f"[禁止包含] {'; '.join(str(x) for x in items)}")

    fmt_rules = expected.get("format_rules", [])
    if fmt_rules:
        items = fmt_rules if isinstance(fmt_rules, list) else [fmt_rules]
        parts.append(f"[格式要求] {'; '.join(str(x) for x in items)}")

    assertions = expected.get("value_assertions", [])
    if assertions:
        assertion_strs = []
        for a in (assertions if isinstance(assertions, list) else [assertions]):
            if isinstance(a, dict):
                field = a.get("field", "?")
                op = a.get("operator", "?")
                val = a.get("value", "?")
                assertion_strs.append(f"{field} {op} {val}")
            else:
                assertion_strs.append(str(a))
        parts.append(f"[数值断言] {'; '.join(assertion_strs)}")

    return "\n".join(parts) if parts else ""


# ──────────────────────────────────────────────
# 字段兼容层（支持新旧 JSON Schema）
# ──────────────────────────────────────────────

_CATEGORY_MAP = {
    "functional": "功能测试",
    "boundary": "边界测试",
    "performance": "性能测试",
    "regression": "回归测试",
    "compatibility": "兼容性测试",
    "security": "安全测试",
    "smoke": "冒烟测试",
}


def _get_module(case: dict) -> str:
    """获取用例所属分类，兼容 module（新版）和 category（旧版）字段。"""
    module = case.get("module", "")
    if module:
        return module
    category = case.get("category", "")
    if category:
        return _CATEGORY_MAP.get(category, category)
    return "未分类"


# ──────────────────────────────────────────────
# Excel 导出
# ──────────────────────────────────────────────

_HEADER_FILL = PatternFill(start_color="1F4E79", end_color="1F4E79", fill_type="solid")
_HEADER_FONT = Font(name="微软雅黑", bold=True, color="FFFFFF", size=11)

_PRIORITY_COLORS = {
    "P0": PatternFill(start_color="FF4D4D", end_color="FF4D4D", fill_type="solid"),
    "P1": PatternFill(start_color="FFA726", end_color="FFA726", fill_type="solid"),
    "P2": PatternFill(start_color="66BB6A", end_color="66BB6A", fill_type="solid"),
    "P3": PatternFill(start_color="B0BEC5", end_color="B0BEC5", fill_type="solid"),
}

_THIN_BORDER = Border(
    left=Side(style="thin"), right=Side(style="thin"),
    top=Side(style="thin"), bottom=Side(style="thin"),
)


def _build_steps_and_expects(case: dict) -> list[tuple[str, str]]:
    """
    将 test_steps 和 expected_result 对齐为步骤-预期配对列表。
    使用 _extract_full_expected_text 完整提取预期结果，兼容所有策略类型。
    """
    steps = case.get("test_steps", [])
    if isinstance(steps, str):
        steps = [steps]

    expected = case.get("expected_result", {})
    if isinstance(expected, str):
        expected = {"description": expected}

    full_expect_text = _extract_full_expected_text(expected)
    expect_lines = [line for line in full_expect_text.split("\n") if line.strip()]

    pairs: list[tuple[str, str]] = []
    for i, step in enumerate(steps):
        expect = expect_lines[i] if i < len(expect_lines) else ""
        pairs.append((step, expect))
    if len(expect_lines) > len(steps):
        for j in range(len(steps), len(expect_lines)):
            pairs.append(("", expect_lines[j]))

    return pairs if pairs else [("", full_expect_text)]


def export_excel(test_case_set: dict, output_path: str) -> str:
    """
    导出 Excel 格式用例。

    格式规格：
    - 表头: 类别 | 用例名称 | 优先级 | 前置条件 | 步骤 | 预期结果
    - 多步骤用例跨行展示，类别/名称/优先级/前置条件仅首行填写并合并单元格
    - 优先级列按 P0(红) P1(橙) P2(绿) P3(灰) 分色标识
    - 首行冻结，自动换行
    """
    wb = Workbook()
    ws = wb.active
    ws.title = "测试用例"

    headers = ["类别", "用例名称", "优先级", "前置条件", "步骤", "预期结果"]
    col_widths = [18, 35, 8, 30, 45, 45]

    for col_idx, (header, width) in enumerate(zip(headers, col_widths), 1):
        cell = ws.cell(row=1, column=col_idx, value=header)
        cell.fill = _HEADER_FILL
        cell.font = _HEADER_FONT
        cell.alignment = Alignment(horizontal="center", vertical="center")
        cell.border = _THIN_BORDER
        ws.column_dimensions[chr(64 + col_idx)].width = width

    ws.row_dimensions[1].height = 28

    cases = test_case_set.get("test_cases", [])
    row = 2

    for case in cases:
        module = _get_module(case)
        title = case.get("title", "")
        priority = case.get("priority", "P2")
        precondition = case.get("precondition", "")
        pairs = _build_steps_and_expects(case)

        first_row = row
        for pair_idx, (step, expect) in enumerate(pairs):
            is_first = pair_idx == 0
            ws.cell(row=row, column=1, value=module if is_first else "")
            ws.cell(row=row, column=2, value=title if is_first else "")
            priority_cell = ws.cell(row=row, column=3, value=priority if is_first else "")
            ws.cell(row=row, column=4, value=precondition if is_first else "")
            ws.cell(row=row, column=5, value=step)
            ws.cell(row=row, column=6, value=expect)

            if is_first and priority in _PRIORITY_COLORS:
                priority_cell.fill = _PRIORITY_COLORS[priority]
                priority_cell.font = Font(bold=True, color="FFFFFF", size=10)

            for col in range(1, 7):
                cell = ws.cell(row=row, column=col)
                cell.border = _THIN_BORDER
                cell.alignment = Alignment(
                    vertical="top", wrap_text=True,
                    horizontal="center" if col == 3 else "left",
                )

            row += 1

        if len(pairs) > 1:
            for col in [1, 2, 3, 4]:
                ws.merge_cells(
                    start_row=first_row, start_column=col,
                    end_row=first_row + len(pairs) - 1, end_column=col,
                )
                ws.cell(row=first_row, column=col).alignment = Alignment(
                    vertical="center", wrap_text=True,
                    horizontal="center" if col == 3 else "left",
                )

        row += 1

    ws.freeze_panes = "A2"
    wb.save(output_path)
    return output_path


# ──────────────────────────────────────────────
# XMind 导出 (content.json 格式)
# ──────────────────────────────────────────────

def _xmind_topic(title: str, children: list | None = None) -> dict:
    """构造一个 XMind topic 节点。"""
    topic: dict[str, Any] = {"id": str(uuid.uuid4()), "title": str(title)}
    if children:
        topic["children"] = {"attached": children}
    return topic


def _case_to_xmind_subtree(case: dict) -> dict:
    """
    将单条用例转换为 XMind 子树。
    结构: 用例标题 [优先级] → 前置条件 → 步骤N → 预期N
    兼容所有策略类型的字段结构。
    """
    priority = case.get("priority", "P2")
    title = f"{case.get('title', '')} [{priority}]"

    precondition = case.get("precondition", "")
    pairs = _build_steps_and_expects(case)

    step_nodes = []
    for i, (step, expect) in enumerate(pairs):
        step_label = step or f"步骤{i + 1}"
        expect_label = expect or ""
        if expect_label:
            step_node = _xmind_topic(f"步骤{i + 1}: {step_label}", [
                _xmind_topic(f"预期{i + 1}: {expect_label}")
            ])
        else:
            step_node = _xmind_topic(f"步骤{i + 1}: {step_label}")
        step_nodes.append(step_node)

    if precondition:
        precond_node = _xmind_topic(f"前置条件: {precondition}", step_nodes)
        return _xmind_topic(title, [precond_node])
    elif step_nodes:
        return _xmind_topic(title, step_nodes)
    else:
        return _xmind_topic(title)


def _build_xmind_by_category(test_case_set: dict) -> dict:
    """按功能分类组织 XMind 结构。"""
    project_name = test_case_set.get("project_name", "测试用例")
    cases = test_case_set.get("test_cases", [])

    modules: dict[str, list[dict]] = {}
    for case in cases:
        module = _get_module(case)
        modules.setdefault(module, []).append(case)

    module_nodes = []
    for module_name, module_cases in modules.items():
        case_nodes = [_case_to_xmind_subtree(c) for c in module_cases]
        module_node = _xmind_topic(f"{module_name} ({len(module_cases)}个)", case_nodes)
        module_nodes.append(module_node)

    return _xmind_topic(project_name, module_nodes)


def _build_xmind_by_priority(test_case_set: dict) -> dict:
    """按优先级组织 XMind 结构。"""
    project_name = test_case_set.get("project_name", "测试用例")
    cases = test_case_set.get("test_cases", [])

    priority_groups: dict[str, list[dict]] = {}
    for case in cases:
        priority = case.get("priority", "P2")
        priority_groups.setdefault(priority, []).append(case)

    priority_nodes = []
    for p in ["P0", "P1", "P2", "P3"]:
        if p not in priority_groups:
            continue
        p_cases = priority_groups[p]
        case_nodes = [_case_to_xmind_subtree(c) for c in p_cases]
        p_node = _xmind_topic(f"{p} ({len(p_cases)}个)", case_nodes)
        priority_nodes.append(p_node)

    return _xmind_topic(project_name, priority_nodes)


def _write_xmind(root_topic: dict, output_path: str) -> str:
    """将 topic 树写入 .xmind 文件（ZIP 包含 content.json + metadata.json + manifest.json）。"""
    sheet = {
        "id": str(uuid.uuid4()),
        "class": "sheet",
        "title": root_topic.get("title", "Sheet1"),
        "rootTopic": root_topic,
    }

    metadata = {"creator": {"name": "test-case-writer", "version": "1.0.0"}}
    manifest = {"file-entries": {"content.json": {}, "metadata.json": {}}}

    buf = BytesIO()
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.writestr("content.json", json.dumps([sheet], ensure_ascii=False, indent=2))
        zf.writestr("metadata.json", json.dumps(metadata, ensure_ascii=False, indent=2))
        zf.writestr("manifest.json", json.dumps(manifest, ensure_ascii=False, indent=2))

    with open(output_path, "wb") as f:
        f.write(buf.getvalue())

    return output_path


def export_xmind_by_category(test_case_set: dict, output_path: str) -> str:
    """导出按功能分类的 XMind 文件。"""
    return _write_xmind(_build_xmind_by_category(test_case_set), output_path)


def export_xmind_by_priority(test_case_set: dict, output_path: str) -> str:
    """导出按优先级的 XMind 文件。"""
    return _write_xmind(_build_xmind_by_priority(test_case_set), output_path)


# ──────────────────────────────────────────────
# 主入口
# ──────────────────────────────────────────────

def export_all(json_path: str, output_dir: str | None = None) -> dict[str, Any]:
    """
    一键导出所有格式（Excel + XMind x2）。

    采用异常隔离机制：单个格式导出失败不影响其他格式的生成，
    确保导出步骤不会阻塞主流程的执行。

    Args:
        json_path: 03_test_cases.json 的路径
        output_dir: 输出目录，默认与 json_path 同目录

    Returns:
        dict: {
            "success": bool,          # 全部导出成功为 True
            "partial": bool,          # 部分成功为 True
            "results": {格式名: 路径}, # 成功导出的文件
            "errors": {格式名: 错误信息} # 失败的格式及原因
        }
    """
    json_path = os.path.abspath(json_path)
    if not os.path.exists(json_path):
        raise FileNotFoundError(f"输入文件不存在: {json_path}")

    with open(json_path, "r", encoding="utf-8") as f:
        data = json.load(f)

    test_case_set = data.get("test_case_set", data)
    cases = test_case_set.get("test_cases", [])
    if not cases:
        raise ValueError("test_cases 为空，无数据可导出")

    if output_dir is None:
        output_dir = os.path.dirname(json_path)
    os.makedirs(output_dir, exist_ok=True)

    base_name = os.path.splitext(os.path.basename(json_path))[0]

    req_types = test_case_set.get("requirement_types", [])
    strategies = test_case_set.get("strategies_applied", [])
    print(f"需求类型: {', '.join(req_types) if req_types else '未指定'}")
    print(f"应用策略: {', '.join(strategies) if strategies else '未指定'}")
    print(f"用例总数: {len(cases)}")
    print("-" * 50)

    export_tasks = [
        ("excel", export_excel, f"{base_name}.xlsx"),
        ("xmind_category", export_xmind_by_category, f"{base_name}_by_category.xmind"),
        ("xmind_priority", export_xmind_by_priority, f"{base_name}_by_priority.xmind"),
    ]

    results: dict[str, str] = {}
    errors: dict[str, str] = {}

    for fmt_name, export_fn, filename in export_tasks:
        output_path = os.path.join(output_dir, filename)
        try:
            export_fn(test_case_set, output_path)
            results[fmt_name] = output_path
        except Exception as e:
            error_msg = f"{type(e).__name__}: {e}"
            errors[fmt_name] = error_msg
            print(f"[WARNING] {fmt_name} 导出失败: {error_msg}")
            traceback.print_exc()

    all_success = len(errors) == 0
    any_success = len(results) > 0

    return {
        "success": all_success,
        "partial": not all_success and any_success,
        "results": results,
        "errors": errors,
    }


def main():
    if len(sys.argv) < 2:
        print("用法: python case_exporter.py <json_path> [output_dir]")
        print("")
        print("  将 JSON 格式测试用例导出为 Excel + XMind 格式")
        print("  适用于所有需求类型（business/api/skills/ai_agent/performance/optimization）")
        print("")
        print("参数:")
        print("  json_path    03_test_cases.json 文件路径")
        print("  output_dir   输出目录（可选，默认与输入文件同目录）")
        print("")
        print("产物:")
        print("  {name}.xlsx                   Excel 用例（多步骤跨行展示）")
        print("  {name}_by_category.xmind      XMind 按功能分类视图")
        print("  {name}_by_priority.xmind      XMind 按优先级视图")
        print("")
        print("特性:")
        print("  - 单格式导出失败不阻塞其他格式")
        print("  - 退出码: 0=全部成功, 1=输入错误, 2=部分成功")
        sys.exit(1)

    json_path = sys.argv[1]
    output_dir = sys.argv[2] if len(sys.argv) > 2 else None

    try:
        outcome = export_all(json_path, output_dir)
    except FileNotFoundError as e:
        print(f"错误: {e}")
        sys.exit(1)
    except json.JSONDecodeError as e:
        print(f"错误: JSON 解析失败 - {e}")
        sys.exit(1)
    except ValueError as e:
        print(f"错误: {e}")
        sys.exit(1)

    print("=" * 50)
    if outcome["success"]:
        print("导出完成！所有格式均成功：")
    elif outcome["partial"]:
        print("导出部分完成（部分格式失败，但不影响主流程）：")
    else:
        print("导出全部失败：")
    print("=" * 50)

    for fmt, path in outcome["results"].items():
        size = os.path.getsize(path)
        print(f"  [成功] {fmt}: {path} ({size:,} bytes)")

    for fmt, err in outcome["errors"].items():
        print(f"  [失败] {fmt}: {err}")

    print("=" * 50)

    if outcome["success"]:
        sys.exit(0)
    elif outcome["partial"]:
        sys.exit(2)
    else:
        sys.exit(1)


if __name__ == "__main__":
    main()
