# Logic 导航

## 核心职责

业务规则与编排层：Handler 调用 Logic，Logic 组合 Model、Repo、QueryEngine 与外部 Client。大部分文件扁平放在本目录；Topic、Workbench 独立子包。

## 关键文件与入口 (Files & Entrypoints)

### 生命周期与组织

- [`lifecycle_api_logic.go`](./lifecycle_api_logic.go) — 空间、业务线、项目 CRUD
- [`lifecycle_skill_logic.go`](./lifecycle_skill_logic.go) — Skill 列表与内容
- [`updaterequirementstatuslogic.go`](./updaterequirementstatuslogic.go) — 需求状态变更
- [`lifecycle_card_detail.go`](./lifecycle_card_detail.go) — 卡片详情、节点、任务
- [`rollback_logic.go`](./rollback_logic.go) — 卡片回滚

### 统一查询

- [`query_view_*`](./) — 视图 CRUD、快捷筛选、Pin
- 与 [`../queryengine/`](../queryengine/README.md) 配合执行 search/groups

### Agent MCP

- 需求列表游标保留数据库完整时间精度，SQL/内存排序及锚点统一为 `updated_at DESC, id ASC`；v1秒级游标明确要求重新开始，展示时间格式不变。`agent_mcp_requirement_pagination_postgres_test.go`覆盖同秒不同微秒和精确并列时间的全量分页。
- `agent_mcp_audit_logic.go` 对TOPIC/KNOWLEDGE的非UUID引用保存于审计context的 `externalResourceId`，UUID列留空，外部操作意图/最终回执及幂等不变；真实UUID列回归见 `agent_mcp_external_resource_postgres_test.go`，不修改生产表结构。

- [`agent_mcp_feedback_read.go`](./agent_mcp_feedback_read.go) / [`agent_mcp_release_query.go`](./agent_mcp_release_query.go) — 反馈快照与正式发布看板适配
- [`agent_mcp_artifact_save.go`](./agent_mcp_artifact_save.go) / [`agent_mcp_artifact_target.go`](./agent_mcp_artifact_target.go) — 文档版本化写入、多归属上传与审计事务
- [`agent_mcp_project_sections.go`](./agent_mcp_project_sections.go) — 项目节点排期与有界材料元数据

- [`agent_mcp_mission.go`](./agent_mcp_mission.go) / [`agent_mcp_mission_fields.go`](./agent_mcp_mission_fields.go) — MIS 独立任务读取与事务写入，默认值、部分修改、终态及删除保护
- [`agent_mcp_mission_list.go`](./agent_mcp_mission_list.go) / [`agent_mcp_mission_stats.go`](./agent_mcp_mission_stats.go) — 复用统一查询权限的分页、聚合、风险下钻与时间趋势；统计使用只读 repeatable-read 快照
- [`agent_mcp_workload.go`](./agent_mcp_workload.go) — MIS/WI 混合统计的权限候选与统一投影；WI 的 varchar 需求引用与 UUID 主键在候选边界统一比较，PG 回归使用原生混合列类型。

- [`agent_mcp_requirement_logic.go`](./agent_mcp_requirement_logic.go) — 需求创建/更新/批量
- [`agent_mcp_work_item_logic.go`](./agent_mcp_work_item_logic.go) — 工作项
- [`agent_mcp_bug_logic.go`](./agent_mcp_bug_logic.go) — Bug 与提醒
- [`agent_mcp_read_logic.go`](./agent_mcp_read_logic.go) — 搜索类读接口
- [`context_v2_search.go`](./context_v2_search.go) / [`context_v2_file_source.go`](./context_v2_file_source.go) — Context V2

### Activity / 知识 / 集成

### REQ-5913 任务排期动态

- Frontend `ActivitySystemEventRow` renders requirement task schedule events with the persisted task-name snapshot as the only link; date/date-range chips stay non-navigable. Deleted or space-less targets remain plain text, and deleted-task clicks show `任务已被删除，请查看其他任务`.
- Work-item patches refresh both task and requirement timelines for schedule, status, assignee, and title changes.
- Requirement timeline permissions expose the `task_schedule` field.

- [`activity_event.go`](./activity_event.go) / [`activity_timeline.go`](./activity_timeline.go) — 动态事件与时间线
- [`nexus_knowledge_api_logic.go`](./nexus_knowledge_api_logic.go) — Nexus Wiki
- [`knowledge_base_permission_api_logic.go`](./knowledge_base_permission_api_logic.go) — 知识库权限
- [`lark_callback_logic.go`](./lark_callback_logic.go) — 飞书回调处理

### Inner / 任务

- Inner 任务逻辑与 handler 同目录命名 `*innertask*` 或 task artifact 相关文件

### 子包

- [`topic/README.md`](./topic/README.md) — 协作 Topic、Mission、DevSession
- [`workbench/README.md`](./workbench/README.md) — 工作台视图与工作项聚合

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
Handler → NewXxxLogic(ctx, svcCtx) → 校验权限上下文 (ctxkey)
       → Repo / Model 事务
       → 可选：activity outbox、Lark 通知、webhook
```

命名习惯：`XxxLogic` 结构体 + `Xxx(ctx, req) (*types.XxxResp, error)`。测试文件 `*_test.go` 与实现同目录。上级：[`../../entry.md`](../../entry.md)
