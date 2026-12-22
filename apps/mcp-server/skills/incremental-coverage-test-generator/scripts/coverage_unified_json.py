#!/usr/bin/env python3
"""
将增量覆盖率平台返回的 scenarios_content 转为与 03_test_cases.json 对齐的
03_cases_from_coverage.json，便于 case-merger、query-generator、case_exporter 消费。

约定：
- 顶层使用 test_case_set，与 test-case-writer / case_exporter 一致；
- 场景正文（test_case_texts）中：用例编号 → case_id；用例标题 → title/description；
  前置条件 → precondition；操作步骤 → test_steps；预期结果 → expected_result.description；
- 若根 JSON 含 api_tests，则按与场景相同的下标对齐：
  api_endpoint ← api.path，request_params ← scenarios.request.params（支持多种嵌套形态）。
"""

from __future__ import annotations

import json
import re
from typing import Any, Dict, List, Optional, Tuple

SCHEMA_VERSION = "1.0"
# 当正文缺少「用例编号」时的回退前缀
CASE_ID_FALLBACK_PREFIX = "CV"

# 与 references/03_cases_from_coverage.example.json 对齐的顶层说明（case-merger 忽略未知键，只读 test_case_set）
DEFAULT_ENVELOPE_COMMENT = (
    "与 03_test_cases.json 同构；供 case-merger、query-generator、case_exporter 消费。case_id 建议 CV 前缀。"
)


def _strip_code_fence(raw: str) -> str:
    """去掉 Markdown 代码块包裹。"""
    s = raw.strip()
    s = re.sub(r"^```(?:json)?\s*", "", s, flags=re.IGNORECASE)
    s = re.sub(r"\s*```$", "", s)
    return s.strip()


def _parse_scenario_text_fields(text: str) -> Dict[str, Any]:
    """
    从单条 test_case_texts 正文中抽取结构化字段。

    支持标签：用例编号、功能点、用例标题、优先级、前置条件、操作步骤、预期结果。
    """
    result: Dict[str, Any] = {
        "case_id": None,
        "title": "",
        "priority": "P1",
        "precondition_lines": [],
        "steps_lines": [],
        "expected_lines": [],
    }
    if not text or not str(text).strip():
        return result

    lines = text.replace("\\n", "\n").splitlines()
    section: Optional[str] = None  # precondition | steps | expected

    for line in lines:
        raw_line = line.rstrip()
        line_stripped = raw_line.strip()
        if not line_stripped:
            continue

        m = re.match(r"用例编号[:：]\s*(.+)", line_stripped)
        if m:
            result["case_id"] = m.group(1).strip()
            section = None
            continue

        m = re.match(r"用例标题[:：]\s*(.+)", line_stripped)
        if m:
            result["title"] = m.group(1).strip()
            section = None
            continue

        m = re.match(r"优先级[:：]\s*(\S+)", line_stripped)
        if m:
            p = m.group(1).strip()
            if re.match(r"^P[0-3]\b", p):
                result["priority"] = p[:2]
            section = None
            continue

        if line_stripped.startswith("功能点"):
            section = None
            continue

        if line_stripped.startswith("前置条件"):
            section = "precondition"
            m2 = re.match(r"前置条件[:：]?\s*(.*)", line_stripped)
            if m2 and m2.group(1).strip():
                result["precondition_lines"].append(m2.group(1).strip())
            continue

        if line_stripped.startswith("操作步骤"):
            section = "steps"
            m2 = re.match(r"操作步骤[:：]?\s*(.*)", line_stripped)
            if m2 and m2.group(1).strip():
                result["steps_lines"].append(m2.group(1).strip())
            continue

        if line_stripped.startswith("预期结果"):
            section = "expected"
            m2 = re.match(r"预期结果[:：]?\s*(.*)", line_stripped)
            if m2 and m2.group(1).strip():
                result["expected_lines"].append(m2.group(1).strip())
            continue

        if section == "precondition":
            result["precondition_lines"].append(line_stripped)
        elif section == "steps":
            result["steps_lines"].append(line_stripped)
        elif section == "expected":
            result["expected_lines"].append(line_stripped)

    return result


