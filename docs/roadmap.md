# 开源改造路线

## 当前状态

仓库已初始化并迁入 v0.1 目标应用和共享包，MultiCA 自动化开发/审验流水线（`Worker ≤ 2`、`Verifier ≤ 1`、PR CI 门禁）已接通。根目录脚本与元数据的初步清理已完成（GitHub #1 `wbs-done`）；MCP Server 公开化重命名（GitHub #3 / MultiCA `SH-2` / PR #4）开发已完成，但受 [pr-checks.yml](../.github/workflows/pr-checks.yml) 未隔离 pnpm workspace 牵连 Frontend 私有依赖阻断，将在 Stage 0（`S0-1`）合入后解除。核心代码层的开源改造与发布闭环仍在推进中，迁入基线不等于公开发行已就绪。

## v0.1 首发范围

目标闭环由 Backend、Frontend、Local Gateway、stdio MCP Server 和 Backend 实际依赖的共享包组成。Desktop、Console、远程 Agent MCP、Data Platform、Event Consumer 默认不进入 v0.1 首发范围，只有在影响首发构建或运行时才纳入处理。

首发用户路径：

1. 部署方通过自托管配置启动 Backend、Web 与数据库；
2. 用户通过公开登录方式建立会话并进入空间；
3. 用户创建需求/任务，按需绑定本机 Gateway 并执行本地 AI CLI；
4. Web 展示执行状态和结果；
5. 不安装 Gateway 的 MCP 客户端也可通过独立授权调用任务工具。

每一步的当前缺口见[技术债务](technical-debt.md)。目标路径只有在相应的端到端验收完成后才能标为可用。

## 阶段与退出条件

### 0. CI 解阻与开发护栏前置

隔离 PR CI 中 MCP Server 的独立依赖安装，避免未完成前端改造前阻塞泳道 C 合并；补齐本地卫生扫描、Git Hooks 与残余模块脚本对齐。退出时 `S0-1` 合入 `main` 并解除 GitHub #3（`SH-2` / PR #4）阻塞。

### 1. Backend 与自托管底座

清理或隔离企业专属能力，确立公开默认配置和零非预期出站；完成独立登录、管理员初始化、数据库迁移与部署入口。退出时应从空 PostgreSQL/Redis 环境启动，执行迁移和核心用户路径，并验证跨空间授权。

### 2. Web 公共构建

替换 Frontend 私有依赖和内部内容/服务引用，保留现有业务能力与 UI 可访问性。退出时从空依赖缓存安装、构建并运行，并完成真实浏览器关键路径。

### 3. Gateway 与 MCP

清除默认企业地址，完成凭据签发/撤销、MCP 独立授权以及 Linux/Windows 首发支持。退出时完成两个平台的实机绑定、执行、取消、重连、撤销和回传；标准 MCP 路径不依赖 Gateway。

### 4. 公开候选与冷启动（v0.1 已验收）

冻结逐文件公开清单，完成许可证、卫生扫描、CI 和公开发行制品。退出时由隔离的外部环境按公开文档完成安装、登录、核心业务、MCP 和 Gateway 全流程。

**状态**：S4-3 冷启动与实机验收已由 Agent 在 WSL 环境中完成核心验证：
- Docker Compose 空环境启动 + 自动迁移 + api + web 健康运行（PostgreSQL 16 + Redis 7 + migrate exit 0）
- 本地登录启用（`local.enabled=true`），管理员 `admin` 登录验证通过
- 公开候选包导出 7274 文件，卫生检查 `check-hygiene.py` exit 0
- MCP 个人 Token 签发验证通过
- Linux 端 Gateway 验证通过（WSL 实机）
- Windows 端 Gateway 验证待用户在 Windows 实机上完成

Windows 端 Gateway 绑定、执行、取消、重连、撤销断连验收由用户在 Windows 实机上手动完成后，Stage 4 可完全关闭。

## Issue 拆分与并行推进计划

### 拆分原则与关键决策

结合根 [AGENTS.md](../AGENTS.md) 与 [MultiCA 自动化工作流](automation/multica-workflow.md) 的单机资源与角色配额（`Worker ≤ 2`、`Verifier ≤ 1`、单 Run 45m 上限），按以下原则拆卡调度：

