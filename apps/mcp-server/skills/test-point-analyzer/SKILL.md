---
name: test-point-analyzer
description: 测试要点分析skill。接收requirement-analyzer输出的需求分析报告，识别并分类测试要点，生成覆盖功能/边界/兼容/回归/性能五个维度的测试要点矩阵。用于AI Agent需求的测试规划阶段。
---

# 测试要点分析 (Test Point Analyzer)

## 触发条件

当接收到 requirement-analyzer 输出的需求分析报告（JSON结构）时激活。

## 输入要求

### 必选输入
需要上游 `requirement-analyzer` 的完整输出，包含：
- `features`: 功能点列表
- `tech_changes`: 技术改动点
- `design_specs`: 设计规格（如有）
- `constraints`: 约束条件

如果上下文中没有需求分析报告，先调用 requirement-analyzer skill 获取。

### 可选输入：用户测试方案
如果产物目录中存在 `00_user_test_plan.md`（用户提供的测试方案），需要读取并解析。用户测试方案可能包含：
- 测试范围和测试策略
- 已梳理的测试点清单
- 测试用例或测试场景描述
- 验收标准和通过条件
- 优先级标注

## 工作流程

### Step 1: 功能测试点提取

针对每个 feature，分析核心验证点：

**分析方法：**
1. 逐个阅读 feature 的 `acceptance_criteria`
2. 将每条验收标准拆解为可独立验证的测试点
3. 分析该功能在 AI Agent 场景下的意图识别和响应准确性
4. 考虑功能的完整业务闭环（输入→处理→输出→反馈）

**测试点维度：**
- 意图识别准确性：AI Agent 是否正确理解用户意图
- 响应内容正确性：回答内容是否符合需求定义
- 业务逻辑完整性：是否覆盖完整业务流程
- 交互流程正确性：多轮对话的上下文连贯性

### Step 2: 边界测试点提取

针对每个功能点和技术改动，分析边界场景：

**分析方法：**
1. 参数边界：最大值、最小值、空值、特殊字符
2. 异常输入：非预期格式、超长文本、注入攻击
3. 极端场景：高并发、网络超时、服务降级
4. AI 特有边界：
   - 模糊/歧义 query 的处理
   - 超出知识范围的 query
   - 多意图混合 query
   - 上下文丢失场景

### Step 3: 兼容性测试点提取

基于 constraints 和 tech_changes 分析：

**分析方法：**
1. 多模型兼容：不同 LLM 后端的响应一致性
2. 多场景兼容：不同业务场景下的表现差异
3. 多端兼容：API 调用方式的兼容性（如有前端）
4. 版本兼容：接口变更对旧版本客户端的影响

### Step 4: 回归测试点提取

基于 tech_changes 的影响范围分析：

**分析方法：**
1. 直接影响：改动代码直接涉及的功能
2. 间接影响：与改动模块有依赖关系的功能
3. 数据影响：数据模型变更可能影响的历史数据
4. 接口影响：接口变更可能影响的下游调用方

### Step 5: 性能测试点提取

基于 constraints.performance 和业务场景分析：

**分析方法：**
1. 响应时间：单次请求的延迟指标
2. 吞吐量：单位时间内可处理的请求数
3. 并发能力：多用户同时请求的表现
4. 资源消耗：CPU/内存/Token 消耗
5. 稳定性：长时间运行的性能退化

### Step 6: 用户测试方案融合（如有）

如果存在用户提供的测试方案（`00_user_test_plan.md`），执行以下融合流程：

#### 6.1 解析用户测试方案

从用户测试方案中提取结构化测试点：
- 逐段阅读文档，识别测试场景、测试点、验证项
- 提取每个测试点的：标题、描述、预期行为、优先级（如有标注）
- 识别用户方案中的分类维度（功能/边界/性能等）

#### 6.2 去重与对照

将用户方案中的测试点与 AI 分析（Step 1-5）生成的测试点逐一对照：

