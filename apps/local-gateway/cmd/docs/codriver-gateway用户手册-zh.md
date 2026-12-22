# GateAI Codriver Local Gateway 用户使用手册

> **当前操作指南：2026-10-13**。适用于包含 start/stop/restart、分环境凭据和权限能力的新代码/发布包。相同的 0.4.3 版本字符串不保证二进制包含最新代码；开发者拉取新代码后必须重新构建。
>
> 最新流程见下文。文末分割线后的 2026-05-19 文档仅作历史参考，其中旧命令名、自启动、默认地址及配置规则不能用于当前安装。

## 最新流程一：本地构建、启动和绑定

### 1. 准备环境与配置

先启动本地 backend 和前端，并按本次代码的发布说明补齐数据库迁移。Gateway 不会自动执行 backend 数据库迁移。例如队列功能需要 `apps/backend/sql/migrations/add_local_conversation_queue.sql`。

从仓库根目录进入 Gateway 目录，后续本节命令均在此目录执行：

```bash
cd apps/local-gateway
```

编辑 `etc/gateway-local.yaml` 中以下字段，保留文件的其他配置：

```yaml
Host: 127.0.0.1
Port: 18082
BackendURL: http://127.0.0.1:9580
AllowedOrigins:
  - http://localhost:5173
  - http://127.0.0.1:5173
ConversationAllowedOrigins:
  - http://localhost:5173
  - http://127.0.0.1:5173
```

同一用户只运行一个 Gateway。若安装版正在运行，先结束执行中的任务，再执行 `~/.local/bin/codriver-gateway stop`；若已有前台开发服务，在它的终端按 Ctrl+C。不要直接按端口杀进程。

### 2. 构建最新二进制

```bash
go build -o /tmp/codriver-gateway-local .
```

此命令不安装发布包、不覆盖 `~/.local/bin/codriver-gateway`，也不清除配置或绑定。更新 Gateway 代码后应停止旧进程、重新构建再启动，不能只重启旧二进制。`/tmp` 文件可能被系统清理，丢失后重新构建即可。

### 3. 前台启动

```bash
/tmp/codriver-gateway-local server -f etc/gateway-local.yaml
```

保持该终端运行，在另一个终端处理绑定。首次没有当前环境凭据时，本机 HTTP 服务可以启动，但不代表已连接平台；已有有效凭据时无需重新绑定。

### 4. 首次绑定，或明确需要重新绑定时

进入**本地前端执行页 → 管理 Gateway 绑定**，生成本地 backend 的绑定命令。token 由接口生成，十分钟有效、一次性使用，不要分享或写进文档。

以下为命令结构示例，`<执行页刚生成的一次性绑定token>` 必须替换，不能原样执行。在另一个终端进入同一 `apps/local-gateway` 目录后执行：

```bash
/tmp/codriver-gateway-local service bind \
  --backend-url 'http://127.0.0.1:9580' \
  --bind-token '<执行页刚生成的一次性绑定token>' \
  -f etc/gateway-local.yaml
```

注意执行目录：本地前端生成的命令如果带的是 `-f 'apps/local-gateway/etc/gateway-local.yaml'`，应在**仓库根目录**执行；在 `apps/local-gateway` 目录内执行时改为 `-f etc/gateway-local.yaml`。也可以使用 YAML 的绝对路径。

绑定不再传 origins，白名单从 YAML 读取。`--backend-url` 必须与 YAML 的 `BackendURL` 一致。**显式带 `-f` 的绑定只保存凭据，不自动启动或重启。**

### 5. 绑定成功后手动重启，再回页面使用

在第 3 步的服务终端按 Ctrl+C，然后重新执行：

```bash
/tmp/codriver-gateway-local server -f etc/gateway-local.yaml
```

另一个终端检查：

```bash
/tmp/codriver-gateway-local status -f etc/gateway-local.yaml
```

确认 Backend 是 `http://127.0.0.1:9580`、平台连接为“已连接”，或前台出现 `[conversation-ws] connected`，再返回执行页刷新/检查连接。

顺序总结：**准备配置与 backend → 构建 → 启动 → 首次绑定 → 手动重启 → 检查连接 → 对话**。已有有效绑定时：**构建 → 启动 → 检查连接**，无需每次重绑。