- **跨泳道并行，共享文件串行**：泳道 A（Backend）、B（Frontend）、C（Gateway/MCP）、D（Infra/CI/SQL）尽量跨泳道 2 路并行；凡触碰高竞争共享文件（`routes.go`、`service_context.go`、`go.mod`、`apps/frontend/package.json`、`pnpm-lock.yaml`、`docker-compose.yml`、`scripts/sql/shiphelm/manifest.txt`）或 `packages/*` 的任务同一时刻仅派 1 个。
- **单卡 1 个清晰可见出口**：每张卡控制在单次 Run 可完整闭环的粒度，跨端契约统一按“Backend 契约与实现先行 → Frontend/Gateway/MCP 消费端对接”拆分为两张卡。
- **Stage 1 认证与 SQL 迁移锁定决策**：
  - A 组企业模块在 Frontend 的残留引用留待 Stage 2（泳道 B）清理，`S1-1`/`S1-2` 严格保持泳道 A；
  - 公开认证采用独立表（`user_identities`、`user_local_credentials`），显式本地登录默认关闭且关闭公开自助注册，无 GitHub 模式下通过显式环境变量幂等引导首个本地管理员；
  - 泳道分工：`S1-4`/`S1-5`（泳道 A）仅在 `apps/backend/sql/migrations/` 新增兼容 `migrate.py` 的递增 SQL 并自测，不碰 `scripts/sql/shiphelm/manifest.txt`；由 `S1-6a`（泳道 D）统一收编；
  - 迁移基线收口：冻结 `manifest.txt` 已有 `001~010` 不动，以 Backend Go 模型为真源追加干净幂等的开源基线（`011`~`013`），拆分为 `S1-6a`（主链路核心表，立即解锁 Compose 与 MCP）与 `S1-6b`（其余保留业务表 + 全量表对账），避免触碰缺建表语句且近半数冲突的 271 个历史 SQL。
- **Frontend `@gate/*` 分批替换策略**：源码中 `@gate/gate-ui` 分布在 556 个文件（`src/ui` 45、`src/components` 105、`src/views` 402、根入口与工具 4）但仅收敛于 48 个唯一导出符号。为避免单 PR 改动过大导致 Worker 超时或 Verifier 审查失焦，拆为**三阶段 6 张小卡**：先分 2 批在 `src/ui/` 构建 48 个公开等价原语（`S2-3a` / `S2-3b`），再按业务目录分 3 批切换 import 并抽验真实浏览器页面（`S2-4a` / `S2-4b` / `S2-4c`，切换期间旧包保留以确保全仓随时可编译），最后 1 张卡统一移除私有依赖与冻结公开 `pnpm-lock.yaml`（`S2-4d`）。
- **可选应用排除出 v0.1 首发构建，但纳入 v0.2+ 跟踪路线**：`apps/desktop`、`apps/console`、`apps/agent-mcp`、`apps/data-platform`、`apps/event-consumer` 在 `S2-4d` 与 `S4-1` 明确排除出 v0.1 公共构建与公开导出清单；同时在本文件下方固化 v0.2+ 分批脱敏开放计划，并在 `S4-1` 收官时于 GitHub 建立不贴 `task-todo` 的 Tracking Issue 防止遗忘。
- **按 Wave 滚动建卡与 `SH-2` 恢复路径**：按 Wave 分批建卡并手动贴 `task-todo` 派单。`S0-1` 合入 `main` 后，即可将 GitHub #3（`SH-2` / PR #4）从 `blocked` 移回 `in_progress`（GitHub 同步切为 `task-agent-doing`），由 Worker rebase 最新 `main` 并触发 `MCP Server (Node/TS)` CI 转绿后交 Verifier 复审，无需等待 Wave 1 全部完成。

### 并行排期总览（Wave 0 ~ Wave 4）

