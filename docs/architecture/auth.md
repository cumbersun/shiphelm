# 认证与会话架构

本页描述 ShipHelm 开源自托管部署的 Web 认证、外部身份映射与会话撤销架构。后端路由真源见 [`routes.go`](../../apps/backend/internal/handler/routes.go)，配置真源见 [`shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml) 与 [`auth_redis.go`](../../apps/backend/internal/config/auth_redis.go)。

## 总体设计

- **不依赖企业 SSO**：开源自托管 Profile（`Profile: oss`）默认关闭企业 SSO（`Auth.SSO.Enabled: false`、`Auth.SSO.VerifyBaseURL` 为空且启动校验禁止 `Auth.SSO.Debug`），请求 `POST /api/auth/login/sso` 直接返回 `403`；直接运行 [`shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml) 时同时默认关闭 GitHub OAuth 与本地账号密码登录（零非预期外部出站）。使用根 [`docker-compose.yml`](../../docker-compose.yml) 启动时，`SHIPHELM_LOCAL_AUTH_ENABLED` 缺省注入为 `true`（默认开启本地密码登录入口，不内置默认管理员凭据），仅使用 GitHub OAuth 的部署可显式设为 `false` 关闭。
- **凭据隔离**：Web 会话 Cookie 与 GitHub OAuth `client_secret`、OAuth `access_token`、本地密码哈希严格分离。OAuth `access_token` 仅在回调请求内存期间用于拉取 GitHub 用户信息，不落库、不复用为平台会话令牌、不进入日志或报错；本地密码采用 `bcrypt` 加盐哈希存于独立表，明文口令与哈希均不写入日志或报错。
- **会话与权限解耦**：GitHub 登录与显式本地登录均复用 Backend 内置 Redis [`AuthCenter`](../../apps/backend/internal/pkg/auth/auth.go) 签发独立 Web 会话 Cookie，所有受保护业务请求统一经 [`AuthMiddleware`](../../apps/backend/internal/middleware/auth_middleware.go) 与 [`PermissionMiddleware`](../../apps/backend/internal/middleware/permission_middleware.go) 派生调用者身份并执行空间隔离（未授权空间返回 `403`）。

## GitHub OAuth 登录与会话闭环

```mermaid
sequenceDiagram
    participant Browser as 浏览器 / 前端
    participant Backend as Backend Outer
    participant Redis as Redis
    participant PG as PostgreSQL
    participant GitHub as GitHub OAuth

    Browser->>Backend: GET /api/auth/providers
    Backend-->>Browser: 返回已启用登录方式（无密钥）
    Browser->>Backend: GET /api/auth/github/login
    Backend->>Redis: 写入随机 CSRF state（短 TTL）
    Backend-->>Browser: 302 跳转 GitHub 授权页
    Browser->>GitHub: 用户授权
    GitHub-->>Browser: 302 回调 /api/auth/github/callback?code=...&state=...
    Browser->>Backend: GET /api/auth/github/callback
    Backend->>Redis: 原子 GET+DEL 一次性消费 state
    Backend->>GitHub: POST /login/oauth/access_token 换取 access_token
    Backend->>GitHub: GET /user（必要时补充 /user/emails）
    Backend->>PG: 查找或创建 users 与 user_identities
    Backend->>Redis: AuthCenter.Login 签发会话并写入会话哈希
    Backend-->>Browser: Set-Cookie(HttpOnly, SameSite=Lax) + 302 回跳前端
    Browser->>Backend: GET /api/user/me 或 /api/spaces/:id（携带 Cookie）
    Backend->>Redis: AuthCenter.VerifyToken 校验会话
    Browser->>Backend: POST /api/auth/logout 或 /api/auth/logout-all
    Backend->>Redis: 删除单条或全部会话并清除 Cookie
```

## 公开 API 契约

