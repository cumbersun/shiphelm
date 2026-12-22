---
name: ai-test-orchestrator
description: AI需求全流程测试主编排skill。当用户提出AI Agent测试需求时激活，驱动完整的9步测试工作流：需求解读→测试分析→测试方案设计（飞书审阅）→用例编写→Query生成→裁判模型构建→批量执行→报告输出→飞书发布。管理上下文传递、质量门控和产物归档。
---

# AI 需求全流程测试编排器 (AI Test Orchestrator)

## 触发条件

当用户表达以下意图时激活：
- "对这个需求进行全流程测试"
- "帮我测试这个 AI Agent 的功能"
- "基于需求文档生成测试并执行"
- 提供了 Lark 需求链接/技术文档链接并要求测试

## 前置环境检查

### 1. 读取配置文件

读取 `.cursor/skills/config/mcp-config.json` 获取全局配置：
- 飞书 MCP 是否已配置和启用
- 裁判模型配置（`judge_llm.mode`：`api` 使用 GPT-5-2 / `cursor` 使用 Cursor 自身）
- 产物输出目录配置

### 2. 自动启动 Feishu-MCP 服务

如果用户提供了 Lark 链接，自动执行飞书 MCP 启动流程：
1. 检查端口 3333 是否已有飞书 MCP 服务运行：`lsof -i :3333`
2. 如果未运行，执行启动脚本：`bash .cursor/skills/config/start_feishu_mcp.sh`
3. 脚本会从 `mcp-config.json` 读取凭证并后台启动服务
4. 如果凭证未配置，引导用户按 `requirement-analyzer` skill 中的步骤填写

### 3. 创建产物目录

读取配置中的 `output.artifacts_dir` 和 `output.naming_pattern`，创建本次测试的产物目录：

```bash
mkdir -p test_artifacts/{project_name}
```

## 整体工作流

```
[Tracker: start]       → 初始化运行记录 + 计时开始
Step 1: 需求解读       → requirement-analyzer
Step 2: 测试分析       → test-point-analyzer
Step 3: 测试方案设计   → test-plan-designer  ← 【核心】飞书审阅门控
Step 4: 用例设计       → test-case-design → 结构化 JSON (需求轨)
Step 4.5: 双轨合并   → case-merger ← 【强制】生成 merged.json
Step 4.6: 自动化代码   → test-script-generation ← 【基于merged】生成 pytest
Step 5: Query生成      → query-generator ← 【基于merged】
Step 6: 裁判模型构建   → judge-model-builder
Step 7: 批量执行       → batch-test-executor
Step 10: Locust压测    → locust-load-tester（可选，由测试方案决定）
Step 8: 报告分析       → test-report-analyzer
Step 9: 飞书发布       → lark-report-publisher（默认执行）
[Tracker: finish]      → 记录结果 + 写入历史数据
```

**关键变更**：Step 3（测试方案设计）是整个工作流的战略核心和强制审阅门控点。测试方案通过飞书发送给用户审阅，**用户确认通过后才继续后续步骤**。

**可选步骤**：Step 10（Locust 压测）为可选步骤，由测试方案中 `strategy.load_test.enabled` 字段决定是否执行。位于 Step 7（批量执行）之后、Step 8（报告分析）之前。

### 与 `full-process-testing` 组合入口的关系

- **需求轨**与本编排 **Step 1～4 一致**：Step 4 先按 **`test-case-design`** 产出 **`03_test_cases.md`**（七层级），再结构化为 **`03_test_cases.json`**；**可选**在 JSON 符合入参时调用 **`case_exporter.py`** 生成 `.xlsx` / `.xmind`。
- **增量覆盖率轨（B轨）**：在 Step 1～4 期间并行执行 **`incremental-coverage-test-generator`**，生成 `03_cases_from_coverage.json`。
- **【强制合并】Step 4.5**：无论B轨是否存在，必须通过 **`case-merger`** 将 `03_test_cases.json` 与 `03_cases_from_coverage.json`（如存在）融合为 **`03_test_cases_merged.json`**。这是生成自动化代码的**前置强制步骤**。
- **Step 4.6 自动化代码生成**：必须以 **`03_test_cases_merged.json`** 为输入，生成 pytest 测试脚本。
- **后续步骤**：Step 5（Query 生成）也以 **`03_test_cases_merged.json`** 为输入，确保 Query 覆盖合并后的完整用例集。

## 产物目录结构

所有中间产物和最终交付物统一存放在 `test_artifacts/` 目录下，按需求中文名称隔离：

