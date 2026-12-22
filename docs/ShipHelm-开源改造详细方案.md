# ShipHelm 开源改造与持续迭代详细方案（定稿版）

> **目标公开仓库**：`/home/miao/workspace/shiphelm`（全新 Git 历史、白名单导出、作为长期开源迭代主仓）  
> **开源协议**：`Apache-2.0`（含 `LICENSE` 与 `NOTICE`，明确专利授权与商标边界）  
> **源参考与改造基线**：`/home/miao/workspace/codrive/shiphelm-integration`（基线 `24bf773dc`，已回退 22:02 越界改动至 21:41 干净状态）  
> **核心路线**：**完整保留打磨成熟的 `backend`（67.8 万行）与 `frontend`（34.1 万行）代码资产，绝不推倒重写**；通过依赖适配层、分级集成治理、内置鉴权接管与白名单干净导出，低风险完成开源化并进入持续迭代。

---

## 1. 总体改造思路与原则

1. **保核心资产，拒绝盲目重写**：保留近 100 万行经过长期迭代验证的 `backend` 与 `frontend` 业务逻辑、边界处理和交互沉淀，以及 `local-gateway`、`mcp-server`、`local-conversation-contract` 等高壁垒引擎。
2. **白名单导出新仓，彻底隔离内部历史**：源仓库含 14,565 条提交、893 MiB pack、9,965 个跟踪文件及大量内部文档/日志/员工数据，绝不直接推送公开；在隔离工作区完成改造与门禁验收后，通过白名单脚本导出至全新的 `/home/miao/workspace/shiphelm` 仓库，以单一干净初始提交起步。
3. **严格守约、禁止临时绕过**：
   - 遵守既有架构约定（如 REQ-5908 共享模块约定），禁止为临时过单测擅自拆包或扩大影响面；
   - 禁止通过削弱安全/权限守卫或固化脏数据来「刷绿」测试；
   - 新仓自首个 Commit 起实行 **CI 100% 绿灯门禁**，不携带任何已知失败基线。
4. **默认零企业出站**：自托管公开 Profile 下，除用户主动触发 GitHub OAuth 或部署方显式配置的外部集成外，不向任何公司域名或第三方服务发起默认请求。

---

## 2. 现有 9 个应用与共享包的处置矩阵

### 2.1 纳入 v0.1 开源首发仓（`/home/miao/workspace/shiphelm`）

| 目录 | 处置策略 | 关键改造内容 |
|---|---|---|
| `apps/backend`（67.8 万行 Go） | **保留并开源化改造** | 复用 `shiphelm-integration` 已打通的公开 Go 依赖；默认文件/环境变量启动；接入 GitHub OAuth + 显式本地登录（复用内置 Redis `AuthCenter`）；按第 3 节分级处置企业集成；切换公开基础镜像；合并导出干净基线 SQL + 合成 Seed；清零 35 个基线失败测试。 |
| `apps/frontend`（34.1 万行 TS/TSX） | **保留并适配层去耦合** | 在 `src/ui/` 建立 `@gate/*` 61 符号兼容适配层 + 一次性 Codemod 移除全部 `@gate/*` 私包与私源 `.npmrc`；替换登录页（去 Gate SSO 回落）；清理内部知识库、夹具、安装提示词与企业代理/CDN 配置；切换公开 Node/Nginx Dockerfile 与干净 pnpm lockfile。 |
| `apps/local-gateway`（4.8 万行 Go） | **保留并脱敏清洗** | 删除已跟踪的 25 MiB 二进制文件、私有发布镜像与公司默认 URL；显式配置自托管 `BackendURL` 与 `AllowedOrigins`；补齐 Linux + Windows 凭据存储与 GitHub Releases 校验发行。 |
| `apps/mcp-server`（1,385 行 TS） | **保留并去品牌清洗** | 公开包重命名（去 `@gateio/`，如 `@shiphelm/mcp-server`）；补齐独立可撤销 MCP 凭据鉴权头与自托管文档。 |
| `packages/local-conversation-contract` | **保留并去内部白名单** | 移除 `gateway_environment.go` 硬编码公司域名白名单（改为部署方显式配置）；剥离企业专属协议字段。 |
| `packages/safego`<br>`packages/context-search`<br>`packages/data-platform-contract` | **按实际编译依赖保留** | 凡 `apps/backend` 当前仍编译依赖的本地共享模块均纳入白名单；**严禁擅自拆分 `bugprogress/v1`**（遵守 REQ-5908 决议），待后续独立解耦时再统一治理。 |

