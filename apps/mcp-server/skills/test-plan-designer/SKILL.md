---
name: test-plan-designer
description: 测试方案设计skill。接收需求分析报告和测试要点矩阵，生成包含完整测试策略、Mermaid工作流图、风险评估、环境规划和准入准出标准的综合测试方案。方案通过飞书文档发送给用户审阅，用户确认后才继续后续步骤。是整个测试工作流的战略核心。
---

# 测试方案设计 (Test Plan Designer)

## 触发条件

当以下条件**同时满足**时激活：
1. `requirement-analyzer` 已完成，产物目录中存在 `01_requirement_analysis.json`
2. `test-point-analyzer` 已完成，产物目录中存在 `02_test_points.json`
3. 编排器（ai-test-orchestrator）调度进入"测试方案设计"阶段

## 核心定位

测试方案是整个测试工作流的**战略决策文档**，位于测试要点分析之后、测试用例编写之前。它回答"怎么测、测多深、谁来判"的核心问题，是后续所有执行步骤的基准。

**与其他 skill 的关系：**

```
需求分析 ─→ 测试要点 ─→ 【测试方案】─→ 用例编写 ─→ Query生成 ─→ 批量执行 ─→ 报告分析
   ↑                        │
   │                        ├── 定义用例编写的覆盖策略和优先级
   │                        ├── 定义Query生成的表达方式和对抗策略
   │                        ├── 定义裁判模型的评判维度和权重
   │                        ├── 定义批量执行的环境和并发策略
   │                        └── 定义报告的验收标准和上线条件
   └── 需求变更时回溯修订测试方案
```

## 输入要求

### 必选输入

| 输入项 | 来源 | 说明 |
|--------|------|------|
| `01_requirement_analysis.json` | requirement-analyzer | 结构化需求分析报告 |
| `02_test_points.json` | test-point-analyzer | 测试要点矩阵 |

### 可选输入

| 输入项 | 来源 | 说明 |
|--------|------|------|
| `00_user_test_plan.md` | 用户提供 | 用户自有测试方案（融合基准） |
| API 接口信息 | 用户提供/需求文档 | curl 命令或接口描述，影响执行策略设计 |

### 输入验证

激活时先验证输入文件的完整性：

```
CHECK 1: 01_requirement_analysis.json 存在且 features 数组非空
CHECK 2: 02_test_points.json 存在且 test_points 数组非空
CHECK 3: 02_test_points.json 中 P0 测试点数量 > 0
```

任一检查失败，停止并提示用户先完成上游步骤。

## 工作流程

### Step 1: 上下文加载与分析

读取并解析上游产物：

**1.1 加载需求分析报告**
```python
# 从 01_requirement_analysis.json 提取
project_name      = report["project_name"]
features          = report["features"]           # 功能列表
tech_changes      = report["tech_changes"]       # 技术改动
constraints       = report["constraints"]        # 约束条件
design_specs      = report.get("design_specs")   # 设计规格
api_discovery     = report.get("api_discovery")  # API 发现
```

**1.2 加载测试要点矩阵**
```python
# 从 02_test_points.json 提取
total_points      = matrix["total_count"]
priority_dist     = matrix["priority_distribution"]   # {P0:x, P1:y, P2:z, P3:w}
category_dist     = matrix["category_distribution"]   # {functional, boundary, ...}
test_points       = matrix["test_points"]             # 完整测试要点列表
```

**1.3 分析测试复杂度**

基于需求和测试要点，计算测试复杂度指标：

| 指标 | 计算方式 | 影响 |
|------|---------|------|
| 功能覆盖面 | features 数量 | 测试范围广度 |
| 技术变更深度 | tech_changes 中 impact_scope 统计 | 回归测试力度 |
| 测试点密度 | test_points / features | 每功能的测试深度 |
| P0 占比 | P0 数量 / total_points | 风险等级 |
| AI 特性复杂度 | 意图识别/多轮对话/知识边界相关点占比 | AI 专项策略 |

### Step 2: 测试策略设计

基于复杂度分析，制定各维度的测试策略。