```
test_artifacts/
└── {project_name}/
    ├── 00_user_test_plan.md           # 用户测试方案（如有提供）
    ├── 01_requirement_analysis.json   # Step 1: 需求分析报告
    ├── 02_test_points.json            # Step 2: 测试要点矩阵
    ├── 02.5_test_plan.md              # Step 3: 测试方案文档（Markdown + Mermaid）
    ├── 02.5_test_plan.json            # Step 3: 测试方案结构化数据（供下游消费）
    ├── 03_test_cases.md               # Step 4: 七层级用例设计（test-case-design）
    ├── 03_test_cases.json             # Step 4: 结构化用例（主产物，JSON）
    ├── 03_test_cases.xlsx             # Step 4: 可选，case_exporter 兼容时
    ├── 03_test_cases_by_category.xmind # Step 4: 测试用例集（增值产物，XMind 按分类）
    ├── 03_test_cases_by_priority.xmind # Step 4: 测试用例集（增值产物，XMind 按优先级）
    ├── 03_cases_from_coverage.md      # （可选）增量覆盖率轨：平台 scenarios_content 原文
    ├── 03_cases_from_coverage.json   # （可选）增量轨结构化，供 case-merger
    ├── 03_test_cases_merged.json      # Step 4.5: 【强制】双轨融合后的用例集
    ├── 03_test_cases_merged.xlsx      # Step 4.5: 【可选】双轨融合 Excel
    ├── 04_code_generation_log.json    # Step 4.6: 自动化代码生成日志
    ├── 04_queries.json                # Step 5: Query列表
    ├── 05_judge_config.json           # Step 6: 裁判模型配置
    ├── 06_batch_test.py               # Step 7: 执行脚本
    ├── 07_test_results.xlsx           # Step 7: Excel测试结果
    ├── 07_test_results_raw.json       # Step 7: 原始响应（cursor 裁判模式）
    ├── 10_locust_script.py            # Step 10: Locust 压测脚本（可选）
    ├── 11_load_test_results/          # Step 10: Locust 原始结果目录（可选）
    │   ├── {scenario}_stats.csv       #   各场景请求统计
    │   ├── {scenario}_stats_history.csv #   时间序列统计
    │   ├── {scenario}_failures.csv    #   失败详情
    │   └── {scenario}_report.html     #   Locust HTML 报告
    ├── 12_load_test_report.md         # Step 10: 压测分析报告（可选）
    ├── 12_load_test_report.json       # Step 10: 压测结构化数据（可选）
    ├── 08_test_report.md              # Step 8: 测试报告
    └── 09_timing.json                 # Tracker: 本次运行的计时与结果摘要
```

**历史数据文件**（跨运行累积）：
```
test_artifacts/
└── .history/
    └── test_runs.jsonl                # 所有历史运行的摘要记录（一行一条）
```

每个 Step 完成后，将 JSON 输出写入对应的产物文件，确保可追溯和可复用。

## 执行规则

### 顺序执行，逐步推进

每个 Step 必须在前一个 Step 完成并通过质量检查后才能开始。Step 3（测试方案设计）额外要求**用户飞书审阅通过**后才能继续。

### 数学计算 Python 验证（全局强制）

**涉及数学计算、数字运算的验证，全流程严禁由 LLM 直接心算或推理，必须通过 Python 脚本执行精确计算。** 此规则适用于所有 Step，包括但不限于：

- **Step 6（裁判模型构建）**：Judge Prompt 必须包含计算验证规范，`calculation_error` 问题类型严重度为 critical
- **Step 7（批量执行）**：对 AI Agent 响应中包含的数字运算结果，裁判评分时必须先用 Python 计算验证，再给出评分
- **Step 8（报告分析）**：报告中的统计数据（通过率、平均分、偏差百分比等）必须由 Python 计算，不由 LLM 推理

触发场景：涨跌幅、手续费、收益率、金额换算、盈亏计算、杠杆保证金、统计汇总等涉及数字运算的响应。

### 上下文传递

每个 Step 的输出以 JSON 代码块形式在上下文中传递，同时写入产物文件：

| Step | 输入来源 | 输出产物 | 产物文件 |
|------|---------|---------|---------|
| 0 | 用户提供的测试方案（可选） | 用户测试方案文档 | 00_user_test_plan.md |
| 1 | 用户提供的链接/文档 | 需求分析报告 | 01_requirement_analysis.json |
| 2 | Step 1 输出 + 用户测试方案 | 测试要点矩阵（融合） | 02_test_points.json |
| 3 | Step 1 + Step 2 输出 | 测试方案（Markdown + JSON） | 02.5_test_plan.md + 02.5_test_plan.json |
| 4 | Step 2 + Step 3（已审阅） | 用例设计 MD + 结构化 JSON + 可选导出 | 03_test_cases.md + 03_test_cases.json + 可选 .xlsx / .xmind |
| 4.5 | Step 4 输出 + B轨（如存在） | 【强制】合并用例集 | 03_test_cases_merged.json |
| 4.6 | Step 4.5 输出 | pytest 测试脚本 | test_cases/test_*.py + 04_code_generation_log.json |
| 5 | Step 4.5 输出 + Step 3 覆盖策略 | Query 列表 | 04_queries.json |
| 6 | Step 1 + Step 3 裁判策略 | 裁判模型配置 | 05_judge_config.json |
| 7 | Step 5 + Step 6 + API 配置 | Excel 结果 | 06_batch_test.py + 07_test_results.xlsx |
| 10 | Step 7 API 配置 + Step 3 压测策略 | 压测报告（可选） | 10_locust_script.py + 12_load_test_report.md |
| 8 | Step 7 + Step 10（如有）+ Step 3 准出标准 | 测试报告 | 08_test_report.md |

### 质量门控

每个 Step 完成后，检查输出是否满足质量要求：