### 2.2 源码已迁入仓库、但默认不随 v0.1 启用（分批改造开放）

| 目录 | 定位 | 迁移与后续规划 |
|---|---|---|
| `apps/desktop` | Electron 桌面外壳（套 `frontend` + 本机 `local-gateway`） | 源码已迁入 `/home/miao/workspace/shiphelm/apps/`；首发由纯 Web + Gateway 闭环，Desktop 留作 v0.2+ 独立发行 |
| `apps/console` | 独立内部管理后台（`/console/`） | 源码已迁入；首发管理员能力随主站与配置完成，后续按需脱敏开放 |
| `apps/agent-mcp` | 面向云端编排器的远程 Streamable HTTP MCP | 源码已迁入；随远端 Agent 生态按需后续开放 |
| `apps/data-platform` | 依赖 Kafka/OCR/S3/Mongo 的异步文档解析与进度评估平台 | 源码已迁入（含 `shiphelm-integration` 已验证的公开 Go 依赖）；作为可选重组件后续分批开放 |
| `apps/event-consumer` | Outbox 事件消费与对外同步投递服务 | 源码已迁入（含 `shiphelm-integration` 已验证的公开 Go 依赖）；需清理默认配置凭据后按需演进为通用 Webhook 投递器 |

### 2.3 永久不迁入公开仓

- `apps/abee-expert`：公司内部 Limen 平台 Prompt 与 Skills 配置（含内部需求编号，非构建服务），**永久不进入公开仓库**。

---

## 3. Backend 14 项外部/企业集成分级处置清单（已锁定）

按耦合度、业务归属与开源合规要求，对 `apps/backend` 中的外部/企业集成执行 **三级分类处置**：

### 3.1 A 组：物理移除（3 项 —— 强公司专属、含行业/内部产品印记、极低耦合）

| 集成模块 | 现状与原用途 | 耦合度（非测试引用） | 移除要点 |
|---|---|---|---|
| **CompetitorMonitor**<br>`internal/competitormonitor/` | 竞品动态采集、报告生成与飞书推送；代码硬编码交易所行业枚举（`spot/derivatives/wallet/web3/earn`） | 10 文件 / 9 处引用 | 删除包、对应路由、定时任务注册、配置段与测试 |
| **Cosignal** | 为公司关联内部产品 Cosignal 提供 OAuth 授权与内部 GitLab 发布配置 | 18 文件 / 9 处引用 | 删除 `registerCosignalOAuth`、对应 handler/logic/config 与测试 |
| **ISHAdmin**<br>`internal/pkg/ishadminproxy/` | 反向代理内部 Harness/ISH 专家管理后台（配合已延期的 `apps/console`） | 3 处引用 | 删除代理包、`ishAdminRoutes` 注册与配置段 |

### 3.2 B 组 + 深耦合组：保留代码 + 开源 Profile 默认全部关闭 + 零出站测试兜底（7 项）

