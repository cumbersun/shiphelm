# ShipHelm Backend 导航

> Go 1.24 + go-zero REST 平台服务。Outer（Web UI，`3460`）与 Inner（MCP / 运维，`9580`）双 Server 同进程启动。

Agent 检索入口：本文件 → 子目录 [`README.md`](./README.md) → 业务域模块 README → 源码。

---

## 1. 工程入口

| 入口 | 文件 | 说明 |
|---|---|---|
| 主进程 | [`gateai_aicp.go`](./gateai_aicp.go) | 加载配置、Telemetry、双 Server、`agent MCP` seed |
| Outer 路由 | [`internal/handler/routes.go`](./internal/handler/routes.go) | `RegisterOuterRoutes`，前缀 `/api/v1/aicp`（网关常剥前缀后为 `/api/*`） |
| Inner 路由 | 同上 `RegisterInnerRoutes` | 前缀 `/internal/v1`，MCP 任务、Artifact、Webhook |
| 依赖容器 | [`internal/svc/service_context.go`](./internal/svc/service_context.go) | DB / Redis / Repo / 外部 Client 注入 |
| 配置 | [`etc/aicp-local.yaml`](./etc/aicp-local.yaml) | 本地无 Nacos 全量配置 |
| API 草案 | [`api/outer/outer.api`](./api/outer/outer.api)、[`api/inner/inner.api`](./api/inner/inner.api) | goctl 源；实际路由以 `routes.go` 为准 |

## 2. 业务域速览

| 域 | API 前缀 | Handler / Logic | 前端对应（`apps/frontend`） |
|---|---|---|---|
| 认证与会话 | `/api/auth/*` | `auth` 相关 logic | 登录、登出 |
| 空间 / 业务线 / 项目 | `/api/spaces`、`/api/businesses`、`/api/projects` | `lifecycle_*`、`space_*` | `project-space`、管理后台 |
| 需求生命周期 | `/api/requirements/*` | `lifecycle_*` | `requirement-lifecycle`、`requirement-create` |
| 统一查询 / 视图 | `/api/query/*` | `query_*`、`queryengine/` | 项目空间列表、资源日历、工作台视图 |
| 工作台 | `/api/workbench/*` | [`logic/workbench/`](./internal/logic/workbench/README.md) | `workbench` |
| 工作项 | `/api/work-items/*` | `work_item_*` | 工作台、Agent |
| Agent MCP 写读 | `/api/agent/*` | `agent_mcp_*` | Codrive Agent、MCP |
| Context V1/V2 | `/api/agent/context/*` | `context_v1/v2_*` | Agent 上下文 |
| Topic 协作 | `/api/topic/*` | [`logic/topic/`](./internal/logic/topic/README.md) | `topics` |
| 动态 / Activity | `/api/activity/*` | `activity_*` | Moments、评论流 |
| 知识库 / Nexus | `/api/knowledge-bases/*`、`/api/nexus/*` | `knowledge_*`、`nexus_*` | 知识库、Nexus Wiki |
| 权限 / 角色 | `/api/permission-*`、`/api/roles` | `permission_*`、`role_*` | `admin` |
| 指标 | `/api/metrics/*` | `metrics_*` | `metrics` |
| MCP 任务（Inner） | `/internal/v1/tasks/*` | `inner_task_*`、`task_artifact_*` | MCP Server → backend |
| Limen 代理与能力状态 | `/api/abee/config`、`/api/abee/limen/*` | `abee_config_handler.go`、`limen_proxy_handler.go` | Abee 运行时启用状态（`limen.enabled`，仅配置判定不出站）与 SSE 代理 |

Web ↔ Backend 契约以实际路由和前端 API 为准：[`internal/handler/routes.go`](./internal/handler/routes.go) 与 [`../frontend/src/api/`](../frontend/src/api/)。

## 3. 基础设施模块

| 模块 | README |
|---|---|
| Handler | [`internal/handler/README.md`](./internal/handler/README.md) |
| Logic | [`internal/logic/README.md`](./internal/logic/README.md) |
| Model | [`internal/model/README.md`](./internal/model/README.md) |
| Repo | [`internal/repo/README.md`](./internal/repo/README.md) |
| Query Engine | [`internal/queryengine/README.md`](./internal/queryengine/README.md) |
| Middleware | [`internal/middleware/README.md`](./internal/middleware/README.md) |
| ServiceContext | [`internal/svc/README.md`](./internal/svc/README.md) |
| Config | [`internal/config/README.md`](./internal/config/README.md) |
| API 定义 | [`api/README.md`](./api/README.md) |
| 配置目录 | [`etc/README.md`](./etc/README.md) |

## 4. 快速命令

```bash
cd apps/backend
go mod tidy

# 本地（无 Nacos）
NACOS_ENABLED=false go run . -f etc/aicp-local.yaml

# 全量测试
GOMAXPROCS=2 go test -p 1 ./...

# 重新生成 model（需 DATABASE_URL）
# 仓库根：./scripts/sql/regenerate_goctl_model.sh
```

Outer Ping：`GET /api/v1/aicp/ping`（或经网关 `/api/ping`）。Inner Ping：`GET /internal/v1/ping`。

Gateway 多环境信任映射配置见 [Gateway 环境切换配置](../../docs/architecture/gateway-environments.md)。
