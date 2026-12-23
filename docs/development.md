# 开发指南

ShipHelm 是多语言、多应用仓库。开始修改前阅读根和目标模块的 `AGENTS.md`，再使用该模块入口中的实际命令。下面列出的命令来自当前脚本定义；它们不代表干净公开环境已可构建。

## 常用入口

- 仓库根 `package.json` 提供开发脚本；根 `pnpm-workspace.yaml` 管理 `apps/*` workspace。
- Go 应用各自维护 `go.mod`，共享包在 `packages/*`。
- 根 `docker-compose.yml` 用于当前本地组合；镜像基础层仍含私有地址，公开环境不能直接依赖它。
- Backend 本地文件配置为 `apps/backend/etc/aicp-local.yaml`；需要禁用 Nacos 时显式设置 `NACOS_ENABLED=false`。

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

Windows 构建命令目前用于重现/跟踪平台支持缺口，仓库中仍有 Unix 专属实现；在相关技术债关闭前，不能视为应当通过的检查。

Frontend（在 `apps/frontend`）：

```bash
pnpm exec tsc --noEmit
pnpm lint
pnpm test:ui
pnpm test:activity
pnpm test:node <路径>
pnpm test:task-management
```

Frontend 当前 `build` 脚本会运行 `scripts/sync-product-knowledge.mjs`，并且依赖私有包。公开构建门禁尚未建立；不要把成功的内部构建当作公开冷启动证据。

MCP Server（在 `apps/mcp-server`）：

```bash
pnpm typecheck
pnpm build
pnpm test
```

## 本地 Compose

仓库根 `make dev` 会执行 `docker compose up --build -d`；`make down` 停止服务，`make clean` 会删除 Compose 卷和镜像。Compose 只挂载 V001 数据库初始化脚本，并把 Backend Inner 端口映射到宿主机；其中镜像基础层也是私有的。因此它只代表现有开发组合，当前不构成可公开发布的自托管安装流程。

## 验证纪律

- 按风险选择现有模块检查；Backend 等重型 Go 测试限核串行运行，不并发执行多套全量测试。
- 跨端改动验证契约的所有消费端，不能只验证一个应用可以编译。
- 记录实际执行命令和结果；未执行项说明原因，不推断通过。
- 文档与纯规则改动检查链接和格式即可，不为其新增运行时代码测试。
