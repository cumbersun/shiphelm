# Internal 导航

## 核心职责

承载 GateAI AICP 全部业务实现：HTTP 接入、权限中间件、领域 Logic、数据访问与查询引擎。Outer Server 面向 Web UI，Inner Server 面向 MCP 与内部集成。

## 关键文件与入口 (Files & Entrypoints)

- [`handler/routes.go`](./handler/routes.go) — `RegisterOuterRoutes` / `RegisterInnerRoutes`，路由真源
- [`handler/*_handler.go`](./handler/) — 按域拆分的 HTTP 入口（约 50+ 文件）
- [`logic/`](./logic/) — 业务逻辑；大域子包 `topic/`、`workbench/`
- [`model/`](./model/) — PostgreSQL goctl sqlx Model
- [`repo/`](./repo/) — GORM Repository 与复合查询
- [`localconversation/`](./localconversation/README.md) — 本地 CLI 会话 PostgreSQL 领域、Run 状态机与 Event 累计 ACK
- [`gatewaydevice/`](./gatewaydevice/) — 一次性安装 Token、长期设备凭证 hash 与设备状态
- [`platformws/`](./platformws/) — Gateway 主动长连接、连接代次、定向 dispatch、Redis 临时路由与累计 ACK
- [`queryengine/`](./queryengine/) — `/api/query/search|groups|views` 执行引擎
- [`middleware/`](./middleware/) — Auth、Permission、Audit、Agent MCP 中间件链
- [`svc/service_context.go`](./svc/service_context.go) — 依赖注入根
- [`types/`](./types/) — API 与 MCP 共用类型

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
HTTP Request
  → middleware (auth → permission → audit / agent-*)
  → handler/*Handler
  → logic/*Logic
  → repo/* 或 model/*Model 或 queryengine
  → PostgreSQL / Redis / MongoDB / S3 / 外部 HTTP（Lark、Nexus、GitLab…）
```

- **Web UI 读列表**：`GET/POST /api/query/*` → `query_handler` → `query_*_logic` → `queryengine`
- **MCP 改需求**：`POST /api/agent/requirements` → `agent_mcp_write_handler` → `agent_mcp_requirement_logic` → model/repo
- **Cursor 执行任务**：MCP → `GET/POST /internal/v1/tasks/:id` → `inner_task_handler` → task/requirement model

上级导航：[`../entry.md`](../entry.md)
