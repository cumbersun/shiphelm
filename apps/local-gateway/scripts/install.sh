#!/bin/bash
# ZIP entry point: preserve credentials, use managed background start, no autostart.
set -euo pipefail
umask 077
fail() {
  printf '[失败] 安装未完成\n  原因：%s\n  排查目录：%s\n  下一步：处理上述问题后重新运行安装命令\n' "$*" "${PACKAGE_ROOT:-当前解压目录}" >&2
  exit 1
}
BACKEND_URL="${SHIPHELM_BACKEND_URL:-}"
PORT="${SHIPHELM_GATEWAY_PORT:-}"
RESTORE_AUTOSTART=false
ALLOW_LEGACY_STOP="${SHIPHELM_ALLOW_LEGACY_STOP:-false}"
ORIGINS="${SHIPHELM_ALLOWED_ORIGINS:-}"
CONVERSATION_ORIGINS="${SHIPHELM_CONVERSATION_ORIGINS:-}"
while [ "$#" -gt 0 ]; do
  case "$1" in
    --allow-legacy-stop) ALLOW_LEGACY_STOP=true ;;
    --no-service) ;; # Accepted for compatibility; always enabled.
    --backend-url=*) BACKEND_URL="${1#*=}" ;;
    --backend-url) shift; BACKEND_URL="${1:?missing backend URL}" ;;
    --port=*) PORT="${1#*=}" ;;
    --port) shift; PORT="${1:?missing port}" ;;
    --allowed-origins=*) ORIGINS="${1#*=}" ;;
    --allowed-origins) shift; ORIGINS="${1:?missing origins}" ;;
    --conversation-allowed-origins=*) CONVERSATION_ORIGINS="${1#*=}" ;;
    --conversation-allowed-origins) shift; CONVERSATION_ORIGINS="${1:?missing conversation origins}" ;;
    --bind-token|--bind-token=*) fail "请在执行页单独绑定" ;;
    *) fail "未知参数：$1" ;;
  esac
  shift
done
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd -P)
PACKAGE_ROOT=$(dirname "$SCRIPT_DIR")
BINARY="$SCRIPT_DIR/shiphelm-gateway"
INSTALLED="$HOME/.local/bin/shiphelm-gateway"
CONFIG="$HOME/.shiphelm-gateway/config.json"
LOG="$HOME/.shiphelm-gateway/logs/gateway-server.log"
printf '\nShipHelm Local Gateway 本机服务 · 安装 / 更新\n\n'
printf '[提示] 保留已有配置和账号绑定；安装期间会停止旧服务\n\n'
printf '[进行中] (1/6) 检查安装包…\n'
for tool in lsof ps curl nohup; do command -v "$tool" >/dev/null || fail "缺少 $tool"; done
[ -f "$BINARY" ] || fail "安装包缺少二进制"
chmod +x "$BINARY"
"$BINARY" version || fail "新程序无法运行，请检查架构与可执行权限"
mkdir -p "$HOME/.shiphelm-gateway/logs"
LOCK="$HOME/.shiphelm-gateway/install.lock"
mkdir "$LOCK" 2>/dev/null || fail "另一安装正在进行；异常退出的锁需确认后清除：$LOCK"
trap 'rmdir "$LOCK" 2>/dev/null || true' EXIT
args=(--no-service)
[ -z "$BACKEND_URL" ] || args+=(--backend-url="$BACKEND_URL")
[ -z "$PORT" ] || args+=(--port="$PORT")
[ -z "$ORIGINS" ] || args+=(--allowed-origins="$ORIGINS")
[ -z "$CONVERSATION_ORIGINS" ] || args+=(--conversation-allowed-origins="$CONVERSATION_ORIGINS")
unset SHIPHELM_BIND_TOKEN
echo ""
printf '[进行中] (2/6) 校验安装配置…\n'
plan=$("$BINARY" service install "${args[@]}" --check) || fail "配置预检失败，未停止旧服务"
read -r OLD_PORT PORT <<< "$plan"
for value in "$OLD_PORT" "$PORT"; do
  case "$value" in ""|*[!0-9]*) fail "预检端口无效" ;; esac
  [ "$value" -gt 0 ] && [ "$value" -le 65535 ] || fail "预检端口无效"
done