| 集成模块 | 现状与原用途 | 耦合度 | 开源 Profile 处置规范 |
|---|---|---|---|
| **TransFlow**（B 组）<br>`internal/transflow/` | 对接内部多语言翻译工单系统 | 8 文件 / 4 处引用 | 保留代码，默认关闭（`TransflowIntegration` 禁用），清理内部默认地址 |
| **Nimbus**（B 组，云枢） | 对接内部发布平台（应用查询 + Kafka 发布状态消费） | 18 文件 / 11 处引用 | 保留代码，默认关闭（`NimbusIntegration` 禁用），清理内部默认地址 |
| **Lark / ABee**（深耦合） | 飞书通知卡片、通讯录/头像同步、群回调、Abee 待办/日报/催办 | 644 文件 / 440 处引用 | **绝不强拆**；默认 `LarkNotify.Enabled=false`，其余飞书/人员池配置置空静默；后续 v0.2 抽象通用通知接口 |
| **Nexus**（深耦合） | **公司内部自研 Wiki/知识库服务（非开源 Nexus）**，联动项目 Wiki、物料上传与个人 MCP 配置 | 18 文件 / 39 处引用 | 默认 `Nexus.Enabled=false`、`Webhook.Nexus.Enabled=false`；清除 `aicp-local.yaml` 中 `nexus-wiki-test.gateio.tech` 与 `CLILogin.KID`；确保未启用时项目 CRUD 与 Gateway setup-ticket 优雅跳过不报错 |
| **Limen**（深耦合） | 后端作为薄代理转发 Abee 对话和沙箱请求至内部 Limen 平台 | 19 文件 / 37 处引用 | 默认 `BaseURL` 为空，代理路由直接返回禁用态、零出站 |
| **SSO / AuthCenter**（深耦合） | 原 `POST /api/auth/login/sso` 调外部 `sso.gatexsecurity.com` 验票；验票后由内置 `AuthCenter` 管会话 | 5 文件 / 71 处引用 | **删除 `verifier.go` 默认公司域名**；未配置外部 SSO 时禁用 `/api/auth/login/sso`；完全复用内置 `AuthCenter`（见第 4 节） |
| **ProductAcceptance** | 需求定时抽检、验收分派与告警子系统 | 77 文件 / 4 处外部引用 | 保留代码，公开配置默认关闭调度与告警，零出站 |

### 3.3 明确保留能力 + 去内部默认配置（4 项）

| 集成模块 | 现状与原用途 | 开源处置规范 |
|---|---|---|
| **Meegle** | 拉取飞书项目（Meegle）交付周期基线用于指标对比 | **按要求保留**；默认关闭，清除公司内部默认 sync 地址与凭据示例 |
| **Multica** | 对接 Multica 多智能体/资源任务协同 | **按要求保留**；默认关闭，清除内部默认地址与凭据示例 |
| **QC / 测试用例模块**<br>`caseimport` / `casemerge` | 测试用例管理、Markdown/脑图导入合并、质量评审 | **保留测试用例与 Markdown 导入核心能力**；关闭/剥离内部 QC 平台直连入口 |
| **GitLab**<br>`internal/pkg/gitlab/` | 需求与代码仓库/MR 关联 | **保留通用 GitLab 对接能力**；默认关闭，清除公司自建 GitLab 默认地址 |

---

## 4. 认证、会话与权限方案（零外部鉴权中心依赖）

源码核实表明：`apps/backend` 的真正认证与权限体系（`svcCtx.AuthCenter` + `NewAuthMiddleware` + `NewPermissionMiddleware`）**完全基于本地 PostgreSQL + 本地 Redis 会话自包含运行**，无需外部鉴权中心。

### 4.1 复用内置鉴权栈，替换/新增自托管登录入口

