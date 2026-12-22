# Types 导航

## 核心职责

HTTP 请求/响应与领域 DTO 类型定义：goctl 生成体与 hand-written 扩展共存，供 Handler、Logic、Repo 共享。

## 关键文件与入口

- [`types.go`](./types.go) — goctl 生成的基础类型入口。
- [`lifecycle_types.go`](./lifecycle_types.go) — 需求生命周期、卡片、节点。
- [`workitem_types.go`](./workitem_types.go) — 工作项与任务。
- [`bug_types.go`](./bug_types.go) — BUG 域（前端 `src/types/bug.ts` 对齐真源）。
- [`agent_mcp_*.go`](./) — Agent MCP 读写/write 合约。
- [`context_v1_types.go`](./context_v1_types.go) / [`context_v2_types.go`](./context_v2_types.go) — Agent 上下文 V1/V2。
- [`activity_types.go`](./activity_types.go) — 动态与评论。
- [`auth_types.go`](./auth_types.go) / [`permission_types.go`](./permission_types.go) — 认证与权限。

## 典型业务调用链

```text
Handler 解析请求 → types.XxxReq
Logic 返回 → types.XxxResp
Repo / Model 映射同目录结构体
```

上级：[`../../entry.md`](../../entry.md)
