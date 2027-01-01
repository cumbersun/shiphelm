# ShipHelm 任务分类矩阵与 WBS 方案评论模板

本文件为 [SKILL.md](../SKILL.md) 的配套参考，定义 4 种标准任务类型、文档更新职责及对应的 GitHub Issue `PLAN_SPEC` 评论模板。Worker 与 Verifier 均以关联 GitHub Issue 中**最新一条 `PLAN_SPEC_VERSION`** 评论作为生效授权与审验基准。

> **基线/CI 前提预检与头部硬约束（所有模板必填）**：
> 1. 顶部 6 行机器可读头（`PLAN_SPEC_VERSION` / `TASK_TYPE` / `LANE` / `DEPENDS_ON` / `DEPENDENCY_GATE` / `SHARED_LOCKS`）必须置于首个 `#` 标题之前、不得放在代码块或引用块内；发布修订版 `PLAN_SPEC_VERSION: N`（`N > 1`）时必须**完整重申全部 6 行**，不得省略或写“同 v1”。`SHARED_LOCKS` 多模块重名文件（如 `apps/backend/go.mod`、`packages/local-conversation-contract`、根 `Makefile`）统一写仓库根相对路径，并与 `## 2` 保持一致。
> 2. 各模板 `## 1` 均须保留 `基线/CI 前提预检` 字段。对照最新 `main` 记录拟验收命令的最小基线结果、预存失败及 CI 门禁适配结论；无阻塞写明验证命令与通过结果，存在阻塞则列出具体失败/CI 缺陷与建议的前置修复卡，**不得将 `DEPENDS_ON` 写成 `NONE`**（前置修复卡建好后将其 `#<编号>` 写入 `DEPENDS_ON`）。执行细则见 [SKILL.md](../SKILL.md) 第 2 步。
> 3. 验收涉及候选导出、全量扫描或安全/卫生门禁时，在同一字段补充三项：**验收对象**（提交、候选清单、导出流程、扫描范围及规则）；**当前证据**（同路径、同范围、同模式的预检命令和结果，或未验证原因及局部证据的覆盖范围）；**问题归属**（按路径和类别登记命中，注明本卡交付项或范围外前置卡编号）。完整路径未验证或失败时不得据此宣称无预存失败或无需前置修复。已知范围外阻塞未拆卡时不得派单。
> 4. 各模板保留独立的 `## 4. 验收要点`，列出实际可验证的结果。Dispatcher 不识别「WBS 与验收」这样的简称。发布后及贴 `task-todo` 前按 Skill 第 5 步使用实际门禁逐单检查。

---

## 1. 任务类型判定与文档更新矩阵

| `TASK_TYPE` | 判定标准 | 是否编写技术方案文档 | 需同步更新的 `docs/` 真源 | 方案评论模板级别 |
| --- | --- | --- | --- | --- |
| `bugfix` | 恢复既有预期行为；不改公开 API、数据模型、凭据或全局拓扑 | 否（PR/评论简述根因与回归即可） | 默认不改（仅当原文档事实有误时顺手纠偏） | 极简版 |
| `chore` | 构建、CI、脚本、依赖/命名清理、规则或纯文档调整，无新业务能力 | 否 | 仅更新受影响的操作/规则文档（如 `docs/development.md`、模块 `AGENTS.md`） | 极简版 |
| `feature` | 新增或重构业务能力，但在既有架构与跨端契约内闭环 | 否（轻量设计直接沉淀在本方案评论与 PR 正文） | 按需更新：若改变页面/模块入口或关闭 `TD-xx`，同步更新对应模块 `entry.md`、`AGENTS.md` 或 `docs/technical-debt.md` | 标准版 |
| `architecture` | 命中任一项即归此类：① 跨端契约或 `packages/*`；② 认证/授权/6 类凭据/安全边界；③ DB 迁移策略；④ 全局运行拓扑/自托管部署架构 | **是**（按 [doc-rule.md](../../../../.codex/rules/doc-rule.md) 活文档原则，在 `docs/architecture/` 或 `docs/security.md` 新增/更新长期有效专题文档） | **强制同步更新**：`docs/architecture/overview.md`（及对应专题）、`docs/security.md`、`docs/technical-debt.md`、`docs/README.md` 索引及模块 `AGENTS.md` | 完整版 |

