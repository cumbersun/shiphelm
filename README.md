# ShipHelm

让 AI 掌舵，把项目从需求推到交付。

> **当前仓库状态**：已完成仓库初始化与 v0.1 目标模块迁入（尚未开始代码层开源改造）。详细改造计划与验收门禁见 [ShipHelm 开源改造详细方案](docs/ShipHelm-开源改造详细方案.md)。

## 目录结构

### v0.1 核心应用
- `apps/backend/` — Go 后端核心服务（Outer/Inner 双端口）
- `apps/frontend/` — React + TypeScript 主站 Web 工作台
- `apps/local-gateway/` — 本机常驻执行网关（连接 Web 与本地 AI CLI）
- `apps/mcp-server/` — 标准 stdio MCP 服务端（面向本地 IDE / AI 客户端）

### 可选 / 后续分批开放应用（已迁入源码，默认不随 v0.1 启用）
- `apps/desktop/` — Electron 桌面客户端外壳
- `apps/console/` — 独立管理后台（`/console/`）
- `apps/agent-mcp/` — 远程 Streamable HTTP MCP 网关
- `apps/data-platform/` — 异步数据消费与分析平台（`context` / `taskengine` / `bugprogress`）
- `apps/event-consumer/` — Outbox 事件消费与 Webhook 同步投递服务

### 共享包、脚本与文档
- `packages/local-conversation-contract/` — 本地对话与 Gateway 共享协议
- `packages/safego/`、`packages/context-search/`、`packages/data-platform-contract/` — 共享 Go 契约与工具包
- `scripts/sql/`、`scripts/shiphelm/` — 数据库脚本与候选导出脚本
- `docs/` — 开源改造详细方案与基线文档

## 开源协议

本项目基于 [Apache License 2.0](LICENSE) 开源。