1. **GitHub OAuth（生产推荐主入口）**：
   - 新增路由：`GET /api/auth/github/start`、`GET /api/auth/github/callback`（复用 `POST /api/auth/logout`、`POST /api/auth/logout-all`）。
   - 安全协议：Authorization Code + 一次性短期 `state` + PKCE S256 + 严格同站点回跳校验；GitHub access token 仅用于换取身份资料，用完即弃、不落库。
   - 用户映射：以 `(provider='github', provider_user_id)` 唯一约束映射本地 `users` 表（使用 GitHub 数字 ID，允许无邮箱、允许改名，并发首次登录幂等收敛到同一用户）。
   - 首位管理员初始化：通过显式配置 `SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID` 指定初始管理员，杜绝「首位登录者自动变管理员」的竞态风险；空间保持默认邀请制。
   - 回调验证通过后，直接调用内置 `svcCtx.AuthCenter` 签发本地 Redis 会话与 `HttpOnly / SameSite / (生产)Secure` Cookie。
2. **显式开启的本地账号/Demo 登录开关（降低首次体验门槛）**：
   - 新增路由：`POST /api/auth/login/local`（仅在配置显式开启 `Auth.LocalLogin.Enabled=true` 时生效，未开启时返回 404/403）。
   - 支持基于本地 `users` 表的密码哈希校验（bcrypt/argon2id）或显式配置的合成演示账号，验证通过后同样走 `svcCtx.AuthCenter` 签发标准 Redis 会话与 Cookie（绝不使用 `DisableMiddleware: true` 绕过权限检查）。
3. **旧企业 SSO 退场**：
   - 移除 `internal/pkg/sso/verifier.go` 中的 `defaultVerifyBaseURL = "https://sso.gatexsecurity.com/..."` 硬编码；
   - 未显式配置 `Auth.SSO.VerifyBaseURL` 时禁用 `/api/auth/login/sso`，且公开配置强制关闭 `Auth.SSO.Debug` 与本地免登旁路。
4. **独立客户端凭据物理隔离**：
   - 保持 **Web 浏览器会话 Cookie、Gateway 一次性绑定票据、Gateway 持久设备凭据、本机 loopback 凭据、MCP 个人作用域凭据、GitHub OAuth Secret** 六类凭据相互隔离、独立撤销、日志全脱敏。

---

## 5. 两大核心工程攻坚设计

### 5.1 Frontend：`@gate/*` 61 符号兼容适配层替换（保留 34.1 万行成熟业务）

静态盘点显示，`apps/frontend/src` 的 584 处 `@gate/*` 引用全部收口在 **4 个运行时包、61 个导出符号**：
- **Top 18 高频原语（占 >90% 引用）**：`Button`(206)、`showNotification`(134)、`Tooltip`(125)、`ThemeProvider`(87)、`Input`(80)、`Avatar`(68)、`Select`(60)、`Alert`(44)、`Textarea`(35)、`Modal`(34)、`Checkbox`(32)、`Skeleton`(32)、`Tabs`(24)、`Radio`(13)、`MultiSelect`(12)、`SearchSelect`(12)、`Popover`(11)、`Switch`(10)。
- **日期组件（~20 处）**：`DatePickerDesktop`、`DateRangePickerDesktop`、`DateTimePickerDesktop` 及对应类型/Ref。
- **主题样式（9 处）**：`@gate/theme/css/v5/*`、`@gate/gate-ui/styles*.css`、`@gate/popover/styles.css`、`@gate/date/styles.css`。

**实施步骤**：
1. **建立公开主题与语义 Token**：在 `apps/frontend/src/ui/theme/` 维护自有浅/深色 CSS 变量、间距、圆角与公开字体（核查并替换 Switzer 等未确认授权的商业字体）。
2. **在 `apps/frontend/src/ui/compat/` 实现 61 符号适配层**：底层采用 **Radix UI / shadcn 源码 + Tailwind CSS + 已有 Ant Design（如日期选择器、通知容器）** 对齐 Props 与交互语义（焦点、键盘导航、弹窗层级）。
3. **一次性 Codemod 全量切换**：将 584 处 `@gate/*` import 迁移至 `@/ui/compat/...`，删除 `package.json` 中的 4 个 `@gate/*` 运行时包与 `@gate/ci-toolkit`，删除私有 `.npmrc` 与过期 `package-lock.json`，使用公开 npm 源重生成唯一 `pnpm-lock.yaml`。
4. **内容脱敏与交付公开化**：
   - 替换 `LoginPage.tsx`（接入 GitHub OAuth + 按后端能力展示可选本地登录，移除 Gate 登录回落）；
   - 清理 `public/inner/docs/product-knowledge/`（25 个文件）、`__fixtures__/requirement{6239,8125}.html`、`src/assets/prompts/gateway-auto-*.md`；
   - 清理 `vite.config.ts`、`.env.pre`、`.env.production` 中的内部代理与 cookie 域；
   - 重写 `apps/frontend/Dockerfile`：使用公开 Node/Nginx 镜像、frozen install，移除内部 CDN 上传步骤。