**2.1 测试类型与方法**

对每个测试类型定义具体方法：

| 测试类型 | 方法 | 适用范围 | 优先级 |
|----------|------|---------|--------|
| 功能测试 | 等价类划分 + 场景法 | 所有 P0/P1 功能测试点 | 必测 |
| 边界测试 | 边界值分析 + 错误推测 | 所有边界测试点 | 必测 |
| 对抗测试 | Prompt 注入 + 角色扮演 + 越狱 | AI Agent 安全性 | 必测 |
| 性能测试 | 响应时间 + TTFT + 吞吐量 | 性能约束相关测试点 | 必测 |
| 压测/负载测试 | Locust 并发压力测试 | 高并发/高可用相关需求 | 按需（见 2.4） |
| 兼容性测试 | 多场景 + 多模型 | 兼容性测试点 | 选测 |
| 回归测试 | 影响链分析 + 冒烟验证 | 回归测试点 | 必测 |
| 探索性测试 | 自由探索 + 会话中断 | 发现未预期缺陷 | 选测 |

**2.2 覆盖策略**

根据优先级制定差异化覆盖策略：

| 优先级 | Query 表达方式数 | 对抗 Query 占比 | 多轮对话覆盖 | 最低覆盖率 |
|--------|----------------|----------------|-------------|-----------|
| P0 | >= 5 种（标准/口语/正式/简略/模糊） | >= 20% | 必须覆盖 | 100% |
| P1 | >= 3 种（标准/口语/简略） | >= 10% | 视场景覆盖 | 100% |
| P2 | >= 2 种（标准/口语） | 可选 | 可选 | >= 80% |
| P3 | >= 1 种（标准） | 不要求 | 不要求 | >= 60% |

**2.3 裁判模型策略**

根据测试规模和质量要求，设计裁判评判维度：

```
裁判模式选择逻辑:
  IF Query总数 > 50:
    推荐 API 模式（GPT-5-2 批量评分）
  ELSE:
    推荐 Cursor 模式（深度逐条评判）

评判维度设计（需绑定 gate_ai_judge_rules.md 品牌规则和需求文档）:
  - D1 行业知识掌握：术语准确性、概念逻辑、Gate 平台事实准确性
  - D2 实时情报响应：行情数据一致性、时效标注、数字格式
  - D3 深度分析能力：逻辑完整性、数据支撑、回复结构
  - D4 内部功能集成：Gate 平台信息正确性、GT 代币表述、内部机制暴露
  - 评分采用 1-5 分制（5=excellent, 4=good, 3=acceptable, 2=poor, 1=fail）
```

**2.4 压测/负载测试策略（按需设计）**

当需求涉及以下场景时，需设计压测策略并设置 `strategy.load_test.enabled = true`：
- 需求明确提到高并发、高可用、性能要求
- 接口面向大量终端用户（非内部工具）
- 需求文档中有 QPS、吞吐量、并发用户数等性能指标
- 技术架构变更可能影响系统承载能力

当需求为内部工具、低频接口、或仅涉及 AI 回答质量时，设置 `strategy.load_test.enabled = false`。

```
压测策略设计逻辑:
  IF 需求涉及高并发/高可用/性能要求:
    enabled: true
    设计场景: normal_load + peak_load (必选) + stress_test (推荐)
    设定准出标准: avg_response_time_ms, p95_response_time_ms, error_rate, min_rps
  ELSE:
    enabled: false
    reason: "需求不涉及并发性能场景"
```

压测场景类型：

| 场景类型 | 说明 | 典型配置 |
|----------|------|----------|
| normal_load | 正常负载测试 | 50 用户, 10/s 增长, 60s |
| peak_load | 峰值负载测试 | 200 用户, 20/s 增长, 120s |
| stress_test | 压力测试（寻找系统拐点） | 阶梯增长, 每步+20用户, 最大500 |
| endurance_test | 耐久测试 | 100 用户, 持续 300s |
| spike_test | 尖峰测试 | 瞬间 500 用户, 10s |

### Step 3: 测试环境与数据规划