> **升级规则**：若排查根因发现 `bugfix` 实际必须改动跨端契约、认证/凭据或 DB 迁移策略，升级为 `architecture`。

---

## 2. 极简版模板（适用于 `bugfix` / `chore`）

```markdown
PLAN_SPEC_VERSION: 1
TASK_TYPE: bugfix
LANE: 泳道 A · Backend (apps/backend)
DEPENDS_ON: NONE
DEPENDENCY_GATE: merged
SHARED_LOCKS: NONE

## 1. 现象、根因与影响定位
- **核实结论**：<对照当前 main 源码核实后的现象与根因，附关键文件路径>
- **影响模块**：<仅列出真实受影响模块>
- **基线/CI 前提预检**：<最新 main 上受影响构建/单测的最小基线结果；整包删除/移动或改 CI 路径时注明 pr-checks/脚本对删除路径与无关包的推导检查；无阻塞写命令与 PASS，有阻塞列预存失败/CI 缺陷与前置修复卡>

## 2. 生效授权范围（Worker & Verifier 基准）
- **允许修改文件/目录**：
  - `<path1>`
  - `<path2>`
- **涉及高竞争共享文件**：无（或明确列出）
- **严禁触碰**：<无关模块与禁止改动边界>

## 3. WBS 初步实施方案
- **技术文档**：无需编写技术文档（如涉及操作文档纠偏请写明具体文件）
- **编码修复 / 调整**：
  1. <改动点 1（含入口文件）>
  2. <改动点 2>
- **验证与回归**：
  - 基线复检：开工前重跑本方案记录的基线命令，确认无新增预存失败变化
  - 必跑命令：`<符合模块 AGENTS.md 与资源纪律的命令，能区分新增失败与基线预存失败>`
  - 回归覆盖：<复现用例 + 正常路径 + 边界/安全负例>

## 4. 验收要点
1. 【正常路径】<操作/命令> -> <预期结果>
2. 【回归/边界】<操作/命令> -> <预期结果>

> **Worker 执行约定**：接单后先对照最新 `main` review 本方案并细化实现。局部细节微调可在交接评论说明；若发现本方案不合理、前提失效或需扩展授权范围，请先在本 Issue 发表 `PLAN_REVIEW_FEEDBACK` 评论并切为 `blocked` / `task-blocked` 等待确认，严禁私自越界改动。
```

---

## 3. 标准版模板（适用于 `feature`）

```markdown
PLAN_SPEC_VERSION: 1
TASK_TYPE: feature
LANE: 泳道 B · Frontend (apps/frontend)
DEPENDS_ON: NONE
DEPENDENCY_GATE: merged
SHARED_LOCKS: NONE

## 1. 需求澄清与影响面分析
- **背景与目标**：<现象、目标及非目标 Non-Goals>
- **代码定位**：<已有能力、复用入口、调用链>
- **跨端契约核对**：<是否涉及 Web↔Backend / Gateway↔Backend / MCP↔Backend；引用已有契约>
- **基线/CI 前提预检**：<最新 main 上拟验收构建/单测的最小基线结果；整包删除/移动/重命名或批量路径变更时注明 pr-checks/相关脚本的 diff 目标推导检查；无阻塞写命令与 PASS，有阻塞列预存失败/CI 缺陷与前置修复卡>

## 2. 生效授权范围（Worker & Verifier 基准）
- **允许修改文件/目录**：
  - `<业务代码目录/文件>`
  - `<按需同步的文档，如 apps/.../entry.md、docs/technical-debt.md；无则省略>`
- **涉及高竞争共享文件**：无（或明确列出，供 Dispatcher 串行调度）
- **严禁触碰**：<明确越界红线>

## 3. WBS 初步实施方案
### 3.1 技术文档更新（按需）
- <明确无需新增独立设计文档；若需同步 `entry.md` / `AGENTS.md` / `technical-debt.md`，列清目标文件与变更要点>

### 3.2 编码实现
1. **WBS-1 `<子任务名>`**：<目标、入口文件、关键边界/状态处理>
2. **WBS-2 `<子任务名>`**：<目标、入口文件、错误处理与兼容策略>

### 3.3 自检与验收验证
- 基线复检：开工前先重跑本方案记录的基线命令，确认预存失败无变化
- 必跑命令：`<受影响单测/构建命令；区分新增失败与基线预存失败；前端 UI 变更注明 Playwright 真实浏览器验证，禁止新增 JSDOM 渲染单测>`
- 重点边界用例：<正常流、空态/错误态、权限/跨空间负例>

## 4. 验收要点
1. 【正常路径】<操作/路径> -> <预期可见结果>
2. 【异常/安全负例】<操作/路径> -> <预期拒绝或错误提示>

> **Worker 执行约定**：接单后先对照最新 `main` review 本方案并细化实现。局部细节微调可在交接评论说明；若发现本方案不合理、前提失效或需扩展授权范围，请先在本 Issue 发表 `PLAN_REVIEW_FEEDBACK` 评论并切为 `blocked` / `task-blocked` 等待确认，严禁私自越界改动。
```

