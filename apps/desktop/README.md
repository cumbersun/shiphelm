# Codriver Desktop

Codriver 桌面客户端（Electron shell，加载 apps/frontend，连接本机 Gateway）。

## 首次启动前必读

### 1. 安装依赖

需要 Node.js >= 22.12.0。桌面运行时固定为 Electron 44.7.0，便于本地验证与打包使用同一内核。

```bash
cd apps/desktop
pnpm install
```

### 2. 下载 Electron 运行时（首次 / 重装后）

Electron 42 起不再通过 postinstall 下载二进制，首次运行时会自动下载；也可以提前下载，避免启动时等待：

```bash
pnpm exec install-electron
```

验证成功：

```bash
env -u ELECTRON_RUN_AS_NODE pnpm exec electron --version
# 应输出 v44.7.0
```

## 开发启动

```bash
cd apps/desktop
pnpm dev        # 仅启动 Electron（前端需单独在 apps/frontend 运行）
pnpm dev:full   # 同时启动前端 dev server + Electron
```

### 本地验证内核升级

先退出已安装的桌面客户端，避免本地网关端口冲突。以下命令仅在本机启动开发版客户端，加载与生产客户端相同的前端，便于复测原来的资源日历路径：

```bash
cd apps/desktop
pnpm dev -- --env=production
```

该命令不发布客户端。页面使用生产数据，复测时只进行查看和导航操作。

## 手动打包构建

切换分支或升级 Electron 后，先执行 `pnpm install --frozen-lockfile`。打包脚本会显式使用 `package.json` 中固定的 Electron 版本，避免旧 `node_modules` 让新应用版本带上旧内核。

### 本地验证包（Codriver-Local）

本地验证包会加载本机前端 `http://127.0.0.1:5173`，由前端代理连接本机后端 `http://127.0.0.1:3460`。本地 gateway 不再打包进桌面客户端，统一由用户本机安装的 `~/.local/bin/codriver-gateway` 提供。

打包前先确认后端已在 `3460` 端口运行，再启动前端：

```bash
cd /Users/beckham/Documents/code/gate/workspace/gateai_aicp/apps/frontend
VITE_API_PROXY_TARGET=http://127.0.0.1:3460 pnpm dev
```

一条命令打包：

```bash
cd /Users/beckham/Documents/code/gate/workspace/gateai_aicp/apps/desktop
AICP_BUILD_ENV=local GOCACHE=/tmp/aicp-go-build-cache pnpm build:app
```

等价于依次执行：

```bash
cd /Users/beckham/Documents/code/gate/workspace/gateai_aicp/apps/desktop

AICP_BUILD_ENV=local pnpm build:main
AICP_BUILD_ENV=local node scripts/build-app.mjs
```

产物位置：

```bash
/Users/beckham/Documents/code/gate/workspace/gateai_aicp/apps/desktop/release/Codriver-Local-0.0.0-arm64.dmg
```

安装并启动验证（卷名 = 应用名，无空格无版本号，按环境区分）：

```bash
cd /Users/beckham/Documents/code/gate/workspace/gateai_aicp/apps/desktop

hdiutil attach -nobrowse -readonly "release/Codriver-Local-0.0.0-arm64.dmg"
ditto "/Volumes/Codriver-Local/Codriver-Local.app" "/Applications/Codriver-Local.app"
xattr -dr com.apple.quarantine "/Applications/Codriver-Local.app"
open "/Applications/Codriver-Local.app"
```

验证完成后卸载 DMG：

```bash
hdiutil detach "/Volumes/Codriver-Local"
```

### 其他环境

通过 `AICP_BUILD_ENV` 切换构建环境：

| 环境 | 应用名 | Bundle ID | 前端入口 |
|------|--------|-----------|----------|
| `local` | `Codriver-Local` | `com.gateai.aicp.desktop.local` | `http://127.0.0.1:5173` |
| `test` | `Codriver-Test` | `com.gateai.aicp.desktop.test` | `https://gate-codriver-test.gatexsecurity.com` |
| `production` | `Codriver` | `com.gateai.aicp.desktop` | `https://gate-codriver.gatexsecurity.com` |

## 生产构建

```bash
pnpm build:app  # 构建 main，再打包 Electron app
```

等价于依次执行：

```bash
pnpm build:main
node scripts/build-app.mjs
```

## 常见问题

| 报错 | 原因 | 解决 |
|------|------|------|
| Electron 运行时未下载或首次启动下载失败 | 首次运行时的二进制下载失败 | 执行第 2 步提前下载，并检查网络 |
| 主窗口 `ERR_CONNECTION_REFUSED 127.0.0.1:5173` | `local` 包需要本机前端 dev server | 先在 `apps/frontend` 执行 `VITE_API_PROXY_TARGET=http://127.0.0.1:3460 pnpm dev` |
| `Codriver-Test 已损坏，无法打开` | DMG/App 未完成 Developer ID 签名与 notarization，下载后被 Gatekeeper 拦截 | 重新构建签名公证包；仅本机临时验证才可移除 quarantine |
| `HTTP status code: 401. Invalid credentials` | Apple notarization 凭证错误 | 确认 `APPLE_ID` 是有 Team 权限的 Apple ID，`APPLE_APP_SPECIFIC_PASSWORD` 是同一账号在 appleid.apple.com 生成的 App 专用密码 |