listeners() { lsof -nP -t -iTCP:"$OLD_PORT" -iTCP:"$PORT" -sTCP:LISTEN || [ "$?" -eq 1 ]; }
validate_listeners() {
  local pid owner executable
  for pid in $(listeners); do
    owner=$(ps -p "$pid" -o uid= | tr -d ' ')
    executable=$(ps -p "$pid" -o comm=)
    [ "$owner" = "$(id -u)" ] || fail "端口被其他用户占用"
    case "${executable##*/}" in shiphelm-gateway|shiphelm-gateway-local) ;; *) fail "端口被其他程序占用：$executable" ;; esac
  done
}
# Verify all listeners before changing any service registration.
validate_listeners
BACKUP=$(mktemp -d "$HOME/.shiphelm-gateway/install-backup.XXXXXX")
[ ! -f "$INSTALLED" ] || cp -p "$INSTALLED" "$BACKUP/shiphelm-gateway"
[ ! -f "$CONFIG" ] || cp -p "$CONFIG" "$BACKUP/config.json"
CHANGED=false
FILES_CHANGED=false
WAS_RUNNING=false
[ -z "$(listeners)" ] || WAS_RUNNING=true
rollback() {
  result=$?
  if [ "$result" -ne 0 ] && [ "$CHANGED" = true ]; then
    printf '[进行中] 正在恢复原程序和配置…\n' >&2
    can_restore=true
    if [ "$FILES_CHANGED" = true ]; then
      "$BINARY" stop || can_restore=false
      if [ "$can_restore" = true ]; then
        if [ -f "$BACKUP/shiphelm-gateway" ]; then
          cp -p "$BACKUP/shiphelm-gateway" "$INSTALLED.restore" && mv -f "$INSTALLED.restore" "$INSTALLED" || can_restore=false
        else
          rm -f "$INSTALLED"
        fi
        if [ -f "$BACKUP/config.json" ]; then cp -p "$BACKUP/config.json" "$CONFIG" || can_restore=false; else rm -f "$CONFIG"; fi
      fi
    fi
    if [ "$can_restore" = true ]; then
      if [ "$WAS_RUNNING" = true ] && [ "$RESTORE_AUTOSTART" != true ] && [ -x "$INSTALLED" ] && [ -z "$(listeners)" ]; then
        if "$INSTALLED" start --help >/dev/null 2>&1; then
          "$INSTALLED" start || printf '[提示] 原程序已恢复，但尚未确认启动成功；请查看服务日志\n' >&2
        else
          (cd "$HOME/.shiphelm-gateway"; nohup "$INSTALLED" server -f "$CONFIG" >> "$LOG" 2>&1 < /dev/null &)
        fi
      fi
      if [ "$RESTORE_AUTOSTART" = true ] && [ "$(uname -s)" = Darwin ]; then
        launchctl enable "$target" || true
        launchctl print "$target" >/dev/null 2>&1 || launchctl bootstrap "gui/$(id -u)" "$plist" || printf '[提示] 旧登录启动设置恢复失败，请检查系统服务\n' >&2
      fi
    else
      printf '[提示] 尚未完成安全恢复，请保留备份排查\n  备份目录：%s\n' "$BACKUP" >&2
    fi
  fi
  rmdir "$LOCK" 2>/dev/null || true
  exit "$result"
}
trap rollback EXIT

# Probe the socket, not its file: old releases may leave a stale socket and
# do not have a stop command. Never fall through when a live guard refuses.
if [ -S "$HOME/.shiphelm-gateway/control.sock" ] &&
   curl --unix-socket "$HOME/.shiphelm-gateway/control.sock" -fsS --max-time 3 http://gateway/status >/dev/null 2>&1; then
  WAS_RUNNING=true
  "$BINARY" stop || fail "有任务执行中或管理接口暂不可用，请稍后重试；未强制停止"
  CHANGED=true
else
  legacy_pids=$(lsof -nP -t -iTCP:"$OLD_PORT" -iTCP:"$PORT" -sTCP:LISTEN || [ "$?" -eq 1 ])
  if [ -n "$legacy_pids" ] && [ "$ALLOW_LEGACY_STOP" != true ]; then
    if [ -t 0 ]; then
      read -r -p "旧版无法检查执行中的任务。请结束任务并退出旧客户端，确认现在更新？[y/N] " answer
      [ "$answer" = y ] || [ "$answer" = Y ] || fail "已取消，旧服务继续运行"
    else
      fail "旧版无法确认任务状态。结束任务并退出旧客户端后，先执行 export SHIPHELM_ALLOW_LEGACY_STOP=true，再运行原安装命令（或 install.sh --allow-legacy-stop）"
    fi
  fi
fi

