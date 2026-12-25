# ShipHelm Local Gateway 用户使用手册

## 概述

`shiphelm-gateway` 是 ShipHelm 的本机代理服务，运行在用户本地机器上，严格监听 `127.0.0.1` loopback。它负责在受信任的本机浏览器与 ShipHelm Backend 之间建立设备通道，并将执行请求路由到本机 AI 编码工具（Cursor、Claude Code、OpenAI Codex 等）。

## 安全默认行为

- **监听边界**：默认且仅允许绑定 `127.0.0.1:18082`（loopback），非 loopback 监听配置将拒绝启动。
- **零企业默认地址**：`BackendURL`、`MCP.Registry`、`MCP.PackageName` 默认为空，不回退到任何内部域名或私有源；未配置 `BackendURL` 时启动将直接报错退出（fail-closed）。
- **本机鉴权强制 fail-closed**：`SharedSecret`（或环境变量 `SHIPHELM_SHARED_SECRET` / `BRIDGE_SHARED_SECRET`，或已持久化在 `~/.shiphelm-gateway/bridge-token` 的有效凭据）缺失或为空时，Gateway 拒绝启动且 loopback 管理/会话接口拒绝访问，不存在空密钥开发旁路。
- **精确 Origin 校验**：`AllowedOrigins` 与 `ConversationAllowedOrigins` 必须配置为精确的 `scheme + host + port`（例如 `http://localhost:5173`），禁止使用通配符 `*`。

## 数据目录与配置文件

- 默认状态目录：`~/.shiphelm-gateway/`
  - 配置文件：`~/.shiphelm-gateway/config.json` 或 `~/.shiphelm-gateway/config.yaml`
  - 本机凭据：`~/.shiphelm-gateway/bridge-token`（权限 `0600`）
  - 运行日志：`~/.shiphelm-gateway/logs/gateway-server.log`
  - 运行时端口发现：`~/.shiphelm-gateway/runtime.json`
- 示例配置：仓库内 `apps/local-gateway/etc/gateway.example.yaml`

> 如曾使用过早期内部测试目录，请手动将必要配置迁移至 `~/.shiphelm-gateway/` 并核对 `BackendURL`、`AllowedOrigins` 与 `SharedSecret`。

## 常用命令

```bash
# 查看帮助与版本
shiphelm-gateway --help
shiphelm-gateway version

# 使用显式配置文件前台启动
shiphelm-gateway server -f etc/gateway.example.yaml

# 后台生命周期管理
shiphelm-gateway start
shiphelm-gateway status
shiphelm-gateway stop
shiphelm-gateway restart

# 安装与绑定（替换为你的自托管后端与前端 Origin）
shiphelm-gateway service install \
  --backend-url 'http://127.0.0.1:9580' \
  --allowed-origins 'http://localhost:5173' \
  --conversation-allowed-origins 'http://localhost:5173'

shiphelm-gateway service bind \
  --backend-url 'http://127.0.0.1:9580' \
  --bind-token '<one-time-bind-token>'

# 代理任务开关与配置查看
shiphelm-gateway enable
shiphelm-gateway disable
shiphelm-gateway config show

# 导出本手册
shiphelm-gateway help-doc
```

## 环境变量说明

| 变量名 | 说明 |
| --- | --- |
| `SHIPHELM_BACKEND_URL` | ShipHelm Backend 地址（必填，无默认企业地址） |
| `SHIPHELM_GATEWAY_PORT` | 监听端口（默认 `18082`） |
| `SHIPHELM_ALLOWED_ORIGINS` | 精确允许的浏览器 Origin 列表，逗号分隔，禁止 `*` |
| `SHIPHELM_CONVERSATION_ORIGINS` | 会话通道允许的浏览器 Origin 列表，逗号分隔，禁止 `*` |
| `SHIPHELM_SHARED_SECRET` / `BRIDGE_SHARED_SECRET` | 本机管理与 `/api/vibe/*` Bearer 鉴权密钥（必填） |
| `SHIPHELM_CLAUDE_BIN` | 自定义本机 `claude` 可执行文件路径 |

> 命令行参数（`--backend-url`、`--port`、`--allowed-origins`）优先级高于配置文件与环境变量。
