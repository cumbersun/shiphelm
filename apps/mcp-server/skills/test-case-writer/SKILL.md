---
name: test-case-writer
description: 测试用例编写skill（策略路由器）。根据需求类型自动检测或由用户指定，加载对应的策略模块（业务/接口/Skills/AI Agent/性能/优化），按专业方法论生成结构化测试用例。支持多类型组合。
---

# 测试用例编写 (Test Case Writer)

## 触发条件

当接收到 test-point-analyzer 输出的测试要点矩阵时激活。

## 架构说明

本 skill 采用**路由器 + 策略模块**架构：

```
SKILL.md（本文件）         → 路由器：类型检测、策略调度、统一输出、质量门控
strategies/
  strategy_business.md     → 业务需求用例策略
  strategy_api.md          → 接口需求用例策略
  strategy_skills.md       → Skills/MCP 需求策略
  strategy_ai_agent.md     → AI Agent 需求策略
  strategy_performance.md  → 性能需求策略
  strategy_optimization.md → 用例优化策略
```

路由器负责统一调度，各策略模块定义独立的设计技术、用例模板和覆盖要求。

## 输入要求

### 必选输入

| 输入项 | 来源 | 说明 |
|--------|------|------|
| `02_test_points.json` | test-point-analyzer | 测试要点矩阵（含 `test_points` 列表） |
| `01_requirement_analysis.json` | requirement-analyzer | 需求分析报告（理解业务上下文） |

### 可选输入

| 输入项 | 来源 | 说明 |
|--------|------|------|
| `02.5_test_plan.json` | test-plan-designer | 测试方案中的覆盖策略和裁判策略 |
| `00_user_test_plan.md` | 用户提供 | 用户自有测试方案（融合基准） |
| `03_test_cases.json`（已有） | 历史产物 | 仅「用例优化」策略需要 |

## 工作流程

### Step 1: 输入加载与需求类型检测

#### 1.1 加载上游产物

```python
# 必须加载
test_points = load("02_test_points.json")["test_point_matrix"]["test_points"]
requirement  = load("01_requirement_analysis.json")

# 按需加载
test_plan    = load("02.5_test_plan.json")      # 如存在
user_plan    = load("00_user_test_plan.md")      # 如存在
```

#### 1.2 自动推断需求类型

从 `01_requirement_analysis.json` 和 `02.5_test_plan.json` 中提取信号：

| 检测信号 | 推断类型 | 置信度规则 |
|----------|---------|-----------|
| `features` 含业务流程描述、用户故事、验收标准涉及状态变化 | `business` | features 中 > 50% 为业务流程型 → 高 |
| `tech_changes` 含 `type: "api_change"`，有 endpoint/参数/响应结构定义 | `api` | 有明确的 API 接口描述 → 高 |
| features 涉及 MCP 工具、Skill 集成、工具可用性验证 | `skills` | 提及 MCP/tool/skill 关键词 → 高 |
| features 涉及 AI 回答质量、意图识别、对话能力、LLM 输出评估 | `ai_agent` | 涉及 query-response 评判 → 高 |
| `constraints.performance` 有 SLA 指标（响应时间/并发/吞吐量） | `performance` | 有数值化 SLA 目标 → 高 |
| 用户明确说「优化现有用例」或已有 `03_test_cases.json` 且要求改进 | `optimization` | 用户意图驱动 → 高 |

一个需求可以同时命中多个类型（如「业务需求 + 接口需求」）。

#### 1.3 用户确认（混合模式）

向用户展示检测结果并请求确认：

```
根据需求分析，检测到以下测试类型（可多选组合）：

  [1] 业务需求 ✓ (置信度: 高)  — 场景法/状态迁移/判定表
  [2] 接口需求 ✓ (置信度: 中)  — 参数矩阵/等价类/边界值
  [3] Skills/MCP 需求           — 工具可用性/数据校验/链路
  [4] AI Agent 需求             — 意图识别/幻觉/一致性/对抗
  [5] 性能需求                  — SLA 验证/负载曲线/退化检测
  [6] 用例优化                  — 缺口分析/去重/风险调整

请确认或调整（输入序号，多选用 + 连接，如 "1+2"）：
```

**规则**：
- 用户确认后锁定类型，不再变更
- 如用户直接在对话中指定了类型（如"这是接口测试"），跳过自动检测直接使用
- 至少选择一种类型

### Step 2: 加载对应策略文件

根据确认的类型列表，依次读取策略文件：

```python
for req_type in confirmed_types:
    strategy = read(f"strategies/strategy_{req_type}.md")
    # 按策略中定义的工作流程执行用例生成
```

