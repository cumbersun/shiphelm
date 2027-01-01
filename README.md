# ShipHelm

让 AI 掌舵，把项目从需求推到交付。

ShipHelm 是一个可自托管的开源 AI 研发协作与任务编排平台，将 Web 工作台、Go 核心后端、独立 stdio MCP 服务端与跨平台（Linux / Windows）本机执行网关整合为一套端到端工作流。

## 核心能力（v0.1）

- **全栈自托管**：通过 Docker Compose 一键编排 PostgreSQL 16、Redis 7、自动 SQL 迁移、Go 后端与 Nginx Web 工作台；默认开源 Profile 关闭全部企业内部集成，零非预期外部出站。
- **独立公开认证**：内置基于 Redis 的会话管理，支持 **GitHub OAuth** 与 **本地账号密码登录**（禁止公开自助注册、无内置默认管理员凭据；Docker Compose 默认开启本地密码登录并由部署者在 `.env` 自行配置首位管理员，直接运行开源 YAML 时默认全部关闭）。
- **独立 MCP 服务端（`@shiphelm/mcp-server`）**：无需安装本机网关，即可通过个人 `shmcp_` 凭据在 Cursor、Claude Desktop、Claude Code、Codex 中调用 `platform_*` 任务与技能工具。
- **跨平台 Local Gateway（`shiphelm-gateway`）**：本机常驻 loopback 守护进程（支持 Linux 与 Windows），使用平台受保护凭据存储（Linux Secret Service / Windows DPAPI）安全调度本地 AI 编码 CLI。

## 快速开始（Docker Compose）

```bash
# 1. 复制并编辑环境变量（至少设置 POSTGRES_PASSWORD 与 SHIPHELM_JWT_SECRET；
#    使用 Compose 默认本地密码登录时，在 .env 中成对填写首位管理员凭据；
#    仅使用 GitHub OAuth 时可显式设置 SHIPHELM_LOCAL_AUTH_ENABLED=false）
cp .env.example .env

# 2. 一键构建并启动 PostgreSQL、Redis、自动迁移、Backend 与 Web
docker compose up --build -d

# 3. 验证服务就绪
curl -fsS http://127.0.0.1:3460/ping
curl -fsS http://127.0.0.1:3460/api/auth/providers
```

完整的登录配置（GitHub OAuth / 本地登录）、首位管理员初始化、MCP 独立配置与 Linux / Windows Local Gateway 安装绑定步骤，请查阅 **[自托管部署指南](docs/self-hosting.md)**。

## 仓库目录结构

### v0.1 核心应用

| 目录 | 说明 |
| --- | --- |
| `apps/backend/` | Go 后端核心服务（Outer `:3460` + Inner `:9580`），开源默认配置见 [`etc/shiphelm-oss.yaml`](apps/backend/etc/shiphelm-oss.yaml) |
| `apps/frontend/` | React + TypeScript 主站 Web 工作台（`node:22-alpine` + `nginx:1.28-alpine` 公开镜像） |
| `apps/local-gateway/` | 本机常驻执行网关（`shiphelm-gateway`），支持 Linux / Windows 源码构建与发布包，见 [使用说明](apps/local-gateway/README.md) |
| `apps/mcp-server/` | 标准 stdio MCP 服务端（`@shiphelm/mcp-server`），见 [使用说明](apps/mcp-server/README.md) |

### 共享包、脚本与文档

- `packages/local-conversation-contract/` — 本地对话与 Gateway 共享协议
- `packages/safego/`、`packages/context-search/`、`packages/data-platform-contract/` — 共享 Go 契约与工具包
- `scripts/sql/`、`scripts/shiphelm/` — 公开有序 SQL 迁移、卫生扫描与工程脚本
- `docs/` — [文档地图](docs/README.md)（架构、认证、自托管部署、开发指南、安全边界、路线图与技术债务）

### 可选 / 后续分批开放应用（默认不随 v0.1 启用）

`apps/desktop/`、`apps/console/`、`apps/agent-mcp/`、`apps/data-platform/`、`apps/event-consumer/` 源码已在仓库内保留，规划在 v0.2+ 分批脱敏开放，详见 [路线图](docs/roadmap.md)。

## 文档与社区治理

- **自托管部署**：[自托管部署指南](docs/self-hosting.md)
- **文档总览**：[文档地图](docs/README.md)
- **参与贡献**：[CONTRIBUTING.md](CONTRIBUTING.md) 与 [开发指南](docs/development.md)
- **安全与漏洞披露**：[SECURITY.md](SECURITY.md) 与 [安全与信任边界](docs/security.md)

## 开源协议

本项目基于 [Apache License 2.0](LICENSE) 开源。
