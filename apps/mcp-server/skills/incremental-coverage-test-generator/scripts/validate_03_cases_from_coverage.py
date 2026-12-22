#!/usr/bin/env python3
"""
校验 03_cases_from_coverage.json 是否与
references/03_cases_from_coverage.example.json 同构（供 case-merger 消费）。

退出码：0 通过，1 失败。
"""
from __future__ import annotations

import argparse
import json
import sys
from typing import Any, Dict, List, Tuple


REQUIRED_TOP = ("test_case_set",)
REQUIRED_SET_KEYS = (
    "project_name",
    "requirement_types",
    "strategies_applied",
    "total_cases",
    "coverage_track_metadata",
    "test_cases",
)
REQUIRED_META_KEYS = ("source", "schema_version")
REQUIRED_CASE_KEYS = (
    "case_id",
    "title",
    "description",
    "module",
    "priority",
    "tag",
    "requirement_type",
    "from_user_plan",
    "api_endpoint",
    "request_params",
    "precondition",
    "test_steps",
    "expected_result",
    "pass_criteria",
    "test_data",
    "strategy_fields",
)


def _errs() -> List[str]:
    return []


def validate_doc(doc: Dict[str, Any], path: str) -> List[str]:
    errors = _errs()
    if "test_case_set" not in doc:
        errors.append(f"{path}: 缺少顶层 test_case_set（禁止仅使用顶层 cases: []）")
        return errors

    tcs = doc["test_case_set"]
    if not isinstance(tcs, dict):
        errors.append(f"{path}: test_case_set 须为对象")
        return errors

    for k in REQUIRED_SET_KEYS:
        if k not in tcs:
            errors.append(f"{path}: test_case_set 缺少字段 {k}")

    if errors:
        return errors

    meta = tcs.get("coverage_track_metadata")
    if not isinstance(meta, dict):
        errors.append(f"{path}: coverage_track_metadata 须为对象")
    else:
        for k in REQUIRED_META_KEYS:
            if k not in meta:
                errors.append(f"{path}: coverage_track_metadata 缺少 {k}")

    tcl = tcs.get("test_cases")
    if not isinstance(tcl, list):
        errors.append(f"{path}: test_cases 须为数组")
        return errors

    if tcs.get("total_cases") != len(tcl):
        errors.append(
            f"{path}: total_cases={tcs.get('total_cases')} 与 test_cases 长度 {len(tcl)} 不一致"
        )

    for i, c in enumerate(tcl):
        if not isinstance(c, dict):
            errors.append(f"{path}: test_cases[{i}] 须为对象")
            continue
        for k in REQUIRED_CASE_KEYS:
            if k not in c:
                errors.append(f"{path}: test_cases[{i}] 缺少 {k}")
        er = c.get("expected_result")
        if isinstance(er, dict):
            for ek in ("description", "type", "must_contain"):
                if ek not in er:
                    errors.append(f"{path}: test_cases[{i}].expected_result 缺少 {ek}")
            if not isinstance(er.get("must_contain"), list):
                errors.append(f"{path}: test_cases[{i}].expected_result.must_contain 须为数组")

    if doc.get("cases") is not None:
        errors.append(
            f"{path}: 不应同时使用顶层 cases 与 test_case_set；B 轨只用 test_case_set.test_cases"
        )

    return errors


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("json_path", help="03_cases_from_coverage.json 路径")
    args = ap.parse_args()
    with open(args.json_path, encoding="utf-8") as f:
        doc = json.load(f)
    errors = validate_doc(doc, args.json_path)
    if errors:
        for e in errors:
            print(e, file=sys.stderr)
        sys.exit(1)
    print("OK:", args.json_path)


if __name__ == "__main__":
    main()
