# ShipHelm v0.1 公开入口与凭据矩阵

WBS 1.2.1 初稿，源码基线 `24bf773dc`。首发路由以 1.1 能力表和 5.2 反代实现共同确认。表中 Backend 路径为当前注册路径，GitHub OAuth 的确切路径由 3.1 冻结。

| 调用方 | 当前入口 | v0.1 入口、凭据及传输 |
| --- | --- | --- |
| 浏览器 → Web | 主站静态文件与 SPA 路由 | 自托管站点 HTTPS 根路径。公开静态文件随候选制品审核。 |
| 浏览器 ↔ Backend ↔ GitHub | 当前登录入口为 `POST /api/auth/login/sso` | 同源 HTTPS 授权发起和回调。部署实例保存 OAuth App secret，Backend 验证一次性 state 并使用 PKCE，GitHub 数字 ID 映射本地身份，回调建立站点会话。 |
| 浏览器 → Backend | `POST /api/auth/logout`、需求和任务 API，包括 `POST /api/tasks`、`GET /api/tasks/:task_id` | HTTPS，同源站点会话。业务授权依空间成员及资源归属。保留页面及其 API 方法由 1.1、4.x 和 5.2 对照实际请求收齐。 |
| 浏览器 → Backend | `GET /api/execution/local-gateway/status`、`POST /api/execution/local-gateway/install-token`、`POST /api/execution/local-gateway/setup-ticket` | HTTPS 站点会话，短期一次性票据用于安装或绑定流程。6.1 冻结最终票据、撤销及重复绑定语义。 |
| 安装器和设备 → Backend | `GET /internal/v1/gateway/{install.sh,update.sh,version/latest}`，`POST /internal/v1/local-gateways/{bind,setup-ticket/consume}` | 对实际使用的安装及版本入口逐条放行 HTTPS，发布端提供可校验制品。设备通过票据兑换设备凭据，实际公开的引导及兑换路由随 6.1、6.9 收口。 |
| 设备 → Backend | `GET /internal/v1/local-gateways/ws`，平台端客户端用设备 Bearer | WSS，需要代理转发 Upgrade。授权主体为绑定设备。验收重连和撤销，并检查代理和应用日志的凭据处理。 |
| 浏览器 → 设备 | HTTP `127.0.0.1:18082` 的状态与启动 API，以及 `/api/execution/v1/ws` | 设备本机 loopback。应用端核对受信 Origin、连接凭据及敏感操作边界，真实 HTTPS 页面验证预检、本地网络许可与会话建立。详细接口由 1.2.2 接续。 |
| AI 客户端 → 核心 MCP | `StdioServerTransport`，四项工具注册 | 客户端启动独立 stdio 进程，以此验证 initialize、tools/list 和 tools/call。 |
| 核心 MCP → Backend | `GET /internal/v1/tasks/:task_id`、`POST /internal/v1/tasks/:task_id/status`、`POST /internal/v1/tasks/:task_id/result`、`GET /internal/v1/skills/:skill_id/content`。现有客户端请求仅设 JSON Content-Type | HTTPS 反代精确放行四项方法和路径。使用独立的有作用域凭据，由 Backend 派生调用者并检查任务或技能资源权限。7.1–7.2 冻结凭据格式、签发及轮换。 |

## 源码证据

- [Backend 路由注册](../../apps/backend/internal/handler/routes.go) 中的登录、Web 与 Gateway 路由，以及带 `/internal/v1` 前缀的注册组。
- [Web nginx 配置](../../apps/frontend/nginx.conf) 当前使用内部 upstream，按 `/api/` 和 `/internal/` 两个前缀转发。5.2 应依据矩阵收窄公开规则，把 Backend 上游端口置于部署私网，并单独验证实时流缓冲和设备 WS Upgrade。
- [Web Gateway API](../../apps/frontend/src/api/gatewayApi.ts)、[Web 本地对话连接](../../apps/frontend/src/views/local-conversation/session.ts)、[Gateway 浏览器服务](../../apps/local-gateway/internal/server/conversation.go)、[Gateway 绑定请求](../../apps/local-gateway/internal/conversation/device/bind.go)与[平台 WS 客户端](../../apps/local-gateway/internal/conversation/platformclient/client.go)。
- [核心 MCP transport](../../apps/mcp-server/src/index.ts)、[工具注册](../../apps/mcp-server/src/tools/index.ts)及 [Backend HTTP 客户端](../../apps/mcp-server/src/client/backend-client.ts)。

## 验收交接

- 3.x 在真实 OAuth 体验中验证回调、会话轮换与登出，覆盖非成员及跨空间拒绝。
- 5.2 对候选代理自动核对方法、路由、TLS、转发头和流式行为。延期产品、企业回调、管理路由和其他 Inner 路由维持部署私网边界。
- 6.x 从 Linux、Windows 真实浏览器分别验证安装、绑定、撤销、执行、流式会话、取消、重连和历史读取。
- 7.x 从独立 MCP 客户端验证四项工具，并验证 Backend 拒绝缺少凭据、权限不足和越权资源请求。
