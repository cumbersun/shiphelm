# Inner API 导航

## 核心职责

面向 MCP Server、local-gateway、飞书回调、Multica Webhook 等的内部 HTTP 接口。统一前缀 `/internal/v1`（Inner Server 端口默认 `9580`）。

## 关键文件与入口 (Files & Entrypoints)

- [`inner.api`](./inner.api) — goctl 源定义
- [`task/README.md`](./task/README.md) — 任务获取、状态、结果
- [`agent/README.md`](./agent/README.md) — Agent 相关 inner 扩展
- 路由实现：[`../../internal/handler/routes.go`](../../internal/handler/routes.go) `RegisterInnerRoutes`

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
MCP platform.get_task
  → GET /internal/v1/tasks/:task_id
  → inner_task_handler → requirement_tasks / skills / documents

MCP platform.update_status / submit_result
  → POST /internal/v1/tasks/:task_id/status|result

Artifact 上传
  → POST /internal/v1/tasks/:task_id/artifacts

Nexus 评论附件下载
  → GET /internal/v1/activity/attachments/:attachmentId/download-url
  → 返回短期对象存储签名 URL
```

Nexus 附件签名接口仅注册在 Inner Server 的 `/internal/v1` 路径下，由内网网络边界限制访问，无需服务 Token。上级：[`../../entry.md`](../../entry.md)