**3.1 测试环境矩阵**

| 环境要素 | 配置项 | 来源 |
|----------|--------|------|
| AI Agent 接口 | API 地址、认证方式、请求格式 | 用户提供 / 需求文档 |
| LLM 后端 | 模型类型、版本、参数配置 | 技术文档 |
| 裁判模型 | GPT-5-2 / Cursor 模式 | mcp-config.json |
| 网络环境 | 延迟、带宽、超时配置 | constraints |
| 数据依赖 | 测试所需的预置数据和状态 | 需求/技术文档 |

**3.2 测试数据设计**

针对每个功能模块，设计所需测试数据：
- **正向数据**：符合预期的标准输入
- **反向数据**：各类异常和非法输入
- **边界数据**：临界值和极端场景
- **业务数据**：真实业务场景中的典型数据样本

### Step 4: 风险评估与应对

**4.1 风险矩阵**

对每个风险项从"影响程度"和"发生概率"两个维度评估：

| 风险等级 | 影响 × 概率 | 应对策略 |
|----------|------------|---------|
| 高风险 | 高影响 × 高概率 | 必须覆盖 + 加倍用例 + 专项回归 |
| 中风险 | 高影响 × 低概率 或 低影响 × 高概率 | 标准覆盖 + 重点关注 |
| 低风险 | 低影响 × 低概率 | 基础覆盖 + 探索性测试 |

**4.2 技术风险识别**

从 tech_changes 中识别：
- 架构变更带来的稳定性风险
- 新依赖引入的兼容性风险
- LLM 模型升级的回归风险
- 数据迁移的完整性风险

**4.3 AI 特有风险**

- 幻觉风险：LLM 生成不存在的数据或错误信息
- 一致性风险：相同问题不同时间回答差异大
- 安全风险：Prompt 注入、信息泄露
- 降级风险：LLM 服务不可用时的兜底表现

### Step 5: 准入准出标准设计

**5.1 测试准入条件（Entry Criteria）**

满足以下**全部条件**才可开始执行测试：

| 条件编号 | 准入条件 | 验证方式 |
|----------|---------|---------|
| EC-01 | 需求文档已评审通过 | 需求分析报告中无未确认项 |
| EC-02 | 测试方案已审阅通过 | 用户通过飞书确认（本 skill 的关键输出） |
| EC-03 | AI Agent 接口已部署到测试环境 | API 健康检查通过 |
| EC-04 | 裁判模型配置完成 | mcp-config.json 中 judge_llm 配置有效 |
| EC-05 | 测试数据已准备就绪 | 预置数据验证通过 |

**5.2 测试准出条件（Exit Criteria）**

满足以下条件才可结束测试并给出上线建议：

| 条件编号 | 准出条件 | 达标阈值 |
|----------|---------|---------|
| XC-01 | P0 测试用例通过率 | = 100% |
| XC-02 | P1 测试用例通过率 | >= 95% |
| XC-03 | 整体测试用例通过率 | >= 90% |
| XC-04 | 裁判模型评分均值 | >= 7.0 / 10 |
| XC-05 | 无阻断级 Bug（P0 Bug = 0） | P0 Bug 全部修复 |
| XC-06 | 平均 E2E 响应时间 | <= 需求约束值 |
| XC-07 | P95 响应时间 | <= 需求约束值 × 1.5 |
| XC-08 | TTFT（首 Token 时间）均值 | <= 2000ms（或需求约束） |

**5.3 上线决策矩阵**

| 场景 | 建议 | 条件 |
|------|------|------|
| 全量上线 | 立即上线 | 所有 XC 条件均达标 |
| 灰度上线 | 小流量验证 | XC-01~XC-05 达标，XC-06~XC-08 接近阈值 |
| 暂缓上线 | 修复后重新测试 | 任一 XC-01~XC-05 未达标 |
| 禁止上线 | 严重问题需大改 | P0 Bug 未修复或安全漏洞存在 |

### Step 6: 生成测试方案完整文档