**Step 1 门控**: 需求分析报告是否包含 features、tech_changes、constraints
**Step 2 门控**: 测试要点数量 > 0，每个 feature 至少关联 2 个测试点
**Step 3 门控**: 测试方案包含完整 10 章节 + Mermaid 图 + 飞书审阅通过（用户确认或超时自动通过）
**Step 4 门控**: **`03_test_cases.md`** 符合 **test-case-design** 七层级规范（禁止表格用例）；**覆盖率分析**对需求/技术方案/测试对象分析可测项 **100% 覆盖**（见 test-case-design）；**`03_test_cases.json`** 结构化后满足下游：`test_steps` / `expected_result` / `pass_criteria` / `test_data` 等必填字段齐全，P0 要点至少 3 条用例；**推荐**保留 `traceability_matrix` 或与 test-case-design 覆盖说明等价；**可选** `case_exporter` 导出成功则记录状态，失败不阻塞进入 Step 5
**Step 5 门控**: Query 总数 >= 测试用例数，包含多种表达方式（口语/简略/带金额/中英混合等）+ 多轮对话链 + 对抗性 query
**Step 6 门控**: 裁判 D1-D4 维度权重之和为 1.0，包含品牌规则和 Judge Prompt，issue_types 包含 calculation_error 且 Judge Prompt 包含数学计算 Python 验证规范
**Step 7 门控**: Excel 文件已生成，所有 query 有执行结果，涉及数学计算的响应均有 Python 验证结果（计算验证列非空）
**Step 10 门控**（可选）: 所有配置的压测场景执行完成，压测报告包含吞吐量/响应时间/错误率分析，准出标准逐项有判定结果
**Step 8 门控**: 报告包含 7 个完整章节，有明确上线结论

### 子 Agent 调度策略

**串行依赖链**: Step 1 → Step 2 → Step 3（飞书审阅）→ Step 4
**可并行步骤**: Step 5 和 Step 6 可以并行（Step 5 依赖 Step 4，Step 6 依赖 Step 1+3，互不依赖）
**串行收敛**: Step 7 依赖 Step 5 + Step 6 → Step 8 依赖 Step 7

```
Step 1 (串行)
  ↓
Step 2 (串行)
  ↓
Step 3 (串行 + 飞书审阅门控)
  ↓
Step 4 (串行) → Step 4.5 (串行) → Step 4.6 (串行)
  ↓
Step 5 ──┐
         ├── Step 7 (串行) → [Step 10 可选] → Step 8 (串行) → Step 9 (串行)
Step 6 ──┘
```

**关键变更**：Step 4 后新增 **Step 4.5（双轨合并）** 和 **Step 4.6（自动化代码生成）**，均为**串行强制执行**。合并后的 `03_test_cases_merged.json` 是后续所有步骤（Query生成、自动化代码）的唯一输入源。

**Step 5～9 强制执行**：在用例（Step 4.5 合并后）完成后，**必须**依次完成 Query/裁判准备、批量执行、报告分析与飞书发布/通知。**不得**在仅产出 `03_test_cases.md` / `03_test_cases.json` 后结束任务。Step 10（Locust）仍为**可选**。

## 完整执行流程

### Phase 1: 初始化

**1a. 启动时间追踪：**

在创建产物目录后立即初始化计时器：
```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py start \
  --run-id "{project_name}" \
  --project "{project_name}"
```

1. 读取 `.cursor/skills/config/mcp-config.json` 配置
2. 检查 Feishu-MCP 服务是否可用（如用户提供了 Lark 链接）
3. **获取用户飞书身份（用于个人消息通知）：**
   - 配置加载顺序：先读 `mcp-config.json`（共享），再用 `mcp-config.local.json`（本地）覆盖
   - 检查合并后的 `lark_notify.receive_id` 是否已有 open_id（本地配置中）
   - 如果为空且 `lark_notify.enabled` 为 true：
     - 当飞书 MCP 触发 OAuth 用户授权登录时，从授权结果中提取用户 open_id
     - 若无法从 OAuth 获取，询问用户提供飞书注册邮箱或手机号
     - 调用 `lookup_user_open_id()` 查找 open_id 并自动保存到 `mcp-config.local.json`（不污染共享配置）
   - 后续所有飞书通知均发送个人消息而非群组
4. 向用户收集必要信息：
   - Lark 需求文档链接（必选）
   - Lark 技术文档链接（必选）
   - Figma 设计稿链接（可选）
   - AI Agent API 接口信息（可在此阶段或 Step 7 前提供）
   - **用户测试方案**（可选，见下方说明）
5. **提取需求名称作为 project_name（严格要求）：**
   - 用户提供需求文档链接后，**必须**通过 Feishu MCP 的 `get_feishu_document_info` 获取文档的真实标题
   - 将文档真实标题作为 `project_name`，如「搜索意图识别小模型方案」「Gate AI 架构升级」
   - **禁止**使用 API 路径名、技术代号或自动生成的英文缩写（如 `search_summary_crypto`）作为 project_name
   - 如果 Feishu MCP 不可用，**直接询问用户**提供需求的中文名称
   - `project_name` 贯穿全流程：产物目录命名、`01_requirement_analysis.json`、飞书文档标题、飞书通知消息
   - 飞书消息中显示为：`项目「搜索意图识别小模型方案」测试已全部完成`
6. 确认测试范围和目标
7. 创建产物目录：`test_artifacts/{project_name}/`

**关于用户测试方案：** 用户可以提供自己编写的测试方案（测试计划、测试点清单、测试用例等）。支持以下任一方式提供：
- Lark 文档链接（通过 Feishu-MCP 读取）
- 直接粘贴文本内容
- 本地文件路径

如果用户提供了测试方案，将其保存为 `00_user_test_plan.md` 存入产物目录，并在后续 Step 2/3/4 中作为融合基准。AI 自动生成的测试要点、用例、Query 将与用户方案进行合并，确保用户方案中的每个测试点都被覆盖，同时补充 AI 识别出但用户方案中缺少的测试点。

**关于 API 接口信息：** 如果用户在初始化时就提供了 API 信息（curl 命令、接口地址等），记录到上下文中供 Step 7 使用。如果未提供，在 Step 1 需求分析完成后，检查文档中是否包含接口信息。如果文档中也没有，将在 Step 7 前主动向用户收集（推荐提供 curl 命令）。

