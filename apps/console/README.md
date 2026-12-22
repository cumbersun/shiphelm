# Codrive Console

独立内部管理后台（REQ-11253），入口 `/console/`。共用 Codrive 浏览器会话与 Go 后端，后台授权与产品角色独立。

Harness 入口为 `/console/harness`，主站菜单进入 `/console/harness/trial` 并保留当前 `spaceId`。启用 `ISHAdmin` 的环境中，旧 `/api/ish/admin/` 页面以不缓存的 302 转到 Console；旧书签的试用、Skill、MCP、资产权限面板映射到相应新页面，其余面板返回专家列表。登录回跳使用 Console 现有同源流程，管理接口仍使用原 `/api/ish/admin/api/*`、实时授权和 CSRF，不更改业务调用链。发布时先更新包含 Console 的 Web 产物，再更新 API；回退为对应旧 Web/API 镜像，不涉及数据库迁移或配置变更。

## 本地运行

使用 Node 22.20+ 和 pnpm 10。仓库根目录执行：

```bash
pnpm install --frozen-lockfile
pnpm dev:console
# 另一个终端：主站 dev server 和当前代码的 backend 需已启动
CONSOLE_PRODUCT_URL=http://127.0.0.1:5175 \
CONSOLE_BACKEND_URL=http://127.0.0.1:3463 pnpm dev:console-gateway
```

浏览器只访问 `http://localhost:5181/console/`，由本地入口代理后台前端（5180）、主站登录（5175）和后端（例：3463）。可以通过 `CONSOLE_GATEWAY_PORT`、`CONSOLE_APP_URL` 覆盖端口。不要把单独 5180 端口的页面误认为已验证同源登录。

本地开发允许复用主站免登：同时满足 `Mode: dev`、`Auth.DisableMiddleware: true`、有效 `Auth.HookUserId` 和实际连接来自回环地址时，直接使用配置的 Hook 用户身份，无需 Cookie/SSO。`etc/aicp-local.yaml` 已包含这些配置，`HookUserId` 来自 `HOOK_UID`。后台仍检查该账号有效性、后台成员身份及模块权限，不自动授予管理员。

非本地请求及 test/pre/pro 环境仍要求真实 AuthCenter / Redis 浏览器会话，`Auth.SSO.Debug` 必须关闭。身份 Header、inspection bearer token 和产品角色均不能代替后台身份或授权。

写接口默认允许以下三个精确 Origin，无需各环境重复配置：

- `https://gate-codriver-test.gatexsecurity.com`
- `https://gate-codriver-pre.gatexsecurity.com`
- `https://gate-codriver.gatexsecurity.com`

三个环境域名均视为可信来源，仍须通过登录和后台权限校验。`Mode: dev` 时额外允许 `http://localhost:5181` 和 `http://127.0.0.1:5181`；非 dev 模式拒绝本地回环来源，包括配置中补充的回环地址。

`Console.AllowedOrigins` 保留为额外精确 Origin 列表（Nacos / 本地配置），不是替换默认列表。更换本地 gateway 端口时可在 dev 配置中补充，例如：

```yaml
Console:
  AllowedOrigins:
    - http://localhost:5182
```

不从请求 Host 或转发头推导可信地址；空配置仍允许内置域名，其他来源及缺失 Origin 的写请求继续拒绝。后台接口使用 `Cache-Control: no-store`。

## 数据迁移和首位管理员

运维使用目标环境的安全连接配置，先执行 `apps/backend/sql/migrations/20261112_console.sql`，再部署后端。迁移仅创建专用表，不预置任何人员或业务数据。管理员必须由环境负责人明确指定为已有有效用户。

```bash
cd apps/backend
# CONSOLE_DATABASE_DSN 从受控环境注入，不写入版本库、日志或命令记录。
go run ./cmd/console-access --user '<已有用户 UUID>'
# 仅当没有有效后台管理员时可恢复；必须说明原因：
go run ./cmd/console-access --recover --user '<已有用户 UUID>' --reason '<恢复原因>'
```

初始化只允许零成员状态；恢复和授权管理复用事务锁、最后管理员保护与独立审计。没有公开 HTTP 初始化/恢复端点。产品管理员不会自动获权。

## UI 规范

新增或修改后台页面、公共组件及交互前，先阅读独立的 [Console UI 与交互规范](../../docs/console/ui-guidelines.md)，按其中的组件复用、视觉、表单、列表、状态反馈、可访问性和验收要求执行。规范正文统一维护在该文件，不沿用其他前端工程的 UI 实现约定。

## 结构