| 接口 | 鉴权 | 行为与说明 |
| --- | --- | --- |
| `GET /api/auth/providers` | 免鉴权 | 探测已启用的登录能力，返回 `{"github":{"enabled":bool,"login_url":"/api/auth/github/login"},"local":{"enabled":bool},"sso":{"enabled":bool}}`（禁用时省略 `login_url`），绝不返回任何密钥。 |
| `GET /api/auth/github/login` | 免鉴权 | 生成 256-bit 加密随机 CSRF `state` 存入 Redis（默认 TTL 600s），302 跳转至 GitHub 授权页。可选 `return_to`/`redirect` 参数仅接受站内安全相对路径（以 `/` 开头且非 `//`），防止开放重定向。未启用时返回 `503`。 |
| `GET /api/auth/github/callback` | 免鉴权 | 校验并原子消费一次性 `state`（缺失返回 `400`，无效/过期/重放返回 `401` 且不签发会话）；换取 GitHub `access_token` 与用户信息，绑定 `user_identities` / `users`，通过 `AuthCenter` 下发独立 Web 会话 Cookie 后 302 回跳前端。已停用账号返回 `403`。 |
| `POST /api/auth/login/local` | 免鉴权 | 本地账号密码登录。直接运行 `shiphelm-oss.yaml` 时默认关闭（未开启时返回 `403`），根 `docker-compose.yml` 缺省注入 `SHIPHELM_LOCAL_AUTH_ENABLED=true`（可显式设为 `false` 关闭）；无公开自助注册。开启后校验用户名与 `bcrypt` 密码哈希，账号不存在与密码错误统一返回模糊 `401` 并执行恒定耗时比对与失败限流（超限返回 `429` + `Retry-After`）；成功后复用 `AuthCenter` 下发 HttpOnly Cookie，返回 `{userId, username}`。 |
| `GET /api/user/me` | 需登录 | 返回当前已认证用户的 `userId`、`user_key`、`username`、`avatarUrl` 及权限范围（含 `is_super_admin`；内置自服务放行，不依赖额外权限组配置）。 |
| `POST /api/auth/logout` | 需登录 | 立即从 Redis 撤销当前会话并清除认证 Cookie；旧 Cookie 再次访问受保护接口返回 `401`。 |
| `POST /api/auth/logout-all` | 需登录 | 立即从 Redis 撤销当前用户的全部会话并清除认证 Cookie；该用户此前签发的所有 Cookie 均返回 `401`。 |
| `POST /api/auth/login/sso` | 免鉴权 | 可选企业 SSO 入口。在开源 Profile（`shiphelm-oss.yaml`）中 `Auth.SSO.Enabled` 默认 `false`，请求直接返回 `403` 禁用错误，彻底阻断默认回落企业 SSO。 |

## 身份映射模型（`user_identities`）

外部身份映射表通过独立递增迁移脚本 [`20261224_user_identities.sql`](../../apps/backend/sql/migrations/20261224_user_identities.sql) 定义（由仓储 [`user_identity_repo.go`](../../apps/backend/internal/repo/user_identity_repo.go) 维护；统一迁移清单编入由后续 `S1-6a` 收口），不侵入改造 `public.users` 核心列：

- 核心字段：`id`、`user_id`（外键关联 `public.users(id) ON DELETE CASCADE`）、`provider`（如 `github`）、`provider_user_id`、`provider_login`、`email`、`avatar_url`、`created_at`、`updated_at`。
- 唯一约束：`UNIQUE (provider, provider_user_id)`，保证同一外部账号稳定映射到同一本地用户。
- 与 `AuthCenter` 兼容：首次登录自动创建 `users` 记录时采用规范化 `user_key`（`github:<provider_user_id>`），使现有 `VerifyToken`、`RefreshSession`、`Logout`、`LogoutAll` 无缝兼容。若 GitHub `login` 与已有 `users.username` 冲突，自动回退为 `user_key` 避免唯一索引冲突。

## 显式本地登录与无自助注册策略

针对纯内网或无 GitHub OAuth 的自托管部署，ShipHelm 提供显式开关控制的本地账号密码登录：

