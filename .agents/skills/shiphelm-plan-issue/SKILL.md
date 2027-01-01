---
name: shiphelm-plan-issue
description: >-
  Use this skill when the user wants to clarify requirements, analyze codebase impact,
  classify task type (bugfix, chore, feature, architecture), and produce a WBS implementation
  plan as a GitHub Issue comment before adding the `task-todo` label in ShipHelm.
---

# ShipHelm Issue 需求澄清与初步方案设计

在给 GitHub Issue 打上 `task-todo` 触发 MultiCA Worker 之前，通过**只读源码分析 + 基线/CI 前提预检 + 必要澄清**，定位问题/功能模块与影响面、核实最新 `main` 的验收前提是否成立、判定任务类型，并按 WBS 原则生成结构化初步实施方案评论（`PLAN_SPEC`）写入 GitHub Issue。

## 硬约束

1. **严格只读代码库**：本 Skill 只做阅读、检索、澄清、基线只读验证与 GitHub Issue 评论，**严禁修改本地任何源码/文档或留下未提交脏文件**，确保 `/data/home/shiphelm` 主仓保持洁净。允许执行不写入仓库的验证命令（如 `GOMAXPROCS=2 go test -p 1 -count=1 ...`、`go build -o /dev/null ...`）；执行前后均须核对 `git status --short`，凡会修改 `go.mod`/`go.sum`、生成仓库内产物或切换分支的命令必须在隔离副本/临时目录执行或改用只读方式。
2. **强制遵循仓库规则**：分析前按受影响路径读取根 [AGENTS.md](../../../AGENTS.md)、[.codex/rules/code-rule.md](../../../.codex/rules/code-rule.md) 及目标模块 `AGENTS.md`；**严禁**加载遗留/产品运行期技能（`apps/mcp-server/skills/**`、`apps/local-gateway/skills/**`、`apps/data-platform/**/SKILL.md`）。
3. **不擅自贴 `task-todo`**：除非用户在本次对话中明确授权自动贴标，否则只发布 `PLAN_SPEC` 评论并等待用户确认后再打 `task-todo`。
4. **单泳道与拆卡原则**：如分析发现任务跨多个泳道、触碰高竞争共享文件且过大、或无法在单次 Worker Run（≤ 45 分钟）内闭环，必须主动建议拆分为多张独立 Issue，而不是硬塞进一张卡。

## 执行步骤

### 第 1 步：读取 Issue 或原始需求

- 若用户提供了 GitHub Issue 编号（如 `#12`），运行：
  `gh -R cumbersun/shiphelm issue view <N> --comments`
- 提取：背景/现象、复现或现状、目标、已有评论（含历史 `PLAN_SPEC_VERSION` 或 `PLAN_REVIEW_FEEDBACK`）。
- 若用户只给了口头/粗略需求，先提炼核心目标与缺失信息，并确认是新建 Issue 还是补充已有 Issue。

### 第 2 步：只读源码调研、影响面定位与基线预检

1. 使用只读检索工具定位真实代码入口、调用链、配置、测试与关联文档，核实 Issue 描述的现象/前提是否与当前 `main` 源码一致。
2. 对照根 [AGENTS.md](../../../AGENTS.md) 检查以下 4 项边界：
   - **所属泳道**：泳道 A（Backend）、B（Frontend）、C（Gateway / MCP）、D（Infra / Docs / Scripts）或跨端共享契约区（`packages/*`）；
   - **三大跨端契约锁点**：`routes.go ↔ frontend/src/api/`、`packages/local-conversation-contract`、`mcp-server/src/client/backend-client.ts ↔ /internal/v1/*`；
   - **高竞争共享文件**：`routes.go`、`service_context.go`、`go.mod`/`go.sum`、SQL 迁移清单、`apps/frontend/package.json`、`pnpm-workspace.yaml`、`pnpm-lock.yaml`、`docker-compose.yml`、根 `Makefile`、`.github/workflows/pr-checks.yml`；
   - **安全与公开红线**：6 类凭据隔离、企业集成 A/B 组边界、零非预期出站、跨空间隔离。
3. **检测冲突与待澄清点**：
   - 若源码事实与需求矛盾、存在未消歧的高影响决策（安全边界、公开 API、数据迁移、共享包拆分/重命名）或跨泳道需要拆卡：**立刻向用户提出聚焦的 1~3 个澄清问题**，待用户拍板后再产出方案，禁止自行猜测。
   - **澄清问题表述规范（面向非技术用户/小白）**：每个问题必须包含四部分，避免只抛专业术语：
     1. **说明**：用一句大白话说清楚"当前是什么情况、哪里不确定"；
     2. **影响**：说清楚"如果不确定、选错，会对发布/构建/运行造成什么后果"；
     3. **场景**：说清楚"在什么实际操作场景下会涉及这个抉择"；
     4. **建议选项**：给出 1~3 个可选方案，并标注推荐项（可选），让用户只需"选 A/B/C"即可，不需要自己研究代码。
   - 禁止只发一句"需要确认 XXX 是否可行"这类缺乏上下文的提问。
