# 架构概览

本页描述当前仓库中的应用和连接关系。它不代表开源发布已经就绪；当前仍处于开源改造前期，公开部署和自托管闭环见[路线图](../roadmap.md)及[技术债务](../technical-debt.md)。

## 核心运行拓扑

```mermaid
flowchart LR
  Browser[浏览器] --> Web[Frontend]
  Web -->|HTTP /api/*| Outer[Backend Outer :3460]
  Web -->|本机 HTTP / WS| Gateway[Local Gateway 127.0.0.1:18082]
  Gateway -->|设备 WS / internal API| Inner[Backend Inner :9580]
  IDE[IDE / MCP 客户端] -->|stdio MCP| MCP[MCP Server]
  MCP -->|HTTP /internal/v1/*| Inner
  Outer --> PG[(PostgreSQL)]
  Outer --> Redis[(Redis)]
  Outer --> Mongo[(MongoDB，可选配置)]
  Inner --> PG
  Inner --> Redis
```

Backend 在同一进程中装配 Outer 和 Inner 两个 HTTP Server。Outer 承载 Web 会话和业务 API；Inner 承载 MCP、设备及内部服务接口。它们使用不同端口，但 Inner 仍须通过部署网络边界限制访问，不能因端口分开而视作已安全隔离。

Local Gateway 作为用户机器上的常驻进程，只应监听 loopback。它连接浏览器本机接口，也以设备身份连接 Backend。MCP Server 是 stdio 进程，由 IDE 或其他 MCP 客户端启动，通过 HTTP 调用 Backend。

## 模块边界