- **运行方式默认值 & 禁止公开自助注册**：[`shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml) 中 `Auth.Local.Enabled` 与 `Auth.Local.AllowSelfRegister` 默认均为 `false`（直接运行时默认关闭）；根 [`docker-compose.yml`](../../docker-compose.yml) 为简化首次部署缺省注入 `SHIPHELM_LOCAL_AUTH_ENABLED=true`（仅使用 GitHub OAuth 时可显式设为 `false` 停用）。启动校验 [`ValidateRedisAndAuth`](../../apps/backend/internal/config/auth_redis.go) 强制拒绝 `AllowSelfRegister: true`，且不暴露任何公开自助注册路由；未开启本地登录时 `POST /api/auth/login/local` 返回 `403`。
- **独立本地凭据表（`user_local_credentials`）**：通过独立递增迁移脚本 [`20261224_user_local_credentials.sql`](../../apps/backend/sql/migrations/20261224_user_local_credentials.sql) 定义（由 [`user_local_credential_repo.go`](../../apps/backend/internal/repo/user_local_credential_repo.go) 维护；统一迁移清单编入由后续 `S1-6a` 收口），包含 `id`、`user_id`（外键 `public.users(id) ON DELETE CASCADE` 且唯一）、`username`（小写归一化唯一）、`password_hash`、`created_at`、`updated_at`。
- **密码安全与防枚举**：密码统一使用 `golang.org/x/crypto/bcrypt` 加盐哈希存储，严禁明文存储或写死默认口令；本地用户 `user_key` 规范化为 `local:<username>`，复用 `AuthCenter` 签发 Cookie 并完整支持 `POST /api/auth/logout` 与 `POST /api/auth/logout-all`。登录失败时账号不存在与密码错误返回完全一致的 `401`（对不存在账号执行虚拟 `bcrypt` 比对均衡耗时），并由 [`login_rate_limiter.go`](../../apps/backend/internal/pkg/auth/login_rate_limiter.go) 基于 Redis 对 `(clientIP, username)` 执行窗口限流（默认 5 分钟内最多 10 次失败，超限返回 `429`）。

## 首位平台管理员显式引导

ShipHelm **严禁**硬编码默认管理员或将空库首个登录用户隐式提权为管理员，所有平台 `SYSTEM_ADMIN` 引导均须通过环境变量显式声明，并由 [`bootstrap_admin_repo.go`](../../apps/backend/internal/repo/bootstrap_admin_repo.go) 幂等写入 `user_groups`（`SYSTEM_ADMIN`）+ `role_assignments` + `user_group_members`：

1. **GitHub OAuth 首位管理员引导（`SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID`）**：
   - 须配置为正整数 GitHub 数字用户 ID（非可变用户名）；未配置时不会自动提权任何用户。
   - 当对应 GitHub 用户完成 `/api/auth/github/callback` 登录时，幂等授予平台 `SYSTEM_ADMIN` 角色；其他 GitHub ID 绝不会自动获得管理员权限；重复登录保持幂等。
2. **无 GitHub 模式的本地管理员启动期引导（`SHIPHELM_LOCAL_ADMIN_USERNAME` + `SHIPHELM_LOCAL_ADMIN_PASSWORD`）**：
   - 仅当本地登录开关开启（`SHIPHELM_LOCAL_AUTH_ENABLED=true`）且同时显式配置用户名与强口令时，在 Backend 启动装配 [`NewServiceContext`](../../apps/backend/internal/svc/service_context.go) 阶段幂等创建/更新本地管理员账号并授予 `SYSTEM_ADMIN` 角色；两项均留空时不会创建任何默认账号，也不自动生成密码。已部署用户按既有管理员引导规则操作即可。
   - 用户名与密码必须成对配置；用户名须为 3–64 位 `[a-z0-9._@-]`，密码须为 12–72 字节、包含至少两类字符（小写/大写/数字/符号）且不得与用户名相同，不符合时启动 fail-closed 拒绝且报错不回显口令。

## 安全与会话撤销不变量

1. **CSRF `state` 防重放**：`state` 通过 [`oauth_state.go`](../../apps/backend/internal/pkg/auth/oauth_state.go) 以 Redis Lua 原子 `GET` + `DEL` 一次性消费；重放、过期、伪造或跨 provider 的 `state` 一律在调用 GitHub Token 端点前被拒绝。
2. **Cookie 安全属性**：Web 会话 Cookie 固定 `HttpOnly: true`、`Path: "/"`，默认 `SameSite=Lax`（可配置 `Strict`/`Lax`/`None`），`Secure` 由 `Auth.CookieSecure` 控制（`shiphelm-oss.yaml` 默认 `true`），Cookie 名称为 `Auth.CookieName`（`shiphelm-oss.yaml` 为 `shiphelm_token`）。
3. **身份防伪造与跨空间隔离**：`AuthMiddleware` 强制校验会话并阻断不一致的 `X-User-Id` 请求头（`403`）；`PermissionMiddleware` 与业务层 `callerMayReadSpace` 共同校验 `space_id`，未授权空间访问返回 `403`。
4. **日志与报错脱敏**：[`AuthGitHub`](../../apps/backend/internal/config/auth_redis.go) 与 [`AuthLocal`](../../apps/backend/internal/config/auth_redis.go) 均覆写 `String()`/`GoString()` 隐藏敏感凭据；[`redact.go`](../../apps/backend/internal/pkg/auth/redact.go) 与登录逻辑层对上游错误与日志执行脱敏，确保 `client_secret`、授权 `code`、`access_token`、明文密码、`password_hash` 与 Web 会话令牌不以明文出现。

## 配置与环境变量

在直接运行 [`shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml) 时 `Auth.GitHub`、`Auth.Local` 与 `Auth.SSO` 默认全部关闭；使用根 [`docker-compose.yml`](../../docker-compose.yml) 启动时，`SHIPHELM_LOCAL_AUTH_ENABLED` 缺省注入为 `true`（可显式设为 `false` 停用），其余登录方式仍默认关闭。按需调整时可配置 YAML 或通过环境变量覆盖：

