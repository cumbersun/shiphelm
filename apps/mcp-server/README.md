# @gateio/aicp-mcp-server

GateAI AICP 平台的 [MCP (Model Context Protocol)](https://modelcontextprotocol.io) 服务端，供 AI 智能体通过标准 MCP 协议与 AICP 平台后端交互，完成任务获取、状态上报和结果提交。

## 安装

```bash
npx @gateio/aicp-mcp-server
```

或全局安装：

```bash
npm install -g @gateio/aicp-mcp-server
```

## 环境变量

| 变量名 | 默认值 | 说明 |
|---|---|---|
| `BACKEND_URL` | `http://127.0.0.1:9090` | AICP 后端服务地址 |
| `BACKEND_TIMEOUT_MS` | `10000` | 后端请求超时时间（毫秒） |

## 在 Cursor 中使用

打开 Cursor 设置，进入 **MCP** 标签页，点击 **Add new MCP server**，或直接编辑配置文件：

- macOS / Linux: `~/.cursor/mcp.json`
- Windows: `%APPDATA%\Cursor\mcp.json`

```json
{
  "mcpServers": {
    "gateai-aicp": {
      "command": "npx",
      "args": ["-y", "@gateio/aicp-mcp-server"],
      "env": {
        "BACKEND_URL": "https://your-aicp-backend.example.com"
      }
    }
  }
}
```

配置完成后重启 Cursor，在 Agent 模式下即可使用 `platform_get_task`、`platform_update_task_status`、`platform_submit_task_result` 等工具。

> **注意：** MCP 工具仅在 Cursor 的 **Agent** 模式下可用，普通 Ask / Edit 模式不支持。

## 在 Claude Desktop 中使用

编辑 Claude Desktop 配置文件：

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "gateai-aicp": {
      "command": "npx",
      "args": ["-y", "@gateio/aicp-mcp-server"],
      "env": {
        "BACKEND_URL": "https://your-aicp-backend.example.com"
      }
    }
  }
}
```

## 在 Claude Code 中使用

```bash
claude mcp add gateai-aicp -- npx -y @gateio/aicp-mcp-server
```

配置后端地址：

```bash
claude mcp add gateai-aicp -e BACKEND_URL=https://your-aicp-backend.example.com -- npx -y @gateio/aicp-mcp-server
```

## 提供的工具

### `platform_get_task`

获取任务执行所需的通用业务上下文。返回结果会过滤状态、历史结果、时间戳、metadata、附件等非执行必需字段。

核心返回字段：

- `business_context`：Codrive 业务对象关系图，包含 `task`、`work_item`、`bug`、`requirement_node`、`requirement`、`project`、`space` 等外部业务 ID 和关系。
- `business_context.space_id`：Codrive 空间 ID，可作为 Nexus MCP `context_snapshot` / `resolve_object` 的 `externalWorkspaceId`。
- `business_context.primary_object_id`：优先用于 Nexus MCP 外部对象查询的业务对象 ID。
- `nexus_context`：旧兼容字段。新链路不要依赖 Codrive 返回 Nexus 内部上下文。

**参数：**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `taskId` | string | 是 | 任务 ID，例如 `"task-req-123-1712345678"` |

**示例：**
```json
{
  "taskId": "task-req-123-1712345678"
}
```

---

### `platform_update_task_status`

向平台上报任务状态变更。

**参数：**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `taskId` | string | 是 | 任务 ID |
| `status` | `opened` \| `running` \| `failed` | 是 | 新状态 |
| `note` | string | 否 | 附加说明 |

**示例：**
```json
{
  "taskId": "task-req-123-1712345678",
  "status": "running",
  "note": "开始处理需求文档"
}
```

---

### `platform_submit_task_result`

提交任务的最终结果。

**参数：**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `taskId` | string | 是 | 任务 ID |
| `summary` | string | 是 | 任务完成情况的简要描述 |
| `resultText` | string | 是 | 任务结果正文（纯文本） |
| `metadata` | object | 否 | 结构化的附加元数据 |

**示例：**
```json
{
  "taskId": "task-req-123-1712345678",
  "summary": "已完成需求分析并生成用户故事",
  "resultText": "## 需求分析结果\n\n...",
  "metadata": {
    "storyCount": 5,
    "priority": "high"
  }
}
```

## 典型工作流

AI 智能体使用本 MCP 服务时的标准流程：

1. 调用 `platform_get_task` 获取任务详情
2. 若需要需求正文或历史事实，使用 `business_context` 中的 Codrive 外部 ID 调用 Nexus MCP
3. 调用 `platform_update_task_status` 将状态更新为 `running`
4. 执行任务逻辑
5. 调用 `platform_submit_task_result` 提交结果
6. 若发生错误，调用 `platform_update_task_status` 将状态更新为 `failed`

## 开发

```bash
# 安装依赖
npm install

# 开发模式（直接运行 TypeScript）
npm run dev

# 构建
npm run build

# 运行测试
npm test
```

## 系统要求

- Node.js >= 20.0.0

## License

MIT