如果是多类型组合，按以下优先级顺序加载和执行：
1. `business` → 2. `api` → 3. `skills` → 4. `ai_agent` → 5. `performance` → 6. `optimization`

### Step 3: 按策略执行用例生成

对每个已加载的策略，按其内部定义的工作流程执行：

1. **策略初始化**: 读取策略的适用范围，筛选出属于该策略的测试点子集
2. **设计技术选择**: 按策略定义的方法论对每个测试点选择设计技术
3. **用例生成**: 按策略的模板和覆盖要求逐点生成用例
4. **策略自检**: 执行策略内定义的专项检查清单

每条用例必须标注 `requirement_type` 和 `strategy` 字段，标明来源策略。

### Step 4: 用户方案融合（如有）

当产物目录中存在 `00_user_test_plan.md` 时：

1. **提取用户用例**: 从用户方案中提取测试场景和预期结果
2. **逐条对照**: 将用户用例与策略生成的用例匹配
3. **融合规则**:

| 对照结果 | 处理方式 |
|----------|---------|
| 完全匹配 | 保留策略版本，标记 `from_user_plan: true`，合并用户更具体的描述 |
| 部分匹配 | 合并为一条取更全面的描述，标记 `from_user_plan: true` |
| 仅用户方案有 | 新增，按最匹配的策略格式补充标准字段，标记 `from_user_plan: true` |
| 仅策略生成有 | 保留，标记 `from_user_plan: false` |

4. **覆盖验证**: 用户方案中的每个验证点必须有对应用例，覆盖率 100%

### Step 5: 多策略融合（多类型组合时）

当选择了多个策略类型时，对各策略产出的用例集执行融合：

1. **去重**: 如果不同策略为同一个 `test_point_id` 生成了高度相似的用例，合并保留覆盖更全面的那条
2. **交叉补充**: 检查是否存在跨策略的覆盖缺口（如接口策略验证了参数正确性，但缺少该接口在业务流程中的 E2E 验证）
3. **优先级校准**: 多策略场景下重新审视优先级分配，确保 P0 不膨胀

### Step 6: 需求追踪矩阵（RTM）

生成完整的可追溯性矩阵，证明覆盖无遗漏：

```json
{
  "traceability_matrix": [
    {
      "feature_id": "F001",
      "feature_name": "功能名称",
      "acceptance_criteria": "验收标准文本",
      "test_point_ids": ["TP001", "TP002"],
      "case_ids": ["TC-BIZ-001", "TC-BIZ-002", "TC-API-001"],
      "covered": true
    }
  ]
}
```

**硬性要求**:
- 每个 `feature` 的每条 `acceptance_criteria` 至少映射 1 条用例
- 每个 `test_point` 至少映射 1 条用例
- `covered` 全部为 `true`（否则补充用例直到 100%）

### Step 7: 质量门控

#### 7.1 通用检查（所有策略必须通过）

- [ ] 所有用例的 `test_steps` 字段非空且至少 2 个步骤
- [ ] 所有用例的 `expected_result` 字段非空且包含 `validation_type`
- [ ] 所有用例的 `pass_criteria` 字段非空
- [ ] 所有用例的 `test_data` 字段非空
- [ ] 所有用例的 `design_technique` 字段已标注
- [ ] 每个 `test_point_id` 至少有 1 条对应用例
- [ ] `traceability_matrix` 覆盖率 100%
- [ ] P0 测试点至少 3 条用例（正向 + 反向 + 边界/场景）
- [ ] P1 测试点至少 2 条用例
- [ ] 用例之间无重复覆盖（去重检查）
- [ ] JSON 结构合法

#### 7.2 用户方案检查（如有）

- [ ] `from_user_plan: true` 的测试点都有对应用例
- [ ] 用户方案覆盖率 100%
- [ ] 用户方案中的预期结果被准确反映

#### 7.3 策略专项检查

每个策略文件内定义了专项检查清单，在此汇总执行。各策略的专项检查见对应的 `strategy_*.md` 文件。

#### 7.4 数学计算验证（全局强制）

涉及数学计算的预期结果（涨跌幅、手续费、收益率等），必须通过 Python 脚本验证，禁止 LLM 直接心算。

### Step 8: 输出测试用例集

以统一 JSON 结构输出到 `03_test_cases.json`，并导出为 Excel 和 XMind 格式。

**适用范围**：此步骤适用于**所有需求类型**（business/api/skills/ai_agent/performance/optimization），无论使用哪种策略或策略组合，均统一执行导出。导出脚本基于统一 JSON Schema 工作，自动兼容所有策略的 `strategy_fields` 和 `expected_result` 扩展字段。

**流程保障**：Excel/XMind 导出为**增值产物**，JSON 为**主产物**。导出脚本采用异常隔离机制，单格式导出失败不阻塞其他格式，也不影响主流程（JSON 已写入即视为 Step 8 核心完成）。