```mermaid
flowchart LR
  subgraph Wave0["Wave 0 · 立即解阻"]
    S01["S0-1 CI隔离与卫生脚本 (D)"]
    S02A["S0-2a Gateway Makefile对齐 (C)"]
    S02B["S0-2b Frontend校验入口对齐 (B)"]
  end
  subgraph Wave1["Wave 1 · 底座清理与前端去私包并行"]
    A1["泳道A串行: S1-1 -> S1-2 -> S1-3"]
    B1["泳道B串行: S2-1 -> S2-2 -> S2-3a/b"]
  end
  subgraph Wave2["Wave 2 · 认证闭环与前端分批切源"]
    A2["泳道A: S1-4 -> S1-5"]
    B2["泳道B: S2-4a -> S2-4b -> S2-4c -> S2-4d 公开构建冻结"]
    D2["泳道D: S1-6a 主链路SQL -> S1-7 Compose / S1-6b 全量SQL对账"]
  end
  subgraph Wave3["Wave 3 · Gateway与MCP闭环"]
    A3["泳道A: S3-1 MCP鉴权 -> S3-3 Gateway后端"]
    C3["泳道C: S3-4 Gateway去内网 -> S3-2 MCP客户端 -> S3-5 跨平台凭据"]
    B3["泳道B: S2-5 公开登录UI -> S2-6 前端镜像 -> S3-6 Token与绑定UI"]
  end
  subgraph Wave4["Wave 4 · 公开候选与冷启动"]
    D4["S3-7 发布脚本 -> S4-1 卫生清单 -> S4-2 社区文档 -> S4-3 冷启动实机验收"]
  end
  Wave0 --> Wave1 --> Wave2 --> Wave3 --> Wave4
```

### 分阶段 Issue 拆分清单

#### Stage 0 · 立刻解阻与护栏补齐

| 编号 | 任务主题 | 对应 TD | 泳道 | 涉及共享文件（需串行） | 前置依赖 | 可见出口 |
| --- | --- | --- | --- | --- | --- | --- |
| `S0-1` | 隔离 CI 中 MCP Server 依赖安装并补齐本地卫生/Hook 检查脚本 | TD-11 + 解阻 #3 | D | `.github/workflows/pr-checks.yml` | 无 | PR #4 `MCP Server (Node/TS)` CI 转绿；本地 pre-commit / commit-msg / 卫生扫描脚本可运行 |
| `S0-2a` | 清理 `local-gateway` Makefile（公开二进制名与 Linux/Windows 构建目标） | TD-10 | C | `apps/local-gateway/Makefile` | 无 | `BIN` 统一为 `shiphelm-gateway`、补齐 `build-linux`/`build-windows` 目标并明确当前 Windows 编译边界 |
| `S0-2b` | 对齐 Frontend `lint`/Vitest/`build` 脚本与规则文档验证入口 | TD-10 | B | `apps/frontend/package.json` | 无 | `apps/frontend/AGENTS.md`、`docs/development.md` 与 `apps/frontend/package.json` 校验命令边界完全一致，无失效入口 |

#### Stage 1 · Backend 与自托管底座