# Disable only the known Gateway unit, never invoke uninstall.
echo ""
printf '[进行中] (3/6) 检查旧自动启动服务…\n'
case "$(uname -s)" in
  Darwin)
    plist="$HOME/Library/LaunchAgents/com.shiphelm.gateway.plist"
    target="gui/$(id -u)/com.shiphelm.gateway"
    if launchctl print "$target" >/dev/null 2>&1; then
      RESTORE_AUTOSTART=true
      WAS_RUNNING=true
      CHANGED=true
      launchctl disable "$target" || fail "无法停用旧自启动服务"
      launchctl bootout "$target" || fail "无法停止旧自启动服务"
    fi
    if [ -f "$plist" ]; then launchctl disable "$target" || fail "无法停用旧自启动服务"; fi
    if launchctl print "$target" >/dev/null 2>&1; then fail "旧自启动服务仍在运行"; fi ;;
  Linux)
    if [ -f /etc/systemd/system/shiphelm-gateway.service ]; then
      systemctl disable --now shiphelm-gateway.service || fail "无权限停用旧 systemd 服务"
    fi ;;
  *) fail "不支持的系统" ;;
esac
echo ""
printf '[进行中] (4/6) 检查并停止旧服务…\n  当前端口：%s\n  目标端口：%s\n' "$OLD_PORT" "$PORT"
validate_listeners
old_pids=$(listeners)
for pid in $old_pids; do
  if kill -0 "$pid" 2>/dev/null; then CHANGED=true; kill -TERM "$pid" || fail "无法停止旧进程"; fi
done
for attempt in {1..30}; do
  running=false
  for pid in $old_pids; do if kill -0 "$pid" 2>/dev/null; then running=true; fi; done
  [ "$running" = false ] && [ -z "$(listeners)" ] && break
  sleep 1
done
[ "$running" = false ] && [ -z "$(listeners)" ] || fail "旧进程未退出或端口被占用"
echo ""
printf '[进行中] (5/6) 安装程序并保存配置…\n'
cd "$SCRIPT_DIR"
CHANGED=true
FILES_CHANGED=true
"$BINARY" service install "${args[@]}"
[ -x "$INSTALLED" ] || fail "未找到安装后的程序"
cmp -s "$BINARY" "$INSTALLED" || fail "安装后的程序与安装包不一致"
# Start outside the developer checkout and explicitly load installed config.
echo ""
printf '[进行中] (6/6) 启动服务并检查运行状态…\n'
cd "$HOME/.shiphelm-gateway"
"$INSTALLED" start || fail "新服务启动失败"
curl --noproxy '*' -fsS --max-time 3 "http://127.0.0.1:$PORT/api/health" >/dev/null || fail "健康检查失败"
if [ "$RESTORE_AUTOSTART" = true ]; then
  "$INSTALLED" service autostart --enable=true || fail "恢复登录启动设置失败"
fi
gateway_pid=$(lsof -nP -t -iTCP:"$PORT" -sTCP:LISTEN || true)
echo ""
printf '[进行中] 服务检查通过，正在清理安装临时文件…\n'
# Only the documented mktemp parent and exact package layout are disposable.
case "$PACKAGE_ROOT" in
  /tmp/shiphelm-gateway-install.*|/private/tmp/shiphelm-gateway-install.*)
    if [ "$(basename "$SCRIPT_DIR")" = gateway ] && [ -O "$PACKAGE_ROOT" ] &&
       [ -f "$PACKAGE_ROOT/gateway.zip" ] && [ ! -L "$PACKAGE_ROOT/gateway.zip" ]; then
      rm -rf -- "$PACKAGE_ROOT"
      printf '  已清理：%s\n' "$PACKAGE_ROOT"
    fi ;;
esac
echo ""
printf '[完成] 安装 / 更新完成\n\n'
printf '  程序路径：%s\n  配置文件：%s\n  本机地址：http://127.0.0.1:%s\n  进程 PID：%s\n  服务日志：%s\n' "$INSTALLED" "$CONFIG" "$PORT" "$gateway_pid" "$LOG"
printf '\n[提示] 本机服务已在后台运行；账号绑定与平台连接请以状态查询结果为准\n'
printf '  下一步：返回 ShipHelm「本机连接」重新检测\n'
printf '\n常用命令\n'
printf '  查看状态  "%s" status\n  启动服务  "%s" start\n  停止服务  "%s" stop\n  重启服务  "%s" restart\n' "$INSTALLED" "$INSTALLED" "$INSTALLED" "$INSTALLED"
printf '  查看日志  tail -f "%s"\n  使用手册  "%s" help-doc\n\n' "$LOG" "$INSTALLED"
