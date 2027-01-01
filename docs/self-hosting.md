# ShipHelm 自托管部署指南

本手册面向首次部署 ShipHelm 的外部用户，提供从零开始的完整步骤：使用 Docker Compose 启动全栈服务、配置 GitHub OAuth 或本地登录并初始化首位平台管理员、独立配置 MCP Server，以及在 Linux / Windows 上安装并绑定 Local Gateway。

> **安全边界提示**：默认开源 Profile（[`apps/backend/etc/shiphelm-oss.yaml`](../apps/backend/etc/shiphelm-oss.yaml)）关闭全部企业内部集成与默认登录方式，不产生非预期外部出站；通过根 [`docker-compose.yml`](../docker-compose.yml) 启动时，为简化首次部署，默认开启本地账号密码登录（`SHIPHELM_LOCAL_AUTH_ENABLED` 缺省为 `true`），但**不内置任何默认管理员凭据**，也不会自动生成密码，须由部署者在 `.env` 中自行配置首位管理员凭据（仅使用 GitHub OAuth 时可显式设为 `false`）。详细安全模型见 [安全与信任边界](security.md) 与 [认证与会话架构](architecture/auth.md)。

## 1. 环境要求

| 组件 | 要求 | 用途 |
| --- | --- | --- |
| Docker Engine + Compose v2 | 支持 `docker compose` 子命令 | 一键启动 PostgreSQL 16、Redis 7、迁移、Backend 与 Web |
| `openssl` 与 `curl` | 系统常见工具 | 生成随机密钥与健康检查 |
| Node.js >= 20（可选） | 仅使用独立 MCP 客户端时必需 | 运行 `npx @shiphelm/mcp-server` |
| Go 1.24+（可选） | 仅从源码构建 Local Gateway 时必需 | 编译 Linux / Windows `shiphelm-gateway` 二进制 |

## 2. 使用 Docker Compose 快速启动

### 2.1 准备环境变量文件 `.env`

在仓库根目录复制示例配置：

```bash
cp .env.example .env
```

编辑 `.env`，至少修改以下两项必填密钥（切勿使用示例默认值，也不要提交 `.env` 到 Git）：

```bash
# 生成 32 字节随机十六进制串作为 SHIPHELM_JWT_SECRET
openssl rand -hex 32
```

在 `.env` 中填入：

```dotenv
POSTGRES_USER=postgres
POSTGRES_PASSWORD=<替换为高强度数据库密码>
POSTGRES_DB=shiphelm
SHIPHELM_JWT_SECRET=<替换为上方生成的随机密钥>
```

### 2.2 启动服务并验证健康状态

在仓库根目录执行：

```bash
docker compose up --build -d
```

Compose 会按依赖顺序自动完成：
1. 启动 `postgres`（PostgreSQL 16）与 `redis`（Redis 7）；
2. 运行一次性 `migrate` 服务执行公开有序 SQL 迁移（`scripts/sql/shiphelm/migrate.py`）；
3. 启动 `api`（Backend Outer `:3460`；Inner `:9580` 仅监听 `api` 容器自身 loopback `127.0.0.1:9580`，默认**不**向宿主机或公网发布端口）；
4. 启动 `web`（Nginx `:80`，仅将 `/api/` 与 `/api/realtime/` 反向代理至 `api:3460`，绝不转发 `/internal/`）。

等待服务就绪后执行健康检查：

```bash
# 1. Backend 存活检查（预期返回 ok / 200）
curl -fsS http://127.0.0.1:3460/ping

# 2. 探测当前已启用的登录方式（绝不返回密钥；Compose 默认 local.enabled=true，github/sso 为 false）
curl -fsS http://127.0.0.1:3460/api/auth/providers

# 3. 检查 Web 前端首页（预期返回 HTTP 200）
curl -fsSI http://127.0.0.1/ | head -n 5
```

此时浏览器访问 `http://127.0.0.1/` 即可打开 ShipHelm 登录页。Compose 默认已开启本地账号密码登录，但不会自动创建默认账号，请按第 3 节配置首位管理员凭据或切换为 GitHub OAuth。

## 3. 配置登录方式与首位平台管理员

ShipHelm **绝不内置共享默认管理员凭据或弱口令**，也不会自动生成密码、额外提供试用配置，或把空库首个登录用户隐式提权为管理员。你可以通过以下两种方式之一（或同时）启用认证与首位平台管理员（`SYSTEM_ADMIN`）。