4. **基线可执行性与 CI 前提预检（必须）**：
   - 以远端最新 `main`（优先 `origin/main`，必要时只读 `fetch` 更新引用、不切分支）为基准，核对工作区洁净度与当前 HEAD；不得用落后或脏的本地分支代替最新 `main`。
   - 对拟写入 `PLAN_SPEC` 验收条件的受影响构建/单测命令，先在干净 `main` 执行**最小必要基线**并记录结果：Go 测试统一 `GOMAXPROCS=2 go test -p 1 -count=1`（重型全量套锁按根 `AGENTS.md`），只跑受影响包，不以全量重型测试代替。无法只读实测时，检查最新 `main` CI 结果并在方案中标注“未实测风险”，不得默认全绿。
   - 验收涉及公开候选导出、全量扫描或安全/卫生门禁时，在最新干净 `main` 上执行与验收同范围、同模式、同导出流程的最小预检。记录验收对象（提交、候选清单）、执行命令、扫描文件范围和规则覆盖。diff-mode 不能代替全量扫描，仓库树扫描不能代替导出候选扫描；扫描零命中只证明已覆盖文件与规则的结果。
   - 正式入口、清单或规则尚未就绪，或命令无法执行时，将对应验收标记为**未验证**，说明原因和缺失条件。已有入口可用于局部验证，单独记录实际范围和结果。如果缺失能力由本卡交付，把它列入本卡工作，并在实现后执行正式验收。完整路径未验证或验证失败时，禁止写“无预存失败”或“无需前置修复”作为验收结论。
   - 检查失败时标记**失败**，按文件路径和类别记录全部已知命中，区分扫描规则缺口与待清理内容，逐项注明归属。范围内问题列入本卡；影响验收的范围外问题须先阻塞派单，拆成有明确泳道、授权范围和验收条件的前置卡，并将精确 Issue 编号写入 `DEPENDS_ON`。禁止把范围外清理交给当前 Worker 或弱化门禁绕过真实命中。
   - 涉及**整包/整目录删除、移动、重命名，或批量增删路由/清单/脚本路径**时，必须检查 `.github/workflows/pr-checks.yml` 及相关脚本从 `git diff` 推导待测/构建目标时是否会传入已删除路径，或连带触发与本次改动无关且已失败的包。
   - 若基线测试已失败、CI 门禁会误伤，或前置修复超出本卡授权：**不得将 `DEPENDS_ON` 写成 `NONE`**；在 `PLAN_SPEC` 中明确列出预存失败/CI 缺陷、影响范围与建议的前置修复卡（涉及基础设施/工作流时归泳道 D）或扩权选项，并先向用户确认拆卡或调整验收口径；前置卡建好后将其精确编号写入 `DEPENDS_ON: #<M>`。
5. **前置依赖与共享锁推导（必须）**：
   - 核实正文、关联文档或拆卡链路中的全部前置 Issue 真实编号（必要时只读查询 `gh -R cumbersun/shiphelm issue list --state open --limit 100 --json number,title,labels`），确保 `DEPENDS_ON` 仅填写精确 `#<编号>` 列表（严禁只写阶段代号如 `S1-4`）且整体构成无环 DAG；
   - 核对本卡将修改的高竞争共享文件/目录，将其规范化填入 `SHARED_LOCKS`（多模块重名文件如 `apps/backend/go.mod`、`apps/local-gateway/go.mod`、`packages/local-conversation-contract`、根 `Makefile` 统一写仓库根相对路径），确保与 `## 2. 生效授权范围` 的「涉及高竞争共享文件」严格一致。

### 第 3 步：判定任务类型与文档职责

阅读 [references/plan-templates.md](./references/plan-templates.md) 的分类矩阵，唯一判定本次任务类型：

- `bugfix`（缺陷修复）：不写技术文档，极简方案；
- `chore`（工程杂务 / 纯文档）：不写技术方案，按需同步操作/规则文档；
- `feature`（单模块功能 / 局部改造）：标准 WBS 方案，按需同步模块 `entry.md` / `AGENTS.md` / `technical-debt.md`；
- `architecture`（架构 / 跨端契约 / 安全与凭据 / 数据迁移 / 部署拓扑）：完整 WBS 方案，强制包含 `docs/` 架构/安全/技术债同步更新任务。

> 若排查根因后发现表面上的 `bugfix` 实际必须改跨端契约或安全边界，必须升级为 `architecture`。

### 第 4 步：编制初步 WBS 实施方案

按 [references/plan-templates.md](./references/plan-templates.md) 对应类型的分级模板起草方案，必须确保：

1. **机器可读标记头（必填，Dispatcher Fail-Closed 校验）**：首部必须包含以下连续头部行（置于第一个 `#` 标题之前，**严禁包裹在代码块或 `>` 引用块内**；发布修订版 `PLAN_SPEC_VERSION: N`（`N > 1`）时必须**完整重申全部 6 行**，不得省略或写“同 v1”）：
   - `PLAN_SPEC_VERSION: <N>`（首次为 `1`，修订递增）
   - `TASK_TYPE: bugfix | chore | feature | architecture`
   - `LANE: <所属泳道>`
   - `DEPENDS_ON: NONE` 或 `#<N1>, #<N2>`（**必填**；确实无前置必须显式写 `NONE`，禁止留空或只写阶段代号）
   - `DEPENDENCY_GATE: merged | accepted`（默认 `merged`，表示前置 PR 合入 `main` 即解锁开发，不代表人类验收；仅当必须等待前置 Issue 经人类 dev 验收关单时写 `accepted`）
   - `SHARED_LOCKS: NONE` 或 `<高竞争共享文件/目录，逗号分隔>`（**必填**；无则显式写 `NONE`，多模块重名文件统一写仓库根相对路径，且与 `## 2` 声明一致）
