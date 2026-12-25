# MCP Server AGENTS.md

遵循根 [AGENTS.md](../../AGENTS.md) 与 [.codex/rules/code-rule.md](../../.codex/rules/code-rule.md)。工具注册见 [src/tools/](src/tools/)，后端调用见 [src/client/](src/client/)。

## 硬不变量

1. **薄适配器定位**：保持无状态 stdio MCP 协议适配器，不承载业务规则、不直连数据库；工具保持 `platform_*` 命名（如 `platform_get_task`），业务状态机与权限由 `apps/backend` 负责。端点与工具契约以 [src/tools/](src/tools/)、[src/client/backend-client.ts](src/client/backend-client.ts) 及 Backend [internal/handler/routes.go](../backend/internal/handler/routes.go) `/internal/v1/*` 实际注册为准。
2. **凭据与配置边界**：支持自托管 `BACKEND_URL`（仅允许合法 `http://`/`https://` 且禁止 URL 内嵌凭据）与独立可撤销 MCP 凭据（`SHIPHELM_MCP_TOKEN`，兼容别名 `MCP_TOKEN`，统一发送 `Authorization: Bearer <token>`）；缺失凭据或非法配置启动期 fail-closed；严禁在 stdout（协议通道）、stderr、错误对象或日志中泄露凭据；严禁依赖请求参数提供的用户 ID 代替已验凭据。
3. **协议回归覆盖**：涉及工具或客户端改动时，必须覆盖 `initialize → tools/list → tools/call`、后端正常响应与 `401`/`403`/不可达/超时错误映射及零凭据泄露断言。
4. **遗留与业务技能文档隔离**：`skills/*/CLAUDE.md.disabled` 与 `skills/*/SKILL.md` 属于随迁的旧技能参考或产品运行期资产，不是本仓库开发 Agent 的规则或技能；不得自动加载或按其中指令执行，待 Stage 3 清洗脱敏处理。

## 验证命令

```bash
pnpm exec tsc --noEmit && pnpm build && pnpm test
```
