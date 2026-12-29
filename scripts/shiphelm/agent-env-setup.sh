#!/usr/bin/env bash
#
# ShipHelm 云主机开发环境 agent 可执行搭建脚本
# 用法：在新云主机（Debian/Ubuntu）以普通 sudo 用户执行：
#   curl -fsSL <本脚本> | bash
# 或：bash scripts/shiphelm/agent-env-setup.sh
#
# 逐步安装：基础工具、Docker Engine+Compose、Go、Node.js+pnpm、magpie（已装则跳过）、
# 可选迁移 Docker 存储至 /data、系统调优、拉取仓库、pnpm install、启动 postgres+redis、全栈冒烟。
set -euo pipefail

REPO_DIR="${REPO_DIR:-/data/home/shiphelm}"
GO_VERSION="${GO_VERSION:-1.24.4}"
NODE_MAJOR="${NODE_MAJOR:-22}"
MIGRATE_DOCKER_ROOT="${MIGRATE_DOCKER_ROOT:-1}"   # 1=迁移 Docker 存储到 /data，0=跳过
INSTALL_MAGPIE="${INSTALL_MAGPIE:-0}"             # 1=尝试安装 magpie（占位，官方命令以文档为准），0=跳过
REPO_URL="${REPO_URL:-https://github.com/cumbersun/shiphelm.git}"

log() { printf '[agent-env-setup] %s\n' "$*"; }
err() { printf '[agent-env-setup][ERROR] %s\n' "$*" >&2; }

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    err "缺少必需命令: $1"
    return 1
  fi
  return 0
}

echo "===== ShipHelm 云主机开发环境搭建开始 ====="
echo "OS: $(cat /etc/os-release 2>/dev/null | grep -E '^PRETTY_NAME=' | cut -d= -f2- | tr -d '"' || uname -s)"
echo "用户: $(whoami) (uid=$(id -u))"
echo "REPO_DIR=$REPO_DIR"

# ---------- 步骤 1：基础系统工具 ----------
log "[1/9] 安装基础系统工具"
sudo apt-get update
sudo apt-get install -y ca-certificates curl gnupg lsb-release unzip tar wget git
for c in curl wget git unzip tar; do need_cmd "$c"; done
log "[1/9] 基础工具就绪"

# ---------- 步骤 2：Docker Engine + Compose v2 ----------
log "[2/9] 安装 Docker Engine + Compose v2"
if ! command -v docker >/dev/null 2>&1; then
  sudo install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/debian/gpg | sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg
  sudo chmod a+r /etc/apt/keyrings/docker.gpg 2>/dev/null || true
  echo \
    "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/debian \
    $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | \
    sudo tee /etc/apt/sources.list.d/docker.list > /dev/null
  sudo apt-get update
  sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
sudo usermod -aG docker "$USER" 2>/dev/null || true
newgrp docker 2>/dev/null || true
need_cmd docker
need_cmd docker
docker compose version >/dev/null 2>&1 || { err "docker compose 不可用"; exit 1; }
log "[2/9] Docker 就绪: $(docker --version) / $(docker compose version)"

# ---------- 步骤 3：Go ----------
log "[3/9] 安装 Go $GO_VERSION"
if ! command -v go >/dev/null 2>&1 || ! go version | grep -qE "go$GO_VERSION|go1\.2[4-9]\."; then
  GO_ARCHIVE="go${GO_VERSION}.linux-amd64.tar.gz"
  curl -fsSL "https://go.dev/dl/${GO_ARCHIVE}" -o "/tmp/${GO_ARCHIVE}"
  sudo rm -rf /usr/local/go
  sudo tar -C /usr/local -xzf "/tmp/${GO_ARCHIVE}"
  rm -f "/tmp/${GO_ARCHIVE}"
fi
sudo tee /etc/profile.d/99-shiphelm-go.sh >/dev/null <<'EOF'
export PATH=$PATH:/usr/local/go/bin
export GOPATH="${GOPATH:-$HOME/go}"
export PATH=$PATH:$GOPATH/bin
EOF
export PATH=$PATH:/usr/local/go/bin
need_cmd go
log "[3/9] Go 就绪: $(go version)"

# ---------- 步骤 4：Node.js + pnpm ----------
log "[4/9] 安装 Node.js $NODE_MAJOR.x LTS 与 pnpm"
if ! command -v node >/dev/null 2>&1 || ! node --version | grep -qE "^v2[0-9]\."; then
  curl -fsSL "https://deb.nodesource.com/setup_${NODE_MAJOR}.x" | sudo -E bash -
  sudo apt-get install -y nodejs
fi
if ! command -v pnpm >/dev/null 2>&1; then
  sudo npm install --global pnpm@latest
fi
export PATH=$PATH:$(npm config get prefix 2>/dev/null)/bin
need_cmd node
need_cmd pnpm
log "[4/9] Node/pnpm 就绪: $(node --version) / $(pnpm --version)"