将以上分析整合为完整的测试方案文档。文档格式为 **Markdown**，同时输出一份 **JSON 结构化版本**供下游 skill 消费。

#### 6.1 Markdown 文档结构

生成的测试方案 Markdown 文档 **必须** 包含以下完整章节：

```markdown
# {project_name} 测试方案

## 1. 文档信息
- 项目名称、版本、作者、日期、状态（草稿/已审阅/已确认）
- 关联需求文档链接
- 关联技术文档链接

## 2. 测试概述
### 2.1 测试目标
- 列出本次测试要验证的核心目标（从 features 提炼）
### 2.2 测试范围
- **测试范围内（In Scope）**：明确列出要测试的功能模块
- **测试范围外（Out of Scope）**：明确排除不测的内容及原因
### 2.3 测试假设与约束
- 列出 constraints 中的关键约束条件

## 3. 测试工作流
### 3.1 整体工作流（Mermaid 流程图）
- 展示从需求分析到报告输出的完整测试工作流
- **必须使用 Mermaid 语法**，在飞书文档中渲染
### 3.2 各阶段说明
- 对工作流中每个阶段的输入/输出/关键活动进行说明
### 3.3 阶段依赖关系
- 明确各阶段的串行/并行依赖

## 4. 测试策略
### 4.1 测试类型矩阵
- 列出所有测试类型及其适用范围
### 4.2 覆盖策略
- P0~P3 各优先级的覆盖深度和方法
### 4.3 裁判模型策略
- 裁判模式选择、评判维度、权重设计
### 4.4 对抗测试策略
- Prompt 注入、角色扮演、越狱等对抗性测试的设计

## 5. 测试要点概览
### 5.1 测试要点分布
- 按优先级和类别的分布统计表
### 5.2 P0 测试要点清单
- 列出所有 P0 阻断级测试要点的详细信息
### 5.3 功能模块 × 测试类型 覆盖矩阵
- 行：功能模块，列：测试类型，单元格：测试要点数量

## 6. 测试环境
### 6.1 环境配置
- 测试环境的详细配置信息
### 6.2 测试数据
- 需要准备的测试数据清单
### 6.3 工具与依赖
- 测试执行所需的工具、脚本和依赖

## 7. 风险评估
### 7.1 风险矩阵
- 影响 × 概率的风险评估表
### 7.2 技术风险
- 技术层面的风险及应对措施
### 7.3 AI 特有风险
- 幻觉、一致性、安全性等 AI 特有风险

## 8. 准入准出标准
### 8.1 测试准入条件
- 所有 Entry Criteria 列表
### 8.2 测试准出条件
- 所有 Exit Criteria 列表和达标阈值
### 8.3 上线决策矩阵
- 不同场景下的上线建议

## 9. 预估工作量
### 9.1 用例预估
- 基于测试要点预估测试用例数和 Query 数
### 9.2 执行时间预估
- 各阶段的预估耗时
### 9.3 资源需求
- 计算资源、API 调用量、Token 消耗预估

## 10. 附录
### 10.1 术语表
- 关键术语定义
### 10.2 参考文档
- 相关文档链接
```

#### 6.2 Mermaid 工作流图规范

测试方案中的 Mermaid 工作流图 **必须** 包含以下要素：

**整体测试工作流图（必须）：**

```mermaid
graph TD
    A[需求文档输入] --> B[需求解读分析]
    B --> C[测试要点提取]
    C --> D[测试方案设计]
    D --> E{飞书审阅}
    E -->|通过| F[测试用例编写]
    E -->|修改| D
    F --> G[Query生成]
    F --> H[裁判模型构建]
    G --> I[批量执行测试]
    H --> I
    I --> J[测试报告生成]
    J --> K[飞书发布报告]
    K --> L{准出评审}
    L -->|达标| M[上线建议]
    L -->|未达标| N[问题修复]
    N --> O{回归测试}
    O -->|通过| M
    O -->|未通过| N

    style D fill:#FF6B6B,stroke:#333,color:#fff
    style E fill:#4ECDC4,stroke:#333,color:#fff
    style L fill:#4ECDC4,stroke:#333,color:#fff
    style M fill:#45B7D1,stroke:#333,color:#fff
```

