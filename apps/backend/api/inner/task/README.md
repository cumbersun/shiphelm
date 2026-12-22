# Inner API / Task 导航

## 核心职责

MCP 任务生命周期 Inner 接口：`GET/POST /internal/v1/tasks/:task_id` 及 status/result/artifacts。

## 关键文件与入口

- [`../inner.api`](../inner.api) — goctl 源定义（task 相关 type/handler 声明）。
- 路由实现：[`../../../internal/handler/routes.go`](../../../internal/handler/routes.go) `RegisterInnerRoutes`。
- Logic：handler 同名的 `*innertask*` / task artifact 逻辑文件。

## 典型业务调用链

```text
MCP platform.get_task / update_status / submit_result
  → /internal/v1/tasks/:id
  → inner task handler → requirement_tasks / skills
```

上级：[`../README.md`](../README.md)
