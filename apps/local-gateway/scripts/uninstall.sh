#!/usr/bin/env bash
# GateAI Codriver Local Gateway 卸载脚本（与 install.sh 对应，支持 Linux、macOS）
# ──────────────────────────────────────────────────────────────────────
# 用途: 卸载 codriver-gateway 并清理相关文件和配置
# 来源: GateAI 官方发布
# 范围: 停止服务、清理进程、删除二进制/Skill/配置（可选保留）
# ──────────────────────────────────────────────────────────────────────
# 用法:
#   curl --fail --show-error --location https://<s3>/install/uninstall.sh | bash
#   curl --fail --show-error --location https://<s3>/install/uninstall.sh | bash -s -- --keep-config

set -e

KEEP_CONFIG=""
SKIP_KILL=""
for i in "$@"; do
  case "$i" in
    --keep-config) KEEP_CONFIG=1 ;;
    --skip-kill) SKIP_KILL=1 ;;
  esac
done

HOME_DIR="${HOME:-/tmp}"
LOCAL_BIN="${HOME_DIR}/.local/bin"
GATE_CODRIVER_DIR="${HOME_DIR}/.gate-codriver"
CONFIG_FILE="${GATE_CODRIVER_DIR}/config.json"
BIN_NAME="codriver-gateway"
BIN_PATH="${LOCAL_BIN}/${BIN_NAME}"
DEFAULT_PORT=18082

detect_os() {
  case "$(uname -s)" in
    Darwin*) echo "darwin" ;;
    Linux*)  echo "linux" ;;
    *)       echo "unknown" ;;
  esac
}

read_config_port() {
  if [ -f "$CONFIG_FILE" ]; then
    local port
    port=$(grep -E '"port"[[:space:]]*:' "$CONFIG_FILE" 2>/dev/null | head -1 | sed -E 's/.*"port"[[:space:]]*:[[:space:]]*([0-9]+).*/\1/')
    if [ -n "$port" ]; then
      echo "$port"
      return 0
    fi
  fi
  echo "$DEFAULT_PORT"
}

OS=$(detect_os)

echo "========================================"
echo "  GateAI Codriver Local Gateway 卸载程序"
echo "========================================"
echo ""

# 停止并卸载系统服务（macOS 优先 launchd）
if [ "$OS" = "darwin" ]; then
  PLIST_PATH="$HOME_DIR/Library/LaunchAgents/com.gateai.$BIN_NAME.plist"
  if [ -f "$PLIST_PATH" ]; then
    if launchctl unload "$PLIST_PATH" >/dev/null 2>&1; then
      echo "已卸载 launchd 服务: $PLIST_PATH"
    else
      echo "launchd 服务未运行或已卸载（跳过）: $PLIST_PATH"
    fi
    rm -f "$PLIST_PATH"
  fi
elif [ "$OS" = "linux" ] && command -v systemctl &>/dev/null; then
  if systemctl is-active --quiet "$BIN_NAME" 2>/dev/null; then
    sudo systemctl stop "$BIN_NAME"
    echo "已停止 systemd 服务: $BIN_NAME"
  fi
  if systemctl is-enabled --quiet "$BIN_NAME" 2>/dev/null; then
    sudo systemctl disable "$BIN_NAME"
    echo "已禁用 systemd 服务: $BIN_NAME"
  fi
  sudo rm -f "/etc/systemd/system/$BIN_NAME.service"
  sudo systemctl daemon-reload
  echo "已卸载 systemd 服务文件"
fi

# 清理残留进程（使用 -x 精确匹配，避免误杀其他包含该字符串的进程）
if [ -z "$SKIP_KILL" ]; then
  if pgrep -x "codriver-gateway" > /dev/null 2>&1; then
    echo "正在清理残留的 codriver-gateway 进程..."
    pkill -x "codriver-gateway" 2>/dev/null || true
    sleep 1
    if pgrep -x "codriver-gateway" > /dev/null 2>&1; then
      pkill -9 -x "codriver-gateway" 2>/dev/null || true
    fi
    echo "已清理残留进程"
  fi
  if command -v lsof &>/dev/null; then
    port=$(read_config_port)
    pids=$(lsof -ti ":${port}" 2>/dev/null || true)
    if [ -n "$pids" ]; then
      echo "$pids" | xargs kill -9 2>/dev/null || true
      echo "已释放端口: ${port}"
    fi
  fi
fi

# 删除二进制
REMOVED=""
if [ -f "$BIN_PATH" ]; then
  rm -f "$BIN_PATH"
  REMOVED=1
  echo "已删除: $BIN_PATH"
fi
if [ -z "$REMOVED" ] && ! command -v codriver-gateway &>/dev/null; then
  echo "未找到 codriver-gateway 二进制，可能已删除或安装路径不同。"
fi

for skill_root in "$HOME_DIR/.claude/skills" "$HOME_DIR/.cursor/skills" "$HOME_DIR/.codex/skills"; do
  for skill_name in gate-codriver-cli gateai-local-proxy; do
    skill_dir="$skill_root/$skill_name"
    if [ -d "$skill_dir" ]; then
      rm -rf "$skill_dir"
      echo "已删除本地代理 Skill: $skill_dir"
    fi
  done
done

# 删除配置目录
if [ -z "$KEEP_CONFIG" ] && [ -d "$GATE_CODRIVER_DIR" ]; then
  rm -rf "$GATE_CODRIVER_DIR"
  echo "已删除配置与数据目录: $GATE_CODRIVER_DIR"
elif [ -n "$KEEP_CONFIG" ]; then
  echo "已保留: $GATE_CODRIVER_DIR（使用了 --keep-config）"
fi

echo ""
echo "卸载完成。"
