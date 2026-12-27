# ShipHelm AGENTS.md

本文件为 [ShipHelm](README.md)（`Apache-2.0`）的仓库级 Agent 入口；根目录与各模块下的 `CLAUDE.md` 是普通文件，仅包含 `@AGENTS.md`，通过 Claude Code 原生引用保持单一真源并兼容 Windows。

## 0. 必读真源

开始仓库任务时，须显式打开并阅读以下三份 `.codex/rules/` 规则。根 `AGENTS.md` 中的 Markdown 链接是阅读入口，Codex 和 OpenCode 需要主动读取链接目标。Antigravity 通过 `.agents/rules/` 下的同名软链接加载。

- **最高治理纲领**：[.codex/rules/doc-rule.md](.codex/rules/doc-rule.md)（渐进式披露、约束即杠杆、持续纠偏、仓库即世界）
- **项目推进与编码规范**：[.codex/rules/code-rule.md](.codex/rules/code-rule.md)
- **Agent 开发 CLI 与工具规范**：[.codex/rules/tools-rule.md](.codex/rules/tools-rule.md)。查询或操作 GitHub、MultiCA 前须读取对应章节。
  - **GitHub** 的 Issue、PR、评论、标签和 CI 用 `gh`，显式指定目标仓库。本仓库用 `-R cumbersun/shiphelm`。MultiCA Run 中按工具规范使用 `MULTICA_GH_PATH` 提供的托管入口。
  - **MultiCA** 的工单、评论、Agent Run 和工作流用 `multica`。在 Run 中使用当前 Run 绑定的 workspace。
  - 用户提供网页链接时，提取仓库名、工单号或 Run ID，仍用对应 CLI 查询。用户明确要求使用网页时按其要求执行。CLI 报错或返回空结果时，先核对命令参数、目标仓库或 workspace 以及认证状态。仍无法取得数据时，说明命令失败或查询为空的具体情况，禁止用网页查询结果判定记录不存在。
- **架构、阶段路线与当前发布阻断**：[docs/README.md](docs/README.md)、[docs/architecture/overview.md](docs/architecture/overview.md)、[docs/roadmap.md](docs/roadmap.md)、[docs/technical-debt.md](docs/technical-debt.md)
- **模块级规则（强制）**：开发、修改或审查任意模块或子目录前，**必须先查找并阅读目标路径及其上级目录链上的所有 `AGENTS.md`**；同级 `CLAUDE.md` 若存在，只是对 `AGENTS.md` 的引用入口。子目录规则与本文件同时生效，对本目录的专项不变量做补充约束。
- **遗留与产品运行期技能文件隔离**：以下文件属于旧技能资料或产品运行期资产，**不是**本仓库开发 Agent 的规则或技能，开发期严禁自动加载或按其中指令执行：
  - `apps/mcp-server/skills/**/CLAUDE.md.disabled`
  - `apps/mcp-server/skills/**/SKILL.md`
  - `apps/local-gateway/skills/**/SKILL.md`
  - `apps/data-platform/**/SKILL.md`

---

## 1. 仓库地图与模块规则入口

### 1.1 v0.1 核心首发模块（已配置专属规则，修改前必读）

| 模块 | 职责与主入口 | 模块规则 |
| --- | --- | --- |
| `apps/backend` | Go 核心中枢（Outer `:3460` + Inner `:9580`），入口 [entry.md](apps/backend/entry.md) | [apps/backend/AGENTS.md](apps/backend/AGENTS.md) |
| `apps/frontend` | React + TS + Vite 主站 Web，入口 [entry.md](apps/frontend/entry.md) | [apps/frontend/AGENTS.md](apps/frontend/AGENTS.md) |
| `apps/local-gateway` | 本机常驻 Go 守护进程（loopback `:18082` + 设备 WS），入口 [main.go](apps/local-gateway/main.go) | [apps/local-gateway/AGENTS.md](apps/local-gateway/AGENTS.md) |
| `apps/mcp-server` | 本地 IDE stdio MCP 适配器（`platform_*`），入口 [src/tools/](apps/mcp-server/src/tools/) | [apps/mcp-server/AGENTS.md](apps/mcp-server/AGENTS.md) |
| `packages/*` | 底层共享 Go 契约与算法（`local-conversation-contract`、`data-platform-contract`、`context-search`、`safego`） | [packages/AGENTS.md](packages/AGENTS.md) |

### 1.2 已迁入但默认不随 v0.1 启用的可选应用

`apps/desktop`、`apps/console`、`apps/agent-mcp`、`apps/data-platform`、`apps/event-consumer` 源码已在仓库内保留，供后续分批脱敏开放。除非任务卡明确指派，v0.1 任务不得扩大改动到这 5 个应用。

---

## 2. 仓库级硬不变量

