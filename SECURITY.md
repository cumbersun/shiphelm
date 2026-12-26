# 安全策略（Security Policy）

感谢您协助保护 ShipHelm 及自托管社区的安全。本文说明 ShipHelm 的支持版本、安全漏洞私密披露流程、响应 SLA 与凭据/信任边界。

架构层面的安全不变量与模块边界详述见 [安全与信任边界](docs/security.md) 与 [认证与会话架构](docs/architecture/auth.md)。

## 支持的版本

| 版本 | 支持状态 | 说明 |
| --- | --- | --- |
| `v0.1.x` / `main` | 支持安全修复 | 当前 v0.1 首发范围（`apps/backend`、`apps/frontend`、`apps/local-gateway`、`apps/mcp-server` 与 `packages/*`） |
| 可选应用（`v0.2+` 规划） | 暂不支持 | `apps/desktop`、`apps/console`、`apps/agent-mcp`、`apps/data-platform`、`apps/event-consumer` 默认不随 v0.1 启用 |

## 报告安全漏洞（私密披露）

**请勿通过公开 GitHub Issue、Pull Request 或公开讨论区披露未修复的安全漏洞。**

请通过以下私密渠道提交漏洞报告：

- **GitHub Security Advisories（推荐）**：访问 [Report a vulnerability](https://github.com/cumbersun/shiphelm/security/advisories/new) 提交私密安全通告。

为加速复现与评估，请在报告中尽量包含：

1. 受影响的模块、版本或 Commit SHA；
2. 漏洞类型与潜在影响（例如认证绕过、跨空间越权、凭据泄露、本地提权/命令注入、CORS/Origin 绕过）；
3. 最小可复现步骤、请求样本或概念验证（PoC），**请务必脱敏，不要附带真实生产凭据或用户隐私数据**；
4. 已知的缓解措施或修复建议（如有）。

## 响应与披露 SLA

| 阶段 | 目标时限 | 说明 |
| --- | --- | --- |
| 首次确认（Acknowledge） | **72 小时内** | 维护者确认收到报告并建立私密沟通 |
| 初步评估（Triage） | **7 天内** | 确认漏洞有效性、严重等级（CVSS）与修复计划 |
| 修复与发布 | 按严重程度排期 | Critical / High 漏洞优先修复；修复前与报告者同步进度 |
| 协调公开披露 | 修复发布后 | 默认遵循协调披露原则，在补丁发布并提供升级指引后再公开细节 |

## 凭据边界与公开协作红线

ShipHelm 严格隔离以下 6 类凭据，它们各自独立签发、校验与撤销，**严禁混用或互相替代**：

1. **Web 会话 Cookie**：由 Backend Redis `AuthCenter` 签发，仅用于浏览器访问 Outer `:3460`。
2. **Gateway 一次性安装/绑定票据**：短时效（10 分钟）且经 Redis 原子单次消费，仅用于首次绑定本机设备。
3. **Gateway 持久设备凭据**：仅存储 SHA-256 哈希，绑定响应仅返回一次；客户端在 Linux 上优先使用 Secret Service keyring（回退 `0700`/`0600` 属主文件），在 Windows 上使用当前用户作用域 DPAPI 加密存储。
4. **Gateway loopback 本机令牌（`SharedSecret`）**：严格绑定 `127.0.0.1` 并强制 fail-closed，与精确 `AllowedOrigins` 校验共同保护本机管理与会话接口。
5. **MCP 个人凭据（`shmcp_`）**：独立签发、轮换与撤销，仅用于 Inner `:9580` 的四项 MCP 工具路由（`Authorization: Bearer shmcp_...`），不可用 Web Cookie 或 Gateway 凭据替代。
6. **GitHub OAuth App Secret**：仅由 Backend 服务端读取用于换取用户信息，不落库、不暴露给浏览器。

参与 Issue、PR 或安全讨论时，请严守以下红线：

- **严禁提交或粘贴真实密钥、Token、会话 Cookie、私钥或内部环境域名**；
- 若不慎在公开 Issue/PR/Commit 中泄露凭据，请立即在对应系统（GitHub OAuth App、Web MCP Token 管理页、Gateway 设备管理页或 `.env`）执行**撤销与轮换**，再清理记录；
- 自托管部署切勿将 Backend Inner `:9580` 直接暴露到公网（详见 [自托管部署指南](docs/self-hosting.md)）。