def _numbered_lines_to_list(lines: List[str]) -> List[str]:
    """将「1. xxx」行转为步骤列表；非编号行原样保留。"""
    out: List[str] = []
    num_pat = re.compile(r"^\s*\d+[\.、)\]\s]+(.+)$")
    for ln in lines:
        m = num_pat.match(ln.strip())
        if m:
            out.append(m.group(1).strip())
        else:
            out.append(ln.strip())
    return out


def _extract_path_and_params_from_api_obj(obj: Any) -> Tuple[str, Dict[str, Any]]:
    """
    从单条 api_tests 元素解析 path 与 params。

    支持形态：
    - { "api": { "path": "..." }, "scenarios": { "request": { "params": {} } } }
    - { "api": { "path": "..." }, "scenarios": [ { "request": { "params": {} } } ] } 取首个
    """
    if not isinstance(obj, dict):
        return "", {}
    api = obj.get("api") or {}
    path = ""
    if isinstance(api, dict):
        path = str(api.get("path") or "").strip()
    scenarios = obj.get("scenarios")
    params: Dict[str, Any] = {}

    if isinstance(scenarios, dict):
        req = scenarios.get("request")
        if isinstance(req, dict):
            p = req.get("params")
            if isinstance(p, dict):
                params = p
    elif isinstance(scenarios, list) and scenarios:
        first = scenarios[0]
        if isinstance(first, dict):
            req = first.get("request")
            if isinstance(req, dict):
                p = req.get("params")
                if isinstance(p, dict):
                    params = p

    return path, params


def _build_api_per_case(root: Optional[dict], n_cases: int) -> List[Optional[Dict[str, Any]]]:
    """
    根据根 JSON 的 api_tests 生成与每条场景同长度的列表。
    每项为 {"path": str, "params": dict} 或 None。
    """
    if not root or n_cases <= 0:
        return [None] * max(n_cases, 0)

    at = root.get("api_tests")
    if at is None:
        return [None] * n_cases

    # 形态 A：api_tests 为列表，与 test_case_texts 按下标一一对应
    if isinstance(at, list):
        out: List[Optional[Dict[str, Any]]] = []
        for i in range(n_cases):
            if i < len(at):
                path, params = _extract_path_and_params_from_api_obj(at[i])
                out.append({"path": path, "params": params})
            else:
                out.append(None)
        return out

    # 形态 B：api_tests 为单个对象，scenarios 为列表 —— 与用例按下标对应
    if isinstance(at, dict):
        api = at.get("api") or {}
        path = str(api.get("path") or "").strip() if isinstance(api, dict) else ""
        scenarios = at.get("scenarios")

        if isinstance(scenarios, list) and len(scenarios) >= n_cases:
            out = []
            for i in range(n_cases):
                sc = scenarios[i]
                pr: Dict[str, Any] = {}
                if isinstance(sc, dict):
                    req = sc.get("request")
                    if isinstance(req, dict):
                        p = req.get("params")
                        if isinstance(p, dict):
                            pr = p
                out.append({"path": path, "params": pr})
            return out

        if isinstance(scenarios, list) and len(scenarios) == 1 and n_cases > 1:
            path_i, params_i = _extract_path_and_params_from_api_obj(at)
            return [{"path": path_i, "params": params_i} for _ in range(n_cases)]

        path_i, params_i = _extract_path_and_params_from_api_obj(at)
        return [{"path": path_i, "params": params_i} for _ in range(n_cases)]

    return [None] * n_cases