#### 8.1 JSON 输出（主产物）

输出结构化 JSON 到 `03_test_cases.json`：

```json
{
  "test_case_set": {
    "project_name": "项目名称",
    "requirement_types": ["business", "api"],
    "strategies_applied": ["strategy_business", "strategy_api"],
    "total_cases": 45,
    "coverage_summary": {
      "total_test_points": 20,
      "covered_test_points": 20,
      "coverage_rate": "100%",
      "by_priority": {"P0": 18, "P1": 15, "P2": 8, "P3": 4},
      "by_tag": {"positive": 20, "negative": 12, "boundary": 6, "scenario": 4, "adversarial": 3},
      "by_strategy": {"strategy_business": 25, "strategy_api": 20},
      "by_design_technique": {
        "scenario_based": 10,
        "equivalence_partition": 8,
        "boundary_value": 6,
        "decision_table": 4,
        "error_guessing": 5,
        "state_transition": 3
      }
    },
    "user_plan_coverage": {
      "has_user_plan": false,
      "user_plan_points_total": 0,
      "user_plan_points_covered": 0,
      "coverage_rate": "N/A"
    },
    "traceability_matrix": [
      {
        "feature_id": "F001",
        "feature_name": "功能名称",
        "acceptance_criteria": "验收标准文本",
        "test_point_ids": ["TP001"],
        "case_ids": ["TC-BIZ-001"],
        "covered": true
      }
    ],
    "test_cases": []
  }
}
```

#### 8.2 导出 Excel + XMind 产物（增值产物，强制执行）

JSON 文件写入磁盘后，**必须**通过 Shell 工具执行导出脚本。导出适用于所有需求类型，脚本自动处理各策略的扩展字段。

**执行方式**：

```bash
python .cursor/skills/test-case-writer/scripts/case_exporter.py <json_path> [output_dir]
```

示例：
```bash
python .cursor/skills/test-case-writer/scripts/case_exporter.py test_artifacts/MyProject/03_test_cases.json
```

**退出码含义**：
- `0`：全部格式导出成功
- `1`：输入错误（文件不存在/JSON 无效/用例为空）
- `2`：部分格式成功（个别格式失败但不影响已成功的产物）

**执行后处理**：
- 退出码 `0` 或 `2`：检查成功导出的文件，将路径告知用户
- 退出码 `1`：检查输入 JSON 是否合法，修复后重试
- 退出码 `2` 时，失败的格式记录在输出日志中，可选择忽略或排查后重试
- **无论导出结果如何，主流程继续执行**（JSON 主产物已完成）

如果脚本报错缺少 `openpyxl`，先执行 `pip install openpyxl` 再重试。

**各策略类型的导出兼容说明**：

| 策略类型 | expected_result 特殊字段 | 导出处理 |
|----------|------------------------|---------|
| business | `keyword_contains` 验证 | 标准提取 description + must_contain |
| api | `value_assertions`（状态码、字段断言） | 提取为 `[数值断言]` 标签 |
| skills | `trigger_expectation`、`action_expectation` | 提取为 `[触发预期]`、`[执行预期]` 标签 |
| ai_agent | `must_not_contain`（安全红线） | 提取为 `[禁止包含]` 标签 |
| performance | `value_assertions`（SLA 指标） | 提取为 `[数值断言]` 标签 |
| optimization | 复用原用例结构 | 标准提取 |

**产物格式规格**：

Excel（Sheet: 测试用例）：多步骤用例跨行展示，类别/名称/优先级/前置条件仅首行填写，P0-P3 分色标识。

XMind 按分类：`项目名 → 模块名 (N个) → 用例标题 [P0] → 前置条件 → 步骤 → 预期`

XMind 按优先级：`项目名 → P0 (N个) → 用例标题 [P0] → 前置条件 → 步骤 → 预期`

#### 8.3 产物交付清单

完成后应向用户提供以下文件：

| 产物 | 类型 | 必要性 | 用途 |
|------|------|--------|------|
| `03_test_cases.json` | 主产物 | 必须 | 下游 query-generator 消费的结构化数据 |
| `03_test_cases.xlsx` | 增值产物 | 强制执行 | 人工审阅、测试执行跟踪 |
| `03_test_cases_by_category.xmind` | 增值产物 | 强制执行 | 按功能模块查看用例覆盖 |
| `03_test_cases_by_priority.xmind` | 增值产物 | 强制执行 | 按优先级查看用例分布 |

**注意**：
- 必须将所有成功导出的文件路径告知用户
- 如有格式导出失败，在告知用户时注明失败原因
- 导出失败不影响 JSON 主产物的交付和后续流程的执行

