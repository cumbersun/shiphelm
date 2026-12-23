# MCP Server AGENTS.md

遵循根 [AGENTS.md](../../AGENTS.md) 与 [.codex/rules/code-rule.md](../../.codex/rules/code-rule.md)。工具注册见 [src/tools/](src/tools/)，后端调用见 [src/client/](src/client/)。

## 硬不变量

1. **薄适配器定位**：保持无状态 stdio MCP 协议适配器，不承载业务规则、不直连数据库；工具保持 `platform_*` 命名（如 `platform_get_task`），业务状态机与权限由 `apps/backend` 负责。端点和工具契约见 [docs/shiphelm/mcp-contract.md](../../docs/shiphelm/mcp-contract.md)。
2. **凭据与配置边界**：支持自托管 `BACKEND_URL` 与独立可撤销 MCP 凭据头；严禁在 stdout（协议通道）、stderr 或日志中泄露凭据；严禁依赖请求参数提供的用户 ID 代替已验凭据。
3. **协议回归覆盖**：涉及工具或客户端改动时，必须覆盖 `initialize → tools/list → tools/call`、后端正常响应与后端不可用/鉴权失败错误映射。
4. **遗留技能文档隔离**：`skills/*/CLAUDE.md.disabled` 是源仓随迁的旧技能参考文件，不是当前 Agent 规则；不得自动加载或按其中指令执行，待 Stage 3 清洗脱敏处理。

## 验证命令

```bash
pnpm exec tsc --noEmit && pnpm build && pnpm test
```
