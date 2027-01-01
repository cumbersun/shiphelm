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

Logic 典型用法：`logic.NewFooLogic(ctx, l.svcCtx)`，通过 `l.svcCtx.DefaultDB`、`l.svcCtx.ProjectRepo` 等访问依赖。新增 Repo 需在 `NewServiceContext` 中构造、挂到结构体字段并同步到 `ServiceContext.Clone()`；事务局部替换仓储或连接时必须使用 `ServiceContext.Clone()`（共享 `liveConfig` 原子热配置槽位，禁止按值复制 `*svcCtx`）。上级：[`../../entry.md`](../../entry.md)