## gitlab发布流程

### 1. 发布前准备

确认根目录 `.env` 只包含 GitLab 发布所需的关键配置：

```bash
GITLAB_HOST=https://git.fulltrust.link
GITLAB_PROJECT_ID=770
GITLAB_PROJECT_PATH=web3-ai/web3-ai-team-space-pilot
PRIVATE_TOKEN=你的GitLabToken
```

确认后端已配置 `DesktopRelease`：

- `test` 指向 `codriver-desktop-test/latest/latest-darwin-arm64.json`
- `production` 指向 `codriver-desktop/latest/latest-darwin-arm64.json`
- 如果下载代理对外域名不能从请求 Host 推断，配置 `DesktopRelease.PublicBaseURL`

### 2. 更新版本与发布说明

修改 `apps/desktop/package.json`：

```json
{
  "version": "0.0.2"
}
```

修改 `apps/desktop/release-notes.md`，写入本次版本的 Markdown 发布说明。

### 3. 测试包发布

```bash
cd apps/desktop

pnpm build:app:test
pnpm publish:gitlab:test
```

默认 `pnpm build:app:test` 只构建安装包，不执行签名、公证、stapler 或发布。需要生成可分发包时显式执行：

```bash
pnpm build:app:test:signed
pnpm verify:mac-release -- --dmg release/Codriver-Test-0.0.1-arm64.dmg
pnpm publish:gitlab:test
```

如果本次测试包需要强制旧版本升级：

```bash
pnpm publish:gitlab:test:force
```

### 4. 生产包发布

```bash
cd apps/desktop

pnpm build:app:prod
pnpm publish:gitlab:prod
```

默认 `pnpm build:app:prod` 也只构建安装包。生产发布前使用：

```bash
pnpm build:app:prod:signed
pnpm verify:mac-release -- --dmg release/Codriver-0.0.1-arm64.dmg
pnpm publish:gitlab:prod
```

如果本次生产包需要强制旧版本升级：

```bash
pnpm publish:gitlab:prod:force
```

### 5. 发布后验证

测试环境：

```bash
curl -fsSL "https://gate-codriver-test.gatexsecurity.com/api/desktop/releases/latest?env=test&platform=darwin-arm64"
```

生产环境：

```bash
curl -fsSL "https://生产域名/api/desktop/releases/latest?env=production&platform=darwin-arm64"
```

验证重点：

- `version` 是本次发布版本
- `url` 是平台后端 `/api/desktop/releases/download`，不是 GitLab Package URL
- `force` 符合普通更新或强制更新预期
- 旧版桌面客户端启动后能看到更新入口和更新弹窗
- 点击「下载更新」后能通过后端代理下载 DMG

### 6. macOS 签名校验

签名/公证配置可以写在仓库根目录 `.env` 或 `apps/desktop/.env`。真实值只保存在本机或 CI Secret，不要提交：

```bash
CSC_NAME="Your Company (TEAMID)"
APPLE_ID="apple开发者账号邮箱"
APPLE_APP_SPECIFIC_PASSWORD="app-specific-password"
APPLE_TEAM_ID="TEAMID"
```

`pnpm build:app:*` 会读取 `.env`，并把 `CSC_NAME` 传给 electron-builder 进行签名。注意 `CSC_NAME` 不要带 `Developer ID Application:` 前缀，例如：

```bash
CSC_NAME="Gate Technology Incorporated (SUBJW7TK52)"
APPLE_TEAM_ID="SUBJW7TK52"
```

公证时使用 `APPLE_ID` / `APPLE_APP_SPECIFIC_PASSWORD` / `APPLE_TEAM_ID`。

注意：默认 `pnpm build:app:test` / `pnpm build:app:prod` 不会签名或公证，即使 `.env` 中存在这些变量。只有传入 `--sign` 或设置 `AICP_BUILD_SIGN=true` 时才会启用，例如：

```bash
pnpm build:app:test -- --sign
# 或
AICP_BUILD_SIGN=true pnpm build:app:test
```

如果只想先验证 Developer ID 签名、不做公证，请从 `.env` 删除或留空：

```bash
APPLE_ID=
APPLE_APP_SPECIFIC_PASSWORD=
```

只要填写了任意 Apple 公证变量，构建脚本会先执行 `xcrun notarytool history` 检查凭证，避免打包完成后才因 401 失败。

发布给其他用户前必须通过 macOS 校验：

```bash
cd apps/desktop
pnpm verify:mac-release -- --dmg release/Codriver-Test-0.0.1-arm64.dmg
```

`publish:gitlab` 会默认执行该校验。未签名/未公证包会被拒绝上传，避免其他用户安装后看到“已损坏，无法打开”。

仅限本机临时验证时可绕过：

```bash
AICP_ALLOW_UNSIGNED_MAC_RELEASE=true pnpm publish:gitlab:test
```