### 5.2 Backend：公开底座、合并基线 SQL 与 35 个基线失败测试清零

1. **承接已验证的公开 Go 底座**：
   - 沿用 `shiphelm-integration` 已验证的公开 `PGConf.Connect`（单主源 + URI 转义 + 连接池）、`sqladapter` 共享事务边界与公开 `nacos-sdk-go v2.3.1`（作为可选适配器）；
   - 公开 Profile 默认 `NACOS_ENABLED=false`，纯 YAML + 环境变量启动；
   - `apps/backend/Dockerfile` 切换公开 `golang:1.25` 与公开运行镜像，验证空缓存 `go build`。
2. **合并干净初始 SQL 与合成 Seed（替代 318 个历史 SQL）**：
   - 在隔离 PostgreSQL 16 中按实测可用顺序构建完整表结构，导出清洗后的 **`deploy/sql/V001__shiphelm_baseline.sql`**（剔除含真实员工/内部数据的历史脚本如 `V018__seed_requirement_role_users.sql`）；
   - 独立提供 **`deploy/sql/seed_demo.sql`**（纯合成示例用户、空间、需求模板与示例需求）；
   - 后续开源迭代新增表变更统一使用严格递增编号（`V002__...`），覆盖空库冷启动、重复执行幂等、已有库升级三类验证。
3. **35 个基线失败测试的分类清零（严格按约定，不刷绿）**：
   - **类别 I — 真实代码缺陷 / 安全守卫报警（修生产代码）**：
     - `TestCallerSpaceInjectionUsesRightHelperPerPath`（修复 `agent_mcp_project_list_logic.go` P0 读路径越权风险）
     - `TestTagOnlyPatchCountsAsAnUpdate`（核查并补齐 `UpdateBug` 只改标签分支）
     - `TestHistoricalValues`（清理 `internal/requirementstatus/status.go` 中混入的个人测试脏数据 `"设计中snow"` / `"设计中snow123"`，**不修改测试去迎合脏数据**）
     - `TestTerminateAndCreateAttributesNewRequirementToActor` 与 `TestTerminateAndCreateRegeneratesRuleTasksAndQualityReview` 等引发的空指针 panic（修复并补跑此前被中断的 `internal/logic` 全部后续用例，确保无隐藏失败）
   - **类别 II — 既有决议导致的历史过期单测（按决议规范更新测试并写明依据）**：
     - `TestBackendDoesNotDependOnDataPlatformContract`：按 REQ-5908 决议允许 `bugprogress/v1`（保留对其他 `data-platform-contract` 子包的边界检查），**不拆包**；
     - `TestAppendActivityItemAnchor_*`、`TestProjectHandlers_CRUDAndMembers`、`TestSkillRecommendation`、`TestWorkbenchBoardRepoKeyset`、`TestConfiguredNexusWebhookSubscriptionExcludesArtifactImports`、`TestFieldResolver`、`TestBugDocumentsMigration`、`TestQueryTemporal*`、`TestAgentWorkItem*`、`TestTaskRepo*`、`TestLifecycle*`、`TestReviewConfirmation*` 等逐项核对生产逻辑与历史提交，确认属主干演进导致的过期期望后再更新断言；
     - `TestEveryAgentRouteReusesAPlatformPermissionBoundary` / `TestEveryProtectedAgentRouteHasExactlyOnePermissionMapping` / `TestAcceptanceMissionReadMapping`：逐条核对新增 Agent 路由的平台权限映射与 `REQ-8592` 豁免，保留守卫说明注释，不无脑改数字。
   - **类别 III — 随 A 组移除或企业专属测试（同步清理/隔离）**：
     - A 组移除模块对应的测试同步删除；
     - 涉及已关闭企业外部交互的历史集成测试（如 ABee/Lark 特定历史窗口测试）逐项定位原因，确认非核心回归后按规范修复或隔离，确保公开仓 `GOMAXPROCS=2 go test -p 1 ./...` **100% 绿灯**。