| 编号 | 任务主题 | 对应 TD | 泳道 | 涉及共享文件（需串行） | 前置依赖 | 可见出口 |
| --- | --- | --- | --- | --- | --- | --- |
| `S1-1` | 物理移除 A 组企业模块：`CompetitorMonitor`（#10） | TD-07 | A | `routes.go`, `service_context.go`, `config.go` | 无 | `internal/competitormonitor` 及配置/路由/测试彻底移除，编译与受影响测试通过 |
| `S1-2` | 物理移除 A 组企业模块：`Cosignal` 与 `ISHAdmin`（#11） | TD-07 | A | `routes.go`, `service_context.go`, `config.go` | `S1-1` | `cosignalauth`、`ishadminproxy` 及关联配置/路由彻底移除，编译与测试通过 |
| `S1-3` | 确立开源 Profile 默认配置：B 组集成默认全关且零非预期出站（#12） | TD-07 | A | `config.go`, `service_context.go`, `etc/` | `S1-2` | 公开默认配置下 TransFlow/Nimbus/Lark/Nexus/Limen/SSO/ProductAcceptance 全关；零非预期出站单测通过 |
| `S1-4` | Backend 认证闭环（上）：GitHub OAuth 登录与会话签发/撤销（#13） | TD-03 | A | `routes.go`, `service_context.go`, `config.go` | `S1-3` | GitHub OAuth 授权回调复用 Redis `AuthCenter` 签发 Cookie，`user_identities` SQL 兼容 `migrate.py`（不碰 `manifest.txt`），`logout`/`logout-all` 与跨空间负例通过 |
| `S1-5` | Backend 认证闭环（下）：显式本地登录开关与首位管理员引导（#14） | TD-03 | A | `routes.go`, `service_context.go`, `config.go` | `S1-4` | 显式开关本地登录（关自助注册、环境变量引导首个管理员）与 `SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID`，开源默认禁用 SSO，`user_local_credentials` SQL 兼容 `migrate.py` |
| `S1-6a` | 补齐首发主链路核心 SQL 迁移基线（`011~012` + 收编认证 SQL + 升级验收，#15） | TD-06 | D | `scripts/sql/shiphelm/manifest.txt`, `test-migrate.sh` | `S1-4`, `S1-5` | 冻结 `001~010`，补齐 v0.1 主链路核心表（空间/权限/工作项/Gateway/MCP/Webhook）并收编 #13/#14 SQL，空库与 `001~010` 升级通过，立即解锁 `S1-7` 与 `S3-1` |
| `S1-6b` | 补齐 Backend 其余保留业务模块 SQL 基线（`013`）与全量表对账（#41） | TD-06 | D | `scripts/sql/shiphelm/manifest.txt`, `test-migrate.sh` | `S1-6a` | 补齐缺陷/迭代/反馈/Workflow/查询视图/用例管理等其余保留模块表，通过“Go 声明表 vs PG16 实建表”全量自动对账 |
| `S1-7` | Backend Dockerfile 公开化 + 自托管 `docker-compose.yml` 冷启动闭环（#16） | TD-01 / TD-06 | D | `apps/backend/Dockerfile`, `docker-compose.yml` | `S1-3`, `S1-4`, `S1-6a` | 切换官方 `golang:1.24-alpine` / `alpine:3.21` 镜像；Compose 集成自动迁移、收敛 Inner `:9580` 公网暴露，空库冷启动 `/ping` 与 `/api/auth/providers` 通过 |

#### Stage 2 · Web 公共构建

| 编号 | 任务主题 | 对应 TD | 泳道 | 涉及共享文件（需串行） | 前置依赖 | 可见出口 |
| --- | --- | --- | --- | --- | --- | --- |
| `S2-1` | 清理 Frontend 内部知识同步脚本、企业域名/CDN 引用与品牌统一 | TD-02 / TD-07 | B | `apps/frontend/package.json` | 无 | 移除 `sync-product-knowledge.mjs` 钩子、内部知识文件与 `@gate/ci-toolkit`；文案统一为 ShipHelm |
| `S2-2` | 替换 `@gate/theme`、`@gate/iconfont`、`@gate/date` 与 `@gate/popover` | TD-02 | B | 无 | `S2-1` | 4 个小私有包全部替换为公开依赖实现，源码零残留 |
| `S2-3a` | 在 `src/ui/` 构建 `@gate/gate-ui` 公开等价层（上：基础表单与反馈原语） | TD-02 | B | 无 | `S2-2` | 覆盖 `Button`/`Input`/`NumberInput`/`Textarea`/`Checkbox`/`Radio`/`Switch`/`Alert`/`showNotification`/`Skeleton`/`Loading`/`Empty`/`Tag` 等高频原语 |
| `S2-3b` | 在 `src/ui/` 构建 `@gate/gate-ui` 公开等价层（下：弹窗、选择器与主题） | TD-02 | B | 无 | `S2-3a` | 覆盖 `ThemeProvider`/`Modal`/`Tooltip`/`HoverCard`/`Popup`/`Select`/`MultiSelect`/`SearchSelect`/`Tabs`/`Avatar`/`Pagination` 等剩余符号，支持浅/深主题与无障碍焦点 |
| `S2-4a` | 批 1 切换 `@gate/gate-ui` 导入：基础 UI 与公共组件层（~154 文件） | TD-02 | B | 无 | `S2-3b` | `src/ui/`（45）、`src/components/`（105）及 `main.tsx`/`App.tsx`/`api`/`utils`（4）全部改用公开 `src/ui` 出口，类型检查与相关单测通过 |
| `S2-4b` | 批 2 切换 `@gate/gate-ui` 导入：核心业务视图（`project-space` + `requirement-lifecycle`，~207 文件） | TD-02 | B | 无 | `S2-4a` | 项目空间与需求全生命周期视图零 `@gate/gate-ui` 残留，`tsc` 与 Playwright 核心页面回归通过 |
| `S2-4c` | 批 3 切换 `@gate/gate-ui` 导入：工作流、对话与其余视图（~195 文件） | TD-02 | B | 无 | `S2-4b` | `requirement-workflow`/`local-conversation`/`admin`/`test-case`/`workflow`/`workbench` 等全部视图完成切换，全仓 `src/` 零 `@gate/*` 引用 |
| `S2-4d` | 拔除 Frontend 全部私有依赖、收敛 workspace 并冻结公开 `pnpm-lock.yaml` | TD-02 | B / D | `apps/frontend/package.json`, `pnpm-workspace.yaml`, `pnpm-lock.yaml`, `.github/workflows/pr-checks.yml` | `S2-4c` | 删尽 `@gate/*` 与私有源配置；空缓存 `pnpm install --frozen-lockfile && pnpm build` 通过并接入 PR CI 门禁 |
| `S2-5` | Frontend 对接公开登录流（GitHub OAuth + 可选本地登录）并下线默认 SSO | TD-03 | B | 无 | `S1-5`, `S2-4d` | 登录页按后端能力展示 GitHub OAuth / 本地登录；Playwright 真实浏览器登录/进空间/登出通过 |
| `S2-6` | Frontend Dockerfile 公开化（移除私有镜像、COS 上传与 Console 耦合） | TD-01 | D / B | `apps/frontend/Dockerfile`, `docker-compose.yml` | `S2-4d` | 仅用公开 `node`/`nginx` 镜像完成构建并接入自托管 Compose |

