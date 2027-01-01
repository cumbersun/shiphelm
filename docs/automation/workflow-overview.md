# 自动化工作流总览（Issue → 澄清 → MultiCA 开发 → PR 合并）

本文从仓库视角汇总 ShipHelm 的端到端自动化链路：**GitHub Issue 创建 → 需求澄清 → MultiCA 自动派单与开发 → 独立审验 → 自动合并 → 人类 dev 验收**，并覆盖各阶段异常场景与常驻自动化组件。

本文是导航与流程总览；角色指令、门禁细节与部署步骤以以下文档和脚本为真源：

- 角色职责、状态映射与异常规则：[MultiCA 自动化工作流](https://github.com/cumbersun/shiphelm/blob/main/docs/automation/multica-workflow.md)
- Webhook、Cloudflare Worker、保活与排障：[GitHub + Cloudflare + Instabox 接入指南](https://github.com/cumbersun/shiphelm/blob/main/docs/automation/github-cloudflare-instabox-setup.md)
- 架构演进优化循环：[架构演进优化循环](https://github.com/cumbersun/shiphelm/blob/main/docs/automation/architecture-evolution.md)
- 通知方案：[Lark 自动化通知方案](https://github.com/cumbersun/shiphelm/blob/main/docs/automation/lark-notifications.md)
- 仓库硬不变量与泳道边界：[AGENTS.md](https://github.com/cumbersun/shiphelm/blob/main/AGENTS.md)
- 确定性调度与门禁脚本：[scripts/shiphelm/](https://github.com/cumbersun/shiphelm/tree/main/scripts/shiphelm)

---

## 1. 总体拓扑

```mermaid
flowchart LR
  subgraph 人工与本地
    U["维护者 / 开发者"] -->|按模板创建 Issue| GH["GitHub Issue"]
    U -->|shiphelm-plan-issue 澄清并评论 PLAN_SPEC| GH
    U -->|确认后手动贴 task-todo| GH
    U -->|dev 批量验收 shiphelm-uat| GH
  end

  subgraph 触发与保活
    GH -->|labeled=task-todo Webhook| CF["Cloudflare Worker\nHMAC 验签 / 唤醒 Instabox\n保活 + 积压巡检"]
    CF -->|转发 Webhook| MC["MultiCA Autopilot\nShipHelm GitHub Dispatcher"]
    CF -->|续租 / 唤醒| IB["Instabox Free\nmultica-daemon（systemd 自启）"]
  end

  subgraph MultiCA 自动开发
    MC -->|dispatch.py apply| DP["MultiCA 工单 todo → in_progress\nGitHub task-todo → task-agent-doing"]
    DP -->|Workflow in_progress| WK["ShipHelm Worker\nAntigravity，并发 ≤ 2"]
    WK -->|推分支 + 建 PR（Refs #N）| PR["GitHub PR\n+ Actions PR Checks"]
    WK -->|交接评论 → in_review| WF["Workflow in_review"]
    WF --> VF["ShipHelm Verifier\nCodex，并发 ≤ 1"]
    VF -->|PASS：task-reviewing / in_review| AM["AutoMerge 定时器\n0-Token，每 5 分钟"]
    VF -->|REJECT ≤ 3 次| WK
    VF -->|BLOCKED 或 > 3 次| BLK["blocked + task-blocked\n人工介入"]
  end

  subgraph 合并与验收
    AM -->|全部门禁通过 gh pr merge| MAIN["main"]
    AM -->|dispatch.py apply 解锁下游依赖| DP
    AM -->|DIRTY / 合并失败| WK
    MAIN -->|发布 dev + shiphelm-uat guide| U
    U -->|close-merged：wbs-done + 关单| DONE["完成"]
    U -->|reject：退回 Worker| WK
  end
```

设计要点：

- **调度与门禁由 0-Token 脚本执行**：`dispatch.py`、`automerge.py`、`multica-quota-recover.py`、`pr_link.py`、`uat.py`，不依赖 LLM 主观判断。
- **LLM Agent 只承担开发与审验**：Worker（Antigravity）负责实现与交接，Verifier（Codex）负责独立审验；Agent 不直接合并 PR、不关闭 Issue、不修改线上配置。
- **双系统状态各司其职**：GitHub 标签表示执行阶段，MultiCA 状态驱动 Workflow 交接；**PR 合并不等于人类 dev 验收通过**。

---

## 2. 状态映射

| 流水线阶段 | GitHub 标签 | MultiCA status | Workflow / 触发 |
| --- | --- | --- | --- |
| 待澄清 / 就绪 | 无 或 `task-todo` | 未建单 / `todo`（保留 `task-todo` 等待依赖或元数据补齐） | Webhook `labeled=task-todo` |
| Worker 开发实现 | `task-agent-doing` | `in_progress` | Workflow 自动触发 Worker |
| Verifier 审验中 | `task-agent-doing` | `in_review` | Workflow 自动触发 Verifier |
| 审验通过，待自动合并 | `task-reviewing` | `in_review`（已有 PASS、无活跃 Run） | AutoMerge 定时器 |
| PR 已合并，待人类 dev 验收 | `task-reviewing` | `done`（PR 合并默认自动归档，仅代码侧收口） | 人工发布 dev 并验收 |
| 阻塞 / 超 3 次打回 / 安全阻断 | `task-blocked` | `blocked` | 人工介入决策 |
| 不可恢复技术失败 | `task-failed` | `blocked` | 人工决策重试或关闭 |
| 人类 dev 验收通过 | `wbs-done` 且 Issue 关闭 | `done` | `shiphelm-uat close-merged` |

互斥执行阶段标签：`task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked`、`task-failed`；里程碑标签 `wbs-done` 独立存在。

---

## 3. 阶段一：Issue 创建

1. 使用 `.github/ISSUE_TEMPLATE/agent-task.yml`（`Agent Task (MultiCA)`）创建任务卡，填写：
   - 任务 ID / 阶段、所属泳道或模块；
   - 背景现象、目标与可见出口；
   - 基线 Commit / 分支；
   - 允许修改目录与共享文件归属（含 `SHARED_LOCKS`）；
   - 入口定位、`DEPENDS_ON` / `DEPENDENCY_GATE` / 允许的 Mock；
   - 给初学者可直接照做的人类验收步骤；
   - 验证命令与证据位置。
2. **模板默认不添加 `task-todo`**，避免草稿或未澄清的任务被立即派单；`config.yml` 保留空白 Issue 入口。
3. 此时 GitHub 无流程标签，MultiCA 尚未建单。

---

## 4. 阶段二：Issue 澄清与 `PLAN_SPEC`

由仓库级只读 Skill `.agents/skills/shiphelm-plan-issue/SKILL.md` 执行，**严格只读代码库**，不留下未提交文件，不擅自贴 `task-todo`。

1. 读取 Issue 正文与历史评论。
2. 只读定位源码入口、调用链、测试与文档；对照 `AGENTS.md` 核对泳道、三大跨端契约、高竞争共享文件与公开红线。
3. 以最新 `origin/main` 为基线执行**最小必要预检**（受影响包测试、构建、卫生/导出/CI 路径推导检查），记录预存失败；范围外阻塞须拆前置卡并写入 `DEPENDS_ON`。
4. 判定任务类型：`bugfix` / `chore` / `feature` / `architecture`，决定是否必须同步技术文档。
5. 存在高影响歧义时，用“说明 + 影响 + 场景 + 建议选项”向用户提出 1~3 个澄清问题；跨泳道或超过单次 Worker Run（45 分钟）的任务建议拆卡。
6. 发布 `PLAN_SPEC_VERSION: <N>` 评论，首部为 6 行机器可读头（位于首个 `#` 标题前，不得包在代码块或引用块内）：

```text
PLAN_SPEC_VERSION: 1
TASK_TYPE: bugfix | chore | feature | architecture
LANE: <所属泳道>
DEPENDS_ON: NONE 或 #<N1>, #<N2>
DEPENDENCY_GATE: merged | accepted
SHARED_LOCKS: NONE 或 <仓库根相对路径列表>
```

评论正文包含：问题/需求影响面、基线/CI 预检结论、**生效授权范围**（允许修改 / 严禁触碰）、WBS 分解、验证命令与验收要点。修订时递增版本号并完整重申全部 6 行头。

7. 人类确认方案完备后**手动添加 `task-todo`**；可用 `python3 scripts/shiphelm/dispatch.py plan --json` 只读确认未被 Fail-Closed 拦截。

---

## 5. 阶段三：触发与 Dispatcher 派单

### 5.1 触发链路

- GitHub `issues.labeled` 且 `label.name == "task-todo"` → Cloudflare Worker `/webhook/github`：
  - 校验 `X-Hub-Signature-256`，失败返回 `401`；
  - 仅放行 `issues + labeled + task-todo`，其余返回 `200 ignored`；
  - 异步续租/唤醒 Instabox（关闭本轮 cycle，避免刚派单被轮转挂起）；
  - 透传 Webhook 给 MultiCA。
- Cloudflare Cron 定时保活与 8 小时前主动轮转，并每 15 分钟检查是否有积压 `task-todo`，有槽位时补推 Webhook；机器刚恢复时同样补推。
- MultiCA `ShipHelm GitHub Dispatcher`（`run_only` + Webhook 触发器）执行 `scripts/shiphelm/dispatch.py`。

### 5.2 `dispatch.py` 判定顺序

1. **异常 Run 巡检（最先执行）**：
   - 对 `in_progress` / `in_review`、`multica issue runs --active` 为空、非 `PASS` 待人工验收、且最新 Run 异常终止的孤儿 Issue 进行恢复；
   - 排除 5h 额度 / 429 失败（交给 `multica-quota-recover.py`）；
   - 同阶段最多自动 `rerun-task` 1 次并记录 `DISPATCHER_RECOVERY_ATTEMPT: 1/1`；仍失败则 `blocked` + GitHub `task-failed` 或 `task-blocked`；
   - 同时幂等补写“已 PASS 但标签未同步 `task-reviewing`”的标签，以及恢复“已建 `todo` 但半步失败”的派单状态。
2. **入站去重与限流**：
   - 以 `multica agent tasks` 返回的真实活跃 Run 数为准：Worker ≤ 2、Verifier ≤ 1，daemon 总并发 `max_concurrent_tasks = 3`；
   - 有活跃 Run 或已 PASS 的 Issue 不重复触发；
   - 高竞争共享文件锁（`SHARED_LOCKS`）冲突的候选延后。
3. **Fail-Closed 元数据解析**：取最新 `PLAN_SPEC_VERSION` 评论（无则正文）解析 6 行头；缺失或非法 → `hold_missing_header`，保留 `task-todo`，不猜“无依赖”；依赖成环 → `cycle_detected`。
4. **前置依赖判定**：
   - `DEPENDENCY_GATE: merged`（默认）：前置关联 PR 已 `MERGED` 进 `main`，或前置 Issue 已关闭/含 `wbs-done`；
   - `DEPENDENCY_GATE: accepted`：必须等待前置 Issue 经人类 dev 验收通过（`wbs-done` 或关闭）；
   - 未满足 → `waiting_deps`。
5. **三步原子幂等落库**（`shiphelm-dispatch.lock` 排他锁）：
   1. MultiCA 创建 `todo` 工单（`--no-start`）或复用既有 `todo`；
   2. 互斥切换 GitHub `task-todo → task-agent-doing`（失败即中止，不触发 Run）；
   3. MultiCA 置 `in_progress` 触发 `ShipHelm Worker`。
   - 若已存在 `blocked` / `done` 关联工单，拒绝重复建单。
6. **纯依赖 `task-blocked` 自动恢复（Fail-Closed）**：
   - 仅当打开的 `task-blocked` Issue 具备可信作者（`OWNER`/`MEMBER`/`COLLABORATOR`）写入的 `DEPENDENCY_BLOCK_RECORD: v1`（由 `dispatch.py block-deps <N>` 写入），且 `BLOCK_REASON: unsatisfied_dependencies_only`、`BLOCK_EVENT_ID` 精确匹配当前最新 `labeled(task-blocked)` 事件 ID、`PLAN_SPEC_VERSION` / `DEPENDS_ON` / `DEPENDENCY_GATE` 与现行已批准方案完全一致、关联 MultiCA 无活跃 Run 且若为 `blocked` 同样具备匹配的 `DEPENDENCY_BLOCK_RECORD`、且 GitHub 与 MultiCA 均无人工/安全/审验/恢复失败等其他阻塞信号、且所有依赖均满足 `evaluate_dependency`（`merged` / `accepted`）门槛时，才允许恢复；
   - `plan` 只读输出 `unblock_actions` 与保持阻塞的 `blocked_candidates`（含证据与拒绝原因）；
   - `apply` 写入前重读最新实时状态与依赖门槛，确认无漂移、无活跃 Run 后，按 **MultiCA `blocked → todo --no-start`（回读确认 + 审计评论）→ GitHub `task-blocked → task-todo`（回读确认 + `DEPENDENCY_UNBLOCK_RECORD` 评论）** 幂等恢复到正常待派单队列，不直接启动 Worker，也不对无记录的历史 `task-blocked` 旧卡做无条件批量迁移。

---

## 6. 阶段四：Worker 自动开发

角色：`ShipHelm Worker`（Antigravity Runtime，单 Agent 并发 ≤ 2），由 Workflow `in_progress` 触发。

1. **读取上下文**：GitHub Issue 正文/评论、最新 `PLAN_SPEC`、MultiCA 工单；读取根 `AGENTS.md`、`.codex/rules/*` 与改动路径对应的模块 `AGENTS.md`。严禁加载遗留/产品运行期技能文件。
2. **方案复核**：对照最新 `main` review 方案并细化局部实现；若方案不合理、前提失效或需扩权，先发 `PLAN_REVIEW_FEEDBACK` 并切 `blocked` / `task-blocked`，不得越界。打回返工须在同一分支、同一 PR 追加提交。
3. **隔离开发**：在独立 worktree / 任务分支开发，不修改 `main`；提交遵循 Conventional Commits；推送前确认未混入无关 `chore(agent): baseline` 提交。
4. **局部自检**：
   - Go 测试 `GOMAXPROCS=2 go test -p 1`，重型/共享端口命令套 `flock /data/tmp/shiphelm-heavy.lock`；
   - 前端可见交互必须本地 Playwright 真实浏览器验证并贴证据，禁止新增 JSDOM 渲染类单测；
   - 按方案同步技术文档 / 模块 `AGENTS.md` / 技术债等。
5. **创建或更新 PR**：推送任务分支，创建指向 `main` 的 PR；正文写 `Refs #<N>`，**严禁 `Closes/Fixes/Resolves`**；正文包含“人类验收步骤（小白可直接照做）”；核对 PR `headRefOid == 本地 HEAD SHA`。
6. **PR 关联门禁**：交接前运行

```bash
python3 scripts/shiphelm/pr_link.py ensure --issue <MultiCA标识> --pr <PR编号> --head-sha <40位交付SHA> --json
```

仅退出码 0 且 `status == ok` 可交接，并将 JSON 证据写入交接评论。

7. **交接**：在 MultiCA 评论提供 `pr_number`、`pr_url`、`branch`、`base_sha`、`head_sha`、`rules_read`、实跑证据与人类验收步骤，然后移至 `in_review`；GitHub 标签暂保 `task-agent-doing`。

---

## 7. 阶段五：PR CI 与 Verifier 审验

### 7.1 GitHub Actions PR Checks

`.github/workflows/pr-checks.yml` 对指向 `main` 的 PR 按改动路径动态触发：

| Job | 触发条件 / 校验内容 |
| --- | --- |
| `hygiene-and-docs` | 公开卫生、Markdown 链接与包边界检查；根配置变更时校验 `package.json`、`Makefile` 目标；运行架构优化 runner 单测 |
| `go-packages` | `packages/*` 禁止反向依赖 `apps/*`，运行共享 Go 包测试 |
| `local-gateway` | Gateway 或共享包变更时测试与 Linux 构建 |
| `mcp-server` | MCP 或根 workspace/lock 变更时类型检查、构建、测试 |
| `frontend` | 前端 / workspace / lock / patches 变更时冻结安装、类型检查、构建 |
| `backend-affected` | 仅构建并测试本次 diff 命中的后端 Go 包；处理已删除或无 Go 文件的目录 |

PR 并发组 `pr-checks-<PR号>` 会取消同 PR 的旧运行；Go 测试统一限核串行。

### 7.2 Verifier 流程

角色：`ShipHelm Verifier`（Codex Runtime，并发 ≤ 1），由 Workflow `in_review` 触发。**始终留在自身 worktree，不切分支、不 checkout Worker 代码、不改业务代码、不合并 PR、不关闭 Issue。**

1. **PR 关联门禁（先于幂等短路）**：

```bash
python3 scripts/shiphelm/pr_link.py verify --issue <MultiCA标识> --pr <PR编号> --head-sha <40位交付SHA> --json
```

`ok` 才继续；`not_linked` / `link_mismatch` → `REJECT`；`platform_unavailable` → `BLOCKED`；其他非零结果不得 PASS，已有 PASS 也不可短路。

2. **阶段 0 幂等短路**：最新交付 `head_sha` 已有 `VERIFIER_RESULT: PASS` 且无新提交时立即退出，不改状态与标签。
3. **PR 核验**：`gh pr view` 确认 `OPEN`、目标 `main`、`headRefOid == 交付 head_sha`、正文无自动关单关键字。
4. **阶段 A 静态审查**：按 `pr diff --name-only` 读取命中模块 `AGENTS.md`，审查公开卫生、安全与凭据隔离、生效授权范围、跨端契约、模块禁令与小白版验收步骤。
5. **阶段 B 动态验证**：`gh pr checks` 核验 PR CI，复核 Worker 本地证据并逐条核验验收场景。
6. **双边发布决策卡片**：同时发到 MultiCA Issue 与 GitHub PR 评论区。首行 `VERIFIER_RESULT: PASS|REJECT|BLOCKED`，紧随机器可读字段：

```text
VERIFIER_PR: <PR 编号>
VERIFIER_SHA: <40 位 headRefOid>
```

卡片包含结论横幅（能否合并 PR）、概况表、逐条用例通过/失败表与小白版 dev 验收步骤。

7. **路由**：
   - **PASS**：MultiCA 保持 `in_review`，GitHub 切 `task-reviewing`；
   - **REJECT**（`N = prior_rejections + 1`，`N <= 3`）：MultiCA 退回 `in_progress`，GitHub 保持/回到 `task-agent-doing`，Worker 在同一 PR 修复后重走完整两阶段；
   - **BLOCKED**（`N > 3` 或安全/凭据/跨泳道阻断）：MultiCA `blocked`，GitHub `task-blocked`，汇总前 3 轮根因转人工。
   - 阶段 A 与阶段 B 共享同一累计打回计数。

---

## 8. 阶段六：AutoMerge 自动合并

本机 systemd user timer `shiphelm-automerge.timer` 每 5 分钟运行 `scripts/shiphelm/automerge.py apply --repo cumbersun/shiphelm`，0 Token，带 `shiphelm-automerge.lock`；启动先校验 `gh auth status` 与 `multica daemon status`，失败直接非 0 退出。

全部合并门禁（Fail-Closed）：

1. PR `OPEN`、`baseRefName == main`、非 draft、`mergeable == MERGEABLE`；
2. PR 最新 `VERIFIER_RESULT` 卡片为 PASS，且其后无 reset 信号（`VERIFIER_RESULT: REJECT/BLOCKED`、GitHub Issue 评论 `HUMAN_UAT_REJECT`、`AUTO_MERGE_BLOCKED`、新的 Worker 交接头）；
3. PASS 卡片带行首 `VERIFIER_PR` 与 40 位 `VERIFIER_SHA`，且 `VERIFIER_SHA == 当前 headRefOid`；缺字段的历史 PASS 卡片记 `legacy_no_sha`，跳过并由维护者人工合并；
4. PR 正文无 `Closes/Fixes/Resolves`；
5. 通过正文 `Refs #<N>`（或 MultiCA identifier）唯一解析到 GitHub Issue：Issue `OPEN` 且无 `wbs-done`，MultiCA 工单为 `in_review`，且 `multica issue runs --active` 为空；若 Verifier 已 PASS 但 GitHub `task-reviewing` 尚未同步，记 `issue_label_pending_reviewing` 等下一轮，不计失败；
6. `statusCheckRollup` 至少一条检查、全部终态且无进行中项，`mergeStateStatus != UNKNOWN`；**不要求全绿**（容忍 `main` 基线已有且属授权范围外的预存失败）；`BEHIND` 不阻断，`DIRTY` 触发降级；
7. 合并命令显式带 `--match-head-commit <head_sha>` 防竞态：

```bash
gh pr merge <N> --merge --match-head-commit <sha>
```

合并后动作：

- PR 评论 `AUTO_MERGE: done (sha=…, mode=merge)`，GitHub 标签保持 `task-reviewing`；
- MultiCA 默认在 PR 合并时自动置 `done`（仅代码侧收口）；
- 持久化待办（`~/.local/state/shiphelm-automerge.json`）记录已合并但尚未派单刷新的 PR，每轮调用 `dispatch.py apply` 解锁下游 `DEPENDS_ON`；若返回 `{"skipped": true}` 或异常则保留待办，下一轮重试。

---

## 9. 阶段七：dev 验收与收单

PR 合并后：

1. 将最新 `main` 发布到 dev 环境。
2. 本机执行 `shiphelm-uat list` / `shiphelm-uat guide`：
   - `list` 区分“已合入 `main` 待 dev 验收”与“Verifier 已通过但 PR 仍 OPEN”；
   - `guide` 从 PR 决策卡片自动提取小白版验收步骤汇总。
3. 人类批量实测：
   - 通过 → `shiphelm-uat close-merged`：GitHub 去 `task-reviewing`、加 `wbs-done`、评论 `HUMAN_UAT_PASS` 并关闭 Issue，同步 MultiCA `done`；
   - 单条不通过 → `shiphelm-uat reject <N> "<现象>"`：GitHub 加 `HUMAN_UAT_REJECT` 评论并切回 `task-agent-doing`，MultiCA 置 `in_progress` 退回 Worker；批量时可用 `close-merged --exclude <N>` 排除该条。
4. `multica-quota-recover.py` 每轮同步已关闭/`wbs-done` 的 GitHub Issue 到 MultiCA `done`/`cancelled`，并把网页端直接关单残留的 `task-reviewing` 归一化为 `wbs-done`。

---

## 10. 异常场景与处理

| 场景 | 识别者 | 处理动作 | 最终状态 / 标签 |
| --- | --- | --- | --- |
| 缺少验收条件、外部决策、方案不合理、需扩权 | Worker / Dispatcher | Worker 发 `PLAN_REVIEW_FEEDBACK`，不猜不越界 | `blocked` / `task-blocked` |
| `PLAN_SPEC` 缺 6 行头或格式非法 | `dispatch.py` | Fail-Closed `hold_missing_header`，不建 MultiCA 工单、不改标签 | 保留 `task-todo` |
| 依赖成环 | `dispatch.py` | `cycle_detected` 拦截 | 保留 `task-todo` |
| 前置依赖未完成 | `dispatch.py` | `waiting_deps` 等待；`merged` 看 PR 合入 `main` / Issue 关闭，`accepted` 看 `wbs-done` / 关闭 | 保留 `task-todo` |
| 显式标记为纯依赖阻塞的 `task-blocked` 且全部前置依赖已满足 | `dispatch.py` | 仅当 `DEPENDENCY_BLOCK_RECORD: v1`（`dispatch.py block-deps <N>`）绑定当前 `BLOCK_EVENT_ID` 与现行 `PLAN_SPEC`、无其他人工/安全阻塞且无活跃 Run 时，`apply` 重读核验后先将 MultiCA 置 `todo --no-start` 再切 GitHub `task-todo` 并写 `DEPENDENCY_UNBLOCK_RECORD`；缺失/过期记录或状态不一致均保持阻塞 | 恢复为 `todo` / `task-todo`，由正常队列择机派发 |
| 活跃 Worker 已满（2）或 Verifier 已满（1） | `dispatch.py` | 本轮不新增派单；Cloudflare 每 15 分钟检查积压并补推 | 排队在 `task-todo` |
| 高竞争共享文件锁冲突 | `dispatch.py` | 候选延后；孤儿恢复也服从共享锁 | `waiting_lock` / `defer_orphan_shared_lock` |
| Worker 本地构建/测试失败 | Worker | 自行修复，不计打回、不标 `task-failed` | 保持 `in_progress` / `task-agent-doing` |
| 真实凭据、内部域名、未授权跨泳道/共享包越界 | Worker / Verifier | 立即停止提交，写脱敏风险说明 | `blocked` / `task-blocked` |
| Worker 交接时 PR 关联门禁失败 | `pr_link.py ensure` | 不得交接；重试或阻塞 | 保持 `in_progress` 或 `blocked` |
| PR 非 OPEN、非 `main`、SHA 不匹配或正文含关单关键字 | Verifier | 不审旧提交；`REJECT`（N≤3）要求重新交接，或 `BLOCKED` | 回 `in_progress` 或 `blocked` |
| PR 关联缺失/不匹配 | `pr_link.py verify` | `not_linked` / `link_mismatch` → REJECT，已有 PASS 也不短路 | 回 Worker 返工 |
| PR 关联平台不可用 | `pr_link.py verify` | `platform_unavailable` → BLOCKED，不当作缺失或通过 | `blocked` / `task-blocked` |
| Verifier 阶段 A 或阶段 B 打回 | Verifier | 写明违规规则/文件行号/失败证据；累计 N≤3 回 `in_progress` | `task-agent-doing` |
| 累计打回超过 3 次 | Verifier | 汇总前 3 轮根因与 PR 链接转人工 | `blocked` / `task-blocked` |
| `main` 基线已有授权范围外 CI 失败 | 澄清预检 / Verifier / AutoMerge | 澄清阶段要求拆前置修复卡并写 `DEPENDS_ON`；AutoMerge 不要求全绿但要求全部终态 | 视阶段决定 |
| AutoMerge `DIRTY` 或合并失败 | `automerge.py` | PR + Issue + MultiCA 三处贴 `AUTO_MERGE_BLOCKED`；GitHub `task-reviewing → task-agent-doing`，MultiCA `in_review → in_progress`，Worker 同 PR rebase 后重走 Verifier | 自上次 Worker 交接起连续失败 2 次 → `blocked` / `task-blocked` |
| 历史 PASS 卡片缺 `VERIFIER_PR` / `VERIFIER_SHA` | `automerge.py` | 记 `legacy_no_sha` 跳过自动合并 | 维护者人工合并 |
| 已 PASS 但 GitHub 标签未同步 `task-reviewing` | `automerge.py` / Dispatcher | 记 `issue_label_pending_reviewing` 等下一轮；Dispatcher 幂等补写并回读 | 下一轮继续合并 |
| 合并后 `dispatch.py apply` 被锁占用或异常 | `automerge.py` | 保留持久待办，下一轮重试，不丢解锁动作 | 下游依赖延迟解锁 |
| 5h 额度耗尽 / 429 | `multica-quota-recover.py`（5 分钟） | 不计打回/崩溃次数；解析重置时间或 `30m → 60m` 退避；按 Provider 金丝雀逐个放行；`rerun-task <run-id>` 不加 `--fresh` 断点续跑；同步恢复 Dispatcher 限流 | 恢复原状态；超过 6 小时仍不可用 → `blocked` / `task-blocked` |
| Agent 崩溃、超时、`failed` / `timed_out` / `cancelled` / `lost`、孤儿无活跃 Run | `dispatch.py` | 先查 active、非 PASS、非额度失败；同阶段最多自动 `rerun-task` 1 次并记录恢复尝试；仍失败置 `blocked`，技术崩溃标 `task-failed`，环境连续中断标 `task-blocked` | 首次恢复原状态；再失败 `blocked` / 对应标签 |
| 派单三步中某步失败 | `dispatch.py` | 中止不触发 Run；后续巡检恢复半步状态并幂等复用 `todo` | 保留 `task-todo` 待重试 |
| 事件重复投递 / Dispatcher 重启 / 锁冲突 | `dispatch.py` | 先回读 GitHub、MultiCA 工单、assignee、打回次数与活跃 Run 再决策；锁冲突跳过并由调用方重试 | 不重复建单或派单 |
| Instabox 休眠、30 分钟空闲暂停、8 小时冷却、daemon 离线 | Cloudflare Worker / Dispatcher | 不视为代码失败；保活、唤醒、积压巡检；恢复后回读现场 | 等待恢复或 `blocked` |
| dev 环境不可用 / 基础设施故障 / 批次占用 | 维护者 / Agent | 置 `blocked` / `task-blocked`；恢复后移回 `in_review` | Verifier 阶段 0 命中已有 PASS 幂等退出 |
| dev 部署因代码缺陷失败 | 维护者 | 退回 Worker 修复并重走 Verifier | `in_progress` / `task-agent-doing` |
| 用户 dev 验收不通过 | `shiphelm-uat reject` | 记录问题并退回 Worker | `in_progress` / `task-agent-doing` |
| 用户验收通过但状态/标签写入部分失败 | `uat.py` / `quota-recover.py` | 以回读为准，幂等补写，不重复派单 | 最终一致 |
| 已关闭任务发现新 Bug | 维护者 | 新建 GitHub 与 MultiCA Issue，不重开旧单 | 旧单保持 `done` |
| PR Checks 仍有 pending | Verifier / AutoMerge | `gh pr checks` 退出码 8，结合 bucket 判断；AutoMerge 等待下一轮 | 继续等待 |
| 认证失效 / daemon 不可用 | 所有定时脚本 | 非 0 退出并记录错误，不伪装为“无待办” | 运维介入 |

---

## 11. 常驻自动化组件

| 组件 | 触发 / 周期 | 作用 |
| --- | --- | --- |
| MultiCA daemon | systemd user 开机自启（`Linger=yes`） | 执行 Agent Run；`workspaces_root=/data/home/.worktrees`，并发 3，看门狗 `45m / 15m / 15m`，日志轮转 |
| Cloudflare Worker | GitHub Webhook + Cron 保活 | `X-Hub-Signature-256` 验签、唤醒保活、8 小时前主动轮转、15 分钟积压巡检 |
| MultiCA Autopilot `ShipHelm GitHub Dispatcher` | 仅 `task-todo labeled` Webhook | 执行 `dispatch.py` 派单与孤儿恢复 |
| MultiCA Workflow `Default` | 状态变化路由 | `in_progress → Worker`、`in_review → Verifier` |
| `shiphelm-automerge.timer` | 每 5 分钟 | `automerge.py apply`，0-Token 门禁合并并解锁下游 |
| `multica-quota-recover.timer` | 每 5 分钟 | 5h 额度/429 恢复、Dispatcher 限流恢复、GitHub 关单到 MultiCA 的零漂移同步 |
| `multica-gc.timer` | 每 6 小时 | `multica daemon gc --max-bytes 4GiB` 控制磁盘水位 |
| `shiphelm-lark-notify.timer` | 每 5 分钟 | 只读巡检 GitHub 状态与 quota-recover 事件并发送 Lark 通知；失败事件留 outbox 重试 |
| 架构演进循环 `arch_evolve.py` | 定时 runner | 隔离 `arch/*` worktree 中运行受控优化周期；runner 做卫生检查/commit/push、建子 Issue 与 MultiCA 工单并交 Verifier 审验，`handoff_pending` 时下次续接 |

---

## 12. 常用只读预检命令

```bash
# 调度预检（只读）、依赖阻塞记录演练与基础单测
python3 scripts/shiphelm/dispatch.py plan --json
python3 scripts/shiphelm/dispatch.py block-deps <Issue编号> --dry-run
python3 -m unittest discover -s scripts/shiphelm -p 'test_*.py' -v

# PR 关联检查（只读）
python3 scripts/shiphelm/pr_link.py verify --issue <SH-ID> --pr <PR编号> --head-sha <40位SHA> --json

# 自动合并预检
python3 scripts/shiphelm/automerge.py plan

# 5h 额度恢复只读检查
python3 scripts/shiphelm/multica-quota-recover.py --dry-run

# dev 验收清单与收单
shiphelm-uat list
shiphelm-uat guide
shiphelm-uat close-merged
shiphelm-uat reject <N> "<现象>"

# 仓库指令与线上配置一致性检查
python3 scripts/shiphelm/multica_instructions.py check
```

---

## 13. 已知边界

- Worker 与 Verifier 的“不切分支、不合并 PR、不越界”由 Agent 规范与审验流程约束，不是操作系统级命令沙箱；AutoMerge 的 `--match-head-commit` 是服务端防竞态强校验。
- 缺 `VERIFIER_PR` / `VERIFIER_SHA` 的历史 PASS 卡片不会自动合并，仍需维护者人工作业。
- Verifier 指令要求 PR CI 全部通过，而 AutoMerge 门禁有意容忍授权范围外的预存失败；出现冲突时以澄清阶段的基线预检与前置修复卡为准。
- 仓库内 `docs/automation/multica-instructions/` 是线上 Workflow/Agent 指令的目标配置，需维护者执行 `multica_instructions.py plan` 并应用后回读，仓库修改本身不会自动改动线上配置。
