#!/usr/bin/env python3
"""
尽量自动跑通 B 轨（增量覆盖率 → 03_cases_from_coverage.json）：

1. 调用 implementation.generate_incremental_test_cases（写同构 JSON）
2. 失败时可选写入与 example 同构的空文件（保证 case-merger 不断链）
3. 自动跑 validate_03_cases_from_coverage.py
4. 若传入 --requirement，自动跑 case-merger/scripts/merge_test_cases.py

用法示例:
  cd .../incremental-coverage-test-generator/scripts
  python3 run_coverage_track.py -s crossx-clearing -b main \\
    -o /path/to/test_artifacts/proj/03_cases_from_coverage.json

  # 同时融合需求轨:
  python3 run_coverage_track.py -s crossx-clearing -b main \\
    -o .../03_cases_from_coverage.json \\
    -r .../03_test_cases.json -m .../03_test_cases_merged.json

  # 业务仓库不放置包装脚本：在业务仓库根目录执行，-o 相对当前目录解析。
  # 业务库与 qc-skill 在同一父目录下（同级）时，可直接用相对路径指向技能库，无需环境变量:
  cd /path/to/business-repo
  python3 ../qc-skill/.cursor/skills/full-process-testing/incremental-coverage-test-generator/scripts/run_coverage_track.py \\
    -s crossx-clearing -b main -o test_artifacts/my_run/03_cases_from_coverage.json
  # 若布局不同：设 QC_SKILL_ROOT 指向 qc-skill 根目录，或把上面 python3 后的路径换成本机绝对路径。

环境变量:
  QC_BACKEND_URL  覆盖率后端地址（与 implementation.py 一致）
  QC_COVERAGE_CONNECT_RETRIES / QC_COVERAGE_CONNECT_RETRY_SEC  连通性重试次数与间隔（秒）
  QC_COVERAGE_TASK_TIMEOUT / QC_COVERAGE_TASK_POLL_SEC  Jenkins 增量任务最长等待与轮询间隔
  QC_COVERAGE_SCENARIO_TIMEOUT / QC_COVERAGE_SCENARIO_POLL_SEC  AI 场景最长等待与轮询间隔

说明:
  本脚本会先解析 -o 输出路径（相对路径相对**当前工作目录**），再切换到脚本所在目录执行，
  与「cd .../scripts && python3 run_coverage_track.py」行为一致，避免从业务仓库根目录直接
  调用时因工作目录不一致导致的偶发问题。Cursor Agent 执行时请开启网络权限，全流程常需 2～8 分钟。
"""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
from pathlib import Path

_SCRIPTS = Path(__file__).resolve().parent
_FPT_ROOT = _SCRIPTS.parent.parent
_MERGER = _FPT_ROOT / "case-merger" / "scripts" / "merge_test_cases.py"
_VALIDATOR = _SCRIPTS / "validate_03_cases_from_coverage.py"


def _run_validator(out_json: Path) -> int:
    r = subprocess.run(
        [sys.executable, str(_VALIDATOR), str(out_json)],
        cwd=str(_SCRIPTS),
    )
    return r.returncode


def _run_merger(req: Path, cov: Path, merged: Path) -> int:
    if not _MERGER.is_file():
        print(f"⚠️  未找到合并脚本: {_MERGER}", file=sys.stderr)
        return 1
    r = subprocess.run(
        [
            sys.executable,
            str(_MERGER),
            "-r",
            str(req),
            "-c",
            str(cov),
            "-o",
            str(merged),
        ],
        cwd=str(_MERGER.parent),
    )
    return r.returncode


