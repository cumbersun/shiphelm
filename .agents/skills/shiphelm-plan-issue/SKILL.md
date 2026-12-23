---
name: shiphelm-plan-issue
description: >-
  Use this skill when the user wants to clarify requirements, analyze codebase impact,
  classify task type (bugfix, chore, feature, architecture), and produce a WBS implementation
  plan as a GitHub Issue comment before adding the `task-todo` label in ShipHelm.
---

# ShipHelm Issue 需求澄清与初步方案设计

在给 GitHub Issue 打上 `task-todo` 触发 MultiCA Worker 之前，通过**只读源码分析 + 必要澄清**，定位问题/功能模块与影响面、判定任务类型，并按 WBS 原则生成结构化初步实施方案评论（`PLAN_SPEC`）写入 GitHub Issue。

## 硬约束

1. **严格只读代码库**：本 Skill 只做阅读、检索、澄清与 GitHub Issue 评论，**严禁修改本地任何源码/文档或留下未提交脏文件**，确保 `/data/home/shiphelm` 主仓保持洁净。
2. **强制遵循仓库规则**：分析前按受影响路径读取根 [AGENTS.md](../../../AGENTS.md)、[.codex/rules/code-rule.md](../../../.codex/rules/code-rule.md) 及目标模块 `AGENTS.md`；**严禁**加载遗留/产品运行期技能（`apps/mcp-server/skills/**`、`apps/local-gateway/skills/**`、`apps/data-platform/**/SKILL.md`）。
3. **不擅自贴 `task-todo`**：除非用户在本次对话中明确授权自动贴标，否则只发布 `PLAN_SPEC` 评论并等待用户确认后再打 `task-todo`。
4. **单泳道与拆卡原则**：如分析发现任务跨多个泳道、触碰高竞争共享文件且过大、或无法在单次 Worker Run（≤ 45 分钟）内闭环，必须主动建议拆分为多张独立 Issue，而不是硬塞进一张卡。

## 执行步骤

### 第 1 步：读取 Issue 或原始需求

- 若用户提供了 GitHub Issue 编号（如 `#12`），运行：
  `gh -R cumbersun/shiphelm issue view <N> --comments`
- 提取：背景/现象、复现或现状、目标、已有评论（含历史 `PLAN_SPEC_VERSION` 或 `PLAN_REVIEW_FEEDBACK`）。
- 若用户只给了口头/粗略需求，先提炼核心目标与缺失信息，并确认是新建 Issue 还是补充已有 Issue。

### 第 2 步：只读源码调研与影响面定位

1. 使用只读检索工具定位真实代码入口、调用链、配置、测试与关联文档，核实 Issue 描述的现象/前提是否与当前 `main` 源码一致。
2. 对照根 [AGENTS.md](../../../AGENTS.md) 检查以下 4 项边界：
   - **所属泳道**：泳道 A（Backend）、B（Frontend）、C（Gateway / MCP）、D（Infra / Docs / Scripts）或跨端共享契约区（`packages/*`）；
   - **三大跨端契约锁点**：`routes.go ↔ frontend/src/api/`、`packages/local-conversation-contract`、`mcp-server/src/client/backend-client.ts ↔ /internal/v1/*`；
   - **高竞争共享文件**：`routes.go`、`service_context.go`、`go.mod`/`go.sum`、SQL 迁移清单、`apps/frontend/package.json`、`pnpm-workspace.yaml`、`pnpm-lock.yaml`、`docker-compose.yml`、根 `Makefile`、`.github/workflows/pr-checks.yml`；
   - **安全与公开红线**：6 类凭据隔离、企业集成 A/B 组边界、零非预期出站、跨空间隔离。
3. **检测冲突与待澄清点**：
   - 若源码事实与需求矛盾、存在未消歧的高影响决策（安全边界、公开 API、数据迁移、共享包拆分/重命名）或跨泳道需要拆卡：**立刻向用户提出聚焦的 1~3 个澄清问题**，待用户拍板后再产出方案，禁止自行猜测。

### 第 3 步：判定任务类型与文档职责

阅读 [references/plan-templates.md](./references/plan-templates.md) 的分类矩阵，唯一判定本次任务类型：

- `bugfix`（缺陷修复）：不写技术文档，极简方案；
- `chore`（工程杂务 / 纯文档）：不写技术方案，按需同步操作/规则文档；
- `feature`（单模块功能 / 局部改造）：标准 WBS 方案，按需同步模块 `entry.md` / `AGENTS.md` / `technical-debt.md`；
- `architecture`（架构 / 跨端契约 / 安全与凭据 / 数据迁移 / 部署拓扑）：完整 WBS 方案，强制包含 `docs/` 架构/安全/技术债同步更新任务。

> 若排查根因后发现表面上的 `bugfix` 实际必须改跨端契约或安全边界，必须升级为 `architecture`。

### 第 4 步：编制初步 WBS 实施方案

按 [references/plan-templates.md](./references/plan-templates.md) 对应类型的分级模板起草方案，必须确保：

1. **机器可读标记头**：首行固定 `PLAN_SPEC_VERSION: <N>`（首次为 `1`，修订递增）与 `TASK_TYPE: bugfix | chore | feature | architecture`；
2. **生效授权范围明确**：明确列出「允许修改文件/目录（含需同步更新的 `docs/`）」、「涉及高竞争共享文件（无则填无）」与「严禁触碰范围」——该清单将直接作为 Worker 与 Verifier 的生效授权边界；
3. **WBS 任务分解完整**：按 `文档编写/更新（按类型）` → `编码与实现` → `自检与回归验证` 清晰拆解，给出精确源码入口与验证命令（Go 测试必须注明 `GOMAXPROCS=2 go test -p 1`，前端可见交互注明真实浏览器 Playwright 验证而非 JSDOM 渲染单测）；
4. **验收场景清晰**：写清可供人类复核的正常路径、边界/异常路径与安全负例；
5. **不写死过细实现**：聚焦模块边界、接口契约与可验证退出条件，留出 Worker 接单后 review 与局部细化的空间。

### 第 5 步：确认与发布 Comment

1. 若存在重要架构取舍、拆卡建议或未决疑问，先将方案摘要呈现给用户确认；若需求清晰无歧义且用户明确要求直接评论到 Issue，可直接写入。
2. 使用临时文件发布评论，避免 shell 引号转义损坏 Markdown：
   ```bash
   gh -R cumbersun/shiphelm issue comment <N> --body-file /tmp/plan-spec-issue-<N>.md
   rm -f /tmp/plan-spec-issue-<N>.md
   ```
3. 核验评论已成功发布（`gh -R cumbersun/shiphelm issue view <N> --comments`）且 `git status -s` 无任何本地污染。
4. 提示用户复核评论内容；仅在用户明确确认后，执行 `gh -R cumbersun/shiphelm issue edit <N> --add-label task-todo` 触发 MultiCA 派单。