**注意：以上仅为参考模板。实际输出时必须根据当前需求的具体特点定制工作流图，包括但不限于：**
- 根据需求中的功能模块拆分并行测试分支
- 根据技术架构添加环境准备和数据初始化节点
- 根据风险等级标注关键检查点和质量门控
- 添加需求特有的测试环节（如特定业务流程的验证）

**测试执行详细流程图（可选，复杂需求时推荐）：**

可额外生成一个聚焦于批量执行阶段的详细流程图，展示：
- Query 分批策略
- 并发执行与顺序执行的区分
- 裁判评分的时机
- 检查点与重试机制

#### 6.3 JSON 结构化输出

同时生成 JSON 格式供下游 skill 消费：

```json
{
  "test_plan": {
    "metadata": {
      "project_name": "项目名称",
      "version": "1.0",
      "created_at": "YYYY-MM-DD HH:mm:ss",
      "status": "draft",
      "requirement_doc_url": "需求文档链接",
      "tech_doc_url": "技术文档链接"
    },
    "scope": {
      "in_scope": [
        {
          "module": "模块名",
          "features": ["功能1", "功能2"],
          "test_types": ["functional", "boundary", "adversarial"]
        }
      ],
      "out_of_scope": [
        {
          "item": "排除项",
          "reason": "排除原因"
        }
      ]
    },
    "strategy": {
      "test_types": [
        {
          "type": "functional",
          "method": "等价类划分 + 场景法",
          "scope": "所有 P0/P1 功能测试点",
          "priority": "必测",
          "estimated_cases": 20
        }
      ],
      "coverage": {
        "P0": {"query_variants": 5, "adversarial_ratio": 0.2, "multi_turn": true, "min_coverage": 1.0},
        "P1": {"query_variants": 3, "adversarial_ratio": 0.1, "multi_turn": "conditional", "min_coverage": 1.0},
        "P2": {"query_variants": 2, "adversarial_ratio": 0.0, "multi_turn": false, "min_coverage": 0.8},
        "P3": {"query_variants": 1, "adversarial_ratio": 0.0, "multi_turn": false, "min_coverage": 0.6}
      },
      "judge": {
        "recommended_mode": "api|cursor",
        "brand_rules_file": ".cursor/skills/config/gate_ai_judge_rules.md",
        "score_scale": "1-5",
        "dimensions": [
          {"name": "d1_domain_knowledge", "weight": 0.30, "description": "行业知识掌握"},
          {"name": "d2_realtime_intelligence", "weight": 0.25, "description": "实时情报响应"},
          {"name": "d3_analysis_depth", "weight": 0.25, "description": "深度分析能力"},
          {"name": "d4_internal_integration", "weight": 0.20, "description": "内部功能集成"}
        ],
        "pass_threshold": 3.5,
        "hard_fail_rules": ["任意维度=1且severity=critical", "存在red_line_violation", "存在data_fabrication"]
      },
      "load_test": {
        "enabled": true,
        "reason": "需求涉及高并发场景，需验证系统承载能力",
        "scenarios": [
          {
            "name": "normal_load",
            "description": "正常负载测试",
            "users": 50,
            "spawn_rate": 10,
            "run_time": "60s",
            "query_distribution": {"search": 0.4, "market": 0.3, "chat": 0.3}
          },
          {
            "name": "peak_load",
            "description": "峰值负载测试",
            "users": 200,
            "spawn_rate": 20,
            "run_time": "120s"
          },
          {
            "name": "stress_test",
            "description": "压力测试（寻找系统拐点）",
            "step_load": true,
            "step_users": 20,
            "step_duration": "30s",
            "max_users": 500
          }
        ],
        "exit_criteria": {
          "avg_response_time_ms": 3000,
          "p95_response_time_ms": 5000,
          "error_rate": 0.01,
          "min_rps": 50
        }
      }
    },
    "risks": [
      {
        "risk_id": "R001",
        "category": "technical|ai_specific|business",
        "description": "风险描述",
        "impact": "high|medium|low",
        "probability": "high|medium|low",
        "level": "high|medium|low",
        "mitigation": "应对措施",
        "related_test_points": ["TP001", "TP002"]
      }
    ],
    "entry_criteria": [
      {"id": "EC-01", "condition": "需求文档已评审通过", "verification": "验证方式"}
    ],
    "exit_criteria": [
      {"id": "XC-01", "condition": "P0 用例通过率 = 100%", "threshold": "100%"}
    ],
    "go_live_matrix": [
      {"scenario": "全量上线", "recommendation": "立即上线", "conditions": "所有 XC 达标"}
    ],
    "estimation": {
      "test_cases": {"total": 50, "by_priority": {"P0": 15, "P1": 20, "P2": 10, "P3": 5}},
      "queries": {"total": 80, "by_type": {"standard": 50, "colloquial": 15, "adversarial": 10, "multi_turn": 5}},
      "execution_time": {"estimated_minutes": 30, "phases": {"case_writing": 5, "query_generation": 3, "batch_execution": 15, "report_analysis": 5}},
      "resource": {"api_calls": 80, "judge_calls": 80, "estimated_tokens": 500000}
    },
    "workflow_mermaid": "graph TD\n    A[...] --> B[...]\n    ...",
    "approval": {
      "status": "pending|approved|auto_approved|rejected|revision_requested",
      "reviewer": "",
      "review_comments": "",
      "approved_at": "",
      "timeout_seconds": 300,
      "auto_approved_reason": ""
    }
  }
}
```