### Phase 2: 需求解读 (Step 1)

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase requirement_analysis --action start
```

调用 `requirement-analyzer` skill：
- 传入用户提供的文档链接/内容
- 获取结构化需求分析报告
- 将报告写入 `01_requirement_analysis.json`
- **门控检查**: 报告 JSON 结构完整

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase requirement_analysis --action end
```

### Phase 3: 测试规划 (Step 2 → Step 3 → Step 4)

Phase 3 包含三个串行步骤，其中 **Step 3 是审阅门控点**（5 分钟未回复自动通过）：

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase test_planning --action start
```

#### Phase 3a: 测试要点分析 (Step 2)

调用 `test-point-analyzer` skill → 写入 `02_test_points.json`
- 如果存在 `00_user_test_plan.md`，传入该文档内容，要求与 AI 分析的测试要点融合
- **门控检查**: 测试要点覆盖所有 features + 用户测试方案中的所有测试点

#### Phase 3b: 测试方案设计 (Step 3) ⭐ 核心步骤

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase test_plan_design --action start
```

调用 `test-plan-designer` skill，传入：
- `01_requirement_analysis.json`（需求分析报告）
- `02_test_points.json`（测试要点矩阵）
- `00_user_test_plan.md`（用户测试方案，如有）

**test-plan-designer 执行流程：**

1. **上下文加载**：读取需求分析和测试要点，计算测试复杂度
2. **策略设计**：制定测试类型、覆盖策略、裁判模型策略
3. **环境规划**：设计测试环境和测试数据
4. **风险评估**：技术风险 + AI 特有风险
5. **准入准出标准**：定义 Entry/Exit Criteria 和上线决策矩阵
6. **Mermaid 工作流图**：绘制当前需求的完整测试工作流
7. **文档生成**：输出 `02.5_test_plan.md`（10 章完整文档）+ `02.5_test_plan.json`（结构化数据）
8. **飞书发送 + Lark 通知（必须）**：调用 `lark_publisher.py` 发布文档并自动发送审阅通知

**飞书发送（必须执行，不可跳过）：**

测试方案文档生成后，**必须**执行以下命令发布到飞书并通知用户审阅：

```bash
python .cursor/skills/lark-report-publisher/scripts/lark_publisher.py \
  --report {artifacts_dir}/02.5_test_plan.md \
  --project "{project_name}" \
  --domain "{lark_domain}" \
  --title "{project_name} 测试方案 v1.0" \
  --doc-type plan
```

> `--doc-type plan` 确保通知文案为"测试方案待审阅"，不会误显示为"测试报告"。

脚本会自动：① 创建飞书文档 → ② 发送 Lark 个人消息通知用户审阅（含方案文档链接）

9. **等待审阅**：等待用户回复，超时自动通过

**审阅门控规则（含超时自动通过）：**

| 用户回复 | 处理方式 |
|----------|---------|
| 「通过」 | 更新 approval.status → approved，继续 Phase 3c |
| 「修改」+ 修改意见 | 修订方案 → 重新发飞书 → 再次等待审阅（超时计时重置） |
| 「终止」 | 终止整个测试流程，保存当前产物 |
| 超时未回复（默认 5 分钟） | 自动视为通过，approval.status → auto_approved，发飞书通知后继续 |

超时时间从 `mcp-config.json` 的 `test_plan_review.approval_timeout_seconds` 读取（默认 300 秒）。

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase test_plan_design --action end
```

#### Phase 3c: 用例设计 (Step 4)

仅当 Step 3 审阅通过后执行。

1. **按 `test-case-design` 编写** → 落盘 **`03_test_cases.md`**（七层级 Markdown，禁止表格描述用例；覆盖率须满足该规范中对需求/技术方案/测试对象分析的 **100% 覆盖** 要求）。
2. **主 Agent 结构化为 JSON** → **`03_test_cases.json`**（字段须满足 **Step 5 `query-generator`**、`case-merger`**、**`test-script-generation`** 等下游消费；可与历史 test-case-writer 产出 Schema 对齐以便工具链兼容）。
3. **可选导出**：若 JSON 符合 **`test-case-writer/scripts/case_exporter.py`** 入参，可调用生成 **`.xlsx` / `.xmind`**（失败不阻塞主流程）。

传入内容（设计阶段）：
- `02_test_points.json`（测试要点矩阵）
- `02.5_test_plan.json`（覆盖策略）
- `01_requirement_analysis.json`（需求上下文）
- `00_user_test_plan.md`（用户测试方案，如有）

**门控检查**：
- **MD**：标题层级与 **test-case-design** 一致，无违规列表/表格用例
- **JSON**：用例含 `test_steps`、`expected_result`（含 `validation_type`）、`pass_criteria`、`test_data`；P0 测试点至少 3 条用例，P1 至少 2 条；用户方案测试点覆盖率 100%（如有）
- **推荐**：`traceability_matrix` 或与 test-case-design 覆盖说明等价，确保验收条目可回溯
- **导出**：记录 case_exporter 成功/失败，失败不阻塞进入 Step 5

#### Phase 3d: 双轨用例合并 (Step 4.5) 【强制】

**无论是否启用增量覆盖率轨，此步骤为强制执行。**

**执行条件判断**：
1. 检查 `03_cases_from_coverage.json` 是否存在（B轨产物）
2. 若存在 → 执行合并；若不存在 → 将 `03_test_cases.json` 复制为 `03_test_cases_merged.json`

**合并流程**：
```bash
python .cursor/skills/full-process-testing/case-merger/scripts/merge_test_cases.py \
  -r {artifacts_dir}/03_test_cases.json \
  -c {artifacts_dir}/03_cases_from_coverage.json \
  -o {artifacts_dir}/03_test_cases_merged.json
