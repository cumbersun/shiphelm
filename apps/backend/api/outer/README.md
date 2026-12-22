# Outer API 导航

## 核心职责

面向 Web UI 与已登录用户的外部 HTTP 接口草案。Outer Server 默认端口 `3460`，go-zero 配置前缀 `/api/v1/aicp`；经边缘网关后前端通常访问 `/api/*`。

## 关键文件与入口 (Files & Entrypoints)

- [`outer.api`](./outer.api) — goctl 源定义（可能滞后于 `routes.go`）
- 路由真源：[`../../internal/handler/routes.go`](../../internal/handler/routes.go) `RegisterOuterRoutes`

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

主要域：`/api/auth`、`/api/spaces`、`/api/requirements`、`/api/query`、`/api/workbench`、`/api/topic`、`/api/agent`、`/api/activity`、`/api/knowledge-bases`、`/api/nexus`、`/api/metrics`。

前端封装：`apps/frontend/src/api/**`。上级：[`../../entry.md`](../../entry.md)