def _parse_platform_payload(
    scenarios_content: str,
) -> Tuple[List[Dict[str, Any]], Optional[dict], Optional[str]]:
    """
    解析平台返回的 scenarios_content。

    返回:
        (条目列表, 根 JSON dict 或 None, 解析说明)
    """
    cleaned = _strip_code_fence(scenarios_content)
    items: List[Dict[str, Any]] = []
    root: Optional[dict] = None
    err: Optional[str] = None

    try:
        data = json.loads(cleaned)
    except json.JSONDecodeError as e:
        return (
            [{"_raw_text": scenarios_content.replace("\\n", "\n").strip()}],
            None,
            f"非 JSON 格式，已作为单条原始场景落盘: {e}",
        )

    if isinstance(data, dict):
        root = data
        if "test_case_texts" in data and isinstance(data["test_case_texts"], list):
            for t in data["test_case_texts"]:
                if isinstance(t, str):
                    items.append({"_raw_text": t.replace("\\n", "\n")})
                elif isinstance(t, dict):
                    items.append(t)
        elif "test_cases" in data and isinstance(data["test_cases"], list):
            for t in data["test_cases"]:
                if isinstance(t, dict):
                    items.append(t)
        else:
            items.append({"_raw_text": json.dumps(data, ensure_ascii=False)})
    elif isinstance(data, list):
        root = None
        for el in data:
            if isinstance(el, str):
                items.append({"_raw_text": el.replace("\\n", "\n")})
            elif isinstance(el, dict):
                items.append(el)

    if not items:
        err = "解析后未找到可用场景，已使用原始内容"
        items = [{"_raw_text": scenarios_content.replace("\\n", "\n").strip()}]

    return items, root, err


def _guess_api_endpoint(text: str) -> str:
    m = re.search(r"(?:GET|POST|PUT|DELETE|PATCH)\s+([^\s]+)", text, re.I)
    if m:
        return m.group(1).strip()
    m = re.search(r"(/api/[^\s\)\'\"]+)", text)
    if m:
        return m.group(1).strip()
    return ""