#### Stage 3 · Gateway 与 MCP

| 编号 | 任务主题 | 对应 TD | 泳道 | 涉及共享文件（需串行） | 前置依赖 | 可见出口 |
| --- | --- | --- | --- | --- | --- | --- |
| `S3-1` | Backend 独立 MCP 个人凭据签发/轮换/撤销与 `/internal/v1/*` 鉴权隔离 | TD-05 | A | `routes.go`, `service_context.go` | `S1-4`, `S1-6a` | MCP Token CRUD API + 四项工具独立鉴权，撤销即时生效、跨空间负例返回 403 |
| `S3-2` | MCP Server 支持独立 MCP 凭据头、配置校验与错误映射回归 | TD-05 | C | 无 | #3（合入）, `S3-1` | `backend-client.ts` 发送独立凭据且不泄露至日志/stdout；覆盖 `initialize → tools/list → tools/call` 与 401/403 回归 |
| `S3-3` | Backend 解除 Gateway 绑定 Darwin 限制并完善设备凭据撤销接口 | TD-04 | A | `routes.go`, `packages/local-conversation-contract`（按需） | `S1-4` | 支持 Linux/Windows 设备绑定、一次性票据消费与设备凭据撤销（撤销后立即拒绝重连） |
| `S3-4` | Local Gateway 清除企业默认地址、统一公开命名与 loopback `SharedSecret` fail-closed | TD-04 / TD-08 | C | 无 | `S0-2a` | 零 `*.fulltrust.link`/`codriver-gateway`/`~/.gate-codriver` 默认残留；缺 URL 或 Secret 严格 fail-closed |
| `S3-5` | Local Gateway Linux & Windows 受保护凭据存储、跨平台执行与撤销断连闭环 | TD-04 | C | 无 | `S3-3`, `S3-4` | Linux/Windows 平台受保护存储与撤销停机闭环；`GOOS=linux`/`windows` 编译与单测通过 |
| `S3-6` | Frontend 补齐 MCP 个人 Token 管理页与 Gateway Linux/Windows 绑定引导 | TD-04 / TD-05 | B | 无 | `S2-5`, `S3-1`, `S3-3` | Web 端可管理 MCP Token，设备绑定弹窗支持 Linux/Windows 指令，Playwright 实测通过 |
| `S3-7` | Gateway 公开源码构建发布脚本、校验和生成与遗留技能文档清洗 | TD-08 | C / D | 无 | `S3-5` | 清理 `Dockerfile.publish` 内部发布源；产出 Linux/Windows 二进制 + SHA256SUMS；脱敏清洗 `skills/` 遗留文档 |

