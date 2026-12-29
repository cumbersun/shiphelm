# ShipHelm 云主机开发环境 agent 可执行搭建文档

本文档面向 agent 在**新云主机**（Debian / Ubuntu）上从零准备 ShipHelm v0.1 开发环境的所有依赖，并可**逐条执行**。每一步都给出可直接粘贴的 shell 命令、预期输出与验证方式。

适用范围：`apps/backend`（Go）、`apps/frontend`（Node/pnpm）、`apps/mcp-server`（Node/pnpm）、`apps/local-gateway`（Go）、`packages/*`（Go）、Docker Compose 中间件（PostgreSQL 16 + Redis 7）。

## 0. 前提条件

- 以普通用户登录，且该用户拥有 `sudo` 权限（或能以 root 执行）。
- 主机能访问公网（拉取 Docker 镜像、Go/Node 模块、magpie）。
- 建议磁盘：系统盘 ≥ 20 GiB，或有独立数据盘可挂至 `/data`（Docker 镜像与构建缓存建议放 `/data`）。

## 1. 环境诊断（先查已装什么，缺什么装什么）

在目标主机执行：

```bash
set -e
echo "=== OS ==="; cat /etc/os-release | head -5
echo "=== 工具链 ==="; command -v go docker node pnpm magpie git curl wget unzip tar python3 sudo
echo "=== 版本 ==="; go version 2>/dev/null || true; docker --version 2>/dev/null || true; docker compose version 2>/dev/null || true; node --version 2>/dev/null || true; pnpm --version 2>/dev/null || true; magpie --version 2>/dev/null || true; python3 --version 2>/dev/null || true
echo "=== 用户与权限 ==="; id; groups
echo "=== 磁盘 ==="; df -h / /data 2>/dev/null || df -h /
```

**判定规则**：`command -v` 有输出即已安装，缺失项进入对应步骤安装；`docker` 与 `docker compose` 必须都可用；Go 建议 ≥ 1.24.0，Node 建议 ≥ 20 LTS，pnpm 建议 ≥ 10。

## 2. 安装基础系统工具

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl gnupg lsb-release unzip tar wget git
```

验证：

```bash
command -v curl wget git unzip tar
```

## 3. 安装 Docker Engine + Compose v2

按官方 apt 源安装（不使用旧版独立 `docker-compose`）：

```bash
# 添加 Docker 官方 GPG 密钥与 apt 源
sudo install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/debian/gpg | sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg
sudo chmod a+r /etc/apt/keyrenders/docker.gpg 2>/dev/null || true

echo \
  "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/debian \
  $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | \
  sudo tee /etc/apt/sources.list.d/docker.list > /dev/null

sudo apt-get update
sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin

# 将当前用户加入 docker 组，避免每次都用 sudo
sudo usermod -aG docker "$USER"
newgrp docker
```

验证：

```bash
docker --version
docker compose version
docker run --rm hello-world
```

预期：`docker --version` 显示 Engine 版本；`docker compose version` 显示 Compose 插件版本；`hello-world` 能正常拉取并运行。

> 若主机系统盘较小（如 `/` 仅 16 GiB），建议继续执行步骤 7，将 Docker data-root 与 containerd root 迁移到 `/data`。

## 4. 安装 Go（≥ 1.24.0）

```bash
GO_VERSION="1.24.4"
GO_ARCHIVE="go${GO_VERSION}.linux-amd64.tar.gz"
curl -fsSL "https://go.dev/dl/${GO_ARCHIVE}" -o "/tmp/${GO_ARCHIVE}"
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf "/tmp/${GO_ARCHIVE}"
rm -f "/tmp/${GO_ARCHIVE}"

# 写入环境变量（对登录 shell 生效）
sudo tee /etc/profile.d/99-shiphelm-go.sh >/dev/null <<'EOF'
export PATH=$PATH:/usr/local/go/bin
export GOPATH="${GOPATH:-$HOME/go}"
export PATH=$PATH:$GOPATH/bin
EOF
export PATH=$PATH:/usr/local/go/bin
```

验证：

```bash
bash -lc 'go version'
```

预期：`go version go1.24.4 linux/amd64`（或更高）。

## 5. 安装 Node.js（≥ 20 LTS）与 pnpm

```bash
# NodeSource Node 22 LTS
curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -
sudo apt-get install -y nodejs

# pnpm（仓库锁定 pnpm 10.x / 12.x，以根 pnpm-lock.yaml 为准）
sudo npm install --global pnpm@latest
```

验证：

```bash
bash -lc 'node --version && pnpm --version'
```

预期：Node ≥ v20，pnpm ≥ 10。

## 6. 安装 magpie（可选，已装则跳过）

magpie 用于本机 AI 编码 CLI 调度。若主机已安装则直接跳过：

```bash
if command -v magpie >/dev/null 2>&1; then
  echo "magpie 已安装: $(magpie --version 2>/dev/null || true)"
else
  echo "magpie 未安装，请按官方文档手动安装，或设置 MAGPIE_SKIP=1 跳过"
  # 占位：官方安装命令以 magpie 官方文档为准，此处不猜测 URL
  exit 0