### 两种运行方式的默认值与首次部署分支

| 运行方式 | 本地密码登录（`SHIPHELM_LOCAL_AUTH_ENABLED`） | GitHub OAuth / 企业 SSO | 首次部署操作要点 |
| --- | --- | --- | --- |
| **Docker Compose（[`docker-compose.yml`](../docker-compose.yml)）** | **默认开启**（缺省注入 `true`） | 默认关闭 | 使用本地密码登录时，只需在 `.env` 成对配置符合校验的首位管理员凭据；若仅使用 GitHub OAuth，可在 `.env` 中显式设置 `SHIPHELM_LOCAL_AUTH_ENABLED=false` 关闭本地登录。 |
| **直接运行开源 YAML（[`apps/backend/etc/shiphelm-oss.yaml`](../apps/backend/etc/shiphelm-oss.yaml)）** | **默认关闭**（`Auth.Local.Enabled: false`） | 默认关闭 | 使用本地密码登录时，须显式设置 `SHIPHELM_LOCAL_AUTH_ENABLED=true`（或在自定义 YAML 中启用）并提供成对管理员凭据。 |

- **空凭据不引导默认账号**：当 `SHIPHELM_LOCAL_ADMIN_USERNAME` 与 `SHIPHELM_LOCAL_ADMIN_PASSWORD` **均留空**时，启动期**不会**创建任何默认本地账号；若仅填写其中一项，Backend 启动会 fail-closed 拒绝启动。
- **已部署用户说明**：若库中已存在管理员账号，沿用既有管理员引导与登录规则即可；重复配置同名本地管理员变量会幂等更新该账号的密码与 `SYSTEM_ADMIN` 角色，引导完成后也可清空环境变量，已创建的本地管理员仍可正常登录。

> **提示**：开启 GitHub OAuth 等附加开关时，推荐在仓库根目录创建本地 `docker-compose.override.yml`（不修改跟踪文件）传入环境变量，再执行 `docker compose up -d api` 使配置生效。

### 方式 A：GitHub OAuth 登录（推荐用于团队自托管）

1. 在 GitHub 打开 **Settings → Developer settings → OAuth Apps → New OAuth App**：
   - **Homepage URL**：`https://<你的域名>`（本机试用可填 `http://127.0.0.1`）
   - **Authorization callback URL**：`https://<你的域名>/api/auth/github/callback`（本机试用可填 `http://127.0.0.1/api/auth/github/callback`）
   - 记录生成的 **Client ID** 与 **Client Secret**。
2. 查询你的 GitHub **数字用户 ID**（不可变，非用户名）：
   ```bash
   curl -fsS https://api.github.com/users/<你的GitHub用户名> | grep '"id":'
   ```
3. 在 `.env` 中填入（若仅使用 GitHub OAuth、不希望开放本地密码登录，可同时显式停用 Compose 的本地登录开关）：
   ```dotenv
   SHIPHELM_LOCAL_AUTH_ENABLED=false
   SHIPHELM_GITHUB_CLIENT_ID=<你的Client ID>
   SHIPHELM_GITHUB_CLIENT_SECRET=<你的Client Secret>
   SHIPHELM_GITHUB_REDIRECT_URL=https://<你的域名>/api/auth/github/callback
   SHIPHELM_GITHUB_FRONTEND_REDIRECT_URL=/
   SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID=<你的GitHub数字ID>
   ```
4. 在仓库根目录创建 `docker-compose.override.yml` 显式开启 GitHub OAuth 开关：
   ```yaml
   services:
     api:
       environment:
         SHIPHELM_GITHUB_OAUTH_ENABLED: "true"
   ```
5. 重启 `api` 并验证 `/api/auth/providers` 中 `"github":{"enabled":true,...}`（若已显式设置 `SHIPHELM_LOCAL_AUTH_ENABLED=false`，`"local":{"enabled":false}` 且 `POST /api/auth/login/local` 返回 `403`）：
   ```bash
   docker compose up -d api
   curl -fsS http://127.0.0.1:3460/api/auth/providers
   ```
6. 在浏览器打开 ShipHelm 登录页，点击 **使用 GitHub 登录** 完成授权。当登录用户的 GitHub 数字 ID 匹配 `SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID` 时，系统自动幂等授予 `SYSTEM_ADMIN` 角色。

### 方式 B：本地账号密码登录（适用于纯内网 / 无 GitHub 环境）