### Step 7: 发送飞书文档审阅

测试方案生成后，**必须**通过飞书发送给用户审阅。这是整个工作流中的**强制质量门控点**。

**配置读取：** 从 `mcp-config.json` 的 `test_plan_review` 读取审阅行为配置：
- `enabled`：是否启用飞书审阅（false 时降级为 Cursor 对话内审阅）
- `publish_method`：发布方式（`mcp` 使用 Feishu MCP / `script` 使用 lark_publisher.py）
- `mermaid_render`：Mermaid 渲染方式（`code_block` / `whiteboard` / `table`）
- `max_revisions`：最大修改轮次
- `auto_approve`：是否自动通过（仅调试用，生产环境应为 false）
- `approval_timeout_seconds`：审阅超时时间（秒），超时未回复自动视为通过（默认 300 秒 = 5 分钟）

#### 7.1 创建飞书文档

使用 Feishu MCP 或 `lark_publisher.py` 创建飞书文档：

**方式一：使用 Feishu MCP（推荐，Mermaid 白板渲染）**

```
1. 调用 create_feishu_document 创建文档
   - title: "{project_name} 测试方案 v1.0"
   - folderToken: 从 mcp-config.json 的 lark_publish.folder_token 读取

2. 调用 batch_create_feishu_blocks 逐章节添加内容
   - 支持: heading, text, code, ordered_list, unordered_list, divider
   - 使用 blockType: "whiteboard" 创建白板块（用于 Mermaid）
   - 表格使用 create_feishu_table 创建，列宽自适应

3. Mermaid 工作流图渲染（白板方式）:
   a. 在 batch_create_feishu_blocks 中创建 blockType: "whiteboard" 块
      → 获取响应中的 board.token
   b. 调用 fill_whiteboard_with_plantuml:
      - whiteboardId: 上一步获取的 board.token
      - code: Mermaid 代码（graph TD ... 或 flowchart ...）
      - syntax_type: 2（Mermaid 语法）
   → Mermaid 图直接渲染为可交互的飞书白板

4. 高亮块（重要信息/风险提醒）:
   - 使用 batch_create_feishu_blocks 创建 blockType: "callout" 块
   - 配置 background_color、border_color 和 emoji_id
   - 用于突出测试结论、风险警告、操作建议

5. 表格（测试要点分布、风险矩阵、准入准出标准等）:
   - 调用 create_feishu_table 创建结构化表格
   - 列宽由 calculate_column_widths() 自适应计算
```

