# Views / Agent MCP Credentials

## 核心职责

Agent MCP 凭证配置页（`/agent-mcp/credentials`）：展示 Cursor / Codex 等客户端的 MCP 连接 URL、Bearer Token 与安装片段。

## 关键文件与入口

- `AgentMcpCredentialsPage.tsx` — 凭证页唯一入口。

## 典型业务调用链

```text
App 路由 /agent-mcp/credentials
  → AgentMcpCredentialsPage
  → agentMcpCredentialApi
  → backend Agent MCP 凭证 API
```

上级：[`../README.md`](../README.md)