### 可选：本地后台管理

需要后台运行时，先停止前台进程，再使用下面命令。它们是分别使用的管理操作，不是要依次全部执行：

```bash
/tmp/codriver-gateway-local start -f etc/gateway-local.yaml
/tmp/codriver-gateway-local status -f etc/gateway-local.yaml
/tmp/codriver-gateway-local stop -f etc/gateway-local.yaml
/tmp/codriver-gateway-local restart -f etc/gateway-local.yaml
```

开发操作始终使用 `/tmp` 二进制和同一 `-f` 文件。不要混用不带 `-f` 的安装版 `codriver-gateway start`，后者读取安装配置，可能连接测试环境。

## 最新流程二：测试环境发布包安装和日常使用

这里的“正式操作”指用户使用已发布安装包，不是连接生产环境。测试环境固定为：

| 配置 | 测试环境值 |
| --- | --- |
| BackendURL | `http://gate-aicp.test.halftrust.xyz` |
| AllowedOrigins / ConversationAllowedOrigins | `https://gate-codriver-test.gatexsecurity.com` |
| 下载目录 | `https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/test/codriver-gateway/install` |
| 安装二进制 | `~/.local/bin/codriver-gateway` |
| 安装配置 | `~/.gate-codriver/config.json` |

### 1. 安装或更新

优先在测试前端左下角获取安装命令，执行并等待“安装 / 更新完成”。先确认发布包包含新版二进制与 `install.sh`。

以下是 **Apple Silicon Mac（arm64）** 的完整安装示例。Intel Mac 将文件名中的 `darwin-arm64.zip` 改为 `darwin-amd64.zip`。此命令保留 nohup，同时显示安装输出：

```bash
set -o pipefail
nohup /bin/bash 2>&1 <<'GATEWAY_INSTALL' | tee /tmp/codriver-gateway-install.log
set -e
trap 'echo "安装未完成，请检查上方错误。" >&2' ERR
cd "$(mktemp -d /tmp/codriver-gateway-install.XXXXXX)"
curl -fL --retry 3 'https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/test/codriver-gateway/install/codriver-gateway-darwin-arm64.zip' -o gateway.zip
unzip -oq gateway.zip -d gateway
bash gateway/install.sh --backend-url 'http://gate-aicp.test.halftrust.xyz' --allowed-origins 'https://gate-codriver-test.gatexsecurity.com' --conversation-allowed-origins 'https://gate-codriver-test.gatexsecurity.com'
GATEWAY_INSTALL
```

`XXXXXX` 是 mktemp 的随机目录模板，原样保留即可。新版安装脚本负责停止旧服务、安装、后台启动、启动检查及安全清理安装临时目录；不先卸载、不绑定账号、不注册登录/开机自启动。升级保留绑定和其他配置，显式传入的环境参数会更新安装配置。遇到运行中的任务先正常结束；安装失败先看输出，不要卸载清配置。

### 2. 在测试执行页绑定

安装完成后进入**测试前端执行页 → 管理 Gateway 绑定**，生成并复制绑定命令。结构示例：

```bash
codriver-gateway service bind \
  --backend-url 'http://gate-aicp.test.halftrust.xyz' \
  --bind-token '<测试执行页刚生成的一次性绑定token>'
```

这里不带 `-f`，也不带 origins，沿用安装配置。**绑定成功后自动重启 Gateway 并检查平台连接**，用户无需另外执行 restart。已有有效绑定的同环境升级不需要重新绑定。

若提示 `command not found`，将命令开头换成 `~/.local/bin/codriver-gateway`。若提示“绑定已保存，但未连接平台”，先检查网络和 status，不要反复重绑。

### 3. 日常启动、停止、查看状态和重启

以下命令按需使用：

```bash
codriver-gateway start
codriver-gateway stop
codriver-gateway status
codriver-gateway restart
```

- `start`：后台启动；没有开机自启动，电脑重启后需手动执行。
- `stop`：停止服务，不删除配置、绑定或历史会话。
- `status`：查看实际 Backend、本机服务及平台连接状态。
- `restart`：停止并重新启动，加载配置和凭据。
- 执行中有任务时可能拒绝停止/重启；先在执行页结束任务。
- PATH 未配置时，上面四条命令都可使用 `~/.local/bin/codriver-gateway` 作为开头。