- `src/app`：会话启动、路由与权限守卫。
- `src/components/ui`：独立 shadcn/Radix 基础组件；`layout` 外壳；`states` 通用状态。
- `src/modules`：统一登记业务模块，生成导航、工作台及占位页。
- `src/pages/access`：人员列表、用户搜索、权限表单、撤销/恢复确认。
- `src/pages/audit`：筛选、记录列表、只读前后快照。
- `src/lib`：请求、类型、资源加载和无 UI 副作用工具。

组件基于 [shadcn/ui](https://ui.shadcn.com/docs/installation) 的 MIT Radix/New York 模式，配置见 `components.json`。为兼容现有镜像 Node 20.17，采用已验证的 React 18.3.1、Vite 5.4.21、Tailwind 3.4.19 组合；不升级主站依赖，不导入主站样式、Store 或桌面运行时。

实现入口：

- 密度与字号通过 `styles/globals.css` 中的 `--control-*`、`--text-*`、`--leading-*` 等 token 和 `tailwind.config.ts` 语义映射维护；列表使用 `.page-toolbar`，标题与操作复用 `PageHeader` 进入顶部栏，表单保留独立尺寸。具体规格以 [Console UI 规范](../../docs/console/ui-guidelines.md) 为准。
- 控件外观集中在 `components/ui/button.tsx` 和 `styles/globals.css`；纯图标操作复用 `IconButton`，复选框复用 `Checkbox`。使用背景色变体，不新增描边控件。
- `components/ui/select.tsx` 与 `dropdown-menu.tsx` 统一值选择和操作菜单；`components/users/UserPicker.tsx` 提供支持中文输入法、键盘选择和固定高度浮层的搜索组合框，复用于成员授权和操作记录筛选。
- `lib/utils.ts` 统一 UTC+08:00 的显示与筛选转换；`lib/table-layout.ts` 为真实列表和骨架提供同一列宽配置。
- `components/ui/dialog.tsx` 统一焦点恢复、提交期间关闭保护及退场完成后的清理；`tooltip.tsx` 和 `disclosure.tsx` 统一图标提示与折叠交互，动效参数集中在 `styles/globals.css`。Dialog、Select、Dropdown Menu、Popover、Tooltip 的 Radix 基础依赖保持兼容，升级时验证嵌套浮层的键盘和焦点行为。
- 人员与操作记录统一显式提交筛选，已应用筛选、页码保存在 URL；刷新保留同条件数据，失败提供重试。权限失效时清除受保护数据。

## 验证

```bash
pnpm --filter console typecheck
pnpm --filter console test
pnpm --filter console build
# 后端权限、事务和接口测试；使用可创建隔离 schema 的本地/测试库：
CONSOLE_TEST_DSN='<测试 PostgreSQL 连接>' go -C apps/backend test ./internal/console

go -C apps/backend test ./internal/middleware -run TestConsole
```

PostgreSQL 测试自动创建 `console_test_*` schema，并清理自己的 schema；不修改产品表。未设置 DSN 时集成测试跳过，不能当作通过。前端测试模拟 API 依赖，不能代替真实账号联调。

## 部署

现有 `apps/frontend/Dockerfile` 增加 console 构建步骤，复制到 Nginx `/console/` 目录；主站 CDN 路径保持不变。Nginx 对后台深链回落 console HTML，缺失哈希资源返回 404，API 仍代理后端。需要同时发布兼容后端、迁移、主站登录返回和 console 产物，再受控初始化管理员。发布前必须在测试环境核验 SSO、Cookie、Origin 和外层网关路由。

关闭入口和回退产物时保留专用成员及审计数据，不执行删表回退。

通知公告、版本更新、帮助中心、产品反馈、数据分析目前仅为权限控制的占位页；没有内容发布、统计或反馈业务 API。

## 服务端错误排查

Console 接口返回 5xx 时，在后端运行日志搜索 `[console] request failed` 或响应 JSON 中的 `rid`。日志包含 `operation`（如 `me`）、`stage`（`session` / `database` / `authorize` / `execute`）、HTTP 方法、状态码及原始 `error`。`authorize` 表示读取成员与权限时失败，`execute` 表示执行具体操作时失败。该日志独立于 GORM 的 SQL 日志级别；接口仍返回原有安全错误文案，不向客户端暴露数据库细节。此日志不记录请求头、Cookie、查询参数或请求体；预期的 4xx 拒绝不会打印为服务端错误。

## 内部工具 · 代理工具（本地网关程序包）

入口 `/console/storage`，仅后台管理员可见及访问。支持文件列表（每页 100 个）、上传、下载、删除；浏览器只连接后台 API，由服务端连接 S3。固定管理 bucket 根目录下的 `test/codriver-gateway/` 与 `prod/codriver-gateway/`，不使用主站 `ObjectStorage.BasePath`，不能管理其他目录。

在**后端 Nacos 配置**新增独立配置（默认关闭，bucket 独立配置；与主站复用服务器 AWS 身份）：

```yaml
Console:
  Storage:
    Enabled: true
    Provider: s3
    Bucket: <存放网关安装包的 bucket>
    Region: ap-northeast-1
    # 使用标准 AWS 时省略 Endpoint；兼容 S3 服务可配置服务地址。
    # Endpoint: https://s3.ap-northeast-1.amazonaws.com
    # 无需配置 AccessKey / SecretKey，使用服务器 AWS 身份。
```

Console、主站对象存储和图床共用 `storage.LoadS3AWSConfig` 凭据加载逻辑。S3 不使用 Nacos 的静态 `AccessKey` / `SecretKey`（遗留值也会忽略），支持 AWS 默认凭据链及容器临时会话凭据。Nimbus 将 Roles Anywhere 配置挂载于 `/opt/aws-roles-anywhere/config/config` 时会自动发现；显式设置的 `AWS_CONFIG_FILE` 优先，命名 profile 通过 `AWS_PROFILE` 选择。配置中的 `credential_process`、签名工具和其依赖必须在服务容器内可用。无需把临时凭据复制到 Nacos。

保留已有 `Console.AllowedOrigins` 等字段。该配置按请求读取，使用现有 Nacos 配置更新链路；`BasePath`、`BaseURL`、`LocalRoot` 等通用存储字段不用于此入口。不要把访问密钥配置到浏览器或提交到仓库。

1. 本地打包 local-gateway，选择测试环境，点击右上角「上传」，在弹窗内选择 ZIP 并手动填写版本号。目标相对路径自动填入 `install/<文件名>`，可修改为目录内路径，例如 `install/skills/gate-codriver-cli/SKILL.md`。
2. 确认目标完整路径后上传。单文件上限 512 MiB，不解压、不改文件内容，也不更新版本配置；可逐个上传各平台 ZIP、安装脚本或其它安装依赖。同名文件默认通过 S3 条件写入拒绝覆盖；需要更新时勾选覆盖，再确认目标与影响。
3. 下载通过后端流式返回，客户端无需连接 S3。覆盖或删除生产目录文件可能立即影响现有安装命令；页面会确认对象和环境。开启 bucket 版本控制后可由运维恢复历史版本，页面不提供恢复功能。
4. 与 `Gateway.S3Root` / `Gateway.InstallZipURL` 保持相同 bucket 和对象路径；例如下载基址为 `.../test/codriver-gateway/install` 时，上传到测试环境的 `install/codriver-gateway-darwin-arm64.zip`。

API（复用后台 Cookie 登录、管理员授权、写请求精确 Origin 校验）：

- `GET /api/console/storage/files?environment=test[&token=...]`：返回 bucket、prefix、items 和 nextToken。每项包含 key、size、modified，上传时记录的 version 和 operator 分别对应版本号、最后上传者（姓名和头像）；历史文件缺少记录时显示「未记录」。
- `PUT /api/console/storage/files?environment=test&path=install/xxx.zip&version=1.2.0[&overwrite=true]`：`Content-Type: application/octet-stream`，请求体为原文件字节；同名默认返回 409。
- `GET /api/console/storage/download?environment=test&path=install/xxx.zip`：附件下载。
- `DELETE /api/console/storage/files?environment=test&path=install/xxx.zip`：`Content-Type: application/octet-stream`，删除指定对象。

S3 权限需要 bucket 的 `ListBucket`（prefix 限制到上述两个目录），以及对应对象的 `GetObject`、`PutObject`、`DeleteObject`。若 bucket 使用 KMS，加密密钥权限由环境负责人配置。原有安装包的下载策略保持由 bucket 管理。

随代码发布 backend 和前端 Nginx：专用路由允许 512 MiB 和 600 秒传输，服务端上传暂存到临时文件以限制内存、请求结束后清理；应给后端临时目录预留空间。若外层 ingress / 网关还有更小的请求体或超时限制，需同步放宽该路径。操作成功记录后端 `[console] storage upload/delete` 日志（操作者、bucket、key、大小及覆盖标记），不写入当前仅支持成员快照的操作记录表。

「反馈分析 → MCP 统计」的入口是 `/console/mcp-statistics`，模块权限键为 `mcp-statistics`。五个页签共用日期范围，可从指标追到调用或对象变更。[产品口径](../../docs/console/06-mcp-statistics.md) · [数据采集及部署](../../docs/console/07-mcp-statistics-storage.md#服务配置和上线顺序)