---

## 6. 分阶段实施路线图与验收门禁

```mermaid
flowchart LR
    S1["Stage 1: Backend 开源闭环\nA组移除 / 登录 / SQL / 测试清零"] --> S2["Stage 2: Frontend 去 Gate UI\n61符号适配层 / 脱敏 / 公开构建"]
    S2 --> S3["Stage 3: MCP & Gateway\n清洗 / Linux+Win / 双路径联调"]
    S3 --> S4["Stage 4: 白名单导出新仓\n/home/miao/workspace/shiphelm\nCI & 外部冷启动验收"]
```

### Stage 1：Backend 公开闭环与全绿测试
- **工作项**：
  1. 物理移除 A 组（`CompetitorMonitor`、`Cosignal`、`ISHAdmin`）；
  2. 为 B 组（`TransFlow`、`Nimbus`）与深耦合组（`Lark/ABee`、`Nexus`、`Limen`、`SSO`、`ProductAcceptance`）以及保留组（`Meegle`、`Multica`、`GitLab`）整理统一公开配置文件 `etc/shiphelm-opensource.yaml`（默认全部关闭外部出站，清除公司 URL 与 KID）；
  3. 实现 GitHub OAuth + 显式本地登录入口（复用内置 Redis `AuthCenter`）+ 首位管理员配置，移除 `sso.gatexsecurity.com` 默认值；
  4. 导出干净合并基线 SQL `V001__shiphelm_baseline.sql` + `seed_demo.sql`，编写公开 `apps/backend/Dockerfile`；
  5. 逐项按规范清零 35 个基线失败测试与全部 panic。
- **退出门禁**：
  - 公开代理空缓存 `go build ./...` 通过；
  - `GOMAXPROCS=2 go test -p 1 ./...` 退出码 `0`（100% 全绿）；
  - 公开 Profile 启动并跑通登录/空间/需求/任务时，对非 GitHub 外部域名出站请求为 `0`；
  - 空库 PostgreSQL 16 + Redis 冷启动、重复迁移幂等与跨空间访问隔离测试通过。

### Stage 2：Frontend `@gate/*` 适配层替换与脱敏
- **工作项**：
  1. 完成 `src/ui/theme/` 与 `src/ui/compat/` 61 符号兼容适配层；
  2. 执行 Codemod 切换 584 处 import，移除 5 个 `@gate/*` 依赖、私有 `.npmrc` 与旧锁文件，重生成公开 `pnpm-lock.yaml`；
  3. 改造 `LoginPage.tsx`（GitHub OAuth + 可选本地登录），清理 `public/inner/docs/product-knowledge/`、`__fixtures__`、内部安装提示词与内部环境配置；
  4. 切换公开 `apps/frontend/Dockerfile` 与自托管相对 API 路径。
- **退出门禁**：
  - 空缓存 `pnpm install --frozen-lockfile && pnpm build` 通过；
  - `pnpm test` 绿灯；
  - 扫描源码、锁文件与 `dist/`：零 `@gate/` 依赖、零内部域名、零企业 CDN 请求；
  - 真实浏览器冒烟验证登录、空间切换、需求创建/列表/详情、任务流转、浅/深主题与弹窗交互。

