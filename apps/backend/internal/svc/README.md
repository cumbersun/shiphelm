# Svc 导航

## 核心职责

`ServiceContext`：应用级依赖容器。启动时初始化 PostgreSQL（GORM）、Redis、全部 ModelStore、Repo、外部 Client（Lark、GitLab、Nexus、TopicHub、Storage 等），供 Handler/Logic/Middleware 注入使用。

## 关键文件与入口 (Files & Entrypoints)

- [`service_context.go`](./service_context.go) — `ServiceContext` 结构体与 `NewServiceContext`
- [`service_context_nexus_test.go`](./service_context_nexus_test.go) — Nexus 客户端集成测试

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
gateai_aicp.go
  → config.Load
  → svc.NewServiceContext(c)
  → handler.RegisterOuterRoutes(server, svcCtx)
  → handler.RegisterInnerRoutes(server, svcCtx)
```

Logic 典型用法：`logic.NewFooLogic(ctx, l.svcCtx)`，通过 `l.svcCtx.DefaultDB`、`l.svcCtx.ProjectRepo` 等访问依赖。新增 Repo 需在 `NewServiceContext` 中构造并挂到结构体字段。上级：[`../../entry.md`](../../entry.md)
