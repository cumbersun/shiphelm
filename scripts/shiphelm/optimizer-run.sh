#!/usr/bin/env bash
# ShipHelm 性能优化 Agent 定时/手动触发执行脚本
# 用法：
#   手动触发：./scripts/shiphelm/optimizer-run.sh
#   定时触发：cron 中加入此脚本（建议每 2 天）
#
# 可配置环境变量：
#   OPTIMIZER_INTERVAL_DAYS   定时间隔天数（默认 2，仅用于 cron 校验）
#   OPTIMIZER_AGENT           opencode agent 名称（默认 shiphelm-perf-loop）
#   OPTIMIZER_PROJECT_DIR     项目根目录（默认 /data/home/shiphelm）
#   OPTIMIZER_AUTO            是否自动批准权限（默认 1/true，用于无人值守）

set -euo pipefail

PROJECT_DIR="${OPTIMIZER_PROJECT_DIR:-/data/home/shiphelm}"
AGENT_NAME="${OPTIMIZER_AGENT:-shiphelm-perf-loop}"
INTERVAL_DAYS="${OPTIMIZER_INTERVAL_DAYS:-2}"
AUTO_FLAG="${OPTIMIZER_AUTO:-1}"
OPTIMIZER_MODEL="magpie/nvidia/nvidia/nemotron-3.5-super-vl-120b-a12b"

LOG_DIR="${PROJECT_DIR}/.shiphelm-optimizer/logs"
STATE_DIR="${PROJECT_DIR}/.shiphelm-optimizer/state"
REPORT_DIR="${PROJECT_DIR}/.shiphelm-optimizer/reports"

mkdir -p "${LOG_DIR}" "${STATE_DIR}" "${REPORT_DIR}"

TIMESTAMP="$(date +%Y%m%d-%H%M%S)"
LOG_FILE="${LOG_DIR}/run-${TIMESTAMP}.log"
STATE_FILE="${STATE_DIR}/last-run.json"

echo "=== ShipHelm 性能优化 Agent 启动 ===" | tee -a "${LOG_FILE}"
echo "时间: $(date '+%Y-%m-%d %H:%M:%S')" | tee -a "${LOG_FILE}"
echo "项目目录: ${PROJECT_DIR}" | tee -a "${LOG_FILE}"
echo "Agent: ${AGENT_NAME}" | tee -a "${LOG_FILE}"
echo "间隔天数: ${INTERVAL_DAYS}" | tee -a "${LOG_FILE}"
MODEL_DISPLAY="${OPTIMIZER_MODEL:-opencode默认模型 (opencode.json 配置)}"
echo "模型: ${MODEL_DISPLAY}" | tee -a "${LOG_FILE}"

# 校验项目目录
if [[ ! -d "${PROJECT_DIR}/.git" ]]; then
  echo "[ERROR] 不是 Git 仓库: ${PROJECT_DIR}" | tee -a "${LOG_FILE}"
  exit 1
fi

# 修复 Git dubious ownership（以 root/systemd 运行时可能遇到）
git config --global --add safe.directory "${PROJECT_DIR}" 2>/dev/null || true

# 校验 agent 是否存在
if ! opencode agent list 2>/dev/null | grep -q "${AGENT_NAME}"; then
  echo "[ERROR] opencode agent 未找到: ${AGENT_NAME}" | tee -a "${LOG_FILE}"
  echo "请先运行：opencode agent create --path ${PROJECT_DIR}/.codex/subagents --mode subagent ..." | tee -a "${LOG_FILE}"
  exit 1
fi

# 记录本次运行状态起点
BASELINE_COMMIT="$(cd "${PROJECT_DIR}" && git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BASELINE_BRANCH="$(cd "${PROJECT_DIR}" && git rev-parse --abbrev-ref HEAD 2>/dev/null || echo unknown)"
echo "基线提交: ${BASELINE_COMMIT} (${BASELINE_BRANCH})" | tee -a "${LOG_FILE}"

cat > "${STATE_FILE}" <<EOF
{
  "run_id": "${TIMESTAMP}",
  "started_at": "$(date -u +%Y-%m-%dT%H:%M:%SZ)",
  "project_dir": "${PROJECT_DIR}",
  "agent_name": "${AGENT_NAME}",
  "baseline_commit": "${BASELINE_COMMIT}",
  "baseline_branch": "${BASELINE_BRANCH}",
  "interval_days": ${INTERVAL_DAYS},
  "status": "running"
}
EOF

# 构造 opencode 执行命令
AUTO_ARGS=""
if [[ "${AUTO_FLAG}" == "1" || "${AUTO_FLAG}" == "true" ]]; then
  AUTO_ARGS="--auto"
fi

MESSAGE="项目根目录位于 ${PROJECT_DIR}。立即开始 ShipHelm 性能优化三轮自主优化 Loop，直接执行完整流程，不要等待用户确认，不要中途询问，直到三轮完成。按 agent system prompt 的三轮工作流（第一轮审计瘦身 -> 第二轮性能攻坚 -> 第三轮独立审查回归）依次执行。每轮结束后创建 GitHub Issue（严禁使用 task-todo 标签）。三轮完成后输出《最终优化验收报告》。不要只给理论建议，输出真实的代码修改和验证结果。所有修改必须在独立分支完成，未经授权不得部署至生产环境。"

echo "开始执行 opencode agent..." | tee -a "${LOG_FILE}"

# 执行 opencode（--auto 自动批准权限）
# opencode run 在有 TTY 时为 TUI，无 TTY 时通过 script 伪终端运行；
# --auto 自动批准权限，适合无人值守定时执行
# 模型写死为当前会话模型：magpie/nvidia/nvidia/nemotron-3.5-super-vl-120b-a12b
set +e
opencode run \
  --dir "${PROJECT_DIR}" \
  --agent "${AGENT_NAME}" \
  ${AUTO_ARGS} \
  --model "${OPTIMIZER_MODEL}" \
  "${MESSAGE}" \
  >> "${LOG_FILE}" 2>&1
RUN_EXIT_CODE=$?
set -e

echo "opencode 退出码: ${RUN_EXIT_CODE}" | tee -a "${LOG_FILE}"

# 更新状态文件
python3 -c "
import json, sys
try:
    with open('${STATE_FILE}') as f:
        d = json.load(f)
except Exception:
    d = {}
d['finished_at'] = '$(date -u +%Y-%m-%dT%H:%M:%SZ)'
d['exit_code'] = ${RUN_EXIT_CODE}
d['status'] = 'done' if ${RUN_EXIT_CODE} -eq 0 else 'failed'
with open('${STATE_FILE}', 'w') as f:
    json.dump(d, f, indent=2, ensure_ascii=False)
" 2>/dev/null || true

if [[ ${RUN_EXIT_CODE} -ne 0 ]]; then
  echo "[ERROR] opencode 执行失败，退出码 ${RUN_EXIT_CODE}" | tee -a "${LOG_FILE}"
  echo "日志文件: ${LOG_FILE}" | tee -a "${LOG_FILE}"
  exit ${RUN_EXIT_CODE}
fi

echo "=== ShipHelm 性能优化 Agent 执行完成 ===" | tee -a "${LOG_FILE}"
echo "日志文件: ${LOG_FILE}" | tee -a "${LOG_FILE}"
echo "状态文件: ${STATE_FILE}" | tee -a "${LOG_FILE}"

exit 0
