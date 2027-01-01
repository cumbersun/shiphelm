# Handler 导航

## 核心职责

HTTP 层入口：解析请求、调用 Logic、写响应。路由注册集中在 `routes.go`；各域 Handler 按文件名拆分，命名约定 `XxxHandler(svcCtx)`。

## 关键文件与入口 (Files & Entrypoints)

- [`routes.go`](./routes.go) — Outer/Inner 全量路由；中间件组合（`combinedMw`、`agentCombinedMw`、`sseMw`）
- [`query_handler.go`](./query_handler.go) — `/api/query/*`（search、views、schema、options）
- [`workviewhandler.go`](./workviewhandler.go) — 生命周期项目/需求/卡片（历史命名 workview）
- [`agent_mcp_read_handler.go`](./agent_mcp_read_handler.go) / [`agent_mcp_write_handler.go`](./agent_mcp_write_handler.go) — Agent MCP 读写
- [`context_v1_handler.go`](./context_v1_handler.go) / [`context_v2_handler.go`](./context_v2_handler.go) — Context 浏览与检索
- [`topic_handler.go`](./topic_handler.go) / [`topic_stream_handler.go`](./topic_stream_handler.go) — Topic 房间、消息、SSE
- [`agent_mcp_optional_paths_test.go`](./agent_mcp_optional_paths_test.go) — 通过真实路由核对文档、反馈、迭代、议题共享路径参数；创建和列表不要求仅编辑或子资源路由才有的参数。
- [`topic_mission_handler.go`](./topic_mission_handler.go) / [`topic_dev_handler.go`](./topic_dev_handler.go) — Mission、DevSession
- [`activity_handler.go`](./activity_handler.go) — 动态时间线、评论、Topic 联动
- [`inner_task_handler.go`](./inner_task_handler.go) — Inner 任务状态/结果（MCP）
- [`task_artifact_handler.go`](./task_artifact_handler.go) — 任务产物上传与读取
- [`permission_handler.go`](./permission_handler.go) / [`role_handler.go`](./role_handler.go) — 权限组、角色、菜单
- [`workbench_work_items_handler.go`](./workbench_work_items_handler.go) — 工作台工作项查询
- [`abee_config_handler.go`](./abee_config_handler.go) / [`limen_proxy_handler.go`](./limen_proxy_handler.go) — Abee 运行时配置（`GET /api/abee/config` 下发 `limen.enabled` 与助手编号，仅基于生效配置判定、不探测上游、不暴露上游地址或凭据）与 Abee/Limen 反向代理（`/api/abee/limen/*`，共用同一有效配置判定，未就绪返回 `503 LIMEN_UNAVAILABLE`，热更新与重启一致）
- [`lark_callback_handler.go`](./lark_callback_handler.go) — 飞书回调（Inner）

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

| 前端模块 | 代表路由 | Handler |
|---|---|---|
| 资源日历 / 项目列表 | `POST /api/query/search` | `SearchQueryHandler` |
| 视图 CRUD | `/api/query/views*` | `*QueryView*Handler` |
| 需求看板 | `/api/requirements*` | `*LifecycleRequirement*Handler` |
| Codrive Agent | `/api/agent/*` | `agent_mcp_*`、`context_*` |
| Topic Room | `/api/topic/*` | `topic_*` |
| MCP 平台任务 | `/internal/v1/tasks/:task_id` | `GetInnerTaskHandler` 等 |

新增路由：在 `routes.go` 对应区块注册，并同步 Agent 权限映射（若走 `/api/agent/*`）。上级：[`../../entry.md`](../../entry.md)
