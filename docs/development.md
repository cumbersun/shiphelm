# 开发指南

ShipHelm 是多语言、多应用仓库。开始修改前阅读根和目标模块的 `AGENTS.md` 与 [贡献指南](../CONTRIBUTING.md)，再使用该模块入口中的实际命令。面向外部用户的自托管安装与配置请见 [自托管部署指南](self-hosting.md)。如使用 Instabox Free 云端开发机，请优先阅读 [Instabox 开发环境搭建手册](instabox-dev-setup.md)。

## 开发机环境

| 工具 | 版本/用途 | 是否必需 |
| --- | --- | --- |
| Git | 拉取、提交和分支协作 | 必需 |
| GitHub CLI（`gh`） | 登录 private 仓库；HTTPS credential helper | 推荐 |
| Go | `apps/backend` 与 `apps/local-gateway` 的 module 声明要求 Go 1.24.0 | 修改或构建 Go 应用时必需 |
| Node.js | 建议 Node 22 LTS；MCP package 要求 Node >=20 | 修改 Frontend 或 MCP 时必需 |
| pnpm | 仓库 Docker 构建脚本使用 pnpm 10.12.4 | 修改 JS/TS 应用时必需 |
| GNU Make + Bash | 根 `Makefile` 声明 `/bin/bash`（标准 Linux/Bash 环境直接可用） | 使用 `make` 目标时必需 |
| Docker Engine + Compose v2 | 本地启动容器化依赖或 Compose | 选择容器运行依赖时必需 |