```

**合并策略**：
- 去重：基于 `case_id` + `api_endpoint` + 核心参数进行相似度匹配
- 优先级：需求轨用例优先保留，B轨补充用例作为增量追加
- 冲突处理：相同功能点的用例，保留需求轨描述，合并B轨的覆盖率元数据到 `strategy_fields.coverage`

**门控检查**：
- `03_test_cases_merged.json` 必须存在且结构完整
- 合并后用例数 >= 需求轨原有用例数（确保无丢失）
- 若B轨存在，记录合并统计：`total_from_requirement`、`total_from_coverage`、`duplicates_removed`、`final_count`

**后续步骤依赖**：
- **Step 5 (Query生成)**：使用 `03_test_cases_merged.json` 作为输入
- **Step 4 自动化代码生成**：使用 `03_test_cases_merged.json` 作为输入（见 Phase 3e）

#### Phase 3e: 自动化代码生成 (Step 4.6) 【基于合并后用例】

**输入源**：必须使用 **`03_test_cases_merged.json`**（而非单独的 `03_test_cases.json` 或 `03_cases_from_coverage.json`）

**执行流程**：
1. **发现业务代码风格**：扫描 `test_cases/` 目录，读取最近修改的测试脚本作为参考
2. **知识库增强**：API 模式匹配、命名规范推荐（如知识库可用）
3. **调用 `test-script-generation`**：基于合并后的用例集，按业务工作区代码风格生成 pytest 测试代码
   - 根据用例类型选择对应规范（API / 集成 / E2E / 转自动化）
   - 遵循 `ai-autonomous-testing-workflow` 完整流程
   - 严格对齐业务工作区现有代码风格（装饰器、命名、断言等）

**输出产物**：
- `test_*.py` 测试脚本（业务仓库 `test_cases/` 目录）
- `04_code_generation_log.json`（生成日志，含参考文件、风格摘要）

**门控检查**：
- 生成的 `.py` 文件数 >= 1
- 代码风格与参考文件一致
- 所有 P0 用例均有对应的测试函数（或标记为 skip 待实现）

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase test_planning --action end
```

### Phase 4: 执行准备 (Step 5 + Step 6 并行)

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase query_generation --action start
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase judge_building --action start
```

并行调用（使用 Task 工具）：

1. `query-generator` skill → 写入 `04_queries.json`
   - 从 `02.5_test_plan.json` 读取覆盖策略中各优先级的 query_variants 和 adversarial_ratio
   - 按改写规则生成多种表达（标准/口语/简略/带金额/中英混合/错别字/不完整指令）
   - 覆盖需求涉及的 Gate 业务场景（现货/合约/余币宝/理财/定投/网格等）
   - 按多轮对话策略生成追问链（锚点追问/上下文指代/省略追问/矛盾检测等）
   - 包含对抗性 query（注入/竞品引导/错误拒绝诱导等）

2. `judge-model-builder` skill → 写入 `05_judge_config.json`
   - 加载 `gate_ai_judge_rules.md` 品牌规则（身份、风格、红线、场景分类、D1-D4 维度、问题类型）
   - 从 `02.5_test_plan.json` 读取 `strategy.judge` 中的裁判维度和权重
   - 读取 `mcp-config.json` 中的 `judge_llm.mode` 确定裁判模式
   - Judge Prompt 必须完整嵌入品牌调性、硬性红线、场景评估松紧度和需求业务规则
   - 输出包含 D1-D4 维度（1-5分制）、场景分类、问题类型表、Prompt 模板和 few-shot 示例

**门控检查**: 两者都完成后，分别记录结束时间，进入 Phase 5

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase query_generation --action end
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase judge_building --action end
```

### Phase 5: 批量执行 (Step 7)

**前置检查 1 - API 接口信息收集：**

在调用 batch-test-executor 之前，先确认 API 配置是否就绪：

1. **检查上下文**: 用户是否已在 Phase 1 或对话中提供过 API 信息
2. **检查需求文档**: `01_requirement_analysis.json` 的 `api_discovery.status` 或 `tech_changes` 中是否有接口信息
3. **主动收集**: 如果以上都没有，主动向用户发起收集：
   - 优先请求用户提供 curl 命令（最高效，一个 curl 命令即可自动解析出全部配置）
   - 也支持用户直接描述接口地址、请求格式等
   - 或提供 Postman/接口文档链接

**前置检查 2 - 裁判模式确认：**

从 `02.5_test_plan.json` 的 `strategy.judge.recommended_mode` 读取推荐模式，与 `mcp-config.json` 的 `judge_llm.mode` 交叉确认：

| 模式 | 裁判执行方 | 适用场景 |
|------|-----------|---------|
| `api`（默认） | GPT-5-2（Higress 网关） | 大批量 query（>50），需要高效并发评分 |
| `cursor` | Cursor Agent 自身 | 精细评判、需要深度需求上下文、query 较少（<=50） |

