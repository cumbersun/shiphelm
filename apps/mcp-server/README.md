# @shiphelm/mcp-server

ShipHelm 平台的 [MCP (Model Context Protocol)](https://modelcontextprotocol.io) 服务端，供 AI 智能体通过标准 MCP 协议与 ShipHelm 平台后端交互，完成任务获取、技能内容读取、状态上报和结果提交。

## 安装

```bash
npx @shiphelm/mcp-server
```

或全局安装：

```bash
npm install -g @shiphelm/mcp-server
```

## 环境变量

| 变量名 | 必填 | 默认值 | 说明 |
|---|---|---|---|
| `SHIPHELM_MCP_TOKEN` | 是（或设置 `MCP_TOKEN`） | 无 | 独立个人 MCP 凭据（`shmcp_...`），由 ShipHelm Web/Outer `/api/mcp/tokens` 签发，统一通过 `Authorization: Bearer <token>` 发送，不可使用 Web Cookie 或 Gateway 设备凭据替代 |
| `MCP_TOKEN` | 否 | 无 | 仅作为 `SHIPHELM_MCP_TOKEN` 的兼容别名；同时设置时优先使用 `SHIPHELM_MCP_TOKEN` |
| `BACKEND_URL` | 否 | `http://127.0.0.1:9090` | ShipHelm Backend Inner 地址（必须为合法 `http://` 或 `https://` URL，禁止在 URL 中内嵌账号密码；本地自托管默认 Inner 端口为 `http://127.0.0.1:9580`） |
| `BACKEND_TIMEOUT_MS` | 否 | `10000` | 后端请求超时时间（正数，单位毫秒） |

### 鉴权、撤销与 Fail-Closed 行为

- **独立使用**：无需安装 Local Gateway，仅配置 `BACKEND_URL` 与个人 `SHIPHELM_MCP_TOKEN` 即可直接调用全部四项 `platform_*` 工具。
- **启动期 Fail-Closed**：未设置凭据（或为空白/含空白字符）、`BACKEND_URL` 非法（非 `http`/`https`、空串或含内嵌凭据）或 `BACKEND_TIMEOUT_MS` 非正数时，进程会向 `stderr` 输出脱敏错误并立即非零退出，不会静默发送匿名请求，也不会向 `stdout`（MCP JSON-RPC 通道）写入任何非协议文本。
- **撤销即时失效与错误映射**：所有请求均附带 `Authorization: Bearer <token>`；在平台撤销或轮换凭据后，后端会立即返回 `401`，工具会返回脱敏可读的鉴权错误（进程不崩溃）；访问未授权空间资源返回 `403`；网络不可达或超时返回不可用提示。所有错误对象、`stdout` 与 `stderr` 均严格脱敏，绝不输出凭据原文。

## 在 Cursor 中使用

打开 Cursor 设置，进入 **MCP** 标签页，点击 **Add new MCP server**，或直接编辑配置文件：

- macOS / Linux: `~/.cursor/mcp.json`
- Windows: `%APPDATA%\Cursor\mcp.json`

```json
{
  "mcpServers": {
    "shiphelm": {
      "command": "npx",
      "args": ["-y", "@shiphelm/mcp-server"],
      "env": {
        "BACKEND_URL": "https://your-shiphelm-backend.example.com",
        "SHIPHELM_MCP_TOKEN": "shmcp_replace_with_your_personal_token"
      }
    }
  }
}
```

配置完成后重启 Cursor，在 Agent 模式下即可使用 `platform_get_task`、`platform_update_task_status`、`platform_submit_task_result`、`platform_get_skill` 等工具。

> **注意：** MCP 工具仅在 Cursor 的 **Agent** 模式下可用，普通 Ask / Edit 模式不支持。

## 在 Claude Desktop 中使用

编辑 Claude Desktop 配置文件：

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "shiphelm": {
      "command": "npx",
      "args": ["-y", "@shiphelm/mcp-server"],
      "env": {
        "BACKEND_URL": "https://your-shiphelm-backend.example.com",
        "SHIPHELM_MCP_TOKEN": "shmcp_replace_with_your_personal_token"
      }
    }
  }
}
```

## 在 Claude Code 中使用

```bash
claude mcp add shiphelm \
  -e BACKEND_URL=https://your-shiphelm-backend.example.com \
  -e SHIPHELM_MCP_TOKEN=shmcp_replace_with_your_personal_token \
  -- npx -y @shiphelm/mcp-server
```

## 在 Codex 中使用

在 `~/.codex/config.toml` 中添加：

```toml
[mcp_servers.shiphelm]
command = "npx"
args = ["-y", "@shiphelm/mcp-server"]

[mcp_servers.shiphelm.env]
BACKEND_URL = "https://your-shiphelm-backend.example.com"
SHIPHELM_MCP_TOKEN = "shmcp_replace_with_your_personal_token"
```

## 提供的工具

### `platform_get_task`

获取任务执行所需的通用业务上下文。返回结果会过滤状态、历史结果、时间戳、metadata、附件等非执行必需字段。

核心返回字段：

- `business_context`：ShipHelm 业务对象关系图，包含 `task`、`work_item`、`bug`、`requirement_node`、`requirement`、`project`、`space` 等业务对象 ID 和关系。
- `business_context.space_id`：所属工作空间 ID，可用于关联外部上下文检索或跨系统对象映射。
- `business_context.primary_object_id`：任务对应的主业务对象 ID（如工作项或需求节点 ID）。
- `nexus_context`：历史兼容字段（默认可能为 `null`），新集成无需依赖该字段。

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

---

### `platform_get_skill`

获取平台托管技能的完整 Markdown 指引内容。

**参数：**

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `skillId` | string | 是 | 技能 ID，例如 `"code-review"` |

**示例：**
```json
{
  "skillId": "code-review"
}
```

## 典型工作流

AI 智能体使用本 MCP 服务时的标准流程：

1. 调用 `platform_get_task` 获取任务详情
2. 若任务关联了平台托管技能，调用 `platform_get_skill` 获取对应技能指引（也可按需使用 `business_context` 关联外部上下文）
3. 调用 `platform_update_task_status` 将状态更新为 `running`
4. 执行任务逻辑
5. 调用 `platform_submit_task_result` 提交结果
6. 若发生错误，调用 `platform_update_task_status` 将状态更新为 `failed`

## 开发

```bash
# 在已完成工作区依赖配置的环境中安装依赖
pnpm install

# 开发模式（直接运行 TypeScript）
pnpm dev

# 类型检查
pnpm typecheck

# 构建
pnpm build

# 运行测试
pnpm test
```

> **提示（独立安装模式）：** 若当前 monorepo 根工作区存在其他子应用的未完成依赖，直接运行 `pnpm install` 会触发根 `pnpm-workspace.yaml` 解析全部工作区包。可在 `apps/mcp-server` 目录使用独立安装方式执行本地开发与测试：
>
> ```bash
> pnpm install --ignore-workspace --no-frozen-lockfile --lockfile=false --config.strictDepBuilds=false
> pnpm --config.verifyDepsBeforeRun=false typecheck
> pnpm --config.verifyDepsBeforeRun=false build
> pnpm --config.verifyDepsBeforeRun=false test
> ```

## 系统要求

- Node.js >= 20.0.0

## License

Apache-2.0