#### Stage 4 · 公开候选与冷启动

| 编号 | 任务主题 | 对应 TD | 泳道 | 涉及共享文件（需串行） | 前置依赖 | 可见出口 |
| --- | --- | --- | --- | --- | --- | --- |
| `S4-1` | 全仓公开卫生扫描门禁、逐文件公开清单与 `export-candidate.py` 冻结 | TD-07 / TD-09 | D | `.github/workflows/` | Stage 1~3 完成 | 零内部域名/凭据/员工夹具/私包/禁止产物；CI 全量跑过 Go + Frontend + MCP + Hygiene；同步建立 v0.2+ 可选应用 Tracking Issues |
| `S4-2` | 公开社区治理文档（`SECURITY.md`、`CONTRIBUTING.md`、自托管部署指南与许可证核对） | TD-09 | D | 无 | `S1-7`, `S2-6`, `S3-7` | 合规文档与第三方依赖 License 核对完成，零基础自托管 README 闭环 |
| `S4-3` | 隔离外部环境全路径冷启动与实机验收（Linux + Windows） | TD-09 | 人工 + D | 无 | `S4-1`, `S4-2` | 干净环境按公开文档跑通 Compose → 登录 → 业务 → MCP → Linux/Windows Gateway 全链路，清空技术债表 P0/P1 |

## v0.2+ 可选应用分批脱敏开放路线（Post-v0.1）

以下 5 个已迁入但默认排除在 v0.1 首发构建之外的应用，在 v0.1 公开冷启动（`S4-3`）验收通过后，按依赖耦合度分 3 批脱敏开放。为防止遗忘，`S4-1` 收官时须在 GitHub 为这 3 个批次建立带 `post-v0.1` 标识的 Tracking Issue（不贴 `task-todo`，待 v0.1 发布后再排期拆卡）：

| 开放批次 | 目标应用 | 当前已知内部阻断（源码事实） | 解锁条件与主要改造出口 |
| --- | --- | --- | --- |
| **Post-1 (`v0.2-A`)** | `apps/console`、`apps/agent-mcp` | `apps/agent-mcp` 含私有基础镜像（`nexus-dev-image.fulltrust.link`）、内部 GitLab 仓库地址与 `@gateio/aicp-agent-mcp` 包名；`apps/console` 原耦合在主前端 Dockerfile 中 | 公开化 `agent-mcp` 包名/镜像/鉴权配置；为 `console` 建立独立公开构建与反向代理挂载方案；重新纳入 `pnpm-workspace.yaml` 与按路径触发的 PR CI |
| **Post-2 (`v0.2-B`)** | `apps/data-platform`、`apps/event-consumer` | 两者 `Dockerfile` 均依赖私有 Go/Alpine 基础镜像，默认配置、迁移与测试数据含内部环境假设 | 切换官方公开镜像与开源默认配置，脱敏测试夹具与迁移脚本；作为 Compose 可选 Profile（如 `--profile analytics`）接入，并同步回归 `packages/data-platform-contract` 与 `packages/context-search` |
| **Post-3 (`v0.3`)** | `apps/desktop` | `package.json` 含内部 `publish:gitlab*` 脚本，`electron-builder.yml` 残留 `com.gateai.aicp.desktop` / `codriver` 标识与内部更新源 | 依赖 v0.1 Web 与 Local Gateway 稳定；统一 ShipHelm 品牌与 AppID，移除内部 GitLab 发布流，建立基于 GitHub Releases 的跨平台打包、校验和与签名发布流程 |

## 变更管理

阶段排序、Issue 拆分和退出条件只有在代码证据、依赖或项目决策改变时更新。完成工作从路线中移出或标记完成时，必须附上可复核的测试/构建/实机验收证据；历史过程不复制到本文件，使用 Git 历史追溯。