def _build_single_case(
    item: Dict[str, Any],
    index: int,
    metadata: Dict[str, Any],
    api_info: Optional[Dict[str, Any]] = None,
) -> Dict[str, Any]:
    """
    将单条平台条目转为与需求轨兼容的用例对象。
    """
    fallback_id = f"{CASE_ID_FALLBACK_PREFIX}{index:03d}"

    # 已是显式结构化（非纯 _raw_text）
    if ("title" in item or "test_steps" in item) and "_raw_text" not in item:
        title = item.get("title") or item.get("name") or f"覆盖率场景-{index}"
        steps = item.get("test_steps")
        if isinstance(steps, str):
            steps = [steps]
        elif not isinstance(steps, list) or not steps:
            steps = _extract_steps_legacy(str(item.get("description", "")))
        desc = item.get("description") or item.get("summary") or title
        exp = item.get("expected_result")
        if isinstance(exp, str):
            exp = {"description": exp, "type": item.get("expected_type", "functional")}
        elif not isinstance(exp, dict):
            exp = {"description": "参见预期结果", "type": "functional"}
        if "type" not in exp:
            exp["type"] = "functional"
        if "must_contain" not in exp or not isinstance(exp.get("must_contain"), list):
            exp["must_contain"] = []

        path = item.get("api_endpoint") or ""
        params = item.get("request_params") if isinstance(item.get("request_params"), dict) else {}
        if api_info:
            if api_info.get("path"):
                path = api_info["path"]
            if api_info.get("params") is not None:
                params = api_info["params"]

        base_sf = item.get("strategy_fields") if isinstance(item.get("strategy_fields"), dict) else {}
        cov_meta = {
            "source": "incremental_coverage",
            "service_name": metadata.get("service_name"),
            "baseline": metadata.get("baseline"),
            "coverage_report_id": metadata.get("coverage_report_id"),
            "analysis_id": metadata.get("analysis_id"),
            "schema_version": SCHEMA_VERSION,
        }
        merged_sf = {**base_sf, "coverage": {**base_sf.get("coverage", {}), **cov_meta}}

        return {
            "case_id": item.get("case_id") or fallback_id,
            "title": str(title)[:500],
            "description": str(desc)[:8000],
            "module": item.get("module") or "增量覆盖率",
            "priority": item.get("priority") or "P1",
            "tag": item.get("tag") or "scenario",
            "requirement_type": item.get("requirement_type") or "api",
            "from_user_plan": bool(item.get("from_user_plan", False)),
            "api_endpoint": path,
            "request_params": params,
            "precondition": item.get("precondition") or item.get("前置条件") or "",
            "test_steps": steps,
            "expected_result": exp,
            "pass_criteria": item.get("pass_criteria") or "",
            "test_data": item.get("test_data") if isinstance(item.get("test_data"), dict) else {},
            "strategy_fields": merged_sf,
        }

    # 自由文本（test_case_texts 字符串）
    raw = item.get("_raw_text", "")
    parsed = _parse_scenario_text_fields(raw)

    case_id = parsed["case_id"] or fallback_id
    title = (parsed["title"] or _guess_title_from_raw(raw)).strip()
    if not title:
        title = f"覆盖率场景-{index}"

    # 描述与 title 一致（产品要求）
    description = title[:8000]

    precondition = "\n".join(_numbered_lines_to_list(parsed["precondition_lines"]))
    test_steps = _numbered_lines_to_list(parsed["steps_lines"])
    if not test_steps:
        test_steps = _extract_steps_legacy(raw)

    expected_desc = "\n".join(_numbered_lines_to_list(parsed["expected_lines"]))
    if not expected_desc.strip():
        expected_desc = "覆盖增量未覆盖代码路径；执行后断言与日志/响应符合业务规则"

    path = ""
    params: Dict[str, Any] = {}
    if api_info:
        path = str(api_info.get("path") or "")
        p = api_info.get("params")
        if isinstance(p, dict):
            params = p
    if not path:
        path = _guess_api_endpoint(raw)

    cov_meta = {
        "source": "incremental_coverage",
        "service_name": metadata.get("service_name"),
        "baseline": metadata.get("baseline"),
        "coverage_report_id": metadata.get("coverage_report_id"),
        "analysis_id": metadata.get("analysis_id"),
        "schema_version": SCHEMA_VERSION,
    }

    return {
        "case_id": case_id,
        "title": title[:500],
        "description": description,
        "module": "增量覆盖率",
        "priority": parsed.get("priority") or "P1",
        "tag": "scenario",
        "requirement_type": "api",
        "from_user_plan": False,
        "api_endpoint": path,
        "request_params": params,
        "precondition": precondition,
        "test_steps": test_steps,
        "expected_result": {
            "description": expected_desc,
            "type": "functional",
            "must_contain": [],
        },
        "pass_criteria": "代码路径被覆盖且行为符合预期",
        "test_data": {},
        "strategy_fields": {"coverage": cov_meta},
    }


def _guess_title_from_raw(text: str) -> str:
    """无「用例标题」时的弱回退。"""
    text = text.strip()
    if not text:
        return ""
    lines = [ln.strip() for ln in text.splitlines() if ln.strip()]
    return lines[0][:120] if lines else ""


def _extract_steps_legacy(text: str) -> List[str]:
    """旧版按全文编号行抽取（无「操作步骤」区块时）。"""
    lines = text.splitlines()
    steps: List[str] = []
    num_pat = re.compile(r"^\s*(\d+)[\.、)\]\s]+(.+)$")
    for ln in lines:
        m = num_pat.match(ln.strip())
        if m:
            steps.append(m.group(2).strip())
    return steps[:50] if steps else ([text[:4000]] if text.strip() else ["（无步骤描述）"])