| 对照结果 | 处理方式 |
|----------|---------|
| **完全匹配** | 保留 AI 版本，标记 `source: "ai+user"`，合并用户方案中更具体的描述 |
| **部分匹配** | 保留两者的信息合并为一条，取更全面的描述，标记 `source: "ai+user"` |
| **仅用户方案有** | 新增该测试点，标记 `source: "user_plan"`，按用户标注的优先级或自动评定 |
| **仅 AI 分析有** | 保留，标记 `source: "ai"`（AI 补充的测试点） |

#### 6.3 覆盖度验证

确保融合后的测试要点矩阵**100% 覆盖用户测试方案中的每一个测试点**：
- 逐条核对用户方案中提到的测试场景是否都有对应的测试点
- 如果用户方案中有而融合结果中遗漏的，必须补充
- 生成覆盖度报告：`user_plan_coverage` 字段

### Step 7: 优先级评定

为每个测试点分配优先级：

| 优先级 | 定义 | 标准 |
|--------|------|------|
| P0 | 阻断级 | 核心功能不可用、数据丢失、安全漏洞 |
| P1 | 严重 | 主要功能异常、性能严重不达标 |
| P2 | 一般 | 次要功能异常、体验问题 |
| P3 | 轻微 | 优化建议、极端边界场景 |

### Step 8: 输出测试要点矩阵

以 JSON 结构输出：

```json
{
  "test_point_matrix": {
    "project_name": "项目名称",
    "total_count": 25,
    "priority_distribution": {"P0": 5, "P1": 8, "P2": 8, "P3": 4},
    "category_distribution": {
      "functional": 10,
      "boundary": 6,
      "compatibility": 3,
      "regression": 4,
      "performance": 2
    },
    "source_distribution": {
      "ai": 12,
      "user_plan": 5,
      "ai+user": 8
    },
    "user_plan_coverage": {
      "has_user_plan": true,
      "user_plan_total_points": 13,
      "covered_points": 13,
      "coverage_rate": "100%",
      "uncovered_points": []
    },
    "test_points": [
      {
        "point_id": "TP001",
        "category": "functional",
        "priority": "P0",
        "source": "ai+user",
        "title": "测试要点标题",
        "description": "详细描述该测试要点要验证什么",
        "related_features": ["F001"],
        "related_tech_changes": ["TC001"],
        "expected_behavior": "预期正确行为的描述",
        "risk_description": "如果此项失败的风险和影响",
        "test_suggestion": "建议的测试方法和关注点",
        "user_plan_ref": "用户方案中对应的测试点描述（如有）"
      }
    ]
  }
}
```

**字段说明：**
- `source`: 测试点来源，`"ai"` 为 AI 分析生成、`"user_plan"` 为用户方案独有、`"ai+user"` 为两者共识
- `user_plan_ref`: 引用用户原始测试方案中的描述文本，便于溯源
- `user_plan_coverage`: 用户方案覆盖度统计，`coverage_rate` 必须为 100%

### Step 9: 质量自检

输出前检查：
- [ ] 每个 feature 至少有 2 个关联测试点
- [ ] P0 测试点覆盖了所有核心功能的验收标准
- [ ] 边界测试点包含了 AI Agent 特有场景（模糊query、超出范围等）
- [ ] 回归测试点覆盖了所有 tech_changes 的影响范围
- [ ] 性能测试点与 constraints.performance 一一对应
- [ ] 每个测试点都有明确的 expected_behavior
- [ ] **如有用户测试方案**：`user_plan_coverage.coverage_rate` 为 100%
- [ ] **如有用户测试方案**：每个用户方案测试点都能映射到至少一个 test_point
- [ ] 每个测试点的 `source` 字段已正确标注
- [ ] JSON 结构合法且 test_points 数组非空

## 注意事项

- 测试要点的粒度要适中：太粗会遗漏场景，太细会导致用例爆炸
- AI Agent 场景要特别关注意图识别和响应质量的测试点
- 对于改动影响不确定的区域，宁可多加回归测试点
- 输出的 JSON 必须用 ```json 代码块包裹
