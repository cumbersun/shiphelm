# 认证与会话架构

本页描述 ShipHelm 开源自托管部署的 Web 认证、外部身份映射与会话撤销架构。后端路由真源见 [`routes.go`](../../apps/backend/internal/handler/routes.go)，配置真源见 [`shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml) 与 [`auth_redis.go`](../../apps/backend/internal/config/auth_redis.go)。

## 总体设计

- **不依赖企业 SSO**：开源自托管 Profile（`Profile: oss`）默认关闭企业 SSO（`Auth.SSO.VerifyBaseURL` 为空且启动校验禁止 `Auth.SSO.Debug`），并默认关闭 GitHub OAuth（零非预期外部出站）；部署方显式配置 GitHub OAuth App 凭据后即开放公开登录闭环。
- **凭据隔离**：Web 会话 Cookie 与 GitHub OAuth `client_secret`、OAuth `access_token` 严格分离。OAuth `access_token` 仅在回调请求内存期间用于拉取 GitHub 用户信息，不落库、不复用为平台会话令牌、不进入日志或报错。
- **会话与权限解耦**：GitHub 登录复用 Backend 内置 Redis [`AuthCenter`](../../apps/backend/internal/pkg/auth/auth.go) 签发独立 Web 会话 Cookie，所有受保护业务请求统一经 [`AuthMiddleware`](../../apps/backend/internal/middleware/auth_middleware.go) 与 [`PermissionMiddleware`](../../apps/backend/internal/middleware/permission_middleware.go) 派生调用者身份并执行空间隔离（未授权空间返回 `403`）。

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
| `GET /api/user/me` | 需登录 | 返回当前已认证用户的 `userId`、`user_key`、`username`、`avatarUrl` 及权限范围（内置自服务放行，不依赖额外权限组配置）。 |
| `POST /api/auth/logout` | 需登录 | 立即从 Redis 撤销当前会话并清除认证 Cookie；旧 Cookie 再次访问受保护接口返回 `401`。 |
| `POST /api/auth/logout-all` | 需登录 | 立即从 Redis 撤销当前用户的全部会话并清除认证 Cookie；该用户此前签发的所有 Cookie 均返回 `401`。 |
| `POST /api/auth/login/sso` | 免鉴权 | 可选企业 SSO 入口，在 `shiphelm-oss.yaml` 中默认关闭。 |

## 身份映射模型（`user_identities`）

外部身份映射表通过独立递增迁移脚本 [`20261224_user_identities.sql`](../../apps/backend/sql/migrations/20261224_user_identities.sql) 定义（由仓储 [`user_identity_repo.go`](../../apps/backend/internal/repo/user_identity_repo.go) 维护；统一迁移清单编入由后续 `S1-6a` 收口），不侵入改造 `public.users` 核心列：

- 核心字段：`id`、`user_id`（外键关联 `public.users(id) ON DELETE CASCADE`）、`provider`（如 `github`）、`provider_user_id`、`provider_login`、`email`、`avatar_url`、`created_at`、`updated_at`。
- 唯一约束：`UNIQUE (provider, provider_user_id)`，保证同一外部账号稳定映射到同一本地用户。
- 与 `AuthCenter` 兼容：首次登录自动创建 `users` 记录时采用规范化 `user_key`（`github:<provider_user_id>`），使现有 `VerifyToken`、`RefreshSession`、`Logout`、`LogoutAll` 无缝兼容。若 GitHub `login` 与已有 `users.username` 冲突，自动回退为 `user_key` 避免唯一索引冲突。

## 安全与会话撤销不变量

1. **CSRF `state` 防重放**：`state` 通过 [`oauth_state.go`](../../apps/backend/internal/pkg/auth/oauth_state.go) 以 Redis Lua 原子 `GET` + `DEL` 一次性消费；重放、过期、伪造或跨 provider 的 `state` 一律在调用 GitHub Token 端点前被拒绝。
2. **Cookie 安全属性**：Web 会话 Cookie 固定 `HttpOnly: true`、`Path: "/"`，默认 `SameSite=Lax`（可配置 `Strict`/`Lax`/`None`），`Secure` 由 `Auth.CookieSecure` 控制（`shiphelm-oss.yaml` 默认 `true`），Cookie 名称为 `Auth.CookieName`（`shiphelm-oss.yaml` 为 `shiphelm_token`）。
3. **身份防伪造与跨空间隔离**：`AuthMiddleware` 强制校验会话并阻断不一致的 `X-User-Id` 请求头（`403`）；`PermissionMiddleware` 与业务层 `callerMayReadSpace` 共同校验 `space_id`，未授权空间访问返回 `403`。
4. **日志与报错脱敏**：[`AuthGitHub`](../../apps/backend/internal/config/auth_redis.go) 覆写 `String()`/`GoString()` 隐藏 `ClientSecret`；[`redact.go`](../../apps/backend/internal/pkg/auth/redact.go) 与 OAuth 逻辑层对上游错误与日志执行脱敏，确保 `client_secret`、授权 `code`、`access_token` 与 Web 会话令牌不以明文出现。

## 配置与环境变量

在 [`shiphelm-oss.yaml`](../../apps/backend/etc/shiphelm-oss.yaml) 中 `Auth.GitHub` 默认关闭（`Enabled: false` 且凭据为空）。启用时可配置 YAML 或通过环境变量覆盖：

- `SHIPHELM_GITHUB_OAUTH_ENABLED`：设为 `true` 启用（启用时强制校验以下三项必填及 Redis 已启用，缺项启动即 fail-closed 失败）
- `SHIPHELM_GITHUB_CLIENT_ID`：GitHub OAuth App Client ID
- `SHIPHELM_GITHUB_CLIENT_SECRET`：GitHub OAuth App Client Secret
- `SHIPHELM_GITHUB_REDIRECT_URL`：回调地址（例如 `https://<host>/api/auth/github/callback`）
- `SHIPHELM_GITHUB_FRONTEND_REDIRECT_URL`：登录完成后前端跳转地址（默认 `/`）
- `SHIPHELM_GITHUB_AUTHORIZE_BASE_URL` / `SHIPHELM_GITHUB_TOKEN_BASE_URL` / `SHIPHELM_GITHUB_API_BASE_URL`：可选覆盖（用于 GitHub Enterprise 或本地 mock 测试）

## 后续规划（未完成，由 Stage 1 S1-5 / #14 补全）

### 显式本地登录（目标）

- 规划在 `#14`（`S1-5`）补充显式开关控制的本地账号密码登录接口，并接入 `GET /api/auth/providers` 的 `local.enabled` 字段；当前 `local.enabled` 固定返回 `false`。

### 首位管理员引导（目标）

- 规划在 `#14`（`S1-5`）支持通过环境变量 `SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID` 在空库首次登录时显式授予首位系统管理员角色，不依赖固定或隐式管理员账号。
