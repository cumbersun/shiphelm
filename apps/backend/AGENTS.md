# Backend AGENTS.md

遵循根 [AGENTS.md](../../AGENTS.md) 与 [.codex/rules/code-rule.md](../../.codex/rules/code-rule.md)。目录索引与业务域定位见 [entry.md](entry.md)。

## 硬不变量

1. **路由与装配真源**：实际接口以 [internal/handler/routes.go](internal/handler/routes.go) 为准（非 `.api` 草案）；所有依赖注入收口在 [internal/svc/service_context.go](internal/svc/service_context.go)。
2. **数据库与事务**：采用公开单主源 `PGConf.Connect`；GORM（`internal/repo`）与 goctl sqlx（`internal/model`）跨层事务必须经 `internal/sqladapter` 共用同一 `*sql.DB` / `*sql.Tx`。事务或局部仓储替换派生 `ServiceContext` 时必须通过 `ServiceContext.Clone()`（严禁按值解引用 `*svcCtx` 复制 `liveConfig` 的 `atomic.Pointer` 槽位，避免并发竞争与 `go vet -copylocks` 告警）。
3. **认证与隔离**：复用内置 Redis `AuthCenter` 与现有权限中间件；调用者身份必须从已验会话/凭据派生，严禁信任请求体或未校验 Header 传入的 `user_id`；业务读写强制校验 `space_id` 隔离，敏感凭据在日志与报错中脱敏。
   - Inner `:9580` 不得直接暴露公网；经反向代理开放的 `/internal/v1/*` 路由必须有独立凭据鉴权（其中四项 MCP 路由强制使用 `NewInnerMCPTokenAuthMiddleware` 校验独立 `shmcp_` 个人凭据与空间隔离，拒绝 Cookie/Gateway 凭据替代）。
   - Gateway 设备绑定（`POST /internal/v1/local-gateways/bind`）仅允许白名单平台（`linux`/`windows`/`darwin`）与架构（`amd64`/`arm64`），一次性安装票据经 Redis `GETDEL` 原子单次消费；Outer 设备列表/撤销路由（`/api/execution/local-gateway/devices*`）严格校验会话归属（跨用户返回 `403`），撤销后立即通知 `PlatformGatewayHub` 断开活跃 WS 并拒绝旧凭据重连（`401`）；相关凭据路由严禁进入 HTTP 详情日志或 `request_events` 原始体捕获。
   - 公开或生产配置不得设置 `Auth.DisableMiddleware: true` 或启用 `Auth.SSO.Debug` 旁路。
   - 首位管理员引导必须显式配置 `SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID`；不得依赖固定或隐式管理员身份。
4. **领域与数据兼容**：
   - 修改 `internal/queryengine` 字段或筛选行为必须遵守 [internal/queryengine/AGENTS.md](internal/queryengine/AGENTS.md)；
   - 写入 `requirement_business` 时必须在同一事务双写 `requirement_business_line`，删除需求时软删新表有效行；
   - 数据库变更只新增递增迁移脚本，不静默修改已发布历史 SQL。
5. **公开边界与测试守卫**：公开自托管默认配置为 [etc/shiphelm-oss.yaml](etc/shiphelm-oss.yaml)（`Profile: oss`、`Mode: pro`），开源 Profile 下 B 组与深耦合企业集成默认关闭且零非预期出站，管理员历史排期回填（`Config.SchedulingBackfillEnabled()`）默认停用（后台 Worker 不启动、不访问 `requirement_scheduling_backfill_jobs`，管理员接口经既有鉴权与参数校验后返回 `503`，非管理员仍返回 `403`，日常需求排期与非 OSS 既有路径不受影响），启动校验对 `Auth.DisableMiddleware` / `Auth.SSO.Debug` / `Auth.AllowDemoUserIDFallback` 执行 fail-closed 拒绝；严禁删减权限守卫（如 `internal/pkg/agentmcp/permissions_test.go`、`internal/logic/agent_mcp_caller_space_test.go`）或迎合脏数据（如历史调试别名）刷绿测试。

## 验证命令

```bash
# 受影响包（默认优先）
GOMAXPROCS=2 go test -p 1 -count=1 ./internal/<pkg>

# 全量测试（严格串行限核，防宿主机 OOM）
GOMAXPROCS=2 go test -p 1 -count=1 ./...
```
