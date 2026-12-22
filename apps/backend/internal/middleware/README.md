# Middleware 导航

## 核心职责

HTTP 横切：SSO 会话、RBAC 权限、审计日志、请求事件、Agent MCP 双通道鉴权。Outer 大部分 `/api/*` 走 `authMw → permMw → auditMw` 组合；SSE 与 Limen 代理使用精简链。

## 关键文件与入口 (Files & Entrypoints)

- [`auth_middleware.go`](./auth_middleware.go) — Cookie / Token 会话校验
- [`permission_middleware.go`](./permission_middleware.go) — 权限校验器链入口
- [`permission/`](./permission/README.md) — Identity / Role / API / Resource / BusinessIsolation 校验器
- [`audit_middleware.go`](./audit_middleware.go) — 写操作审计（读 `audit_rules`）
- [`request_event_middleware.go`](./request_event_middleware.go) — 请求级事件
- [`agent_mcp_*_middleware.go`](./) — Agent 用户态、服务态、Credential Scope
- [`activity_operation_middleware.go`](./activity_operation_middleware.go) — Inner Activity 操作标记

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
routes.go: combinedMw = auth → perm → audit → requestEvent
  → ctx 注入 PermissionData、UserID
  → Logic 用 ctxkey 取 authorized_business_ids 过滤查询

/api/agent/* : agentCombinedMw（用户 + MCP 服务 + Agent 权限映射）
/api/topic/.../stream : sseMw（仅 auth + perm，无 audit 缓冲）
```

权限扩展见 [`permission/README.md`](./permission/README.md) 与 `docs/permission-middleware/`。上级：[`../../entry.md`](../../entry.md)