### GitHub OAuth 与首位管理员引导

- `SHIPHELM_GITHUB_OAUTH_ENABLED`：设为 `true` 启用（启用时强制校验以下三项必填及 Redis 已启用，缺项启动即 fail-closed 失败）
- `SHIPHELM_GITHUB_CLIENT_ID`：GitHub OAuth App Client ID
- `SHIPHELM_GITHUB_CLIENT_SECRET`：GitHub OAuth App Client Secret
- `SHIPHELM_GITHUB_REDIRECT_URL`：回调地址（例如 `https://<host>/api/auth/github/callback`）
- `SHIPHELM_GITHUB_FRONTEND_REDIRECT_URL`：登录完成后前端跳转地址（默认 `/`）
- `SHIPHELM_GITHUB_AUTHORIZE_BASE_URL` / `SHIPHELM_GITHUB_TOKEN_BASE_URL` / `SHIPHELM_GITHUB_API_BASE_URL`：可选覆盖（用于 GitHub Enterprise 或本地 mock 测试）
- `SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID`：可选，指定首位平台管理员的 GitHub 数字用户 ID

### 显式本地登录与本地管理员引导

- `SHIPHELM_LOCAL_AUTH_ENABLED`：控制本地账号密码登录开关（需同时配置 Redis）。直接运行 `shiphelm-oss.yaml` 时默认 `false`（须显式设为 `true` 启用）；根 `docker-compose.yml` 缺省注入 `true`（仅使用 GitHub OAuth 时可显式设为 `false` 停用）
- `SHIPHELM_LOCAL_ADMIN_USERNAME`：可选，启动期幂等引导的首位本地管理员用户名（须与密码成对配置）
- `SHIPHELM_LOCAL_ADMIN_PASSWORD`：可选，首位本地管理员口令（须满足 12–72 字节及至少两类字符强度要求，禁止写死弱口令）

### 企业 SSO 开源隔离

- 开源 Profile（`Profile: oss`）下 `Auth.SSO.Enabled` 默认为 `false`（缺省亦按禁用处理），请求 `POST /api/auth/login/sso` 返回 `403`；仅当部署方显式设置 `Auth.SSO.Enabled: true` 并配置自有 `Auth.SSO.VerifyBaseURL` 时才会启用企业 SSO。
