# API 导航

## 核心职责

go-zero `.api` 草案：描述 Outer / Inner 接口形状，供 goctl 生成初始 Handler/Types。**运行时路由真源是 `internal/handler/routes.go`**，变更 API 需同时核对 `.api`、routes、frontend client、MCP client。

## 关键文件与入口 (Files & Entrypoints)

- [`outer/outer.api`](./outer/outer.api) — 外部 Web UI 接口草案
- [`inner/inner.api`](./inner/inner.api) — 内部 MCP / 运维接口草案
- [`inner/task/`](./inner/task/README.md) — 任务相关 inner 说明
- [`inner/agent/`](./inner/agent/README.md) — Agent inner 说明
- [`inner/chat/`](./inner/chat/README.md) — Chat inner 说明

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

| 消费者 | 前缀 | 契约文档 |
|---|---|---|
| Frontend | `/api/*`（经网关） | [`internal/handler/routes.go`](../internal/handler/routes.go) ↔ [`apps/frontend/src/api/`](../../frontend/src/api/) |
| MCP Server | `/internal/v1/tasks/*` | `apps/mcp-server` backend client |
| Agent HTTP | `/api/agent/*` | Agent MCP 权限映射 + audit_rules |

上级：[`../entry.md`](../entry.md)