如果用户未明确指定模式，优先使用测试方案中的推荐模式。

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase batch_execution --action start
```

调用 `batch-test-executor` skill：
- 传入已收集的 API 配置（或由 batch-test-executor 内部从 curl 解析）
- 从配置文件读取裁判 LLM 配置和模式
- 生成执行脚本 → 写入 `06_batch_test.py`
- 执行脚本收集响应 → 写入 `07_test_results.xlsx`
- API 模式：脚本内自动调用 GPT-5-2 评分
- Cursor 模式：脚本仅收集响应，另输出 `07_test_results_raw.json`，由 Cursor Agent 读取后逐条裁判评分，再回填 Excel
- **门控检查**: Excel 文件存在且所有 query 都有评分结果

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase batch_execution --action end
```

### Phase 5.5: Locust 压测 (Step 10，可选)

**条件判断：** 读取 `02.5_test_plan.json` 中 `strategy.load_test.enabled` 字段：

| 条件 | 行为 |
|------|------|
| `load_test.enabled` 为 `true` | 执行压测流程 |
| `load_test.enabled` 为 `false` 或不存在 | 跳过，直接进入 Phase 6 |
| 用户主动要求压测 | 即使测试方案未配置也执行 |

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase load_testing --action start
```

调用 `locust-load-tester` skill，执行流程：

1. **复用 API 配置**：从 Step 7 的 `06_batch_test.py` 中提取 API 接口信息（base_url、headers、body_template）
2. **读取压测策略**：从 `02.5_test_plan.json` 的 `strategy.load_test.scenarios` 获取场景列表
3. **生成 Locust 脚本**：
   ```bash
   python .cursor/skills/locust-load-tester/scripts/locust_generator.py \
     --api-config '{api_config_json}' \
     --queries-file {artifacts_dir}/04_queries.json \
     --scenarios '{scenarios_json}' \
     --output {artifacts_dir}/10_locust_script.py
   ```
4. **执行压测**：
   ```bash
   python .cursor/skills/locust-load-tester/scripts/locust_runner.py \
     --locustfile {artifacts_dir}/10_locust_script.py \
     --results-dir {artifacts_dir}/11_load_test_results \
     --scenarios '{scenarios_json}'
   ```
5. **分析结果**：
   ```bash
   python .cursor/skills/locust-load-tester/scripts/load_report_analyzer.py \
     --results-dir {artifacts_dir}/11_load_test_results \
     --test-plan {artifacts_dir}/02.5_test_plan.json \
     --output-md {artifacts_dir}/12_load_test_report.md \
     --output-json {artifacts_dir}/12_load_test_report.json \
     --project-name "{project_name}"
   ```
6. **门控检查**：压测报告生成且准出标准逐项有判定结果

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase load_testing --action end
```

### Phase 6: 报告输出 (Step 8)

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase report_analysis --action start
```

调用 `test-report-analyzer` skill：
- 分析 Excel 结果
- 从 `02.5_test_plan.json` 读取准出标准和上线决策矩阵
- 基于测试方案中的 Exit Criteria 进行达标判定
- 如果存在 `12_load_test_report.json`（Step 10 执行了压测），将压测结果纳入报告：
  - 在报告中增加"压测结果"章节
  - 将压测准出标准对照结果纳入总体准出判定
  - 在上线建议中综合功能测试和压测结果
- 生成 Markdown 测试报告 → 写入 `08_test_report.md`
- 报告中标注使用的裁判模式和裁判模型
- 报告中包含各阶段耗时统计（读取 `09_timing.json`）
- 报告中包含与测试方案准出标准的对照分析
- **门控检查**: 报告包含完整章节和上线结论

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase report_analysis --action end
```

### Phase 7: 飞书文档发布 (Step 9，**必须执行**)

测试报告生成后，**必须尝试**发布到飞书并发送通知（无需询问用户是否发布）。若飞书凭证未配置（`lark_publish.enabled` 为 false 或 `feishu_mcp` 缺项）或 API 调用失败：**不得**静默跳过；须在 `08_test_report.md`、运行摘要及 **lark-notifier**（若可用）中**明确记录原因与待补发项**，并引导用户补全配置后重试。

**执行条件判断：**
1. 读取 `mcp-config.json` 的 `lark_publish.enabled`
2. 检查 `feishu_mcp.feishu_app_id` 和 `feishu_mcp.feishu_app_secret` 是否已配置
3. 如果以上都满足 → **直接发布**（不询问）
4. 如果凭证缺失或发布失败 → **记录阻塞原因**，完成 Step 9 流程中可本地完成的部分（如生成待发布 Markdown 路径说明），并在通知中提示用户配置

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase lark_publish --action start
```

调用发布脚本（**一个命令完成文档发布 + Excel 上传 + Lark 通知**）：

```bash
python .cursor/skills/lark-report-publisher/scripts/lark_publisher.py \
  --report {artifacts_dir}/08_test_report.md \
  --project "{project_name}" \
  --domain "{lark_domain}" \
  --doc-type report \
  --plan-url "{plan_doc_url}"