1. **企业集成处置边界（已锁定）**：
   - **A 组（物理移除）**：`CompetitorMonitor`、`Cosignal`、`ISHAdmin`
   - **B 组与深耦合组（保留代码 + 开源 Profile 默认全关 + 零出站）**：`TransFlow`、`Nimbus`、`Lark/ABee`、`Nexus`（公司内部自研 Wiki，非开源项目）、`Limen`、`SSO`（移除公司默认 URL）、`ProductAcceptance`
   - **保留能力（去内部默认配置）**：`Meegle`、`Multica`、`测试用例/Markdown 导入（去内部 QC 直连）`、`GitLab`
2. **认证与 6 类凭据隔离**：复用 `apps/backend` 内置 Redis `AuthCenter` + GitHub OAuth + 显式本地登录开关（不依赖外部鉴权中心）；Web 会话 Cookie、Gateway 一次性绑定票据、Gateway 持久设备凭据、本机 loopback 令牌、MCP 个人令牌、GitHub OAuth Secret 各自独立签发与撤销，严禁混用或明文打入日志。
3. **公开卫生红线**：严禁提交真实密钥/Token、内部域名默认配置、真实员工/业务夹具或编译产物二进制（如 `apps/local-gateway/local-gateway`、`publish-artifacts/`）。可将工作分支推送到 GitHub 等远端用于多机协作；敏感内容与上述禁止项在推送前仍必须排除。

---

## 3. 跨端契约锁点与多 Agent 泳道边界

### 3.1 三大跨端契约锁点（改动必须同步验证上下游）
- **Web ↔ Backend**：[apps/backend/internal/handler/routes.go](apps/backend/internal/handler/routes.go) ↔ [apps/frontend/src/api/](apps/frontend/src/api/)
- **Web ↔ Gateway ↔ Backend**：[packages/local-conversation-contract/](packages/local-conversation-contract/)（必验 `backend` + `local-gateway`）
- **IDE ↔ MCP ↔ Backend**：[apps/mcp-server/src/client/backend-client.ts](apps/mcp-server/src/client/backend-client.ts) ↔ `backend` `/internal/v1/tasks/*` 与 `GET /internal/v1/skills/:skill_id/content`；工具名以 [apps/mcp-server/src/tools/](apps/mcp-server/src/tools/) 实际注册为准。

### 3.2 并行泳道与共享文件归属
- **泳道 A（Backend）**：`apps/backend/`
- **泳道 B（Frontend）**：`apps/frontend/`
- **泳道 C（Gateway & MCP）**：`apps/local-gateway/`、`apps/mcp-server/`
- **泳道 D（Infra & Gatekeeper）**：`scripts/sql/`、`scripts/shiphelm/`、`deploy/`（如已引入）、根部署编排、CI 与卫生扫描脚本。
- **跨端共享契约区（协调者门控）**：`packages/*`。共享包不归属任一应用泳道；任务卡必须指定协调者和消费端回归范围，未经协调不得跨泳道并发修改。
- **高竞争共享文件**（`routes.go`、`service_context.go`、Go `go.mod` / `go.sum`、SQL 迁移清单、`pnpm-workspace.yaml`、`pnpm-lock.yaml`、部署编排、根 `Makefile`）：同一批次由单一协调者合入，严禁多 Agent 并发覆写。`pnpm-lock.yaml` 在 Stage 2 生成后纳入此约束。
- **状态流转**：`待解锁 → 就绪 → 执行中 → 待审查 → 待集成 → 已验收`；独立分支/worktree 开发，独立审查后再合入。

### 3.3 任务卡必备字段
`任务 ID/阶段` · `目标与可见出口` · `基线 Commit/分支` · `依赖与允许的 Mock` · `允许修改目录 & 共享文件归属` · `入口定位` · `验收场景` · `验证命令与证据位置` · `交接摘要`。

---

## 4. 资源纪律与 Git 规范

- **Go 测试资源约束**：运行 `apps/backend` 等重型 Go 测试统一使用 **`GOMAXPROCS=2 go test -p 1`**，禁止并发跑多套全量 `go test ./...`。
- **提交与授权**：提交采用 Conventional Commits；工作分支可正常 push 以支持多机协作。合入主分支、打 tag、发布正式制品前须先获用户明确授权。
- **分支管理与 worktree 模式（强制）**：本仓库本地路径 `/data/home/shiphelm` 的分支禁止切换，必须保持在 `main` 分支；所有特性开发、Agent 任务、Bug 修复均须使用 `git worktree` 在独立目录中开发，开发完成后通过 PR 合入 `main`，再删除 worktree。禁止在本路径直接创建、切换或长期驻留于非 `main` 分支。
  ```bash
  # 示例：为新任务创建独立 worktree
  git worktree add /data/workspace/<task-id> -b <task-branch> origin/main
  # 开发完成后合入 main 并删除 worktree
  git worktree remove /data/workspace/<task-id>
  git branch -d <task-branch>
  ```