安装日志：`/tmp/codriver-gateway-install.log`。后台运行日志：`~/.gate-codriver/logs/gateway-server.log`。前台 `server` 的连接日志直接显示在启动终端。

## 本地构建连接测试环境与凭据说明

开发者不必安装发布包才能联调测试环境。沿用“最新流程一”，将 YAML 的三个环境字段改为：

```yaml
BackendURL: http://gate-aicp.test.halftrust.xyz
AllowedOrigins:
  - https://gate-codriver-test.gatexsecurity.com
ConversationAllowedOrigins:
  - https://gate-codriver-test.gatexsecurity.com
```

从测试执行页生成新 token，改用开发二进制和 YAML，在 `apps/local-gateway` 目录执行：

```bash
/tmp/codriver-gateway-local service bind \
  --backend-url 'http://gate-aicp.test.halftrust.xyz' \
  --bind-token '<测试执行页刚生成的一次性绑定token>' \
  -f etc/gateway-local.yaml
```

修改环境前先结束任务并停止旧进程；绑定后仍须手动执行 `server -f etc/gateway-local.yaml`。不要把本机 `/tmp` 路径或 `BindConfigFile` 写进共享测试 Nacos。

设备凭据保存在 macOS Keychain，按 backend 环境隔离；YAML/config.json 不保存 token。不同环境凭据可共存，但当前只运行一个 Gateway、连接一个环境。同一环境同一账号重新绑定时，凭原设备凭据保留 Gateway ID 并轮换设备 token；若历史凭据已丢失，不能保证自动恢复旧会话。一次性绑定 token 不等于长期设备凭据。固定使用同一个 BackendURL，不要随意互换 localhost、127.0.0.1 或不同端口写法。

## 按环境清除本机绑定凭据（测试无 token 场景）

`service forget` 仅删除指定 backend 环境在本机 Keychain 中的设备凭据，不调用后端解绑接口。先结束任务并停止本机 Gateway（即使它正在连接另一个环境），避免进程继续使用内存里的凭据；命令也会持有实例锁，防止清除期间启动新进程。

安装版按需选择一个环境清除：

```bash
codriver-gateway stop
codriver-gateway service forget --backend-url 'http://127.0.0.1:9580'
# 或清除测试环境，不要为了测试一个环境而把两个命令都执行：
codriver-gateway service forget --backend-url 'http://gate-aicp.test.halftrust.xyz'
```

本地开发在 `apps/local-gateway` 目录操作（前台 server 也可先按 Ctrl+C 停止）：

```bash
/tmp/codriver-gateway-local stop -f etc/gateway-local.yaml
/tmp/codriver-gateway-local service forget --backend-url 'http://127.0.0.1:9580'
# 删除成功后手动启动，测试没有本机凭据的状态：
/tmp/codriver-gateway-local server -f etc/gateway-local.yaml
```

- 先用最新代码构建，旧二进制没有此命令。PATH 未配置时使用 `~/.local/bin/codriver-gateway`。
- `--backend-url` 必须明确指定；forget 不依赖配置文件，不需要 `-f`，也不会切换安装环境或修改 origins。环境识别与绑定相同，URL 路径/查询不区分环境。
- 命令显示目标环境和不可撤销风险，只有输入 `yes` 后回车才删除；其他输入或输入结束均取消。不提供默认清除全部环境的操作。
- 删除同环境的专属凭据及可确认归属的旧兼容条目，防止旧 token 回退生效；其他环境条目保留。没有凭据时重复操作也成功。
- 旧记录损坏、缺少环境标记或 Keychain 权限不足时拒绝继续；删除多条记录不是原子事务，部分失败会明确提示，可修复权限后重试。
- 不启动、不重启、不卸载，不删除配置、会话或 Codex 文件。后端仍可能显示“已有绑定记录”，这不等于本机还有 token。
- **删除不可撤销。没有原设备证明时重新绑定可能生成新 Gateway ID，旧会话可能无法续用。建议使用测试账号；不要用本命令排查普通离线问题。**
- 新版 Gateway 通过实例锁保护；旧版/不受管理进程在默认 18082 端口监听时同样拒绝。若旧版运行在自定义端口，须自行确认已停止，命令不根据裸 PID 杀进程。