# ---------- 步骤 5：magpie（已装则跳过；未装时不阻断） ----------
log "[5/9] 检查 magpie"
if command -v magpie >/dev/null 2>&1; then
  log "magpie 已安装: $(magpie --version 2>/dev/null || true)"
else
  if [ "$INSTALL_MAGPIE" = "1" ]; then
    log "magpie 未安装，且未提供官方安装命令，跳过（请按 magpie 官方文档手动安装）"
  else
    log "magpie 未安装，跳过（设置 INSTALL_MAGPIE=1 可尝试安装）"
  fi
fi

# ---------- 步骤 6：可选迁移 Docker 存储到 /data ----------
if [ "$MIGRATE_DOCKER_ROOT" = "1" ] && [ -d /data ]; then
  log "[6/9] 迁移 Docker data-root 与 containerd root 到 /data"
  sudo mkdir -p /data/docker /data/containerd /etc/docker
  sudo tee /etc/docker/daemon.json >/dev/null <<'EOF'
{
  "data-root": "/data/docker",
  "log-driver": "json-file",
  "log-opts": {
    "max-size": "10m",
    "max-file": "3"
  }
}
EOF
  sudo systemctl stop docker docker.socket containerd 2>/dev/null || true
  sudo cp -a /var/lib/containerd/. /data/containerd/ 2>/dev/null || true
  sudo find /var/lib/containerd -mindepth 1 -delete 2>/dev/null || true
  sudo sed -i 's|^#root = "/var/lib/containerd"|root = "/data/containerd"|' /etc/containerd/config.toml
  sudo systemctl start containerd docker
  docker info --format 'DockerRootDir={{.DockerRootDir}} StorageDriver={{.Driver}}'
  log "[6/9] Docker 存储已迁移至 /data"
else
  log "[6/9] 跳过 Docker 存储迁移 (MIGRATE_DOCKER_ROOT=$MIGRATE_DOCKER_ROOT)"
fi

# ---------- 步骤 7：系统调优 ----------
log "[7/9] 系统内核与文件句柄调优"
sudo tee /etc/sysctl.d/99-shiphelm-dev.conf >/dev/null <<'EOF'
fs.inotify.max_user_watches=524288
fs.inotify.max_user_instances=512
EOF
sudo sysctl --system 2>/dev/null || /usr/sbin/sysctl --system 2>/dev/null || true
sudo tee /etc/security/limits.d/99-nofile.conf >/dev/null <<'EOF'
* soft nofile 65536
* hard nofile 524288
EOF
sudo tee /etc/profile.d/99-nofile.sh >/dev/null <<'EOF'
ulimit -n 65536 2>/dev/null || true
EOF
log "[7/9] 调优完成"

# ---------- 步骤 8：拉取仓库 + pnpm install ----------
log "[8/9] 拉取仓库并安装 JS/TS 依赖"
mkdir -p /data/home
if [ ! -d "$REPO_DIR/.git" ]; then
  git clone "$REPO_URL" "$REPO_DIR"
fi
cd "$REPO_DIR"
git checkout main 2>/dev/null || true
git pull --ff-only 2>/dev/null || true
pnpm install --frozen-lockfile
log "[8/9] 仓库就绪: $REPO_DIR，pnpm 依赖已安装"

# ---------- 步骤 9：启动中间件 + 全栈冒烟 ----------
log "[9/9] 启动 PostgreSQL 16 + Redis 7，并做全栈冒烟"
cd "$REPO_DIR"
cp -n .env.example .env 2>/dev/null || true
docker compose up -d --wait postgres redis
docker compose exec -T postgres pg_isready -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-shiphelm}"
docker compose exec -T redis redis-cli ping

# Go 后端构建检查
GOMAXPROCS=2 go -C apps/backend build ./...
log "Go 后端 build 通过"

# 前端类型检查
pnpm typecheck
log "前端 typecheck 通过"

# MCP 类型检查
pnpm --filter mcp-server exec tsc --noEmit
log "MCP typecheck 通过"

# 后端冒烟（Outer :3460）
NACOS_ENABLED=false go -C apps/backend run . -- -f etc/aicp-local.yaml &
BACKEND_PID=$!
sleep 6
curl -fsS http://127.0.0.1:3460/ping && echo "backend /ping OK"
curl -fsS http://127.0.0.1:3460/api/auth/providers && echo "backend /api/auth/providers OK"
kill "$BACKEND_PID" 2>/dev/null || true
wait "$BACKEND_PID" 2>/dev/null || true

echo "===== ShipHelm 云主机开发环境搭建完成 ====="
echo "建议后续："
echo "  - 编辑 $REPO_DIR/.env，设置 POSTGRES_PASSWORD 与 SHIPHELM_JWT_SECRET"
echo "  - 遵循根 AGENTS.md：worktree 开发，GOMAXPROCS=2 go test -p 1 运行测试"