本地登录**严禁公开自助注册**，也不提供共享默认账号或自动生成密码。使用根 Docker Compose 启动时，本地登录开关默认已开启（`SHIPHELM_LOCAL_AUTH_ENABLED` 缺省为 `true`）；直接运行 [`apps/backend/etc/shiphelm-oss.yaml`](../apps/backend/etc/shiphelm-oss.yaml) 时默认关闭，须显式设置 `SHIPHELM_LOCAL_AUTH_ENABLED=true`。

启用首位本地管理员须成对配置满足以下校验规则的凭据（两项均留空时不会创建默认账号）：

- **用户名规则**：3–64 位，仅允许 `[a-z0-9._@-]`；
- **密码规则**：12–72 字节，至少包含两类字符（小写字母 / 大写字母 / 数字 / 符号），且不得与用户名相同（不满足时 Backend 启动期 fail-closed 拒绝启动）。

1. 在 `.env` 中填入你自行设定的首位管理员用户名与强密码：
   ```dotenv
   SHIPHELM_LOCAL_ADMIN_USERNAME=<你的管理员用户名>
   SHIPHELM_LOCAL_ADMIN_PASSWORD=<12位以上高强度随机密码>
   ```
2. 按运行方式确认开关：
   - **Docker Compose**：根 `docker-compose.yml` 缺省已将 `SHIPHELM_LOCAL_AUTH_ENABLED` 设为 `true`，无需额外编写 `docker-compose.override.yml`，直接重启 `api` 即可；
   - **直接运行开源 YAML**：须在启动 Backend 进程前显式导出 `SHIPHELM_LOCAL_AUTH_ENABLED=true`（或在自定义 YAML 中将 `Auth.Local.Enabled` 设为 `true`）。
3. 重启 `api` 并验证 `/api/auth/providers` 中 `"local":{"enabled":true}`：
   ```bash
   docker compose up -d api
   curl -fsS http://127.0.0.1:3460/api/auth/providers
   ```
4. 在浏览器打开 ShipHelm 登录页，使用上述管理员用户名与密码登录。

> **关于 HTTPS 与 Cookie**：开源默认配置 [`apps/backend/etc/shiphelm-oss.yaml`](../apps/backend/etc/shiphelm-oss.yaml) 中 `Auth.CookieSecure` 默认为 `true`。生产环境请务必在前端挂载 HTTPS 反向代理；若仅在本机纯 HTTP（`http://127.0.0.1`）试用，现代浏览器通常对 `127.0.0.1` / `localhost` 放行 `Secure` Cookie，如遇非 localhost 纯 HTTP 局域网测试无法保持会话，请挂载自定义 YAML 将 `Auth.CookieSecure` 设为 `false`（切勿用于公网）。

## 4. 独立配置 MCP Server（无需安装 Local Gateway）

AI IDE 或命令行智能体（Cursor、Claude Desktop、Claude Code、Codex）可通过标准 stdio MCP 协议直接调用 ShipHelm 任务与技能工具，**无需安装 Local Gateway**。

### 4.1 显式启用同机受控 Inner 入口（`127.0.0.1:9580`）

> **适用拓扑与限制（v0.1）**：本节仅支持**同机部署**（Docker 宿主机与你的 IDE MCP 客户端 / Local Gateway 运行在**同一台机器**上）。文中的 `127.0.0.1` / `localhost` 均指 **Docker 宿主机本机**。异机接入与团队内网远程反代不属于本指南当前已支持范围，请勿通过公网或修改 `apps/frontend/nginx.conf` 暴露 Inner。

公开镜像默认使用 [`apps/backend/etc/shiphelm-oss.yaml`](../apps/backend/etc/shiphelm-oss.yaml)，其 Backend Inner 仅监听 **`api` 容器自身**的 `127.0.0.1:9580`。因此**不能**仅在 `api` 上追加 `"127.0.0.1:9580:9580"` 宿主机端口映射（Docker 端口转发会落到容器 `eth0`，无法到达容器内 loopback）。