### Stage 3：MCP + Local Gateway 清洗与双路径端到端联调
- **工作项**：
  1. `apps/mcp-server` 去品牌清洗（包名/CLI/文档），接入后端可撤销 MCP 凭据鉴权；
  2. `packages/local-conversation-contract` 去掉硬编码公司 Origin 白名单，改为显式配置；
  3. `apps/local-gateway` 删除 25 MiB 已跟踪二进制、私有镜像和公司默认 URL，完善 Linux（systemd + 安全存储）与 Windows（原生构建 + 凭据存储）及公开校验安装/更新脚本；
  4. 搭建公开 `deploy/docker-compose.yml`（Web + Backend + PostgreSQL 16 + Redis + MongoDB）。
- **退出门禁**：
  - **标准 MCP 路径**：干净客户端配置 `BACKEND_URL` + MCP 凭据，在未安装 Gateway 情况下跑通 `initialize → tools/list → get-task → update-task-status → submit-task-result`，Web 可见回传，撤销凭据后立即被拒；
  - **本机执行与 Web 本地对话路径**：在 Linux 和 Windows 实机验证安装、一次性票据绑定、HTTPS 浏览器 loopback CORS 与本地网络权限处理、拉起公网可获取 AI CLI（如 Claude Code / Codex）完成流式输出/取消/断线重连/历史读取，以及服务端撤销设备凭据后无法重连。

### Stage 4：白名单导出新仓 `/home/miao/workspace/shiphelm` 与开源发布门禁
- **工作项**：
  1. 冻结白名单文件清单，使用审核后的导出脚本（参考 `scripts/shiphelm/export-candidate.py`）将 4 个首发应用、必要共享包、公开 Compose、干净 SQL 与公开文档导出到全新仓库 `/home/miao/workspace/shiphelm`；
  2. 写入 `LICENSE`（Apache-2.0）、`NOTICE`、第三方许可证声明、`README.md`、`SECURITY.md`、`CONTRIBUTING.md`；
  3. 建立 GitHub Actions CI（`ci.yml` 全量构建测试 + `check-public-hygiene.sh` 内部域名/私库/凭据/大二进制守卫 + `release-gateway.yml` Linux/Windows 自动构建与 SHA256 清单）；
  4. 在完全隔离的外部环境中严格按 `README.md` 从零走通部署、登录、需求、MCP 与 Gateway 全链路。
- **退出门禁**：
  - 全仓凭据扫描、敏感词/内部域名扫描、依赖许可证核查 0 阻断项；
  - CI 100% 绿灯；
  - 从此以后以 `/home/miao/workspace/shiphelm` 为唯一开源研发主仓持续迭代。

---

## 7. 开源持续迭代治理规范（v0.1 之后）

1. **分支与 CI 纪律**：所有功能与修复以 PR 进入 `/home/miao/workspace/shiphelm`，强制通过 Go/TS 单测、构建与公开卫生检查，绝不再引入带红灯的基线债务。
2. **企业集成演进方向**：
   - `Lark/ABee` 通知路径逐步抽象为通用 `Notifier` / `Webhook` 插件（支持 Slack / Discord / 飞书 / 钉钉等按配置启用）；
   - `Meegle`、`Multica`、`GitLab` 作为官方可选集成模块维护独立配置文档与适配测试；
   - `Desktop`、`Console`、`Agent MCP`、`Data Platform` 等延期应用在后续 v0.2+ 版本按独立模块完成去内部化后，以独立目录或独立仓库分批开放。
3. **凭据与安全响应**：维护 `SECURITY.md` 漏洞披露通道；任何涉及认证、权限、Gateway loopback、MCP 凭据的改动必须附带回归单测。
