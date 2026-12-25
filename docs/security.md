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
- MCP HTTP 客户端当前未附带独立、可撤销的 MCP 凭据；不能将 MCP 使用视为已完成凭据隔离。
- Gateway 默认企业地址、旧内部命名及空 `SharedSecret` / 通配 CORS 旁路已由 `S3-4` 闭合；Linux / Windows 原生设备凭据受保护存储、撤销重连与公开构建发行仍分别归属 `S3-5`、`S3-6`、`S3-7`。
- 根 Compose 已不再映射 Inner `:9580` 到宿主机（仅容器内网可达），密钥改由 `.env` 显式提供；仍是自托管/开发组合，不得直接作为面向公网的部署模板。
- Backend Dockerfile 已改用公开基础镜像（`golang:1.24-alpine` / `alpine:3.21`）；Frontend、Gateway 等其余 Dockerfile 中仍有内部包源、基础镜像或企业配置引用。

修复认证、权限、Gateway loopback、MCP 凭据或默认出站行为时，按根及模块 `AGENTS.md` 的安全门禁补回归验证。漏洞披露入口在仓库发布前需随 `SECURITY.md` 一并建立。