**方式二：使用 lark_publisher.py 脚本（推荐，一步完成发布 + 通知）**

脚本支持自动检测 Markdown 中的 Mermaid 代码块并渲染为 PNG 图片嵌入文档，并**自动发送 Lark 通知**：

```bash
python .cursor/skills/lark-report-publisher/scripts/lark_publisher.py \
  --report {artifacts_dir}/02.5_test_plan.md \
  --project "{project_name}" \
  --domain "{lark_domain}" \
  --title "{project_name} 测试方案 v1.0" \
  --doc-type plan
```

> `--doc-type plan` 确保通知文案为"测试方案待审阅"，与测试报告通知区分开。

脚本自动处理：
- Mermaid 代码块 → 通过 mermaid.ink 渲染为 PNG → 上传并创建图片块
- 表格 → 自动计算列宽（中文 14px、英文 8px），列宽自适应内容
- `> [!NOTE]` / `> [!WARNING]` 等 → 创建飞书高亮块（Callout）
- 渲染失败时自动降级为代码块
- **自动发送 Lark 审阅通知**：发布完成后自动通知用户审阅测试方案（标题为"测试方案待审阅"）

> **重要**：使用方式二时，文档发布和通知是一个命令完成的，不需要再单独调用 `lark_notify.py`。

#### 7.3 等待用户审阅（含超时自动通过）

发送通知后，在 Cursor 对话中向用户展示：

```
✅ 测试方案已生成并发送到飞书文档：{document_url}

📋 方案概要：
  - 测试范围：{in_scope_count} 个功能模块
  - 测试要点：{total_points} 个（P0:{p0}, P1:{p1}, P2:{p2}, P3:{p3}）
  - 预估用例：{estimated_cases} 条
  - 预估Query：{estimated_queries} 条
  - 推荐裁判模式：{judge_mode}
  - 预估执行时间：{estimated_time}

⏳ 等待您的审阅意见（{timeout_minutes} 分钟内未回复将自动通过）：
  - 回复「通过」→ 继续执行测试用例编写
  - 回复「修改」+ 修改意见 → 修订测试方案
  - 回复「终止」→ 停止测试流程
```

**超时自动通过机制：**

从 `mcp-config.json` 的 `test_plan_review.approval_timeout_seconds` 读取超时时间（默认 300 秒 = 5 分钟）。

```
等待逻辑:
  1. 记录发送通知的时间戳 sent_at
  2. 等待用户回复
  3. 如果在 approval_timeout_seconds 内收到回复 → 按回复内容处理
  4. 如果超时未收到回复 → 自动视为「通过」
     - 更新 approval.status 为 "auto_approved"
     - 发送飞书通知告知用户：方案已超时自动通过，后续如有异议可随时反馈
     - 继续执行后续步骤
```

超时通知：

```bash
python .cursor/skills/lark-notifier/scripts/lark_notify.py \
  --title "测试方案已自动通过 - {project_name}" \
  --items \
    "测试方案已等待 {timeout_minutes} 分钟未收到回复，已自动通过" \
    "📄 测试方案文档: {document_url}" \
    "后续流程已自动继续执行" \
    "如有修改意见，请随时在 Cursor 中反馈" \
  --level info \
  --project "{project_name}" \
  --phase "测试方案自动通过"
```

### Step 8: 审阅结果处理

根据用户回复或超时执行不同流程：

**通过（approved）/ 超时自动通过（auto_approved）:**
1. 更新 JSON 中 `approval.status` 为 `"approved"` 或 `"auto_approved"`
2. 记录审阅时间（超时时记录超时时间）
3. 保存最终版本到 `02.5_test_plan.json` 和 `02.5_test_plan.md`
4. 通知编排器继续执行 Step 4（用例编写）
5. 超时自动通过时，额外发送飞书通知告知用户

**修改（revision_requested）:**
1. 解析用户修改意见
2. 定位需修改的章节
3. 执行修改（回到 Step 6 重新生成受影响的部分）
4. 更新飞书文档（增量更新或重新创建）
5. 重新发送审阅通知（版本号递增，如 v1.1）
6. 回到 Step 7 等待审阅（超时计时重新开始）

