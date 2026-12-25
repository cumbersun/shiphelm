# 安全与信任边界

本页记录安全不变量、当前实现和开源自托管目标。下列“当前边界”是必须满足的要求，不表示每项已在代码中闭合。当前配置中仍有企业地址、旧登录路径及开发便利项；这些不是公开部署建议，相关发布阻断列在[技术债务](technical-debt.md)。

## 当前边界

- Backend Outer 默认处理浏览器业务请求；Inner 提供 MCP、设备和内部接口。Inner `:9580` 不得直接暴露公网，部署反代只放行明确需要的路由，并对每类调用执行独立鉴权。
- Gateway HTTP 服务严格绑定 `127.0.0.1` loopback（CLI 公开命令名 `shiphelm-gateway`，默认状态目录 `~/.shiphelm-gateway`，自托管示例配置 [`apps/local-gateway/etc/gateway.example.yaml`](../apps/local-gateway/etc/gateway.example.yaml)）：
  - 默认配置零企业地址（`BackendURL`、`MCP.Registry`、`MCP.PackageName` 默认留空）；未显式配置合法 `BackendURL` 或监听非 `127.0.0.1` 地址时，启动期强制 fail-closed 拒绝启动；
  - Origin / CORS 校验严格精确匹配 `scheme + host + port`，严禁通配 `*` 或反射未配置来源，非法 Origin 返回 `403`；
  - loopback 不代表可信：所有本机管理/会话与 `/api/vibe/*` 接口均强制校验本机凭据，`SharedSecret`（或已持久化于 `~/.shiphelm-gateway/bridge-token` 的有效凭据）缺失或为空时严格 fail-closed 拒绝启动与拒绝请求，无空值开发旁路。
- 用户、空间和资源授权由 Backend 从已验证会话或凭据派生。不得从请求体或未验证 Header 接受调用者身份。
- 外部集成默认关闭或要求部署方显式配置；自托管默认运行不得请求企业域名或无关第三方服务。
- Backend 公开自托管默认配置为 [`apps/backend/etc/shiphelm-oss.yaml`](../apps/backend/etc/shiphelm-oss.yaml)（`Profile: oss`、`Mode: pro`）：
  - 默认关闭 Nacos、OTLP Telemetry 与全部 B 组/深耦合企业集成（`TransFlow`、`Nimbus`、`Lark/ABee`、`Nexus`、`Limen`、`SSO`、`ProductAcceptance`），不初始化外部客户端、不启动企业外呼定时任务；保留能力（`GitLab`、`Meegle`、`Multica`、用例导入）无内部默认地址，仅在显式配置后启用；
  - Inner 默认仅绑定 `127.0.0.1:9580`；
  - 启动期强制 fail-closed 校验：公开/开源 Profile 或任意非 `dev` 模式下若开启 `Auth.DisableMiddleware: true`、`Auth.SSO.Debug: true` 或 `Auth.AllowDemoUserIDFallback: true`，Backend 将直接报错并拒绝启动；
  - 公开自托管认证闭环已在 Backend 落地（默认均关闭，按需显式开启）：GitHub OAuth（`/api/auth/providers`、`/api/auth/github/login`、`/api/auth/github/callback`、`user_identities`）、显式本地账号密码登录（`POST /api/auth/login/local`、`user_local_credentials` `bcrypt` 加盐哈希、禁止公开自助注册、失败限流与防枚举）、首位平台管理员显式引导（`SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID` 与 `SHIPHELM_LOCAL_ADMIN_USERNAME` + `SHIPHELM_LOCAL_ADMIN_PASSWORD`）及开源 Profile 默认封堵 `/api/auth/login/sso`（返回 `403`），详见[认证与会话架构](architecture/auth.md)。
- Backend 侧独立 MCP 个人凭据体系（`shmcp_`、`mcp_personal_tokens`）已落地（`S3-1`）：
  - Outer `:3460` 提供需已验 Web 会话的个人自助管理 API（`GET/POST /api/mcp/tokens`、`POST /api/mcp/tokens/:id/rotate`、`POST /api/mcp/tokens/:id/revoke`、`DELETE /api/mcp/tokens/:id`），仅存储 SHA-256 哈希与脱敏展示前缀（`shmcp_<8hex>...`），明文仅在创建/轮换响应返回一次且响应头禁用缓存（`Cache-Control: no-store`），管理端路由不进入 `request_events` 捕获；
  - Inner `:9580` 四项 MCP 工具路由（`GET /internal/v1/tasks/:task_id`、`POST /internal/v1/tasks/:task_id/status`、`POST /internal/v1/tasks/:task_id/result`、`GET /internal/v1/skills/:skill_id/content`）强制校验独立 `Authorization: Bearer shmcp_...` 凭据，拒绝 Web 会话 Cookie、Gateway 设备凭据与遗留 `amcp_` API 凭据替代，且不受 `DisableMiddleware`/`LocalAuthBypass` 旁路影响；
  - 调用者 `user_id` 与允许的 `space_id` 范围严格由已验 Token 记录与实时空间授权派生：缺失/无效/过期/已撤销/轮换前旧 Token 返回 `401`，跨空间访问或伪造 `X-User-Id`/查询参数/请求体 `user_id` 返回 `403`，日志、请求转储与错误响应对明文 Token 全程脱敏。