仓库提供了显式同机接入叠加配置 [`deploy/local-inner/docker-compose.yml`](../deploy/local-inner/docker-compose.yml) 与白名单代理 [`deploy/local-inner/nginx.conf`](../deploy/local-inner/nginx.conf)：
- `inner-proxy`（`nginx:1.28-alpine`）以 `network_mode: "service:api"` 与 `api` 共享网络命名空间，在容器内 `19580` 端口监听并转发至同命名空间的 `http://127.0.0.1:9580`；
- 宿主机仅绑定 `127.0.0.1:9580 -> 19580`（不监听任何非 loopback 网卡），并拒绝非 loopback `Host` 请求（包括容器内网直连 `api:19580`）；
- 白名单代理**仅放行**以下 8 条路由及对应 HTTP 方法，其余所有内部管理/迁移/巡检/回调接口一律返回 `403`：
  - MCP 四条工具路由（强制校验独立 `Authorization: Bearer shmcp_...`）：`GET /internal/v1/tasks/:task_id`、`POST /internal/v1/tasks/:task_id/status`、`POST /internal/v1/tasks/:task_id/result`、`GET /internal/v1/skills/:skill_id/content`；
  - Local Gateway 必需路由（强制校验一次性绑定票据或持久设备凭据）：`POST /internal/v1/local-gateways/bind`、`GET /internal/v1/local-gateways/ws`、`GET /internal/v1/gateway/config`、`GET /internal/v1/gateway/version/latest`。

**启用同机受控 Inner 入口**（在仓库根目录执行）：

```bash
docker compose -f docker-compose.yml -f deploy/local-inner/docker-compose.yml up -d
```

**关闭并恢复默认隔离状态**（移除 `inner-proxy` 并重建 `api` 以撤回宿主机 `127.0.0.1:9580` 映射）：

```bash
docker compose -f docker-compose.yml -f deploy/local-inner/docker-compose.yml stop inner-proxy \
  && docker compose -f docker-compose.yml -f deploy/local-inner/docker-compose.yml rm -f inner-proxy \
  && docker compose up -d --force-recreate api
```

如需静态核对默认隔离与叠加配置是否合规，可在仓库根目录执行：

```bash
python3 deploy/local-inner/check-compose.py
```

> **凭据边界提醒**：Web 会话 Cookie 仅用于 Outer `:3460`（Web 浏览器）；MCP 个人凭据（`shmcp_`）仅用于上述四条 MCP 工具路由；Gateway 一次性绑定票据（10 分钟单次消费）、Gateway 持久设备凭据与本机 loopback `SharedSecret` 各自独立，严禁混用或明文提交到仓库。

### 4.2 在 Web 中签发个人 MCP Token（`shmcp_`）

1. 登录 ShipHelm Web 工作台，进入 **MCP 凭据管理** 页面（对应后端 `/api/mcp/tokens`）；
2. 点击 **创建凭据**，填写名称并设置允许访问的空间范围与有效期；
3. 弹窗仅展示一次完整明文（前缀 `shmcp_...`），请妥善保存。如发生泄露，可随时在页面执行 **轮换** 或 **撤销**，旧 Token 立即失效（返回 `401`）。

### 4.3 配置本地 AI 客户端

> **注意**：`apps/mcp-server` 客户端内置回退地址为 `http://127.0.0.1:9090`，因此**必须显式设置** `BACKEND_URL="http://127.0.0.1:9580"`（Web 页面的客户端预设模板已默认填充 `http://127.0.0.1:9580`）。

以 Cursor（`~/.cursor/mcp.json` 或 Windows `%APPDATA%\Cursor\mcp.json`）为例：

```json
{
  "mcpServers": {
    "shiphelm": {
      "command": "npx",
      "args": ["-y", "@shiphelm/mcp-server"],
      "env": {
        "BACKEND_URL": "http://127.0.0.1:9580",
        "SHIPHELM_MCP_TOKEN": "shmcp_replace_with_your_personal_token"
      }
    }
  }
}
```

Claude Code、Claude Desktop 与 Codex 的完整配置片段及工具说明见 [`apps/mcp-server/README.md`](../apps/mcp-server/README.md)。

## 5. 安装并绑定 Local Gateway（Linux & Windows）

