# Views / ShipHelm MCP

## 核心职责

ShipHelm MCP 个人 Token 管理与 IDE 接入配置页（`/agent-mcp`）：
- 对接后端 `S3-1` 接口（`/api/mcp/tokens`、`POST /api/mcp/tokens/:id/rotate`、`POST /api/mcp/tokens/:id/revoke`）；
- 列表仅展示脱敏前缀（`shmcp_...`）、空间作用域、状态与到期时间；
- 创建或轮换 Token 时通过 `OneTimeSecretDialog` 一次性展示明文并支持复制，关闭后即从内存清空；
- 提供 Cursor / Claude Code / Codex / VS Code / Gemini CLI 等客户端的 `shiphelm-mcp-server` 配置片段（含 `SHIPHELM_MCP_TOKEN` 与 `BACKEND_URL`）。

## 关键文件与入口

- `CodriveMcpPage.tsx`（导出 `CodriveMcpPage` 与别名 `ShipHelmMcpPage`）— 页面入口。
- `CreateCredentialDialog.tsx` / `OneTimeSecretDialog.tsx` / `CredentialList.tsx` — 个人 Token 创建、一次性明文展示与列表轮换/撤销。
- `clientPresets.ts` / `ClientConfigPanel.tsx` — `shiphelm-mcp-server` 各 IDE 配置片段生成器与面板。

## 典型业务调用链

```text
App 路由 /agent-mcp
  → CodriveMcpPage (ShipHelmMcpPage)
  → agentMcpCredentialApi (/api/mcp/tokens*)
  → backend MCP Personal Token API
```

上级：[`../README.md`](../README.md)