2. **生效授权范围明确**：明确列出「允许修改文件/目录（含需同步更新的 `docs/`）」、「涉及高竞争共享文件（无则填无）」与「严禁触碰范围」——该清单将直接作为 Worker 与 Verifier 的生效授权边界；
3. **基线/CI 前提预检结论**：必须列出最新 `main` 上的基线验证命令与结果、预存失败（如有）、CI 门禁适配结论及前置修复卡。涉及公开候选或安全/卫生门禁时，按第 2 步补齐验收对象、证据状态和问题归属；不得把无关预存失败写成 Worker 在本卡内的修复或验收义务；
4. **WBS 任务分解完整**：按 `文档编写/更新（按类型）` → `编码与实现` → `自检与回归验证` 清晰拆解，给出精确源码入口与验证命令（Go 测试必须注明 `GOMAXPROCS=2 go test -p 1`，前端可见交互注明真实浏览器 Playwright 验证而非 JSDOM 渲染单测）；自检验证须区分“开工前基线复检/预存失败”与“实现后新增改动验证/无新增回归”；
5. **单列验收要点（必填）**：保留模板的 `## 4. 验收要点`，写清正常路径、边界/异常路径与安全负例的可复核结果。不要将本节并入「WBS 与验收」等只有「验收」字样的标题；Dispatcher 的 `acceptance` 检查不识别该简称。
6. **不写死过细实现**：聚焦模块边界、接口契约与可验证退出条件，留出 Worker 接单后 review 与局部细化的空间。

### 第 5 步：确认与发布 Comment

1. 若存在重要架构取舍、拆卡建议、基线预存失败、CI 前置缺陷或未决疑问，先将问题与方案摘要呈现给用户确认；若需求清晰无歧义且用户明确要求直接评论到 Issue，可直接写入。
2. 使用临时文件发布评论，避免 shell 引号转义损坏 Markdown：
   ```bash
   gh -R cumbersun/shiphelm issue comment <N> --body-file /tmp/plan-spec-issue-<N>.md
   rm -f /tmp/plan-spec-issue-<N>.md
   ```
3. 核验评论已成功发布（`gh -R cumbersun/shiphelm issue view <N> --comments`），确认包含完整 6 行机器可读头（置于首个 `#` 标题之前、无代码块包裹）与 `基线/CI 前提预检` 结论，且 `git status -s` 无任何本地污染。
4. **派单质量门禁预检（必做）**。方案发布并回读后，按以下命令使用仓库 Dispatcher 的实际检查函数。贴 `task-todo` 前重新检查，每个目标 Issue 都须通过。批量操作时先预检全部目标。此检查直接读取指定 Issue，无需先加标签，不写 GitHub 或 MultiCA 状态。

   ```bash
   python3 -B - 141 142 <<'PY'
   import json
   import os
   import subprocess
   import sys

   sys.path.insert(0, "scripts/shiphelm")
   from dispatch import check_quality_gate

   if len(sys.argv) < 2:
       raise SystemExit("Provide at least one Issue number")
   gh = os.environ.get("MULTICA_GH_PATH") or "gh"
   failed = False
   for number in sys.argv[1:]:
       raw = subprocess.check_output(
           [gh, "-R", "cumbersun/shiphelm", "issue", "view", number,
            "--json", "body,comments"],
           text=True,
       )
       missing = check_quality_gate(json.loads(raw))
       print(f"#{number}: " + (f"missing {', '.join(missing)}" if missing else "PASS"))
       failed |= bool(missing)
   sys.exit(1 if failed else 0)
   PY
   ```

   从仓库根执行，将示例参数替换为真实编号。质量门禁合并检查 Issue 正文和最新 `PLAN_SPEC` 评论中的 `goal`、`scope`、`acceptance`；规范的评论可以满足检查。发现缺项时补齐实质内容后复跑。查询、脚本或格式校验失败时暂停贴标，报告具体原因。仅运行 `dispatch.py plan --json` 无法预检尚未贴标的目标，也可能只显示前置依赖未满足而尚未到达质量门禁。

5. 用户确认后再贴 `task-todo`。确认完整方案头、授权范围和前置依赖有效，无未处理的方案或基线阻塞，且第 4 步对每张目标均通过。已建卡且有明确编号的前置可以保留，Dispatcher 会按依赖门槛等待。贴标后可运行只读 `python3 scripts/shiphelm/dispatch.py plan --json` 核对队列状态，关注 `hold_missing_header`、`cycle_detected`、`need_quality_gate_block` 与 `waiting_deps`。