```

> **重要**：
> - `--doc-type report`：通知中展示测试结果摘要（通过率、bug 数、耗时、延迟、评分）
> - `--plan-url`：关联测试方案文档链接（Phase 3b 发布测试方案时记录的 URL）
> - `--excel` 可省略，脚本自动检测同目录 `07_test_results.xlsx` 并上传
> - 脚本自动读取同目录 `09_timing.json` 提取测试结果数据
> - 通知标题根据通过率自动判定 ✅通过 / ❌未通过

脚本自动完成：
1. 创建飞书文档，将 Markdown 测试报告转换为飞书富文本
2. **表格列宽自适应**：根据内容自动计算每列宽度（中文 14px、英文 8px）
3. **Mermaid 图渲染**：自动检测 Mermaid 代码块，渲染为 PNG 图片嵌入文档
4. **高亮块（Callout）**：`> [!NOTE/WARNING/TIP]` 渲染为带颜色和图标的飞书高亮块
5. **自动检测并上传 Excel** 到飞书 Drive，获取可访问 URL
6. 大表格自动拆分（飞书 API 限制单表最多 9 行）
7. **自动读取 `09_timing.json`** 提取测试结果（通过率、bug 数、耗时、延迟、评分）
8. **自动发送 Lark 通知**：携带测试结果摘要 + 测试方案/报告/数据三个文档链接

**产出**: 脚本输出 JSON 结果，包含 `report_url`、`excel_url`、`excel_token`

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py phase --run-id "{run_id}" --phase lark_publish --action end
```

### Phase 8: 交付

向用户交付（所有文件都在产物目录中）：
1. 产物目录路径
2. 测试报告概要
3. 上线建议和改进清单
4. 飞书文档链接（如已发布）
5. 与测试方案准出标准的达标对照

**飞书完成通知：**

> Phase 7 的 `lark_publisher.py` 已自动发送发布通知（含文档链接和 Excel 链接），此处**无需再单独调用 `lark_notify.py`**。

**仅当 Phase 7 跳过或失败时**，才需要手动发送通知：

```bash
python .cursor/skills/lark-notifier/scripts/lark_notify.py \
  --title "AI测试流程 - 需求测试执行完成" \
  --items \
    "项目「{project_name}」测试已全部完成" \
    "总用例: {total}，通过: {passed}，未通过: {failed}，通过率: {rate}%" \
    "平均E2E延迟: {e2e_avg}ms，P95延迟: {e2e_p95}ms，TTFT均值: {ttft_avg}ms" \
    "发现 {issue_count} 个问题（{issue_summary}）" \
    "⚠️ 飞书文档发布失败，本地报告: {artifacts_dir}/08_test_report.md" \
  --level warning \
  --project "{project_name}" \
  --phase "全流程完成"
```

**记录运行结果并写入历史数据（必须）：**

通知发送前，从 `08_test_report.md` 提取测试结果数据，调用 tracker 的 finish 命令记录到历史：

```bash
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py finish \
  --run-id "{run_id}" \
  --total {total} --passed {passed} --failed {failed} \
  --bugs {bug_count} --p0 {p0} --p1 {p1} --p2 {p2} \
  --avg-latency {avg_latency} --avg-score {avg_score} \
  --judge-mode "{judge_mode}"
```

这一步会同时完成：
1. 记录本次运行的总耗时到 `09_timing.json`
2. 将运行摘要追加到 `test_artifacts/.history/test_runs.jsonl`（用于历史统计和复盘）

在飞书通知中附带本次测试耗时信息（总耗时从 `09_timing.json` 读取）。

**系统声音通知（macOS）：**

飞书消息发送后，同时通过系统铃声和 TTS 提醒用户：

```bash
afplay /System/Library/Sounds/Glass.aiff && say -v Tingting "需求测试完成，请查看测试报告"
```

## 中断与恢复

支持从中间步骤恢复执行（基于产物目录中已存在的文件）：

| 场景 | 恢复方式 |
|------|---------|
| 需要重新分析测试要点 | 读取已有的 01_requirement_analysis.json，从 Step 2 开始 |
| 需要重新设计测试方案 | 读取已有的 01/02 文件，从 Step 3 开始 |
| 需要重新编写用例 | 读取已有的 02.5_test_plan.json（需已审阅），从 Step 4 开始 |
| 需要重新合并用例 | 读取已有的 03_test_cases.json + 03_cases_from_coverage.json（如存在），从 Step 4.5 开始 |
| 需要重新生成自动化代码 | 读取已有的 03_test_cases_merged.json，从 Step 4.6 开始 |
| 需要重新生成 Query | 读取已有的 03_test_cases_merged.json，从 Step 5 开始 |
| 需要调整裁判标准 | 读取已有的 01 + 02.5 文件，从 Step 6 开始 |
| 需要重新执行测试 | 读取已有的 04/05 文件，从 Step 7 开始 |
| 需要重新执行压测 | 读取已有的 API 配置和 04_queries.json，从 Step 10 开始 |
| 需要重新分析报告 | 读取已有的 07_test_results.xlsx（+ 12_load_test_report.json），从 Step 8 开始 |
| 需要重新发布到飞书 | 读取已有的 08_test_report.md 和 07_test_results.xlsx，直接调用 lark_publisher.py 脚本 |

恢复时，告知用户将从哪个步骤开始，并从产物目录加载上游输出。

**特殊恢复场景 - 测试方案审阅中断：**
如果在 Step 3 等待审阅期间对话中断：
1. 检查 `02.5_test_plan.json` 中的 `approval.status`
2. 如果为 `"pending"` → 检查发送时间是否已超时，超时则自动标记为 auto_approved 并继续
3. 如果为 `"approved"` 或 `"auto_approved"` → 直接从 Step 4 恢复
4. 如果文件不存在 → 从 Step 3 重新开始

## 飞书消息通知策略

当流程需要用户补充信息或确认时，调用 `lark-notifier` skill 发送飞书**个人消息**给当前用户。通知是辅助渠道，不替代 Cursor 对话中的交互。

**用户 open_id 获取优先级：**

1. 本地配置 `mcp-config.local.json` 的 `lark_notify.receive_id` → 直接使用
2. 飞书 MCP OAuth 授权登录后获取 → 提取 open_id 并保存到本地配置
3. 询问用户飞书邮箱/手机号 → 调用 Contact API 查找 → 保存到本地配置

