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
  - 默认关闭 Nacos、OTLP Telemetry 与全部 B 组/深耦合企业集成（`TransFlow`、`Nimbus`、`Lark/ABee`、`Nexus`、`Limen`、`SSO`、`ProductAcceptance`），不初始化外部客户端、不启动企业外呼定时任务；其中登录态 `GET /api/abee/config` 通过 `limen.enabled` 反映当前生效的 Limen 代理配置状态（开源默认、无效或不完整配置恒为 `false`，且仅本地配置判定不向上游发起健康探测、不暴露上游地址或凭据）；保留能力（`GitLab`、`Meegle`、`Multica`、用例导入）无内部默认地址，仅在显式配置后启用；
  - 默认停用管理员历史排期回填后台 Worker 与接口（`/api/admin/requirements/scheduling-backfill-jobs*`），避免访问未纳入公开迁移的历史回填任务表；非管理员访问仍返回 `403`，管理员经既有鉴权与参数校验后返回明确的 `503` 停用提示，不影响日常需求排期与资源日历；
  - Inner 默认仅绑定 `127.0.0.1:9580`；
  - 启动期强制 fail-closed 校验：公开/开源 Profile 或任意非 `dev` 模式下若开启 `Auth.DisableMiddleware: true`、`Auth.SSO.Debug: true` 或 `Auth.AllowDemoUserIDFallback: true`，Backend 将直接报错并拒绝启动；
  - 公开自托管认证闭环已在 Backend 落地（直接运行 `shiphelm-oss.yaml` 时默认均关闭、按需显式开启；根 `docker-compose.yml` 缺省开启本地密码登录 `SHIPHELM_LOCAL_AUTH_ENABLED=true`，但两项管理员变量均留空时不创建默认账号，仅使用 GitHub OAuth 时可显式设为 `false`）：GitHub OAuth（`/api/auth/providers`、`/api/auth/github/login`、`/api/auth/github/callback`、`user_identities`）、本地账号密码登录（`POST /api/auth/login/local`、`user_local_credentials` `bcrypt` 加盐哈希、禁止公开自助注册、失败限流与防枚举）、首位平台管理员显式引导（`SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID` 与 `SHIPHELM_LOCAL_ADMIN_USERNAME` + `SHIPHELM_LOCAL_ADMIN_PASSWORD`）及开源 Profile 默认封堵 `/api/auth/login/sso`（返回 `403`），详见[认证与会话架构](architecture/auth.md)。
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
- Local Gateway（`apps/local-gateway`）Linux / Windows 原生受保护凭据存储、跨平台编译与撤销断连闭环已落地（`S3-5`）：
  - **受保护设备凭据存储**：通过 `internal/conversation/device` 抽象平台无关 `ProtectedCredentialStore` 接口并按 `backend_url` 哈希作用域隔离。Linux 优先使用 Secret Service keyring（通过 `secret-tool` 以 `stdin` 传参，严禁经命令行参数传递密钥），不可用时记录清晰脱敏告警并回退至 `0700` 目录 / `0600` 属主私有文件（拒绝符号链接与过宽权限）；Windows 使用当前用户作用域 DPAPI（`CryptProtectData`/`CryptUnprotectData`，`CRYPTPROTECT_UI_FORBIDDEN` + 按环境派生 entropy）加密持久化并校验属主与非重解析点；旧 macOS Keychain 通过 `//go:build darwin` 隔离；所有日志、错误与 stdout/stderr 零凭据明文；
  - **跨平台系统调用隔离**：通过 `*_unix.go` / `*_windows.go` build tags 拆分 `lifecycle`、`attachments`、`skillcache`、`providersetup`、`provider`、`supervisor`、`browserws`、`maintenance` 与 `cmd` 中的文件锁（`Flock`/`LockFileEx`）、符号链接/重解析点防护（`O_NOFOLLOW`/`FILE_FLAG_OPEN_REPARSE_POINT`）、属主校验与子进程组/Windows Job Object 终止，`GOOS=linux` 与 `GOOS=windows` 均可零阻塞编译；外部输入一律以固定可执行文件与参数数组启动，严禁 shell 字符串拼接；
  - **绑定与撤销断连停机**：绑定请求按实际运行平台（`linux`/`windows`）与架构上报；当服务端返回 HTTP `401` 或 WS 关闭码 `4003`（`device revoked`）时，Gateway 立即终止自动重连循环、清除本地已撤销凭据、将 `Supervisor` 置为永久撤销态（拒绝一切新任务并停止/收敛进行中执行），且诊断日志全程脱敏。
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

