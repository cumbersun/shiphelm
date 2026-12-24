# Etc 导航

## 核心职责

服务 YAML 配置：RestConf、数据库、Redis、认证、本地 Gateway、可选集成与 Telemetry。入口 `-f` 指向的文件决定本地/开源自托管全量加载模式或可选 Nacos 模式。

## 关键文件与入口 (Files & Entrypoints)

- [`shiphelm-oss.yaml`](./shiphelm-oss.yaml) · **公开自托管默认配置（开源 Profile）**。设置 `Profile: oss`、`Mode: pro`，默认关闭 Nacos、Telemetry 上报与全部 B 组企业集成（`TransFlow`、`Nimbus`、`Lark/ABee`、`Nexus`、`Limen`、`SSO`、`ProductAcceptance`），保障启动与核心无集成路径下零非预期外部出站；并强制开启认证安全校验（开启 `Auth.DisableMiddleware` / `Auth.SSO.Debug` / `Auth.AllowDemoUserIDFallback` 时启动 fail-closed 报错拒绝）。
- [`aicp-local.yaml`](./aicp-local.yaml) · 本地开发全量配置模板（`Mode: dev`），已清理所有内部企业域名默认地址；B 组集成默认关闭，按需通过环境变量或本地覆盖开启。
- [`aicp-api.yaml`](./aicp-api.yaml) · 可选 Nacos 连接引导配置（仅在显式 `-f etc/aicp-api.yaml` 或 `NACOS_ENABLED=true` 时生效，公开自托管默认不依赖 Nacos）。

## 启动与环境变量覆盖

`gateai_aicp.go` 加载配置时开启 `conf.UseEnv()`，支持通过进程环境变量或 `.env`（优先级：进程环境变量 > 仓库根 `.env` > `apps/backend/.env`）注入连接信息与密钥：

```bash
# 公开自托管默认配置（推荐）
POSTGRES_HOST=127.0.0.1 POSTGRES_DB=shiphelm POSTGRES_USER=postgres POSTGRES_PASSWORD=postgres \
REDIS_HOST=127.0.0.1:6379 REDIS_KEY=shiphelm SHIPHELM_JWT_SECRET=replace-with-strong-secret \
go run . -f etc/shiphelm-oss.yaml

# 本地开发配置（默认 -f etc/aicp-local.yaml）
go run .

# 可选 Nacos 配置中心模式
go run . -f etc/aicp-api.yaml
```

`Databases.default` 为 PostgreSQL 单主源连接；校验与配置结构见 [`internal/config/pgconf.go`](../internal/config/pgconf.go) 与 [`shiphelm-oss.yaml`](./shiphelm-oss.yaml)。上级：[`../entry.md`](../entry.md)

## 自动信息审查测试白名单

在开启 `RequirementReviewAI.Enabled: true` 的完整配置中可按需设置：

```yaml
RequirementReviewAI:
  Enabled: true
  InfoReviewSkipUserIDs:
    - "测试用户的 UUID"
```

`InfoReviewSkipUserIDs` 默认空列表，按自动审查触发人的 userId 匹配，覆盖创建需求及节点重新完成的共用入口。命中后不调用 AI，沿用现有 AI 失败后的人工确认状态与页面表现；`Enabled: false` 时仍沿用原有全局关闭后的自动通过逻辑。