- `apps/backend/`：Go 业务服务、认证和权限、数据库访问、Web API、设备连接及内部 API。路由真源为 [`internal/handler/routes.go`](../../apps/backend/internal/handler/routes.go)，装配入口为 [`internal/svc/service_context.go`](../../apps/backend/internal/svc/service_context.go)，公开自托管默认配置（开源 Profile）为 [`etc/shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml)（默认关闭 Nacos 与全部 B 组企业集成，并默认停用管理员历史排期回填 Worker 及 `/api/admin/requirements/scheduling-backfill-jobs*` 入口，日常需求排期与资源日历不受影响；启动期强制校验拒绝危险认证调试旁路，确保零非预期外部出站；保留能力与 GitHub OAuth 仅在显式配置后启用，认证设计见[认证与会话架构](auth.md)）。Gateway 设备绑定与撤销闭环位于 [`internal/gatewaydevice/`](../../apps/backend/internal/gatewaydevice/) 与 [`internal/platformws/`](../../apps/backend/internal/platformws/)：Outer 提供需已验会话的设备列表/撤销接口，Inner 提供一次性票据换绑与 Platform WS 连接；设备撤销通过 `RevokeNotifier` 与 Redis 广播通道即时断开活跃 WS 连接；共享契约 `packages/local-conversation-contract` 中 `Platform` 为字符串字段，无需共享枚举迁移。
- `apps/frontend/`：React + TypeScript Web 工作台。页面、API、UI 原语和状态管理入口见 [`entry.md`](../../apps/frontend/entry.md)。已完成公开依赖收敛（移除 `@gate/*` 私有包并冻结根 `pnpm-lock.yaml`）与公开容器镜像构建（[`Dockerfile`](../../apps/frontend/Dockerfile) 使用 `node:22-alpine` + `nginx:1.28-alpine`，[`nginx.conf`](../../apps/frontend/nginx.conf) 仅将 `/api/` 与 `/api/realtime/` 反代至 `api:3460`，不代理 Inner `:9580`）。
- `apps/local-gateway/`：本机 CLI（`shiphelm-gateway`，默认状态目录 `~/.shiphelm-gateway`）、loopback 服务（仅绑定 `127.0.0.1`、精确 Origin 校验与空 `BackendURL`/`SharedSecret` fail-closed）、会话执行、设备 WebSocket 与跨平台受保护凭据存储；公开自托管示例配置见 [`etc/gateway.example.yaml`](../../apps/local-gateway/etc/gateway.example.yaml)。系统调用差异通过 `*_unix.go` / `*_windows.go` build tags 分层（文件锁、符号链接/重解析点防护、进程组/Windows Job Object 清理），设备凭据由 [`internal/conversation/device/`](../../apps/local-gateway/internal/conversation/device/) 按平台适配（Linux Secret Service 优先 + `0600` 受保护回退、Windows DPAPI），服务端撤销（`401` / WS `4003`）在 [`internal/conversation/platformclient/`](../../apps/local-gateway/internal/conversation/platformclient/) 与 [`internal/conversation/supervisor/`](../../apps/local-gateway/internal/conversation/supervisor/) 触发停止重连、清除本地凭据与拒绝新任务闭环；Linux/Windows 实机验收与剩余收口见[技术债务](../technical-debt.md)。
- `apps/mcp-server/`：轻量 stdio MCP 适配器。当前注册四项 `platform_*` 工具，名称和后端请求以 [`src/tools/`](../../apps/mcp-server/src/tools/) 和 [`backend-client.ts`](../../apps/mcp-server/src/client/backend-client.ts) 为准；客户端启动期强制校验 `SHIPHELM_MCP_TOKEN`（兼容别名 `MCP_TOKEN`）与 `BACKEND_URL`（fail-closed），对所有请求统一携带 `Authorization: Bearer <token>` 并对 `401`/`403`/不可达返回脱敏可读错误（stdout/stderr 零凭据泄露）；Backend Inner 四项对应路由（`/internal/v1/tasks/:task_id*` 与 `/internal/v1/skills/:skill_id/content`）强制校验独立 MCP 个人凭据与空间隔离，凭据管理由 Outer `/api/mcp/tokens*` 提供（Web 管理页见 `S3-6`）。
- `packages/*`：跨应用共享契约和通用库，不依赖 `apps/*`。Backend、Gateway、MCP 对共享契约的改动须同步检查所有消费端。
- `apps/desktop`、`apps/console`、`apps/agent-mcp`、`apps/data-platform`、`apps/event-consumer`：已迁入源码但不在 v0.1 默认启用范围，除非任务明确指派，不扩大首发改动到这些应用。

## 数据与部署

- PostgreSQL 是核心业务库；Backend 当前使用单主库配置，生成模型与 GORM 共用底层连接池。入口见 [`PGConf`](../../apps/backend/internal/config/pgconf.go)。
- Redis 支持会话、缓存和分布式协作。MongoDB 由 Backend 配置按需启用，不是当前根 Compose 启动的服务。
- 根 [`docker-compose.yml`](../../docker-compose.yml) 是本地开发/自托管组合，默认 `docker compose up -d` 即可启动全部 5 个服务（`postgres`、`redis`、`migrate`、`api`、`web`）。`api` 与 `web` 镜像均已基于官方公开基础镜像构建，`migrate` 一次性服务在 PostgreSQL healthy 后自动执行迁移，`web`（`80:80`）经 nginx 将 `/api/` 与 `/api/realtime/` 反代至 `api:3460`，Inner `:9580` 仅监听 `api` 容器自身 `127.0.0.1:9580` 且默认不发布到宿主机；同机运行独立 MCP Server 或 Local Gateway 时，可显式叠加 [`deploy/local-inner/docker-compose.yml`](../../deploy/local-inner/docker-compose.yml)（与 `api` 共享网络命名空间的白名单 Nginx sidecar，宿主机仅绑定 `127.0.0.1:9580 -> 19580`）；它仍不是面向公网的生产部署方案。
- [公开 PostgreSQL 16 迁移](../../scripts/sql/shiphelm/README.md)通过清单保留历史迁移校验和，并排除历史排期回填表 `requirement_scheduling_backfill_jobs`（与开源 Profile 默认停用对齐）。迁移 `021` 补齐 `bug_business`（缺陷与协作业务线关系），迁移 `022` 补齐 `view_spaces`（查询视图与空间关联，主键 `(view_id, space_id)`、级联删除外键与 `space_id` 反向索引），迁移 `023` 为内置默认产品模板（`prd-rnd` v1，`START` 阶段）补齐预完成起点节点 `start_1`（`skip_task_generation = true`，保留 `P1`/`P2`/`P3` 且不覆盖自定义模板或已实例化需求），使 Backend 创建产品需求时能将唯一的 `REQUIREMENT_INFO_REVIEW` 审查工作项挂载于 `start_1`（见 [`review/constants.go`](../../apps/backend/internal/review/constants.go) 与 [`requirement_review_integration.go`](../../apps/backend/internal/logic/requirement_review_integration.go)）。
- Bug 列表按 `bugs.space_id` 判定显式归属。历史 Bug 的 `space_id` 为空时，列表根据主业务线、协作业务线或关联需求的业务线匹配空间。该空间条件与调用者权限范围共同生效，见 [Backend 查询模型](../../apps/backend/internal/model/bugs_model.go)。
- [公开迁移与对账说明](../../scripts/sql/shiphelm/README.md#verification)提供默认产品模板 `start_1` 回归、`bug_business` / `view_spaces` 局部 PG16 定向验收和发布级全库对账入口。

## 契约修改入口

跨端契约变更至少检查以下两端：

- Web ↔ Backend：[`routes.go`](../../apps/backend/internal/handler/routes.go) 与 [`apps/frontend/src/api/`](../../apps/frontend/src/api/)。
- Web ↔ Gateway ↔ Backend：[`local-conversation-contract`](../../packages/local-conversation-contract/)。
- MCP ↔ Backend：[`backend-client.ts`](../../apps/mcp-server/src/client/backend-client.ts) 与 Backend 对应 `/internal/v1/` 路由。

具体任务前应阅读目标目录及父目录链上的 `AGENTS.md`；不要在此重复模块规则或完整路由表。

Gateway 多环境切换的显式信任映射与双端一致性校验见 [Gateway 环境切换配置](gateway-environments.md)。