def build_test_case_set_from_scenarios(
    scenarios_content: str,
    metadata: Dict[str, Any],
) -> Dict[str, Any]:
    """
    将 scenarios_content 转为与 03_test_cases.json 对齐的 test_case_set 结构。

    参数 metadata 建议包含:
        service_name, baseline, is_branch, coverage_report_id, analysis_id, task_id, language
    """
    items, root, parse_note = _parse_platform_payload(scenarios_content)
    api_list = _build_api_per_case(root, len(items))

    cases: List[Dict[str, Any]] = []
    for i, item in enumerate(items, start=1):
        api_info = api_list[i - 1] if i - 1 < len(api_list) else None
        cases.append(_build_single_case(item, i, metadata, api_info))

    meta_block = {
        "source": "incremental_coverage",
        "schema_version": SCHEMA_VERSION,
        "service_name": metadata.get("service_name"),
        "baseline": metadata.get("baseline"),
        "is_branch": metadata.get("is_branch"),
        "coverage_report_id": metadata.get("coverage_report_id"),
        "analysis_id": metadata.get("analysis_id"),
        "task_id": metadata.get("task_id"),
        "language": metadata.get("language"),
        "parse_note": parse_note,
    }

    project = metadata.get("service_name") or "incremental_coverage"
    inner = {
        "project_name": f"{project}_coverage_track",
        "requirement_types": ["api"],
        "strategies_applied": ["incremental_coverage"],
        "total_cases": len(cases),
        "coverage_track_metadata": meta_block,
        "test_cases": cases,
    }
    return wrap_coverage_envelope(inner, comment=metadata.get("_envelope_comment"))


def wrap_coverage_envelope(
    test_case_set: Dict[str, Any],
    *,
    comment: Optional[str] = None,
    extra_top_level: Optional[Dict[str, Any]] = None,
) -> Dict[str, Any]:
    """
    与 03_cases_from_coverage.example.json 同构：顶层含 _comment + test_case_set。
    extra_top_level 可含 _note、_timeout 等（合并器只消费 test_case_set）。
    """
    doc: Dict[str, Any] = {
        "_comment": comment or DEFAULT_ENVELOPE_COMMENT,
        "test_case_set": test_case_set,
    }
    if extra_top_level:
        for k, v in extra_top_level.items():
            if k == "test_case_set":
                continue
            doc[k] = v
    return doc


def write_03_cases_from_coverage_json(
    output_path: str,
    scenarios_content: str,
    metadata: Dict[str, Any],
) -> str:
    """
    写入 03_cases_from_coverage.json。

    返回:
        写入的文件绝对路径。
    """
    import os

    payload = build_test_case_set_from_scenarios(scenarios_content, metadata)
    path = os.path.abspath(output_path)
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        json.dump(payload, f, ensure_ascii=False, indent=2)
    return path


def empty_coverage_json(
    *,
    service_name: Optional[str] = None,
    baseline: Optional[str] = None,
    note: Optional[str] = None,
    timeout: bool = False,
) -> Dict[str, Any]:
    """
    未启用 B 轨或跳过时，供 case-merger 消费的空集合（与 example 同构：_comment + test_case_set）。
    """
    meta = {
        "source": "incremental_coverage",
        "schema_version": SCHEMA_VERSION,
        "service_name": service_name,
        "baseline": baseline,
        "is_branch": True,
        "coverage_report_id": None,
        "analysis_id": None,
        "task_id": None,
        "language": None,
        "parse_note": note,
        "skipped": True,
    }
    proj = service_name or "coverage_track_skipped"
    inner = {
        "project_name": f"{proj}_coverage_track",
        "requirement_types": ["api"],
        "strategies_applied": ["incremental_coverage"],
        "total_cases": 0,
        "coverage_track_metadata": meta,
        "test_cases": [],
    }
    extra: Dict[str, Any] = {}
    if note is not None:
        extra["_note"] = note
    if timeout:
        extra["_timeout"] = True
    return wrap_coverage_envelope(inner, extra_top_level=extra or None)


def write_empty_coverage_json(
    output_path: str,
    *,
    service_name: Optional[str] = None,
    baseline: Optional[str] = None,
    note: Optional[str] = None,
    timeout: bool = False,
) -> str:
    """写入与 example 同构的空 B 轨文件，避免误用顶层 cases: []。"""
    import os

    doc = empty_coverage_json(
        service_name=service_name,
        baseline=baseline,
        note=note,
        timeout=timeout,
    )
    path = os.path.abspath(output_path)
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        json.dump(doc, f, ensure_ascii=False, indent=2)
    return path