安装包版本以仓库声明为准；Node 可从 [Node.js 下载页](https://nodejs.org/en/download)安装，Go 从[官方安装页](https://go.dev/doc/install)安装，Docker 依据目标发行版使用[官方 Engine 安装指南](https://docs.docker.com/engine/install/)。Linux Compose 使用 `docker compose` 插件，不需要旧版独立 `docker-compose`。

pnpm 可用 Node 自带的 npm 安装项目使用的版本：

```bash
npm install --global pnpm@10.12.4
```

GitHub HTTPS 登录可用 `gh auth login`，登录后运行 `gh auth setup-git` 配置 Git 凭据帮助器。GitHub CLI 的官方登录方式见[文档](https://docs.github.com/en/github-cli/github-cli/authenticating-with-github-cli)。

常用版本核对：

```bash
git --version
go version
node --version
pnpm --version
docker version
docker compose version
gh auth status
```

## 本地依赖服务

Backend 主依赖为 PostgreSQL 16 和 Redis 7。根 Compose 可只启动这两个服务：

```bash
docker compose up -d postgres redis
```

Compose 现含一次性 `migrate` 服务，在 postgres healthy 后自动执行 `scripts/sql/shiphelm/migrate.py`。MongoDB 由 Backend 按功能配置启用，当前 Compose 未包含它；只有开发对应 Topic/协作等功能时才需要单独准备。

## 常用入口

- 仓库根 `package.json` 提供开发脚本；根 `pnpm-workspace.yaml` 收敛管理 v0.1 首发 JS/TS 包（`apps/frontend`、`apps/mcp-server`）并由根 `pnpm-lock.yaml` 冻结公开依赖。
- Go 应用各自维护 `go.mod`，共享包在 `packages/*`。
- 根 `docker-compose.yml` 已全部使用公开基础镜像（Backend：`golang:1.24-alpine` + `alpine:3.21`；Frontend：`node:22-alpine` + `nginx:1.28-alpine`），`docker compose up --build -d` 默认拉起全栈服务（`postgres`、`redis`、`migrate`、`api`、`web`）。
- Backend 本地文件配置为 `apps/backend/etc/aicp-local.yaml`；需要禁用 Nacos 时显式设置 `NACOS_ENABLED=false`。

## 构建磁盘保护

根目录的 `make build`、`make frontend-build`、`make mcp-install`、`make mcp-build`、`make mcp-test`、`make mcp-typecheck`、`make dev` 和 `make rebuild` 通过 [with-build-space.py](../scripts/shiphelm/with-build-space.py) 执行。用户主目录位于 `/data/home` 下且 `/data` 为独立挂载点时启用空间检查。其他环境直接执行原命令。

脚本在启动命令前检查 `/data` 和 `/var/tmp` 所在文件系统的可用空间。任一文件系统低于 **1.5 GiB** 时，尝试回收对应的构建缓存：

| 空间不足的位置 | 自动清理动作 |
| --- | --- |
| `/var/tmp` 所在文件系统 | 用 `go clean -cache` 清理当前用户的专用缓存 `/var/tmp/shiphelm-build-<UID>/go-cache`。各 worktree 的受保护命令默认共享该目录。显式设置的 `GOCACHE` 仍用于构建。 |
| `/data` | 仅当本机 Docker daemon 的数据目录位于 `/data` 下时，通过本机 Unix socket 执行 `docker builder prune --force`，清理可回收构建缓存。 |

受保护的命令持共享锁，可以并行执行。清理前获取同一用户的独占锁，等待正在执行的受保护命令完成。清理后重新检查空间，任一文件系统仍低于 **1.5 GiB** 时返回退出码 1，原命令不会启动。自动清理的范围仅限表中两类构建缓存。检查发生在命令启动前，构建期间的空间增长由实际任务决定。

直接运行 Go 测试或 pnpm 安装时，可以在仓库根目录显式使用同一入口。

```bash
GOMAXPROCS=2 python3 scripts/shiphelm/with-build-space.py go -C apps/backend test -p 1 ./...
python3 scripts/shiphelm/with-build-space.py pnpm install
```

若清理后仍触发拦截，可用 `df -h /data /var/tmp` 核对报错位置，并用 `docker system df` 查看 Docker 可回收空间。

## 检查命令

Backend（在 `apps/backend`）：

```bash
GOMAXPROCS=2 go test -p 1 -count=1 ./internal/<pkg>
GOMAXPROCS=2 go test -p 1 -count=1 ./...
```

Local Gateway（在 `apps/local-gateway`）：

```bash
GOMAXPROCS=2 go test -p 1 -count=1 ./...
GOOS=linux GOARCH=amd64 go build ./...
GOOS=windows GOARCH=amd64 go build ./...
```

`GOOS=linux` 与 `GOOS=windows` 跨平台编译及平台受保护凭据存储（Linux Secret Service / Windows DPAPI）均已在 `S3-5` 闭合。Gateway 的真实执行需要本机安装所选 AI CLI（例如 Claude Code / Codex CLI），但日常 Backend/Web 开发与独立 MCP 使用不依赖 Gateway。

Frontend（在 `apps/frontend`）：

```bash
pnpm typecheck
pnpm test:ui
pnpm test:activity
pnpm test:task-management
pnpm test:node <路径>
pnpm exec vitest run --config vitest.<domain>.config.ts
```

- **静态检查与 `lint` 状态**：`apps/frontend` 尚未引入 ESLint 依赖与配置文件，`package.json` 已清理失效的 `eslint` 脚本；当前统一使用 `pnpm typecheck`（`tsc --noEmit`）进行类型与静态检查。
- **专项 Vitest 配置路由**：除 `package.json` 已暴露的 `test:ui`（`vitest.config.ts`）、`test:activity`、`test:task-management` 外，其余领域专项配置统一存放在 `apps/frontend/vitest.<domain>.config.ts`（可用 `ls vitest.*.config.ts` 查看），按需通过 `pnpm exec vitest run --config vitest.<domain>.config.ts` 运行。
- **公开构建门禁**：`TD-02` 已在 Stage 2（`S2-4d`）关闭，在干净公开环境可执行 `pnpm install --frozen-lockfile && NODE_OPTIONS="--max-old-space-size=4096" pnpm --filter frontend build`（`tsc && vite build`）。完整按改动类型路由见 [apps/frontend/AGENTS.md](../apps/frontend/AGENTS.md)。

MCP Server（在 `apps/mcp-server`）：

```bash
pnpm typecheck
pnpm build
pnpm test
```

## 本地 Compose

全栈自托管冷启动（含自动迁移、Backend 与 Web）：

```bash
cp .env.example .env   # 并修改 POSTGRES_PASSWORD / SHIPHELM_JWT_SECRET
docker compose up --build -d
curl -fsS http://127.0.0.1:3460/ping
curl -fsS http://127.0.0.1:3460/api/auth/providers
curl -fsSI http://127.0.0.1/ | head -n 5
```

`migrate` 成功退出后 `api` 才启动，随后 `web` 就绪；默认库名为 `shiphelm`；Backend Inner `:9580` 默认不映射到宿主机（需要时仅可改为 `127.0.0.1:9580:9580`）。登录配置、管理员初始化与完整部署步骤见 [自托管部署指南](self-hosting.md)。`make clean` 会删除 Compose 卷和镜像。

## 公开卫生检查与 Git Hooks

仓库提供本地与 CI 复用的卫生守卫脚本 [check-hygiene.py](../scripts/shiphelm/check-hygiene.py)（由 [pr-checks.yml](../.github/workflows/pr-checks.yml) 同步调用），覆盖敏感凭据模式、禁止提交产物路径（`publish-artifacts/`、`apps/local-gateway/local-gateway`）、Markdown 相对链接与 Mermaid `<br>` 拦截，以及 `packages/*` 反向导入检查：

```bash
# 检查当前全部未提交改动（默认模式）
python3 scripts/shiphelm/check-hygiene.py --all-changed

# 检查暂存区文件
python3 scripts/shiphelm/check-hygiene.py --staged

# 按提交区间检查（与 PR CI 一致）
python3 scripts/shiphelm/check-hygiene.py --base origin/main --head HEAD

# 检查指定文件或全量 packages/* 依赖边界
python3 scripts/shiphelm/check-hygiene.py --files docs/README.md docs/development.md
python3 scripts/shiphelm/check-hygiene.py --check-packages-boundary
```

推荐在仓库根目录启用本地 Git Hooks，在提交前自动拦截卫生与提交信息问题：

```bash
git config core.hooksPath .githooks
```

- [pre-commit](../.githooks/pre-commit)：对暂存文件自动执行 `python3 scripts/shiphelm/check-hygiene.py --staged`。
- [commit-msg](../.githooks/commit-msg)：校验提交标题符合 Conventional Commits 格式（自动放行 `Merge ` 与 `Revert `）。

## 验证纪律

- 按风险选择现有模块检查；Backend 等重型 Go 测试限核串行运行，不并发执行多套全量测试。
- 跨端改动验证契约的所有消费端，不能只验证一个应用可以编译。
- 记录实际执行命令和结果；未执行项说明原因，不推断通过。
- 文档与纯规则改动检查链接和格式即可，不为其新增运行时代码测试。