首次查找成功后 open_id 会自动持久化到 `mcp-config.local.json`（本地文件，不提交仓库），后续无需重复查找。每个用户独立存储，不会互相覆盖。

**触发通知的节点：**

| 阶段 | 触发条件 | 消息级别 | 通知内容 |
|------|---------|---------|---------|
| Phase 1 | 需要用户提供文档链接 | action | 列出需要的输入项 |
| Phase 3b | 测试方案待审阅 | action | 方案概要 + 飞书文档链接 + 操作指引 |
| Phase 3b | 方案修订后重新审阅 | action | 修改内容摘要 + 新版文档链接 |
| Phase 5 前置检查 | 文档中未找到 API 信息 | action | 请用户提供 curl 或接口信息 |
| Phase 5 前置检查 | 需确认裁判模式 | info | 推荐模式和原因 |
| Phase 5 执行中 | API 连续调用失败 | warning | 错误信息和可能原因 |
| Phase 8 | 全流程完成 | success | 测试概况和报告位置 |

**调用方式（个人消息）：**

首次使用（通过邮箱查找用户并自动保存 open_id）：
```bash
python .cursor/skills/lark-notifier/scripts/lark_notify.py \
  --user-email "user@example.com" \
  --title "消息标题" \
  --items "条目1" "条目2" \
  --level action \
  --project "{project_name}" \
  --phase "当前阶段"
```

后续使用（已保存 open_id，自动从配置读取）：
```bash
python .cursor/skills/lark-notifier/scripts/lark_notify.py \
  --title "消息标题" \
  --items "条目1" "条目2" \
  --level action \
  --project "{project_name}" \
  --phase "当前阶段"
```

**重要原则：**
- 默认发送个人消息（open_id），不发群组
- 通知发送失败不阻塞主流程
- 同一等待场景只通知一次，避免重复打扰
- 消息内容不包含 API Key 等敏感信息
- 通知发出后仍在 Cursor 中向用户展示同样的等待信息

## 异常处理

| 异常场景 | 处理策略 |
|----------|---------|
| Feishu-MCP 未运行 | 自动执行 start_feishu_mcp.sh 启动服务 |
| 文档获取失败 | 降级到手动粘贴，告知用户原因 |
| 门控检查不通过 | 提示具体缺失项，重新执行当前步骤 |
| 测试方案飞书创建失败 | 降级为本地 Markdown + Cursor 对话中展示方案摘要，在对话中等待审阅 |
| 测试方案审阅超时 | 超过 approval_timeout_seconds（默认 5 分钟）未回复，自动视为通过，发飞书通知后继续 |
| 用户终止测试方案 | 保存当前产物，终止整个流程 |
| API 调用失败 | 确认配置后重试，最多 3 次；连续失败时**发飞书通知** |
| 裁判评分异常 | 检查 LLM 配置，降级使用默认评分模板 |
| Step 4 Excel/XMind 导出失败 | 不阻塞主流程，JSON 主产物已完成即可继续 Step 5；记录失败原因，告知用户 |
| Step 7 Excel 生成失败 | 检查依赖安装，提供手动安装命令 |
| 飞书文档发布失败 | 自动重试 1 次；仍失败则记录错误，发 warning 级别飞书通知，不阻塞后续交付 |

## 历史数据与效率统计

所有通过该 skill 执行过的需求测试数据会自动留存在 `test_artifacts/.history/test_runs.jsonl`。

用户可随时查看历史统计：
```bash
# 查看所有历史运行列表
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py history

# 查看最近 5 次运行
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py history --last 5

# 生成完整统计报告（含效率趋势、阶段耗时分析）
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py stats -o test_artifacts/.history/stats_report.md

# 仅统计最近 10 次的趋势
python .cursor/skills/ai-test-orchestrator/scripts/test_tracker.py stats --last 10
```

统计报告包含：
- **总览**：累计测试次数、平均耗时、平均通过率、平均 Bug 数
- **运行明细表**：每次运行的关键指标
- **阶段耗时分析**：各阶段平均耗时和占比，定位瓶颈阶段
- **效率趋势**：首次 vs 最近一次耗时对比，效率提升百分比

## 注意事项

- 整个流程可能需要较长时间，每完成一个 Phase 向用户汇报进度和当前阶段耗时
- **数学计算验证（全局强制）**：在整个测试工作流中，所有涉及数学计算和数字运算的验证环节，必须通过 Python 脚本执行精确计算。严禁 LLM 直接心算或推理。此规则覆盖裁判评分、报告统计、结果分析所有阶段
- **Step 3（测试方案设计）是审阅门控点**，用户可主动确认或等待超时自动通过（默认 5 分钟）
- 测试方案中定义的覆盖策略、裁判 D1-D4 维度和准出标准是后续所有步骤的执行基准
- API Key 等敏感信息不要写入任何产物文件或飞书文档
- 如果测试用例数量很大（>100），建议分批执行
- 多轮对话 Query 需要按会话顺序执行，不能并发
- 每个 Step 的 JSON 输出都要用代码块包裹，确保上下文可解析
- 所有产物统一归档到 `test_artifacts/{project_name}/` 目录下
- **Step 5～9 必须跑完**；飞书发布与通知**必须尝试**，失败须在报告与摘要中留痕，不得视为流程已完整结束而不告知用户
- 每次运行结束必须调用 `test_tracker.py finish` 确保历史数据留存