- MCP Server（`apps/mcp-server`）独立凭据客户端闭环已落地（`S3-2`）：
  - 启动期强制 fail-closed 校验独立 MCP 凭据（`SHIPHELM_MCP_TOKEN`，兼容别名 `MCP_TOKEN`，严禁复用 Web 会话 Cookie 或 Gateway 设备凭据）、`BACKEND_URL`（仅允许合法 `http://`/`https://` 且禁止 URL 内嵌凭据）与 `BACKEND_TIMEOUT_MS`，缺失或非法配置立即向 `stderr` 输出脱敏错误并退出，不发送匿名请求、不污染 `stdout`（MCP JSON-RPC 通道）；
  - 所有 `/internal/v1/*` 请求统一附带 `Authorization: Bearer <token>`，将后端 `401`（凭据无效/过期/已撤销）、`403`（跨空间无权）及网络不可达/超时映射为清晰的脱敏 MCP 工具错误，并在错误对象、诊断日志、`stdout` 与 `stderr` 中对凭据全程零泄露。
- Backend 侧 Gateway 跨平台绑定与设备凭据撤销闭环已落地（`S3-3`）：
  - 绑定校验（`POST /internal/v1/local-gateways/bind`）正式允许显式白名单平台 `linux`、`windows`（及兼容 `darwin`）与架构 `amd64`、`arm64`，未知/空/大小写异常/路径注入等非法值在消费一次性票据前即返回 `400`；
  - 一次性安装/绑定票据由 Redis `GETDEL` 原子单次消费（10 分钟有效期），重放或过期返回 `401`；兑换的持久设备凭据仅在数据库持久化 SHA-256 哈希，明文仅在绑定响应（`Cache-Control: no-store`）返回一次，且严禁替代 Web 会话 Cookie 或 MCP `shmcp_` 凭据；
  - Outer `:3460` 提供需已验 Web 会话的设备列表与主动撤销接口（`GET /api/execution/local-gateway/devices`、`POST /api/execution/local-gateway/devices/:device_id/revoke`、`DELETE /api/execution/local-gateway/devices/:device_id`），响应仅返回脱敏设备元数据（无 Token 明文/哈希）；跨用户撤销他人设备返回 `403`，不存在返回 `404`；
  - 撤销操作在事务内原子设置 `revoked_at` 并清空在线状态，同时通知 `PlatformGatewayHub`（及 Redis 跨实例广播通道）以关闭码 `4003` 立即断开目标设备活跃 Platform WS 连接且不影响其他设备，后续使用已撤销设备凭据重连 WS 或调用 `/internal/v1/local-gateways/*` 接口均返回 `401`；上述 Gateway 凭据路由已纳入 HTTP 日志脱敏与 `request_events` 忽略清单。
- 真实凭据不得进入源码、测试夹具、日志、错误消息或发布制品。测试凭据必须合成且作用域隔离。

## 凭据隔离目标

以下凭据承担不同信任关系，不能复用或互相替代：

1. Web 会话 Cookie；
2. Gateway 一次性安装/绑定票据；
3. Gateway 持久设备凭据；
4. Gateway loopback 本机令牌；
5. MCP 用户凭据；
6. GitHub OAuth App Secret。

每种凭据都应有明确签发者、校验方、作用域、存储位置、过期和撤销行为。凭据值不得明文记录。Linux 和 Windows 的 Gateway 设备凭据应使用各平台受保护存储。

## 当前尚未闭合的边界

- Backend 侧公开认证闭环（GitHub OAuth、显式本地登录开关、首位平台管理员显式引导及开源 Profile 默认关闭 `/api/auth/login/sso`）已闭合；Frontend 公开登录页与会话流接入仍在 Stage 2（`S2-5`）交付中。
- Backend 侧独立 MCP 个人凭据签发/轮换/撤销与 Inner 四项路由鉴权隔离已由 `S3-1` 闭合，MCP Server 客户端独立凭据头、fail-closed 校验与错误映射已由 `S3-2` 闭合；Frontend 个人凭据管理页对接（`S3-6`）仍在 Stage 3 交付中。
- Backend 侧 Gateway 跨平台绑定（Linux/Windows）、设备列表/撤销接口与活跃 WS 即时断连已由 `S3-3` 闭合；Gateway 默认企业地址、旧内部命名及空 `SharedSecret` / 通配 CORS 旁路已由 `S3-4` 闭合；Linux / Windows 原生设备凭据受保护存储、客户端撤销重连与前端设备管理页及公开构建发行仍分别归属 `S3-5`、`S3-6`、`S3-7`。
- 根 Compose 已不再映射 Inner `:9580` 到宿主机（仅容器内网可达），密钥改由 `.env` 显式提供；仍是自托管/开发组合，不得直接作为面向公网的部署模板。
- Backend Dockerfile 已改用公开基础镜像（`golang:1.24-alpine` / `alpine:3.21`）；Frontend、Gateway 等其余 Dockerfile 中仍有内部包源、基础镜像或企业配置引用。

修复认证、权限、Gateway loopback、MCP 凭据或默认出站行为时，按根及模块 `AGENTS.md` 的安全门禁补回归验证。漏洞披露入口在仓库发布前需随 `SECURITY.md` 一并建立。