### 统一用例字段规范

每条用例**必须**包含以下字段（缺失即不合格）：

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `case_id` | string | 必填 | 格式: `TC-{策略缩写}-{序号}`，如 `TC-BIZ-001`、`TC-API-003` |
| `title` | string | 必填 | 简明用例标题 |
| `priority` | enum | 必填 | `P0` / `P1` / `P2` / `P3` |
| `module` | string | 必填 | 所属功能模块 |
| `test_point_id` | string | 必填 | 关联的测试要点 ID |
| `requirement_type` | string | 必填 | 需求类型: `business`/`api`/`skills`/`ai_agent`/`performance`/`optimization` |
| `strategy` | string | 必填 | 使用的策略: `strategy_business` 等 |
| `design_technique` | string | 必填 | 设计技术: `scenario_based`/`equivalence_partition`/`boundary_value`/`decision_table`/`state_transition`/`error_guessing`/`pairwise`/`availability_matrix`/`intent_matrix`/`hallucination_probe`/`consistency_probe`/`sla_validation` 等 |
| `tag` | string | 必填 | `positive`/`negative`/`boundary`/`scenario`/`adversarial`/`smoke`/`regression`/`integration` |
| `from_user_plan` | boolean | 必填 | 是否源自用户测试方案 |
| `precondition` | string | 必填 | 执行前置条件 |
| `test_steps` | string[] | 必填 | 有序测试步骤列表（至少 2 步） |
| `test_data` | object | 必填 | 测试输入数据（至少包含核心输入） |
| `expected_result` | object | 必填 | 结构化预期结果（见下方规范） |
| `pass_criteria` | string | 必填 | 通过/失败判定标准（一句话） |
| `strategy_fields` | object | 可选 | 策略特有扩展字段（各策略自定义） |

### 预期结果精度体系（`expected_result` 结构）

```json
{
  "expected_result": {
    "validation_type": "semantic_similarity | exact_match | keyword_contains | format_check | negative_check | status_code | data_integrity | composite",
    "description": "预期结果的自然语言描述",
    "must_contain": ["必须包含的关键词/要素"],
    "must_not_contain": ["必须不包含的内容"],
    "format_rules": ["格式校验规则"],
    "value_assertions": [
      {"field": "字段路径", "operator": "eq|gt|lt|in|match", "value": "期望值"}
    ]
  }
}
```

**各 `validation_type` 适用场景**:

| 类型 | 适用策略 | 说明 |
|------|---------|------|
| `exact_match` | api、skills | 精确匹配（状态码、错误码、固定值） |
| `keyword_contains` | business、ai_agent | 响应包含特定关键词 |
| `semantic_similarity` | ai_agent | 语义级别匹配（AI 回答质量评估） |
| `format_check` | api、skills | 验证返回数据格式/类型/结构 |
| `negative_check` | ai_agent、business | 验证不应出现的内容（安全/合规） |
| `status_code` | api | HTTP 状态码匹配 |
| `data_integrity` | skills | 数据字段完整性和值范围校验 |
| `composite` | 任意 | 组合多种验证方式 |

### 策略缩写对照

| 策略 | case_id 缩写 |
|------|-------------|
| strategy_business | `TC-BIZ-` |
| strategy_api | `TC-API-` |
| strategy_skills | `TC-SKL-` |
| strategy_ai_agent | `TC-AI-` |
| strategy_performance | `TC-PRF-` |
| strategy_optimization | `TC-OPT-` |

## 覆盖策略规划（消费上游测试方案）

如果存在 `02.5_test_plan.json`，读取其中的 `strategy.coverage` 来指导用例数量：

| 优先级 | 最少用例数/测试点 | 覆盖要求 |
|--------|-----------------|---------|
| P0 | 3 条 | 正向 + 反向 + 边界/场景（三种 tag 至少各 1） |
| P1 | 2 条 | 正向 + 反向或边界 |
| P2 | 1 条 | 正向验证 |
| P3 | 1 条 | 基本验证 |

如 `02.5_test_plan.json` 中定义了更高的覆盖要求，以测试方案为准。

## 注意事项

- 各策略文件中定义了该策略特有的设计技术、用例模板和覆盖要求，主路由器不重复定义
- 输出的 JSON 必须用 ```json 代码块包裹
- 多类型组合时，同一个 test_point 可能被多个策略覆盖（如既有接口参数验证又有业务流程验证），这是正常的
- `strategy_fields` 是各策略的扩展区域，字段定义见各策略文件
- 数学计算相关的 `expected_result` 中的数值，必须通过 Python 脚本计算验证
- 用例编写完成后，确保 `traceability_matrix` 中所有条目 `covered: true`
