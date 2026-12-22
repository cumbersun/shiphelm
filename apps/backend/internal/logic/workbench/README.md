# Workbench Logic 导航

## 核心职责

个人工作台的数据聚合：我的工作项查询/计数、工作台专属视图、与统一查询引擎的衔接。对应 API 前缀 `/api/workbench/*`。

## 关键文件与入口 (Files & Entrypoints)

- 本子包内 workbench 专用 logic（与 `workbench_work_items_handler.go` 配对）
- 关联父目录：[`work_item_skill_scope.go`](../work_item_skill_scope.go) 等工作项范围逻辑
- Handler：[`../../handler/workbench_work_items_handler.go`](../../handler/workbench_work_items_handler.go)
- 看板双路径：[`board.go`](board.go) 的 `Query()` 只产出 `groups`/`count`（禁止改内部排序收组）；[`board_missions.go`](board_missions.go) 的 `QueryWithMissions()` 另起协程查 OWNER missions，按列挂 `missions`/`missionCount`。全量入口 `POST /api/workbench/board/query`（无 `status`）走后者，忽略 `pageSize`。

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
工作台首页
  → POST /api/workbench/work-items/query
  → POST /api/workbench/work-items/counts
  → GET  /api/workbench/views
  → CRUD /api/workbench/views/:id
```

与 `/api/query/*` 共享 queryengine 字段定义；视图数据可能落库在 query views 表。前端：`apps/frontend/src/views/workbench`。上级：[`../../../entry.md`](../../../entry.md)
