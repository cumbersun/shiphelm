# Repo 导航

## 核心职责

在 goctl Model 之上封装 GORM 查询、跨表聚合与权限过滤。Handler/Logic 优先通过 `ServiceContext` 注入的 Repo 访问数据，避免 Handler 直写 SQL。

## 关键文件与入口 (Files & Entrypoints)

- [`space_repo.go`](./space_repo.go) / [`business_repo.go`](./business_repo.go) / [`project_repo.go`](./project_repo.go) — 组织与项目
- [`permission_repo.go`](./permission_repo.go) / [`role_assignment_repo.go`](./role_assignment_repo.go) — 权限与角色授权
- [`knowledge_base_repo.go`](./knowledge_base_repo.go) / [`knowledge_repo.go`](./knowledge_repo.go) — 知识库
- [`nexus_knowledge_repo.go`](./nexus_knowledge_repo.go) — Nexus Wiki 持久化
- [`topic_repo.go`](./topic_repo.go) / [`topic_message_repo.go`](./topic_message_repo.go) — Topic 房间与消息
- [`comment_repo.go`](./comment_repo.go) — 需求评论
- [`context_sync_publish_repo.go`](./context_sync_publish_repo.go) — Context 同步发布
- [`activity_outbox_repo.go`](./activity_outbox_repo.go) — Activity 出站事件
- [`permission/`](./permission/) — 权限中间件专用 Repo 子包

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
Logic → svcCtx.ProjectRepo.List(ctx, filter)
      → GORM + 业务线 ID 过滤（来自 permission middleware ctx）
      → []model / 自定义 DTO
```

`service_context.go` 构造时注册全部 Repo；新增表通常先有 `model/*_model.go`，再按需加 Repo 方法。上级：[`../../entry.md`](../../entry.md)