## 常见问题：先检查什么

- “已绑定但离线”：先用对应的 status 确认实际 Backend；`-f` 绑定后是否手动重启；最后看 WS 日志，不直接重新绑定。
- “请更新并重启 Gateway 和 Codex CLI 后使用所选权限模式”：先确认 Gateway 是最新代码构建/最新发布包，而非只看 0.4.3 版本字符串；再核对 Codex CLI 的能力，不直接切到更宽松权限。
- `column c.queue_paused does not exist`：backend 数据库未同步队列迁移，不能靠重绑或重装修复。
- `address already in use`：先检查已有实例及对应配置，不同时运行安装版和开发版。
- 更完整的开发、发布与凭据边界见仓库 `docs/deployment/gateway-developer-lifecycle.md`。

---

## 历史参考区（2026-05-19，非当前操作指南）

> 以下原文保留供追溯，**不建议复制执行**。旧版 `aicp-gateway` 命名、自动注册系统服务、默认后端和配置优先级等说明已过时；安装、启动、停止、绑定及升级请以上方最新流程为准。


> **版本**: v0.1.0  
> **更新日期**: 2026-05-19

## 目录

- [简介](#简介)
- [安装](#安装)
- [快速开始](#快速开始)
- [命令详解](#命令详解)
  - [server - 启动服务](#server---启动服务)
  - [status - 查看状态](#status---查看状态)
  - [config - 配置管理](#config---配置管理)
  - [enable - 开启代理](#enable---开启代理)
  - [disable - 关闭代理](#disable---关闭代理)
  - [upgrade - 升级](#upgrade---升级)
  - [version - 显示版本](#version---显示版本)
  - [publish - 发布到 S3](#publish---发布到-s3)
  - [install - 安装系统服务](#install---安装系统服务)
  - [uninstall - 卸载系统服务](#uninstall---卸载系统服务)
  - [help-doc - 导出用户手册](#help-doc---导出用户手册)
- [配置文件](#配置文件)
- [环境变量](#环境变量)
- [常见问题](#常见问题)
- [全局选项](#全局选项)

---

## 简介

`codriver-gateway` 是 GateAI Codriver 的本地代理服务，运行在用户本地机器上。它将前端 Web 请求路由到不同的 AI 编码平台（Cursor、Claude Code、OpenAI Codex），自动管理 MCP 配置，实现多平台任务执行。

### 系统架构

```
Web 前端 → POST /api/launch → 本地网关 → 平台适配器 → AI 编码工具
                                      ├── Cursor (deeplink)
                                      ├── Claude Code (终端)
                                      ├── Claude GUI (deeplink)
                                      ├── Codex CLI (终端)
                                      └── Codex GUI (deeplink)
```

### 支持的平台

| 平台 | 标识 | 启动方式 |
|------|------|----------|
| Cursor IDE | `cursor` | 自定义协议 deeplink |
| Claude Code CLI | `claude` | 新终端窗口 |
| Claude Code GUI | `claude-gui` | 自定义协议 deeplink |
| OpenAI Codex CLI | `codex` | 新终端窗口 |
| OpenAI Codex GUI | `codex-gui` | 自定义协议 deeplink |

## 安装

### 一键安装（推荐）

```bash
curl --fail --show-error --location https://<s3>/codriver-gateway/install/install.sh | bash
```

安装完成后，网关会自动注册为系统服务并开机自启。

### 手动安装

1. 从官方渠道下载对应平台的二进制文件
2. 将文件放入 PATH 目录（如 `/usr/local/bin/` 或 `~/.local/bin/`）
3. 添加执行权限：`chmod +x codriver-gateway`

### 卸载

```bash
curl --fail --show-error --location https://<s3>/codriver-gateway/install/uninstall.sh | bash
curl --fail --show-error --location https://<s3>/codriver-gateway/install/uninstall.sh | bash -s -- --keep-config
```

## 快速开始

```bash
# 1. 查看网关状态
codriver-gateway status

# 2. 启动服务
codriver-gateway server

# 3. 查看版本
codriver-gateway version

# 4. 查看当前配置
codriver-gateway config show

# 5. 开启/关闭代理
codriver-gateway enable
codriver-gateway disable
```

---

## 命令详解

### server - 启动服务

启动本地网关 HTTP 服务。

**语法**

```bash
codriver-gateway server [选项]
```

**选项**

| 选项 | 说明 | 默认值 |
|------|------|--------|
| `-f, --file` | 配置文件路径 | `etc/gateway-local.yaml` |
| `-p, --port` | HTTP 服务监听端口 | 覆盖 YAML 配置 |
| `--backend-url` | GateAI Codriver 后端地址 | 覆盖 YAML 配置 |

**示例**

```bash
# 使用默认配置启动
codriver-gateway server

# 指定端口
codriver-gateway server -p 8080

# 指定后端地址
codriver-gateway server --backend-url http://your-backend:9090
```

**默认配置**

| 配置项 | 默认值 |
|--------|--------|
| 监听地址 | `127.0.0.1:18082` |
| 后端地址 | `http://gate-codriver.dev.halftrust.xyz` |
| 工作目录 | 当前进程工作目录 |
| MCP 包 | `@gateio/codriver-mcp-server` |
| MCP 超时 | 10000ms |

---

### status - 查看状态

查看网关运行状态和端口占用情况。

**语法**

```bash
codriver-gateway status
```

**输出示例**

```
监听地址: 127.0.0.1:18082
端口状态: 已占用
网关服务: 运行中
代理开关: 已开启
网关版本: v0.1.0
平台状态:
  - cursor: installed
  - claude: installed
  - codex: not_installed
配置文件: etc/gateway-local.yaml
```

**平台状态说明**

| 状态 | 说明 |
|------|------|
| `installed` | 已安装可用 |
| `not_installed` | 未安装 |
| `error` | 安装异常 |

---

### config - 配置管理

查看或设置网关配置。

**子命令**

- `codriver-gateway config show` — 显示当前配置
- `codriver-gateway config set <url>` — 设置代理地址

#### config show

显示当前配置，包括 YAML 配置和从网关 API 获取的代理地址。

**示例**

```bash
codriver-gateway config show
```

**输出示例**

```
当前配置:
  监听地址:   127.0.0.1:18082
  后端地址:   http://gate-codriver.dev.halftrust.xyz
  工作目录:   
  MCP 包:     @gateio/codriver-mcp-server
  MCP 超时:   10000ms
  代理地址:   http://192.168.1.100:18082
```

#### config set

设置本地代理地址。

**示例**

```bash
codriver-gateway config set http://192.168.1.100:18082
```

---

### enable - 开启代理

开启本地代理，允许执行任务。

**语法**

```bash
codriver-gateway enable
```

**输出示例**

```
代理已开启
```

---

### disable - 关闭代理

关闭本地代理，拒绝新任务执行。

**语法**

```bash
codriver-gateway disable
```

**输出示例**

```
代理已关闭
```

**注意**: 关闭后 `/api/launch` 接口将返回 403 错误。

---

### upgrade - 升级

升级网关二进制、Skill 或 MCP 组件。

**语法**

```bash
codriver-gateway upgrade [选项]
```

**选项**

| 选项 | 说明 | 默认值 |
|------|------|--------|
| `--resource-type` | 升级类型: `cli`/`skill`/`mcp` | `cli` |
| `--resource-id` | 资源 ID（skill_id 或 mcp_name） | 空 |

**示例**

```bash
# 升级网关本身
codriver-gateway upgrade

# 升级指定 skill
codriver-gateway upgrade --resource-type=skill --resource-id=skill-uuid

# 升级指定 mcp
codriver-gateway upgrade --resource-type=mcp --resource-id=@gateio/codriver-mcp-server
```

---

### version - 显示版本

显示 CLI 版本号。

**语法**

```bash
codriver-gateway version
```

**输出示例**

```
v0.1.0
Build Time: 2026-05-19T10:00:00Z
Commit: abc1234
```

---

### publish - 发布到 S3

将本地编译的多平台二进制文件和安装/卸载脚本上传到 S3，供用户通过 curl 一行命令安装。

**语法**

```bash
codriver-gateway publish
```

**环境变量**（通过 `.env` 文件配置）

| 变量 | 必填 | 说明 |
|------|------|------|
| `GATE_CODRIVER_PUBLISH_S3_Bucket` | 是 | S3 Bucket 名称 |
| `GATE_CODRIVER_PUBLISH_S3_Region` | 是 | S3 区域 |
| `GATE_CODRIVER_PUBLISH_S3_AccessKey` | 否 | 访问密钥 |
| `GATE_CODRIVER_PUBLISH_S3_SecretKey` | 否 | 密钥 |
| `GATE_CODRIVER_PUBLISH_S3_BaseURL` | 否 | 用于注入 install.sh |

**示例**

```bash
# 配置 .env
cp .env.example .env
# 编辑 .env 填入 S3 配置

# 发布到 S3
codriver-gateway publish
```

---

### install - 安装系统服务

将网关注册为系统服务，实现开机自启。

**语法**

```bash
codriver-gateway install
```

**系统支持**

| 系统 | 服务类型 |
|------|----------|
| Linux | systemd |
| macOS | launchd |

---

### uninstall - 卸载系统服务

从系统中移除网关服务。

**语法**

```bash
codriver-gateway uninstall
```

---

### help-doc - 导出用户手册

将用户手册导出为 Markdown 文件到当前目录。

**语法**

```bash
codriver-gateway help-doc
```

**输出示例**

```
已导出用户手册: ./codriver-gateway用户使用手册.md
```

---

## 配置文件

配置文件位于项目目录下的 `etc/gateway-local.yaml`。

**完整配置示例**

```yaml
Name: codriver-local-gateway

# 本地网关 HTTP 服务监听地址
Host: 127.0.0.1
Port: 18082

# GateAI Codriver 后端地址
BackendURL: http://gate-codriver.dev.halftrust.xyz

# 平台默认工作目录
WorkingDir: ""

# MCP server npx 安装参数
MCP:
  Registry: ""                          # 私有 npm registry
  PackageName: "@gateio/codriver-mcp-server"
  BackendTimeoutMS: 10000               # MCP server 请求后端的超时时间（毫秒）
```

**字段说明**

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `Host` | string | `127.0.0.1` | 监听地址 |
| `Port` | int | `18082` | 监听端口 |
| `BackendURL` | string | `http://gate-codriver.dev.halftrust.xyz` | 后端地址 |
| `WorkingDir` | string | 空 | 平台工作目录 |
| `MCP.Registry` | string | 空 | npm registry |
| `MCP.PackageName` | string | `@gateio/codriver-mcp-server` | MCP 包名 |
| `MCP.BackendTimeoutMS` | int | `10000` | MCP 超时（毫秒） |

---

## 环境变量

| 变量名 | 说明 | 示例 |
|--------|------|------|
| `CODRIVER_BACKEND_URL` | 后端地址 | `http://gate-codriver.dev.halftrust.xyz` |
| `CODRIVER_GATEWAY_PORT` | 监听端口 | `18082` |

---

## 常见问题

### Q: 如何查看网关是否在运行？

```bash
codriver-gateway status
```

### Q: 如何关闭代理？

```bash
codriver-gateway disable
```

### Q: 如何重新开启代理？

```bash
codriver-gateway enable
```

### Q: 如何修改监听端口？

```bash
codriver-gateway server -p 8080
```

或者修改 `etc/gateway-local.yaml` 中的 `Port` 配置。

### Q: 如何升级网关到最新版本？

```bash
codriver-gateway upgrade
```

### Q: 配置文件在哪里？

默认位于项目目录下的 `etc/gateway-local.yaml`，可通过 `-f` 参数指定。

---

## 全局选项

所有命令都支持以下全局选项：

| 选项 | 说明 |
|------|------|
| `-f, --file` | 配置文件路径 |
| `-p, --port` | 服务监听端口 |
| `--backend-url` | 后端地址 |
| `-h, --help` | 显示帮助信息 |

**示例**

```bash
# 显示帮助
codriver-gateway --help
codriver-gateway server --help
codriver-gateway status --help
```
