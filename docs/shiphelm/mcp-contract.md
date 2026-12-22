# 核心 MCP 首发契约

WBS 1.2.3，基线 `24bf773dc`。沿用实际注册的下划线工具名与本地 stdio transport。Backend HTTP 方法、路径及请求字段来自当前客户端，凭据及权限规则是 7.x 首发实施约束。仅下表接口进入[公开入口矩阵](public-interfaces.md)的核心 MCP 代理清单。

| 工具 | Backend 方法及路径 | 输入与授权 |
| --- | --- | --- |
| `platform_get_task` | `GET /internal/v1/tasks/:task_id` | `taskId`；读取调用者有权查看的任务执行上下文。 |
| `platform_update_task_status` | `POST /internal/v1/tasks/:task_id/status` | `taskId`、`status`（`opened`、`running`、`failed`）及可选 `note`；按该任务状态机和调用者写入权限检查。 |
| `platform_submit_task_result` | `POST /internal/v1/tasks/:task_id/result` | `taskId`、`resultText`、可选 `summary` 和 `metadata`。HTTP 正文沿用 `result_text`、`summary`、`metadata`。提交仅适用于具备结果写入权限及有效状态的任务。 |
| `platform_get_skill` | `GET /internal/v1/skills/:skill_id/content` | `skillId`；按调用者的空间和技能可见性检查。 |

- 按工具动作和资源校验凭据作用域。Backend 从经验证的独立凭据解析调用者及空间，任何工具输入的资源 ID 均需再做授权。配置支持签发、撤销与轮换，应用结果及日志只记录必要的诊断。
- 7.1–7.2 定义并共同实现稳定错误映射。覆盖缺失或失效凭据、权限不足、不可见资源、非法状态转移，以及超时或 Backend 不可用；客户端保留现有成功返回格式，错误回传可识别类别。
- 使用独立安装的 MCP 在干净环境走一次 `initialize`、`tools/list` 和四项工具调用。使用两个空间验证拒绝路径，状态写入和结果提交以 Backend 持久化和 Web 读回为验收证据。

源码入口见 [stdio 启动](../../apps/mcp-server/src/index.ts)、[工具注册](../../apps/mcp-server/src/tools/index.ts)、[Backend 客户端](../../apps/mcp-server/src/client/backend-client.ts)、[路由注册](../../apps/backend/internal/handler/routes.go)和[任务 handler](../../apps/backend/internal/handler/inner_task_handler.go)。当前 HTTP 客户端发送 JSON 而未附核心 MCP 凭据，7.1 和 7.2 需配套交付。
