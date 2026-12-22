# Inner API / Agent 导航

## 核心职责

Inner Server 上 Agent 相关扩展接口（与 Outer `/api/agent/*` 互补），供 MCP / gateway 通道调用。

## 关键文件与入口

- [`../inner.api`](../inner.api) — goctl 源定义。
- 路由实现：[`../../../internal/handler/routes.go`](../../../internal/handler/routes.go) `RegisterInnerRoutes`。

## 典型业务调用链

```text
Inner Client → /internal/v1/... agent 路由
  → handler → logic（agent_mcp_* / context_*）
```

上级：[`../README.md`](../README.md)