如需从 ShipHelm Web 直接调度本机 AI 编码 CLI（如 Claude Code / Codex）并实时回传执行流，需在与 Docker 宿主机**同一台机器**上安装并绑定 `shiphelm-gateway`（先按 [4.1 节](#41-显式启用同机受控-inner-入口1270019580) 启用同机受控 Inner 入口）。

### 5.1 获取二进制与校验完整性

方式一：从 ShipHelm GitHub Releases 下载对应平台的压缩包与 `SHA256SUMS`。

方式二：在仓库根目录从源码构建 Linux（`amd64`/`arm64`）与 Windows（`amd64`）发布包并校验校验和：

```bash
./apps/local-gateway/scripts/build-release.sh
(cd apps/local-gateway/dist && sha256sum -c SHA256SUMS)
```

构建产物位于 `apps/local-gateway/dist/`（详见 [`apps/local-gateway/README.md`](../apps/local-gateway/README.md)）。

### 5.2 安装可执行文件

**Linux（Bash）**：

```bash
mkdir -p "$HOME/.local/bin"
# 将下载或构建得到的 shiphelm-gateway 放入 ~/.local/bin 后执行：
chmod +x "$HOME/.local/bin/shiphelm-gateway"
export PATH="$HOME/.local/bin:$PATH"
shiphelm-gateway --version
```

**Windows（PowerShell）**：

```powershell
$dir = "$env:LOCALAPPDATA\ShipHelm\bin"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
# 将下载或构建得到的 shiphelm-gateway.exe 放入 $dir 并加入用户 PATH 后执行：
& "$dir\shiphelm-gateway.exe" --version
```

### 5.3 生成配置文件与本机共享密钥

参考公开示例 [`apps/local-gateway/etc/gateway.example.yaml`](../apps/local-gateway/etc/gateway.example.yaml)，复制为 `~/.shiphelm-gateway/config.yaml`（Windows 为 `%USERPROFILE%\.shiphelm-gateway\config.yaml`）并显式填写：

- `Host: 127.0.0.1`（强制仅监听 loopback）
- `BackendURL`：指向同机受控 Inner 入口 `http://127.0.0.1:9580`（仅当已按 4.1 节启用 `deploy/local-inner/docker-compose.yml` 时可达）
- `SharedSecret`：高强度随机字符串（也可通过环境变量 `SHIPHELM_SHARED_SECRET` 注入，缺失时启动 fail-closed 拒绝启动）
- `AllowedOrigins` / `ConversationAllowedOrigins`：精确填写你在浏览器打开 ShipHelm Web 的 Origin（含 `scheme + host + port`，**严禁使用 `*`**）。默认 Docker Compose 的 `web` 服务监听宿主机 `80` 端口，因此请按实际访问地址填写 `http://127.0.0.1` 与/或 `http://localhost`（若修改了 `web` 映射端口或前端开发模式 `:5173`，须填写对应精确 Origin）

### 5.4 使用一次性票据绑定设备

1. 登录 ShipHelm Web，打开 **本地执行网关 / 设备连接** 弹窗；
2. 选择本机系统（**Linux (Bash)** 或 **Windows (PowerShell)**），点击生成一次性绑定命令（票据 10 分钟有效且仅可单次消费）；
3. 在本机终端执行复制的绑定命令：

```bash
# Linux (Bash) 示例
shiphelm-gateway service bind --backend-url 'http://127.0.0.1:9580' --bind-token '<一次性票据>'
shiphelm-gateway status
```

```powershell
# Windows (PowerShell) 示例
shiphelm-gateway.exe service bind --backend-url 'http://127.0.0.1:9580' --bind-token '<一次性票据>'
shiphelm-gateway.exe status
```

绑定成功后：
- **凭据存储**：Linux 优先写入 Secret Service keyring（不可用时自动告警并回退至 `0700`/`0600` 属主私有文件）；Windows 使用当前用户作用域 DPAPI 加密持久化；
- **设备撤销**：在 Web 设备列表点击 **撤销** 后，Backend 原子失效凭据并以关闭码 `4003` 立即断开活跃 WebSocket 连接，本机 Gateway 自动停止重连并清除本地已撤销凭据。

## 6. 生产部署安全检查清单

- [ ] 已为 `POSTGRES_PASSWORD` 与 `SHIPHELM_JWT_SECRET` 设置高强度随机密钥，且 `.env` 权限受限（`chmod 600 .env`）并排除在版本控制之外；
- [ ] 前端通过 HTTPS 反向代理对外提供服务，`Auth.CookieSecure` 保持为 `true`；
- [ ] Backend Inner `:9580` **未在默认 Compose 发布且未暴露至公网**；同机联调仅通过 `deploy/local-inner/docker-compose.yml` 显式启用，并通过 `127.0.0.1:9580` 白名单代理限制路由与 Host；
- [ ] Local Gateway 严格监听 `127.0.0.1`，配置了强 `SharedSecret` 与精确 `AllowedOrigins` 白名单；
- [ ] 已为 PostgreSQL 卷（`postgres_data`）配置定期备份与恢复演练；
- [ ] 如发现安全隐患，按 [SECURITY.md](../SECURITY.md) 通过私密通道披露。
