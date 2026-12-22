#!/usr/bin/env python3
"""
在未跑通 qc 覆盖率后端时，写入与 03_cases_from_coverage.example.json 同构的空 B 轨文件，
供 case-merger 正常消费（避免误写顶层 cases: []）。

示例:
  python3 emit_empty_coverage_json.py -o ./03_cases_from_coverage.json \\
    --service crossx-clearing --baseline main --note "后端未调用"
"""
from __future__ import annotations

import argparse

from coverage_unified_json import write_empty_coverage_json


def main() -> None:
    ap = argparse.ArgumentParser(description="写入同构的空 03_cases_from_coverage.json")
    ap.add_argument("-o", "--output", required=True, help="输出文件路径")
    ap.add_argument("--service", default=None, help="服务名，写入 metadata")
    ap.add_argument("--baseline", default=None, help="基线分支名")
    ap.add_argument("--note", default=None, help="写入顶层 _note 与 coverage_track_metadata.parse_note")
    ap.add_argument("--timeout", action="store_true", help="标记顶层 _timeout（覆盖率请求超时等）")
    args = ap.parse_args()
    p = write_empty_coverage_json(
        args.output,
        service_name=args.service,
        baseline=args.baseline,
        note=args.note,
        timeout=args.timeout,
    )
    print(p)


if __name__ == "__main__":
    main()