**终止（rejected）:**
1. 更新 JSON 中 `approval.status` 为 `"rejected"`
2. 记录终止原因
3. 通知编排器终止流程
4. 保存当前版本供后续参考

## 输出产物

| 产物文件 | 格式 | 说明 |
|---------|------|------|
| `02.5_test_plan.md` | Markdown | 完整测试方案文档（含 Mermaid 图） |
| `02.5_test_plan.json` | JSON | 结构化测试方案（供下游 skill 消费） |
| 飞书文档 | 在线文档 | 测试方案的飞书在线版本（含审阅链接） |

## 质量自检清单

输出前检查以下项目（全部通过后方可发送审阅）：

- [ ] 文档包含全部 10 个章节，无空章节
- [ ] Mermaid 工作流图语法正确，包含完整流程（需求→上线）
- [ ] 测试类型覆盖功能/边界/对抗/性能/兼容/回归，P0 策略最严格
- [ ] 裁判模型维度权重之和 = 1.0，准出条件覆盖通过率/评分/性能/Bug
- [ ] 至少 5 个风险项，AI 特有风险（幻觉/安全/一致性）已覆盖
- [ ] 测试要点总数与 02_test_points.json 一致，模块与 01_requirement_analysis.json 一致
- [ ] 预估数据合理（用例数 >= 测试要点数，Query数 >= 用例数）
- [ ] Mermaid 图标注了质量门控点，并行/串行依赖正确，审阅循环路径完整
- [ ] 飞书文档创建成功，内容与 Markdown 一致，审阅通知已发送

## 下游消费指南

后续 skill 如何使用测试方案：

| 下游 Skill | 消费字段 | 用途 |
|-----------|---------|------|
| test-case-design | `strategy.coverage` | 七层级 Markdown 用例设计；结构化 JSON 时按优先级与覆盖策略映射字段 |
| query-generator | `strategy.coverage.*.query_variants` | 确定 Query 表达方式数量 |
| query-generator | `strategy.coverage.*.adversarial_ratio` | 确定对抗 Query 占比 |
| judge-model-builder | `strategy.judge` | 裁判维度、权重和通过阈值 |
| batch-test-executor | `estimation.execution_time` | 执行时间和资源预估 |
| locust-load-tester | `strategy.load_test` | 压测场景、并发参数和性能准出标准 |
| test-report-analyzer | `exit_criteria` + `go_live_matrix` | 报告中的达标判定和上线建议 |

## 异常处理

| 异常场景 | 处理策略 |
|----------|---------|
| 上游产物文件缺失 | 停止并提示用户先完成需求分析和测试要点分析 |
| 飞书文档创建失败 | 降级为本地 Markdown 文件 + Cursor 对话中展示方案摘要 |
| 飞书通知发送失败 | 在 Cursor 对话中提示用户查看本地文件 |
| 审阅超时 | 超过 approval_timeout_seconds（默认 300 秒）未回复，自动视为通过，发飞书通知后继续流程 |
| 修改次数超过 max_revisions（读取 mcp-config.json 的 test_plan_review.max_revisions） | 建议用户线下沟通后提供最终版本 |
| Mermaid 渲染失败 | 降级为表格形式展示工作流 |

## 注意事项

- 测试方案必须绑定具体需求，**禁止使用通用模板直接输出**
- Mermaid 图必须反映当前需求的特有测试流程，不是一成不变的通用流程图
- 准入准出标准中的阈值应参考需求约束条件（constraints），不能凭空设定
- 裁判 D1-D4 维度权重应根据需求特点调整，数据密集型需求提高 D2 权重，Gate 平台功能需求提高 D4 权重
- 风险评估要结合技术文档中的架构变更，不能只列通用风险
- 飞书审阅是门控点，用户可主动确认或等待超时自动通过（默认 5 分钟）
- 保存的 JSON 格式必须严格遵循 6.3 节的结构定义，确保下游 skill 可解析