def main() -> int:
    ap = argparse.ArgumentParser(description="自动跑 B 轨（覆盖率用例 JSON）")
    ap.add_argument("-s", "--service", required=True, help="服务名，如 crossx-clearing")
    ap.add_argument("-b", "--baseline", default="main", help="基线分支或 commit")
    ap.add_argument(
        "-o",
        "--output",
        required=True,
        help="03_cases_from_coverage.json 绝对或相对路径（建议业务仓库 test_artifacts 下）",
    )
    ap.add_argument(
        "--is-branch",
        default="true",
        choices=("true", "false"),
        help="baseline 是否为分支",
    )
    ap.add_argument("--env", default=None, help="容器化部署环境名（可选）")
    ap.add_argument("--group", default=None, help="容器化部署分组名（可选）")
    ap.add_argument(
        "--qc-backend-url",
        default=None,
        help="覆盖环境变量 QC_BACKEND_URL",
    )
    ap.add_argument(
        "--no-fallback",
        action="store_true",
        help="B 轨失败时不写入空同构文件，直接退出 1",
    )
    ap.add_argument(
        "--strict",
        action="store_true",
        help="若发生了空文件降级（后端/部署失败），仍退出 1，便于 CI 卡点",
    )
    ap.add_argument(
        "-r",
        "--requirement",
        default=None,
        help="03_test_cases.json，若指定则在 JSON 就绪后自动合并",
    )
    ap.add_argument(
        "-m",
        "--merged-out",
        default=None,
        help="03_test_cases_merged.json 输出路径（默认与 requirement 同目录）",
    )
    ap.add_argument(
        "--skip-validate",
        action="store_true",
        help="跳过 validate_03_cases_from_coverage.py",
    )
    args = ap.parse_args()

    if args.qc_backend_url:
        os.environ["QC_BACKEND_URL"] = args.qc_backend_url

    # 相对路径按调用者 cwd 解析，再固定到脚本目录执行（与先 cd scripts 再跑一致）
    out_path = Path(args.output).resolve()
    os.environ["COVERAGE_03_JSON"] = str(out_path)

    ok = False
    used_fallback = False
    _prev_cwd = os.getcwd()
    os.chdir(_SCRIPTS)
    try:
        sys.path.insert(0, str(_SCRIPTS))
        from coverage_unified_json import write_empty_coverage_json
        from implementation import generate_incremental_test_cases

        is_branch = args.is_branch == "true"
        ok = generate_incremental_test_cases(
            args.service,
            args.baseline,
            is_branch,
            args.env,
            args.group,
            output_json_path=str(out_path),
        )
    finally:
        try:
            os.chdir(_prev_cwd)
        except OSError:
            pass

    if not ok:
        if args.no_fallback:
            print("✗ B 轨失败且未启用降级", file=sys.stderr)
            return 1
        sys.path.insert(0, str(_SCRIPTS))
        from coverage_unified_json import write_empty_coverage_json

        note = (
            "增量覆盖率流水线未成功；已写入与 example 同构的空 test_case_set，"
            "便于 case-merger 继续执行。请检查 QC_BACKEND_URL、服务注册与 GOC/JaCoCo。"
        )
        write_empty_coverage_json(
            str(out_path),
            service_name=args.service,
            baseline=args.baseline,
            note=note,
            timeout=False,
        )
        used_fallback = True
        print("\n⚠️  已降级写入空 B 轨:", out_path)

    if not args.skip_validate:
        v = _run_validator(out_path)
        if v != 0:
            print("✗ validate_03_cases_from_coverage 失败", file=sys.stderr)
            return 1

    if args.requirement:
        req = Path(args.requirement).resolve()
        merged = (
            Path(args.merged_out).resolve()
            if args.merged_out
            else req.parent / "03_test_cases_merged.json"
        )
        mr = _run_merger(req, out_path, merged)
        if mr != 0:
            print("✗ merge_test_cases 失败", file=sys.stderr)
            return 1
        print("✓ 已合并:", merged)

    if used_fallback and args.strict:
        print("✗ --strict：B 轨未真实成功", file=sys.stderr)
        return 1

    if ok:
        print("✓ B 轨完成:", out_path)
    return 0


if __name__ == "__main__":
    sys.exit(main())