---

## 4. 完整版模板（适用于 `architecture`）

```markdown
PLAN_SPEC_VERSION: 1
TASK_TYPE: architecture
LANE: 泳道 A · Backend (apps/backend)
DEPENDS_ON: NONE
DEPENDENCY_GATE: merged
SHARED_LOCKS: apps/backend/internal/handler/routes.go, apps/backend/internal/svc/service_context.go

## 1. 需求澄清、现状与架构影响分析
- **背景与痛点**：<当前源码/配置/部署现状与必须改造的原因>
- **核心设计边界与关键决策**：
  - 接口/协议契约：<路由、请求/响应或消息格式>
  - 数据模型/迁移策略：<新增表/索引、幂等与升级兼容性>
  - 安全与信任边界：<鉴权派生、6 类凭据隔离、跨空间隔离、零非预期出站、失败语义 fail-closed>
- **影响模块与上下游消费端**：<明确列举并说明本卡只改哪一端、下游卡编号是什么>
- **基线/CI 前提预检**：<最新 main 上受影响构建/单测/迁移校验的最小基线结果；整包删除/移动或 CI 路径变更时注明 workflow/脚本推导检查；无阻塞写命令与 PASS，有阻塞列预存失败/CI 缺陷与前置修复卡>

## 2. 生效授权范围（Worker & Verifier 基准）
- **允许修改文件/目录**：
  - `<代码目录/文件>`
  - `<必须同步更新的长期真源文档，如 docs/architecture/overview.md、docs/architecture/<topic>.md、docs/security.md、docs/technical-debt.md、docs/README.md、模块 AGENTS.md>`
- **涉及高竞争共享文件**：<明确列出，如 routes.go、service_context.go、manifest.txt 等>
- **严禁触碰**：<明确越界红线与未授权目录>

## 3. WBS 初步实施方案
### 3.1 技术文档编写与真源同步（必做）
1. 新增/更新 `<docs/architecture/<topic>.md>`（记录长期有效的架构设计、契约与信任边界，不堆砌一次性施工过程）；
2. 同步更新 `<docs/architecture/overview.md / docs/security.md / docs/technical-debt.md / docs/README.md>` 中受影响的事实表述。

### 3.2 编码实现
1. **WBS-1 `<基础契约/存储/配置>`**：<入口文件与不变量>
2. **WBS-2 `<核心逻辑与路由装配>`**：<入口文件与鉴权/错误处理>
3. **WBS-3 `<默认安全配置与向后兼容>`**：<开源 Profile 默认行为与禁令校验>

### 3.3 验证与回归
- 基线复检：开工前先重跑本方案记录的基线命令，确认预存失败无变化
- 必跑命令：`<如 GOMAXPROCS=2 go test -p 1 -count=1 ./internal/<pkg> 等；区分新增失败与基线预存失败>`
- 安全与负例回归：<未认证 401、跨空间 403、凭据撤销失效、零非预期出站、配置非法 fail-closed>
- 文档校验：<相对链接、Mermaid 语法与公开卫生扫描>

## 4. 验收要点
1. 【架构/主路径】<操作/命令> -> <预期结果>
2. 【安全/隔离负例】<操作/命令> -> <预期拒绝结果>
3. 【文档同步】确认上述 `docs/` 真源已与新实现保持一致且链接有效

> **Worker 执行约定**：接单后先对照最新 `main` review 本方案并细化实现。局部细节微调可在交接评论说明；若发现本方案不合理、前提失效或需扩展授权范围，请先在本 Issue 发表 `PLAN_REVIEW_FEEDBACK` 评论并切为 `blocked` / `task-blocked` 等待确认，严禁私自越界改动。
```