fi
```

验证：

```bash
magpie --version
```

预期：输出版本号（如 `magpie 0.1.x`）。

## 7. 可选：将 Docker 存储迁移到 `/data`（小系统盘主机强烈建议）

Docker 29 默认使用 containerd snapshotter，必须**同时**迁移 Docker `data-root` 与 containerd `root`，否则镜像仍占系统盘。

```bash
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
```

验证：

```bash
docker info --format 'DockerRootDir={{.DockerRootDir}} StorageDriver={{.Driver}}'
grep -n '^root =' /etc/containerd/config.toml
```

预期：`DockerRootDir=/data/docker`，`containerd` 配置含 `root = "/data/containerd"`。

## 8. 系统调优（Vite / Vitest / Go 测试常用）

```bash
sudo tee /etc/sysctl.d/99-shiphelm-dev.conf >/dev/null <<'EOF'
fs.inotify.max_user_watches=524288
fs.inotify.max_user_instances=512
EOF
sudo sysctl --system

sudo tee /etc/security/limits.d/99-nofile.conf >/dev/null <<'EOF'
* soft nofile 65536
* hard nofile 524288
EOF
sudo tee /etc/profile.d/99-nofile.sh >/dev/null <<'EOF'
ulimit -n 65536 2>/dev/null || true
EOF
```

验证：

```bash
/usr/sbin/sysctl fs.inotify.max_user_watches fs.inotify.max_user_instances 2>/dev/null || sudo sysctl fs.inotify.max_user_watches fs.inotify.max_user_instances
bash -lc 'ulimit -n'
```

## 9. 拉取仓库并安装 JS/TS 依赖

```bash
REPO_DIR="/data/home/shiphelm"
mkdir -p /data/home
if [ ! -d "$REPO_DIR/.git" ]; then
  git clone https://github.com/cumbersun/shiphelm.git "$REPO_DIR"
fi
cd "$REPO_DIR"
git checkout main
git pull --ff-only

# 冻结锁文件安装公开 JS/TS 依赖（apps/frontend + apps/mcp-server）
pnpm install --frozen-lockfile
```

> 若为私有仓库或需认证，先执行 `gh auth login`（GitHub CLI）并配置 `gh auth setup-git`。

验证：

```bash
ls node_modules >/dev/null && echo "pnpm install OK"
ls pnpm-lock.yaml pnpm-workspace.yaml >/dev/null && echo "锁文件存在"
```

## 10. 准备环境变量 `.env`

```bash
cd "$REPO_DIR"
cp .env.example .env
# 至少修改以下两项（切勿提交 .env）：
#   POSTGRES_PASSWORD=<高强度密码>
#   SHIPHELM_JWT_SECRET=$(openssl rand -hex 32)
```

## 11. 启动中间件（PostgreSQL 16 + Redis 7）并验证

```bash
cd "$REPO_DIR"
docker compose up -d --wait postgres redis
```

验证：

```bash
docker compose ps postgres redis
docker compose exec -T postgres pg_isready -U postgres -d shiphelm
docker compose exec -T redis redis-cli ping
```

预期：`postgres` 返回 `accepting connections`，`redis` 返回 `PONG`。

## 12. 全栈验收（agent 可执行收口）

```bash
cd "$REPO_DIR"

# Go 后端构建检查（限核，避免小机 OOM）
GOMAXPROCS=2 go -C apps/backend build ./...

# 前端类型检查
pnpm typecheck

# MCP 类型检查
pnpm --filter mcp-server exec tsc --noEmit

# 启动后端（Outer :3460）并做冒烟
NACOS_ENABLED=false go -C apps/backend run . -- -f etc/aicp-local.yaml &
BACKEND_PID=$!
sleep 5
curl -fsS http://127.0.0.1:3460/ping && echo "backend ping OK"
curl -fsS http://127.0.0.1:3460/api/auth/providers && echo "auth providers OK"
kill "$BACKEND_PID" 2>/dev/null || true
```

预期：`go build` 无错误；`pnpm typecheck` 无错误；`/ping` 返回成功；`/api/auth/providers` 返回提供商列表。

## 13. 常用验证命令清单（agent 回归用）

```bash
go version
docker --version && docker compose version
node --version && pnpm --version
magpie --version 2>/dev/null || true
docker compose ps postgres redis
curl -fsS http://127.0.0.1:3460/ping
```

## 14. 交接摘要

执行完步骤 1–12 后，新云主机已具备：
- Docker Engine + Compose v2，并能拉起 `postgres:16`、`redis:7`
- Go ≥ 1.24.0（用于 `apps/backend`、`apps/local-gateway`、`packages/*`）
- Node ≥ 20 + pnpm（用于 `apps/frontend`、`apps/mcp-server`，已 `pnpm install --frozen-lockfile`）
- magpie（若已安装）
- 仓库代码位于 `/data/home/shiphelm`，分支 `main`
- `.env` 已配置，中间件运行，后端 `/ping` 可通

后续开发请遵循根 `AGENTS.md` 的 worktree 模式与 `GOMAXPROCS=2 go test -p 1` 测试资源约束。