- Backend 与 Frontend 公开认证闭环（GitHub OAuth、显式本地登录开关、首位平台管理员显式引导与开源 Profile 默认关闭 `/api/auth/login/sso`）已由 `S1-4` / `S1-5` / `S2-5` 落地；端到端冷启动验收归属 `S4-3`。
- Backend 侧独立 MCP 个人凭据签发/轮换/撤销与 Inner 四项路由鉴权隔离（`S3-1`）、MCP Server 客户端独立凭据头与 fail-closed 校验（`S3-2`）以及 Frontend 个人凭据管理页（`S3-6`）均已落地；端到端撤销验收归属 `S4-3`。
- Backend 侧 Gateway 跨平台绑定与即时断连（`S3-3`）、Gateway 企业默认地址清理与 loopback `SharedSecret` fail-closed（`S3-4`）、Local Gateway Linux/Windows 原生受保护凭据存储与撤销断连停机（`S3-5`）、Frontend 跨平台设备管理页（`S3-6`）及公开构建发行脚本（`S3-7`）均已落地；Linux/Windows 实机绑定、凭据保护与撤销重连验收归属 `S4-3`。
- 根 Compose 默认不再映射 Inner `:9580` 到宿主机（`api` 容器内 Inner 仅监听容器自身 `127.0.0.1:9580`），密钥改由 `.env` 显式提供；同机接入 MCP / Local Gateway 时须显式叠加 [`deploy/local-inner/docker-compose.yml`](../deploy/local-inner/docker-compose.yml)（通过共享 `api` 网络命名空间的白名单 Nginx sidecar 仅在宿主机 `127.0.0.1:9580` 放行 4 条 MCP 工具路由与 4 条 Gateway 必需路由，拒绝非 loopback `Host` 与其余内部接口）；面向公网部署前仍须按 [自托管部署指南](self-hosting.md) 配置 HTTPS 反向代理与网络隔离。
- Backend Dockerfile（`golang:1.24-alpine` / `alpine:3.21`）与 Frontend Dockerfile（`node:22-alpine` / `nginx:1.28-alpine`，且 `apps/frontend/nginx.conf` 已移除 `/internal/` Inner 代理及旧 Console/企业路径、反代上游收口至 `api:3460`）均已公开化；其余未随 v0.1 启用的可选应用（如 `event-consumer` 等）Dockerfile 仍留待后续分批脱敏处理。

修复认证、权限、Gateway loopback、MCP 凭据或默认出站行为时，按根及模块 `AGENTS.md` 的安全门禁补回归验证。安全漏洞请通过 [SECURITY.md](../SECURITY.md) 中声明的私密披露入口报告。

Gateway 环境切换默认关闭；部署方显式配置双端映射并保护到 Backend 的连接。请求 Origin 必须精确匹配，目标配置缺失、非法或不一致时拒绝切换。配置方法和边界见 [Gateway 环境切换配置](architecture/gateway-environments.md)。

## 部署站点地址

反馈通知链接使用显式配置的 `LarkNotify.BoardBaseURL` HTTPS 站点 Origin，不接受路径、查询参数或用户信息。Console 跨站请求需显式配置 `Console.AllowedOrigins`；SSO 验证需显式配置 `Auth.SSO.VerifyBaseURL`。
