# 集成测试规范（通用规范）

> **本文件是《测试类型规范》的一部分，专注于集成测试自动化用例规则**
> 
> 主规范文件：[../SKILL.md](../SKILL.md)
> 
> 其他测试类型：
> - [e2e-test.md](e2e-test.md) - 端到端测试规范
> - [test-case-to-automation.md](test-case-to-automation.md) - 转自动化测试规范

> ⚠️ **【核心要求】创建或修改 test_*.py / test_*.md 文件后，必须执行 Checker 过程！**
> 
> ⚠️ **【AI Agent 强制执行要求】测试脚本生成后，必须立即自主执行完整的Checker流程！**
> - ✅ **必须由AI Agent自主执行**，无需用户手动触发
> - ✅ 必须使用 `test-script-debugging-healing` skill 进行脚本调试和自愈
> - ✅ 必须使用 `bug-identification-management` skill 进行Bug识别和业务限制处理
> 
> Checker 过程详见：`bug-identification-management` skill，包括：
> 1. Markdown 格式检查（Tab缩进、步骤/预期1v1对应）
> 2. 运行 pytest 测试（⚠️ 必须执行）
> 3. 三步分析失败原因（包含业务限制怀疑）
> 4. **业务限制自主识别与处理**（⚠️ 必须自主执行）🆕
>    - 自主识别业务限制
>    - 自主记录到项目特定的业务限制规范
>    - 自主应用业务限制到测试用例
> 5. **自动修复**（Category C测试数据问题必须自动修复）🆕
>    - **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回和业务理解智能修复 🆕
> 6. **循环检查**（修复后重新执行完整Checker流程，直到符合规范）🆕
>    - **正向用例的 Category C 问题**：不限制循环次数 🆕
>    - **反向用例/其他用例**：最多5次循环
> 7. 生成 Checker 结果报告（包含自动修复统计、循环检查状态、业务限制识别记录）🆕

## 📋 规范层级说明

**本规范基于以下规范**：
- **《测试开发基础规范》**（`test-development-foundation`）- 核心开发原则（SOLID、KISS、DRY等）和 pytest 测试框架通用规范
- **《测试用例设计规范》**（`test-case-design`）- 用例设计方法
- **《Bug识别与管理规范》**（`bug-identification-management`）- Checker检查流程
- **《测试对象分析规范》**（`test-object-analysis` skill）- 通用的业务工作流分析方法
- 项目特定的业务工作流规范应在项目定制部分定义（如AMS项目的 `ams-test-object-analysis` skill）★★ **集成测试、端到端测试重要依据**

### 规范继承关系图

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                      第0层：核心规范层 (Core Layer)                          │
├─────────────────────────────────────────────────────────────────────────────┤
│                    python_development_standards.mdc                         │
│                    Python开发基础规范                                        │
│  ────────────────────────────────────────────────────────────────────────   │
│  理论基础：SOLID、KISS、DRY、YAGNI、Clean Code、重构、认知心理学             │
└─────────────────────────────────────────────────────────────────────────────┘
                                     ↓
                                   继承
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                         第1层：基础规范层 (Foundation Layer)                 │
├──────────────────────────────────┬──────────────────────────────────────────┤
│ pytest_framework_general_rules   │ ams_test_design_methodology.mdc          │
│ .mdc                             │ (测试用例设计方法论)                       │
│ (pytest通用规范)                  │                                         │
│ • 项目结构规范                   │ • 核心设计原则（Myers/Google/FIRST）      │
│ • 命名规范                       │ • 等价类划分法                           │
│ • 测试用例编写规范               │ • 边界值分析法                           │
│ • Setup和Teardown规范           │ • 正向/反向/安全用例设计                  │
│ • Fixture使用规范               │ • 组合测试设计                           │
│ • 参数化测试规范                 │ • 路径覆盖设计                           │
│ • 断言规范、日志规范             │ • 用例文档输出格式                       │
│ • 标记使用规范                   │                                         │
└──────────────────────────────────┴──────────────────────────────────────────┘
                                     ↓
                               继承 + 扩展
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第2层：ams_integration_test.mdc (本文档)                  │
│                    (集成测试专项规范 - 应用规范层)                            │
├─────────────────────────────────────────────────────────────────────────────┤
│  继承核心规范 + 通用规范 + 测试设计方法论的全部内容 +                         │
│                                                                             │
│  集成测试特有/扩展内容：                                                     │
│  ✓ 集成测试定义和特点                                                       │
│  ✓ 业务流程设计原则  ←── 引用 ams_business_workflow.mdc                    │
│  ✓ 数据依赖管理 (特有)                                                      │
│  ✓ 多步骤清理机制 (扩展)                                                    │
│  ✓ 流程步骤命名规范 (特有)                                                  │
│  ✓ 中间状态验证 (特有)                                                      │
│  ✓ 数据一致性验证 (特有)  ←── 引用 data-validation skill                 │
│  ✓ 异常恢复验证 (特有)                                                      │
│  ✓ Fixture高级应用 (扩展)                                                  │
│  ✓ 集成测试最佳实践 (扩展)                                                  │
└─────────────────────────────────────────────────────────────────────────────┘
                                     ↓
                                   引用
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第3层：ams_test_checker.mdc                               │
│                    (Checker检查规范 - 检查层)                                │
├─────────────────────────────────────────────────────────────────────────────┤
│  执行检查：Python代码质量、pytest规范、用例设计规范、Markdown格式            │
│  集成测试特有：Category D（时序问题）、清理机制检查、数据依赖检查            │
│  触发条件：**/test_cases/**/*.py, **/test_cases/**/*.md                     │
└─────────────────────────────────────────────────────────────────────────────┘
```

**规范层级**：
- **核心规范**：`python_development_standards.mdc` - Python开发基础原则（SOLID、KISS、DRY等）
- **基础规范**：`pytest_framework_general_rules.mdc` - pytest测试框架通用规范
- **设计规范**：`ams_test_design_methodology.mdc` - 测试用例设计方法论
- **业务规范**：`ams_business_workflow.mdc` - 业务工作流定义（集成测试、端到端测试重要依据）
- **本规范**：`ams_integration_test.mdc` - 集成测试专项规范
- **检查规范**：`ams_test_checker.mdc` - Checker检查流程
- **数据规范**：`data-validation` skill - 数据库校验规范

**规范关系**：
- 本规范**继承**核心规范的所有原则（SOLID、KISS、DRY、代码整洁、认知负荷等）
- 本规范**继承**通用规范的所有内容（项目结构、命名规范、Setup/Teardown、Fixture、参数化、断言、日志、标记、配置等）
- 本规范**继承**测试设计方法论的所有方法（等价类划分、边界值分析、用例分类设计等）
- 本规范**扩展**集成测试特有的内容（流程设计、数据依赖、清理机制、多步骤验证等）
- 本规范**引用**业务工作流规范定义业务流程（集成测试、端到端测试必须遵循）
- 本规范**引用**Checker规范执行检查、引用数据库规范进行数据校验
- 当基础规范与本规范存在冲突时，以本规范为准（针对集成测试的特殊性）

### 如何使用本规范

1. **首次学习路径**
   ```
   Step 0: 阅读 python_development_standards.mdc
           ↓ 掌握核心开发原则（SOLID、KISS、DRY、代码整洁）
   Step 1: 阅读 ams_test_design_methodology.mdc
           ↓ 掌握测试用例设计方法论（等价类、边界值、用例分类）
   Step 2: 阅读 pytest_framework_general_rules.mdc
           ↓ 掌握pytest基础规范
   Step 3: 阅读本规范 (ams_integration_test.mdc)
           ↓ 了解集成测试特点
   Step 4: 了解 ams_test_checker.mdc
           ↓ 掌握Checker检查流程
   Step 5: 结合规范编写集成测试
   ```

2. **日常使用路径**
   - **代码质量**：参考核心规范（SOLID、KISS、DRY、函数设计、命名）
   - **设计测试用例**：参考测试设计方法论（等价类划分、边界值分析、用例分类）
   - **编写基础代码**：参考通用规范（命名、结构、断言、日志等）
   - **设计流程测试**：参考本规范（流程设计、数据依赖、清理机制）
   - **数据库校验**：参考数据库规范（DDL解析、数据验证）
   - **执行Checker**：参考Checker规范（静态检查、动态检查、分类处理）
   - **遇到问题**：核心规范 → 设计方法论 → 通用规范 → 本规范

3. **规范标注说明**
   - **继承自核心规范**：遵循SOLID、KISS、DRY等核心原则
   - **继承自测试设计方法论**：遵循等价类、边界值、用例分类设计方法
   - **继承自通用规范**：完全遵循通用规范，不再重复定义
   - **扩展自通用规范**：在通用规范基础上增加集成测试特定内容
   - **集成测试特有**：集成测试独有的规范，基础规范中不存在
   - **引用Checker规范**：测试编写完成后执行Checker检查

### 规范内容对比表

| 规范内容 | 通用规范 | 集成测试规范 | 说明 |
|---------|---------|-------------|------|
| 项目结构 | ✓ 完整定义 | 继承 + 扩展目录结构 | 集成测试增加 `ams_integration/` 目录 |
| 命名规范 | ✓ 完整定义 | 继承 | 完全遵循通用规范 |
| 测试用例编写 | ✓ 基础结构 | 继承 + 扩展流程测试 | 增加多步骤流程测试结构 |
| Setup/Teardown | ✓ 完整定义 | 继承 + 强化 | 强调使用Fixture，增加多步骤清理 |
| Fixture使用 | ✓ 基础用法 | 继承 + 高级应用 | 增加工厂模式、多阶段清理等 |
| 参数化测试 | ✓ 完整定义 | 继承 | 完全遵循通用规范 |
| 断言规范 | ✓ 基础断言 | 继承 + 扩展 | 增加状态断言、一致性断言 |
| 日志规范 | ✓ 基础规范 | 继承 + 扩展 | 增加清理操作日志、流程分隔符 |
| 标记使用 | ✓ 完整定义 | 继承 + 集成标记 | 必须同时使用三个标记：`integration`、`sit`、`regression` |
| 配置管理 | ✓ 完整定义 | 继承 | 完全遵循通用规范 |
| 测试数据管理 | ✓ 基础管理 | 继承 + 数据依赖 | 增加数据依赖管理、数据流转 |
| 测试报告 | ✓ 完整定义 | 继承 | 完全遵循通用规范 |
| 流程设计 | - | ✓ 集成测试特有 | 业务流程设计、步骤拆分 |
| 数据依赖管理 | - | ✓ 集成测试特有 | 步骤间数据传递和验证 |
| 中间状态验证 | - | ✓ 集成测试特有 | 每个步骤的状态验证 |
| 数据一致性验证 | - | ✓ 集成测试特有 | 多接口数据一致性 |
| 异常恢复验证 | - | ✓ 集成测试特有 | 系统恢复能力验证 |

---

## 📝 更新记录

| 版本 | 日期 | 更新内容 | 更新人 |
|-----|------|---------|--------|
| v1.11 | 2026-01-21 | **重要增强**：大幅加强数据一致性与准确性校验的检查点设计，新增"数据一致性校验检查点设计"章节，包含操作前快照、API与API一致性、API与DB一致性、DB与DB一致性、数据准确性、事务一致性等6大类检查点，并针对不同操作类型（申购、赎回、转账、分红、更新设置）提供详细的校验检查点清单 | AI Agent |
| v1.10 | 2026-01-21 | **重要修复**：修复模板示例中"检查 fixture 数据准备状态"的缩进问题，明确说明该步骤必须使用3个Tab（测试步骤层级），并在缩进层级定义和格式检查清单中强调 | AI Agent |
| v1.9 | 2026-01-21 | **重要更新**：在 Checker 过程章节添加详细的执行步骤说明，包括静态检查、运行测试、三步分析、修正代码文档、重新验证、生成报告等完整流程 | AI Agent |
| v1.8 | 2026-01-21 | **重要更新**：引用《AMS业务工作流规范》，集成测试流程设计必须遵循业务工作流定义，新增"业务工作流遵循原则" | AI Agent |
| v1.7 | 2026-01-21 | **强制要求**：测试数据准备应优先自行构建，避免依赖配置中的预置数据，新增"测试数据准备优先自行构建原则" | AI Agent |
| v1.6 | 2026-01-20 | **优化**：Fixture 数据准备失败时使用 `pytest.fail()` 标记为失败，而不是 skip，避免错过问题 | AI Agent |
| v1.5 | 2026-01-19 | **强制要求**：用例部分严格禁止空行（分类之间、用例之间、用例内部均禁止空行） | AI Agent |
| v1.4 | 2026-01-19 | **强制要求**：加强 Markdown 文档格式约束，禁止使用表格/标题层级描述用例，必须使用 Tab 缩进层级结构 | AI Agent |
| v1.3 | 2026-01-19 | **强制要求**：Fixture 禁止回退逻辑，数据准备失败必须明确标记为测试失败，新增"Fixture 禁止回退原则" | AI Agent |
| v1.2 | 2026-01-19 | **强制要求**：每次修改 Python 测试文件后必须执行 Checker 过程，新增"Checker 强制执行原则" | AI Agent |
| v1.1 | 2026-01-15 | **强制要求**：所有集成测试用例必须同时使用三个标记：`@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression` | AI Agent |
| v1.0 | 2026-01-15 | 初始版本：建立在通用规范基础上的集成测试专项规范 | AI Agent |

---

## 目录

1. [项目概述](#项目概述)
2. [集成测试定义](#集成测试定义)
3. [集成测试流程设计](#集成测试流程设计)
4. [测试用例生成规范](#测试用例生成规范)
5. [关键规范](#关键规范)
6. [集成测试特有规范](#集成测试特有规范)
7. [重要原则](#重要原则)
8. [Checker过程](#checker-过程)
9. [生成流程](#生成流程)
10. [集成测试最佳实践](#集成测试最佳实践)
11. [注意事项](#注意事项)
12. [示例：完整的集成测试用例](#示例完整的集成测试用例)
13. [规范总结](#规范总结)

---

## 项目概述
这是一个基于 pytest 的自动化测试项目的**集成测试规则**，主要用于测试 AMS (Asset Management System) 相关的**业务流程**。

**核心原则**：
1. **继承通用规范的所有原则**（参见 `pytest_framework_general_rules.mdc`）
2. 本项目是自动化测试项目，**严格禁止修改任何接口的 response 数据**（继承自通用规范）
3. 集成测试关注**完整的业务流程**，验证多个接口按业务逻辑组合调用的正确性，包括数据流转、状态变化、异常处理等
4. 集成测试必须具备**数据隔离**和**清理机制**，确保测试可重复执行且不影响其他测试

## 集成测试定义

### 什么是集成测试
集成测试是验证多个接口组合在一起，按照业务流程正确协作的测试。与单接口测试不同：
- **单接口测试**：测试单个接口的输入输出、参数校验、异常处理
- **集成测试**：测试完整的业务流程，验证多个接口的协作、数据流转、状态转换

### 集成测试的特点
1. **多步骤流程**：按照业务逻辑顺序调用多个接口
2. **数据依赖**：后续步骤依赖前置步骤的返回数据
3. **状态验证**：验证每个步骤的状态变化和最终状态
4. **端到端验证**：验证从起点到终点的完整业务流程
5. **数据隔离**：每个测试用例应该使用独立的测试数据，不相互影响
6. **清理机制**：测试完成后应清理测试数据，恢复初始状态

### 集成测试的适用场景
1. **创建-查询-更新-删除**（CRUD）完整流程
2. **申请-审批-执行**流程（如产品申购、赎回）
3. **数据一致性**验证（如订单创建后库存变化）
4. **状态机流转**验证（如订单状态：待支付->已支付->已完成）
5. **权限和角色**组合验证（如管理人创建产品，投资者申购）
6. **异常恢复**流程（如支付失败后重试）

## 集成测试流程设计

> ⚠️ **【重要】业务工作流遵循原则**
> 
> 集成测试的流程设计**必须遵循《AMS业务工作流规范》**（`ams_business_workflow.mdc`）中定义的业务工作流：
> - 测试用例应按照工作流定义的步骤设计
> - 验证点必须与工作流定义一致
> - 覆盖工作流的正常路径和异常分支
> - 端到端测试应覆盖完整的工作流链路

### 流程设计原则
1. **遵循业务工作流定义**：参考 `ams_business_workflow.mdc` 中定义的工作流，确保测试用例与业务工作流一致
2. **明确业务目标**：清楚测试的业务流程是什么，起点和终点是什么
3. **拆分关键步骤**：将完整流程拆分为多个关键步骤（按照工作流定义）
4. **定义数据依赖**：明确每个步骤的输入来自哪里（配置、前置步骤返回、新生成）
5. **设计验证点**：每个步骤需要验证什么（返回值、状态、数据一致性），验证点必须与工作流定义一致
6. **考虑异常场景**：正常流程、异常流程、边界情况（参考工作流定义的异常场景）
7. **设计清理策略**：如何清理测试数据，恢复初始状态

### 流程设计示例

#### 示例1：产品申购完整流程
**业务目标**：验证投资者申购产品的完整流程

**关键步骤**：
1. 准备阶段：创建测试产品（管理人操作）
2. 申购阶段：投资者提交申购申请
3. 审批阶段：管理人审批申购申请
4. 确认阶段：查询申购结果，验证产品份额
5. 清理阶段：删除测试数据

**数据依赖**：
- 步骤1输出：`product_id`（产品ID）
- 步骤2输入：`product_id`，输出：`apply_id`（申购ID）
- 步骤3输入：`apply_id`
- 步骤4输入：`product_id`, `apply_id`
- 步骤5输入：`product_id`, `apply_id`

**验证点**：
- 步骤1：产品创建成功，状态为"可申购"
- 步骤2：申购申请提交成功，状态为"待审批"
- 步骤3：审批通过，申购状态变为"已确认"
- 步骤4：产品份额正确增加
- 步骤5：测试数据清理完成

#### 示例2：资金转账完整流程
**业务目标**：验证用户之间的资金转账流程

**关键步骤**：
1. 准备阶段：查询转出方和转入方的初始余额
2. 转账阶段：发起转账请求
3. 确认阶段：查询转账结果
4. 验证阶段：验证双方余额变化正确
5. 清理阶段：执行反向转账，恢复初始状态

**数据依赖**：
- 步骤1输出：`from_balance`, `to_balance`（初始余额）
- 步骤2输入：`from_user_id`, `to_user_id`, `amount`，输出：`transfer_id`（转账ID）
- 步骤3输入：`transfer_id`
- 步骤4输入：`from_user_id`, `to_user_id`, `from_balance`, `to_balance`, `amount`
- 步骤5输入：`to_user_id`, `from_user_id`, `amount`

**验证点**：
- 步骤1：成功获取初始余额
- 步骤2：转账请求提交成功
- 步骤3：转账状态为"已完成"
- 步骤4：转出方余额减少正确，转入方余额增加正确
- 步骤5：余额恢复到初始状态

## 测试用例生成规范

> **注意**：本节基于通用规范的测试用例编写规范，增加了集成测试特有的内容。通用规范的内容请参考 `pytest_framework_general_rules.mdc`。

### 当用户提供集成测试需求时，需要按以下步骤生成测试用例：

#### 1. 分析业务流程（集成测试特有）
- **参考业务工作流规范**：查阅 `ams_business_workflow.mdc`，找到相关的工作流定义
- **理解业务目标和完整流程**：基于工作流定义理解业务流程
- **识别涉及的接口和角色**：按照工作流定义识别接口和角色
- **确定数据流和依赖关系**：按照工作流定义确定数据依赖
- **设计验证点和清理策略**：验证点必须与工作流定义一致

#### 2. 确认依赖的 API 方法
- 检查所有需要的 API 方法是否已存在于 `apis/ams/ams_api_handle.py` 或 `apis/earn/earn_api_handle.py`
- 如果 API 方法不存在，需要先按照单接口测试规则生成对应的 API 方法
- 确保 API 方法的返回值满足集成测试的需求（原样返回，不修改）

#### 3. 设计测试用例结构（集成测试特有）
- 使用类封装完整的业务流程测试
- **优先使用 Fixture** 准备测试数据和环境（继承自通用规范的Setup/Teardown规范和Fixture使用规范）
- 使用 yield fixture 实现清理机制（推荐）
- 明确标注每个步骤的依赖关系

#### 4. 生成测试用例 Python 文件（test_cases/ams_integration/{category}/test_{flow_name}.py）

**文件命名规范**（继承自通用规范，集成测试特化）：
- 命名格式：`test_{业务流程名称}.py`
- 使用下划线连接，描述性命名
- 示例：
  - `test_product_subscription_flow.py`（产品申购流程）
  - `test_fund_transfer_flow.py`（资金转账流程）
  - `test_product_redemption_flow.py`（产品赎回流程）
  - `test_user_registration_and_kyc_flow.py`（用户注册和KYC流程）

**目录结构**（集成测试特有）：
- `test_cases/ams_integration/`: 集成测试根目录
  - `product/`: 产品相关业务流程
  - `fund/`: 资金相关业务流程
  - `user/`: 用户相关业务流程
  - `performance/`: 业绩相关业务流程
  - `other/`: 其他业务流程

> **继承通用规范**：以下内容完全继承自 `pytest_framework_general_rules.mdc`，不再重复定义。

**作者名获取**（继承自通用规范）：通过运行 `git config user.name` 命令获取 Git 配置的用户名作为作者名。如果获取失败，使用默认值 "Auto Generated"。

**change_log 增量补充规则**（继承自通用规范）：
- 初始版本：`# {日期}：初始版本`
- 增量更新：在 change_log 中追加新行，格式为 `# {日期}：{改动描述}`
- 改动描述应清晰说明本次改动内容
- 保持时间顺序，最新的改动在最下方

**测试步骤与预期结果1v1对应原则（继承自通用规范，必须严格遵守）**：
- **核心原则**：每个测试步骤必须有且仅有一个明确的预期结果，测试步骤与预期结果必须严格1v1对应
- **完整定义请参考通用规范**：详细的对应关系要求、代码结构要求、Markdown文档要求等，请参考 `pytest_framework_general_rules.mdc` 的"测试步骤与预期结果1v1对应原则"章节

文件结构：
```python
# description：{业务流程描述}
# author：{作者名}  # 从 git config user.name 获取
# date：{当前日期 YYYY-MM-DD}
# change_log:
# {日期}：初始版本
# {日期}：{改动描述}  # 增量更新时追加
import json
import uuid
import allure
from gate_atf_utils.log_util import logger
import pytest

from config import config
from test_cases.conftest import report_case, allure_author
# 注：ams_api 和 mysql_handle 通过 conftest.py 中的 fixtures 注入
# fixtures 定义位置：test_cases/ams_integration/conftest.py

common_config = config.get('ams').get('ams_test_case_config').get('common')

@allure_author("{作者名}")  # 从 git config user.name 获取
@allure.feature("{业务流程功能描述}")
class Test{FlowClassName}:
    """
    {业务流程完整描述}
    
    注：本测试类使用的 fixture 定义在 test_cases/ams_integration/conftest.py 中
    可用的 fixtures：
    - prepare_new_user: 准备新用户测试数据
    - prepare_manager_apply_data: 准备已完成首次申请的测试数据
    - integration_ams_api: AMS API 客户端
    - integration_mysql_handle: MySQL 数据库连接
    """
    case_set_name = "{测试集名称}"
    case_set_id = {测试集ID}  # 需要用户提供或使用默认值
    # 注：ams_api 和 mysql_handle 通过 fixture 注入，不再作为类变量
    
    # 从配置获取测试数据（静态配置）
    manager_uid = common_config.get('manager_uid')
    investor_uid = common_config.get('investor_uid')
    # 其他需要的配置数据...
    
    # 注：fixture 定义已迁移至 test_cases/ams_integration/conftest.py
    # 请勿在测试类中定义 fixture，应使用 conftest.py 中的公共 fixture
    
    # ==================== 正向流程用例 ====================
    @allure.story("{正向流程描述}")
    @pytest.mark.integration      # 必须：集成测试标记
    @pytest.mark.sit             # 必须：SIT环境标记
    @pytest.mark.regression      # 必须：回归测试标记
    @pytest.mark.engine_regression  # 可选：引擎回归测试标记
    @report_case(case_name="{用例名称}", set_name=case_set_name, set_id=case_set_id)
    def test_{flow_name}_success(self, prepare_test_data):
        """
        正向用例：{业务流程完整描述}
        
        业务流程：
        1. {步骤1描述}
        2. {步骤2描述}
        3. {步骤3描述}
        ...
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：{准备操作描述} -> 预期结果1：{准备操作的预期结果}
        2. 步骤2：{第一个业务操作} -> 预期结果2：{第一个业务操作的预期结果}
        3. 步骤3：验证步骤2的返回数据 -> 预期结果3：{返回数据的预期内容}
        4. 步骤4：{第二个业务操作，使用步骤2的数据} -> 预期结果4：{第二个业务操作的预期结果}
        5. 步骤5：验证步骤4的返回数据 -> 预期结果5：{返回数据的预期内容}
        6. 步骤6：{查询最终状态} -> 预期结果6：{最终状态的预期值}
        7. 步骤7：验证最终数据一致性 -> 预期结果7：{数据一致性的预期结果}
        ...
        
        数据清理：通过 fixture 的 teardown 自动清理
        """
        logger.info("=== 开始测试：{业务流程名称} ===")
        
        # ==================== 从 fixture 获取依赖 ====================
        test_data = prepare_test_data
        user_id = test_data['user_id']
        apply_uuid = test_data['apply_uuid']
        ams_api = test_data['ams_api']  # 从 fixture 获取 API 客户端
        mysql_handle = test_data['mysql_handle']  # 从 fixture 获取数据库连接
        
        # ==================== 业务流程执行 ====================
        # 步骤1：{第一个业务操作描述}
        # 例如：投资者提交申购申请
        step1_response = ams_api.{api_method_1}({参数})  # 使用 fixture 提供的 ams_api
        logger.info(f"步骤1响应: {step1_response}")
        # 预期结果1：{第一个业务操作的预期结果}
        assert step1_response['code'] == 0, \
            f"步骤1失败：期望code为0，实际为{step1_response.get('code')}, 错误信息: {step1_response.get('message')}"
        
        # 步骤2：验证步骤1的返回数据
        # 预期结果2：{返回数据的预期内容}
        assert step1_response['data'] is not None, \
            "步骤2失败：返回数据不应为空"
        assert 'key_field' in step1_response['data'], \
            "步骤2失败：返回数据中应包含关键字段"
        # 提取后续步骤需要的数据
        key_data = step1_response['data']['key_field']
        
        # 步骤3：{第二个业务操作描述，使用步骤1的数据}
        # 例如：管理人审批申购申请
        step3_response = ams_api.{api_method_2}(key_data, {其他参数})  # 使用 fixture 提供的 ams_api
        logger.info(f"步骤3响应: {step3_response}")
        # 预期结果3：{第二个业务操作的预期结果}
        assert step3_response['code'] == 0, \
            f"步骤3失败：期望code为0，实际为{step3_response.get('code')}, 错误信息: {step3_response.get('message')}"
        
        # 步骤4：查询数据库验证状态
        step4_result = mysql_handle.execute_query_sql(  # 使用 fixture 提供的 mysql_handle
            "SELECT status FROM table WHERE id = %s", (key_data,)
        )
        logger.info(f"步骤4：数据库查询结果: {step4_result}")
        # 预期结果4：数据库状态正确
        assert len(step4_result) > 0, "步骤4失败：数据库中应存在记录"
        assert step4_result[0]['status'] == 'expected_status', \
            f"步骤5失败：期望状态为'expected_status'，实际为'{step4_response['data'].get('status')}'"
        
        # ==================== 结果验证阶段 ====================
        # 步骤6：{查询最终状态}
        # 例如：查询产品份额
        step6_response = self.ams_api.{api_method_3}({参数})
        logger.info(f"步骤6响应: {step6_response}")
        # 预期结果6：{最终状态的预期值}
        assert step6_response['code'] == 0, \
            f"步骤6失败：查询失败，响应: {step6_response}"
        
        # 步骤7：验证最终数据一致性
        # 预期结果7：{数据一致性的预期结果}
        # 例如：验证份额正确增加
        # assert step6_response['data']['shares'] == expected_shares, \
        #     f"步骤7失败：期望份额为{expected_shares}，实际为{step6_response['data'].get('shares')}"
        
        logger.info(f"✅ 业务流程验证通过：{case_name}")
    
    # ==================== 异常流程用例 ====================
    @allure.story("{异常流程描述}")
    @pytest.mark.integration      # 必须：集成测试标记
    @pytest.mark.sit             # 必须：SIT环境标记
    @pytest.mark.regression      # 必须：回归测试标记
    @report_case(case_name="{异常用例名称}", set_name=case_set_name, set_id=case_set_id)
    def test_{flow_name}_exception(self, prepare_test_data):
        """
        异常用例：{异常场景描述}
        
        业务流程：
        1. {正常步骤1}
        2. {异常步骤2}（模拟异常）
        3. {验证异常处理}
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：{正常操作} -> 预期结果1：{正常操作成功}
        2. 步骤2：{触发异常的操作} -> 预期结果2：{返回错误码或抛出异常}
        3. 步骤3：验证异常处理 -> 预期结果3：{异常被正确处理}
        4. 步骤4：验证数据未被错误修改 -> 预期结果4：{数据保持一致}
        ...
        
        数据清理：通过 fixture 的 teardown 自动清理
        """
        logger.info("=== 开始测试：{异常流程名称} ===")
        case_name = "{异常用例名称}"
        
        test_data = prepare_test_data
        
        # 步骤1：{正常操作描述}
        step1_response = self.ams_api.{api_method_1}({参数})
        logger.info(f"步骤1响应: {step1_response}")
        # 预期结果1：{正常操作成功}
        assert step1_response['code'] == 0, \
            f"步骤1失败：正常操作应成功，响应: {step1_response}"
        
        # 步骤2：{触发异常的操作描述}
        # 例如：使用无效参数调用接口
        step2_response = self.ams_api.{api_method_2}(invalid_param)
        logger.info(f"步骤2响应: {step2_response}")
        # 预期结果2：{返回错误码}
        assert step2_response['code'] != 0, \
            f"步骤2失败：异常操作应返回错误码，实际返回: {step2_response}"
        
        # 步骤3：验证异常处理
        # 预期结果3：{异常被正确处理，返回合理的错误信息}
        assert 'message' in step2_response, \
            "步骤3失败：响应中应包含错误信息"
        assert step2_response['message'] != 'ok', \
            "步骤3失败：异常场景不应返回'ok'"
        
        # 步骤4：验证数据未被错误修改
        # 查询数据，确保异常操作未影响数据状态
        step4_response = self.ams_api.{api_method_3}({参数})
        logger.info(f"步骤4响应: {step4_response}")
        # 预期结果4：{数据保持原始状态，未被错误修改}
        assert step4_response['code'] == 0, \
            f"步骤4失败：查询失败，响应: {step4_response}"
        assert step4_response['data']['status'] == 'original_status', \
            f"步骤4失败：数据状态应保持不变，实际为: {step4_response['data'].get('status')}"
        
        logger.info(f"✅ 异常流程验证通过：{case_name}")
    
    # ==================== 边界场景用例 ====================
    @allure.story("{边界场景描述}")
    @pytest.mark.integration      # 必须：集成测试标记
    @pytest.mark.sit             # 必须：SIT环境标记
    @pytest.mark.regression      # 必须：回归测试标记
    @report_case(case_name="{边界用例名称}", set_name=case_set_name, set_id=case_set_id)
    def test_{flow_name}_boundary(self, prepare_test_data):
        """
        边界用例：{边界场景描述}
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：{边界场景操作} -> 预期结果1：{边界场景的预期结果}
        ...
        """
        logger.info("=== 开始测试：{边界场景名称} ===")
        # 边界场景测试逻辑...
        pass
```

#### 5. 生成测试用例 Markdown 文档（test_cases/ams_integration/{category}/test_{flow_name}.md）

文档结构（新文件，严格遵循测试步骤与预期结果1v1对应）：
```markdown
# {业务流程名称} - 集成测试用例文档

## 业务流程说明
{业务流程的详细描述，包括涉及的角色、接口、数据流等}

## 测试用例

正向流程
	{用例名称}
		前置条件：{前置条件描述，如果没有则为"无"}
			检查 fixture 数据准备状态
				fixture 数据准备成功，包含 {数据项1}、{数据项2} 等
			{第一个业务操作描述}
				接口返回 code=0，message='ok'
			验证第一个操作的返回数据
				返回数据包含 {字段1}、{字段2} 字段，且值符合预期
			{第二个业务操作描述，使用第一个操作的返回数据}
				接口返回 code=0，message='ok'
			验证第二个操作的返回数据
				返回数据中状态字段更新为预期值
			{查询最终状态}
				接口返回 code=0，查询成功
			验证最终数据一致性
				数据状态、数值等符合业务预期，流程完整正确
			清理测试数据
				测试数据清理成功

异常流程
	{异常用例名称}
		前置条件：{前置条件描述}
			检查 fixture 数据准备状态
				fixture 数据准备成功
			{正常操作}
				正常操作成功，返回 code=0
			{触发异常的操作}
				接口返回错误码（code != 0）
			验证异常处理
				返回合理的错误信息，错误信息描述清晰
			验证数据未被错误修改
				数据状态保持不变，未受异常操作影响
			清理测试数据
				测试数据清理成功

边界场景
	{边界用例名称}
		前置条件：{前置条件描述}
			检查 fixture 数据准备状态
				fixture 数据准备成功
			{边界场景操作}
				{边界场景的预期结果}
			...
```

**注意**：上述示例中的缩进必须使用 Tab 字符（\t），而不是空格。在代码中生成时，必须使用 `\t` 来表示 Tab。

### Markdown 文档格式强制约束（必须严格遵守）

> ⚠️ **格式约束是强制性的，违反将导致文档不符合规范**

#### 1. 缩进层级结构（必须使用 Tab 字符）

**缩进层级定义**：
- **一级（用例分类）**：无缩进，如 `正向流程`、`异常流程`、`边界场景`、`数据库验证`
- **二级（用例名称）**：1个 Tab，如 `\t验证已报名产品在实验组的状态`
- **三级（前置条件）**：2个 Tab，格式：`\t\t前置条件：{前置条件描述}`
- **四级（测试步骤）**：3个 Tab，如 `\t\t\t查询管理人的产品参赛信息列表`
  - **重要**：如果测试用例使用 fixture，第一个测试步骤必须是 `\t\t\t检查 fixture 数据准备状态`（3个Tab），对应的预期结果是 `\t\t\t\tfixture 数据准备成功`（4个Tab）
- **五级（预期结果）**：4个 Tab，如 `\t\t\t\t接口返回 code=0，message='ok'`

#### 2. 禁止使用的格式（严格禁止）

**❌ 禁止使用 Markdown 表格格式**：
```markdown
<!-- ❌ 错误示例：禁止使用表格 -->
| 步骤 | 操作 | 预期结果 |
|------|------|----------|
| 步骤1 | 检查 fixture 数据准备状态 | fixture 数据准备成功 |
| 步骤2 | 查询管理人的产品参赛信息列表 | 接口返回 code=0 |
```

**❌ 禁止使用多级 Markdown 标题**：
```markdown
<!-- ❌ 错误示例：禁止在用例内使用多级标题 -->
### 用例1：验证已报名产品在实验组的状态

**用例ID**: ct001abc12345

**业务流程**:
1. 管理人A的产品已报名实验组
```

**❌ 禁止使用空格缩进**：
```markdown
<!-- ❌ 错误示例：禁止使用空格缩进 -->
正向流程
    验证已报名产品在实验组的状态  <!-- 使用了4个空格，错误 -->
        前置条件：...               <!-- 使用了8个空格，错误 -->
```

**❌ 禁止在用例部分使用空行**：
```markdown
<!-- ❌ 错误示例：用例部分禁止空行 -->
正向流程
	验证已报名产品在实验组的状态
		前置条件：...
			检查 fixture 数据准备状态
				fixture 数据准备成功
                              <!-- ❌ 禁止：用例内部不能有空行 -->
	验证管理人参赛产品列表查询    <!-- ❌ 禁止：用例之间不能有空行 -->
		前置条件：...

异常流程                          <!-- ❌ 禁止：分类之间不能有空行 -->
	已报名产品重复报名同组别被拒绝
```

#### 3. 空行控制规则（严格禁止）

> ⚠️ **用例部分（`## 测试用例` 到下一个 `##` 之间）严格禁止空行**

**空行控制原则**：
- **`## 测试用例` 前后可以有空行**（章节分隔）
- **用例分类之间禁止空行**（如 `正向流程` 和 `异常流程` 之间）
- **同一分类下的用例之间禁止空行**
- **用例内部（前置条件、步骤、预期结果之间）禁止空行**
- **最后一个用例到 `## 测试数据说明` 之间可以有1个空行**（章节分隔）

**为什么禁止空行**：
1. 保持用例结构紧凑，便于阅读
2. 避免解析工具误判层级关系
3. 确保格式一致性

#### 4. 正确格式示例

**✅ 正确示例：使用 Tab 缩进层级结构，无空行**：
```markdown
正向流程
	验证已报名产品在实验组的状态
		前置条件：管理人A的产品已报名实验组，fixture数据准备成功
			检查 fixture 数据准备状态
				fixture 数据准备成功，包含 manager_uid、product_id、ams_api
			查询管理人的产品参赛信息列表
				接口返回 code=0，message='ok'，查询成功
			验证产品在参赛列表中
				产品存在于参赛列表，返回数据包含该产品记录
			验证产品组别为实验组
				产品的 contest_group_id=3（实验组）
	验证管理人参赛产品列表查询
		前置条件：管理人已有参赛产品，fixture数据准备成功
			检查 fixture 数据准备状态
				fixture 数据准备成功
			查询管理人的产品参赛列表
				接口返回 code=0，message='ok'，查询成功
异常流程
	已报名产品重复报名同组别被拒绝
		前置条件：管理人的产品A已导入实验组，fixture数据准备成功
			检查 fixture 数据准备状态
				fixture 数据准备成功
			尝试将已报名产品再次报名同组别
				接口返回 code=-1，提示产品已存在
			验证错误信息包含"already exists"
				错误信息包含产品已存在的提示
```

#### 5. 格式检查清单

生成或修改 Markdown 文档时，必须检查：

- [ ] 用例分类（正向流程/异常流程/边界场景）无缩进
- [ ] 用例名称使用 1 个 Tab 缩进
- [ ] 前置条件使用 2 个 Tab 缩进，格式为 `前置条件：{描述}`
- [ ] 测试步骤使用 3 个 Tab 缩进，直接描述操作
  - [ ] **重要**：如果使用 fixture，第一个测试步骤必须是 `检查 fixture 数据准备状态`（3个Tab），不是2个Tab
- [ ] 预期结果使用 4 个 Tab 缩进，紧跟在对应步骤后
  - [ ] **重要**：`检查 fixture 数据准备状态` 对应的预期结果 `fixture 数据准备成功` 必须使用4个Tab，不是3个Tab
- [ ] **未使用 Markdown 表格格式**
- [ ] **未使用多级 Markdown 标题（###、**加粗**等）描述用例结构**
- [ ] **只使用 Tab 字符缩进，未使用空格**
- [ ] **用例部分无空行**（分类之间、用例之间、用例内部均无空行）
- [ ] 每个测试步骤后紧跟对应的预期结果（1v1 对应）
- [ ] 前置条件有且只有 1 条

#### 6. 文档整体结构

```markdown
# {业务流程名称} - 集成测试用例文档

## 业务流程说明
{业务流程的详细描述}

涉及的接口：
- 接口1 `api_method_1`
- 接口2 `api_method_2`

## 测试用例

正向流程
	{用例名称1}
		前置条件：{前置条件描述}
			检查 fixture 数据准备状态
				fixture 数据准备成功
			{测试步骤1}
				{预期结果1}
			{测试步骤2}
				{预期结果2}
	{用例名称2}
		前置条件：{前置条件描述}
			检查 fixture 数据准备状态
				fixture 数据准备成功
			{测试步骤1}
				{预期结果1}
异常流程
	{异常用例名称}
		前置条件：{前置条件描述}
			检查 fixture 数据准备状态
				fixture 数据准备成功
			{测试步骤1}
				{预期结果1}

## 测试数据说明
{fixture 和测试数据的说明}

## 变更记录
| 日期 | 版本 | 变更说明 | 作者 |
|------|------|----------|------|
| {日期} | v1.0 | 初始版本 | {作者} |
```

> **说明**：变更记录部分可以使用 Markdown 表格，因为它不是测试用例步骤描述。

## 关键规范

> **规范继承说明**：本章节部分内容继承自通用规范（`pytest_framework_general_rules.mdc`），只列出集成测试特有或扩展的内容。完整的通用规范内容请参考基础规范文档。

### 1. 测试步骤与预期结果1v1对应原则（继承自通用规范，必须严格遵守）

> **详细定义请参考**：`pytest_framework_general_rules.mdc` 的"测试步骤与预期结果1v1对应原则"章节

**核心要求（摘要）**：
- 每个测试步骤必须有且仅有一个明确的预期结果
- 步骤编号与预期结果编号必须一一对应
- 格式：`# 步骤X：{操作描述}` 后紧跟 `# 预期结果X：{预期结果描述}` 和对应的断言
- 每个用例必须包含前置条件，且有且只能有1条前置条件

### 2. 数据依赖管理（集成测试特有）
- **显式声明依赖**：在代码注释和文档中明确标注每个步骤的输入来源
- **数据传递方式**：
  - 使用变量保存前置步骤的返回数据
  - 变量命名应清晰反映数据来源，如：`step2_product_id`, `apply_id_from_step3`
- **数据验证**：在使用依赖数据前，先验证数据的有效性
- **数据隔离**：不同测试用例使用独立的测试数据，避免相互影响
- **【强制】优先自行构建数据**（v1.7 新增）：
  - 测试数据应优先通过 API 接口或测试工具动态创建
  - 禁止依赖配置中的预置数据（除非只读测试且明确说明原因）
  - 确保每个测试用例使用独立构建的数据，避免数据污染

### 3. 清理机制（集成测试特有，扩展自通用规范的Setup/Teardown规范）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"Setup和Teardown规范"章节

- **清理时机**（集成测试推荐）：
  - **优先使用 pytest fixture 的 yield 机制**（推荐，继承自通用规范）
  - 或使用 setup/teardown 方法（参见通用规范）
  - 或在测试方法的 finally 块中
- **清理范围**（集成测试特化）：
  - 清理测试创建的所有数据（产品、订单、用户等）
  - 恢复修改的状态（如余额、份额等）
  - 删除临时文件或缓存
- **清理顺序**（集成测试特有）：
  - 按照数据依赖的逆序清理（后创建的先清理）
  - 例如：先清理订单，再清理产品，最后清理用户
- **清理失败处理**（继承自通用规范）：
  - 记录清理失败的日志
  - 不影响测试结果的判断
  - 可选：重试清理操作

### 4. 标记使用规范（继承并扩展自通用规范，集成测试强化）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"标记使用规范"章节

**集成测试必须使用的标记（强制要求）**：

所有集成测试用例**必须同时使用以下三个标记**：

1. **`@pytest.mark.integration`**（必须）
   - 标识这是集成测试用例
   - 用于筛选运行所有集成测试
   - 示例：`pytest -m integration`

2. **`@pytest.mark.sit`**（必须）
   - SIT (System Integration Test) - 系统集成测试标记
   - 用于在SIT环境中运行集成测试
   - 示例：`pytest -m sit`

3. **`@pytest.mark.regression`**（必须）
   - 回归测试标记
   - 确保集成测试纳入回归测试范围
   - 示例：`pytest -m regression`

**可选标记**：
- `@pytest.mark.engine_regression`：引擎改动回归测试（根据具体场景添加）
- `@pytest.mark.P0/P1/P2/P3`：优先级标记（根据用例重要性添加）

**标记使用示例**：
```python
@pytest.mark.integration    # 必须
@pytest.mark.sit           # 必须
@pytest.mark.regression    # 必须
@pytest.mark.engine_regression  # 可选
@pytest.mark.P0            # 可选
def test_example_flow(self):
    """集成测试用例"""
    pass
```

**运行集成测试的方式**：
```bash
# 运行所有集成测试
pytest -m integration

# 运行SIT环境的集成测试
pytest -m sit

# 运行回归测试中的集成测试
pytest -m "regression and integration"

# 组合标记运行
pytest -m "integration and P0"
```

### 5-13. 通用规范（继承自基础规范）

> **以下规范完全继承自通用规范**（`pytest_framework_general_rules.mdc`），不再详细列出：
> 
> - **case_id 使用规范**：可选参数，默认不填；如填写则为12位随机字符串，唯一且不可修改
> - **case_name 使用规范**：必须保证唯一性，已有case不允许修改
> - **文件命名**：遵循通用规范的命名约定
> - **测试数据来源**：遵循通用规范的测试数据管理规范
> - **断言规范**：遵循通用规范的断言规范（集成测试增加状态断言和一致性断言）
> - **日志规范**：遵循通用规范的日志规范（集成测试增加清理操作日志）
> - **作者名获取**：从 `git config user.name` 获取
> - **Markdown 文件缩进规范**：必须使用 Tab 字符（\t）
> - **增量 Markdown 文件规范**：创建增量文件，不修改原文件

### 13. 集成测试特有规范

> **说明**：以下规范是集成测试独有的，通用规范中不存在这些内容。这些规范是基于集成测试的特点（多步骤、数据依赖、状态流转）而制定的。

#### 13.1 流程步骤命名规范（集成测试特有）
- 使用 `step1_`, `step2_` 等前缀命名变量，清晰标识步骤顺序
- 变量名应反映数据来源，如：`step2_product_id`, `step3_apply_response`
- 避免使用泛化命名，如：`response`, `data`, `result`
- 示例：
  ```python
  # ✅ 推荐：清晰的步骤命名
  step1_create_response = self.ams_api.create_product(...)
  step1_product_id = step1_create_response['data']['product_id']
  
  step2_apply_response = self.ams_api.submit_subscription(step1_product_id, ...)
  step2_apply_id = step2_apply_response['data']['apply_id']
  
  # ❌ 不推荐：泛化命名
  response = self.ams_api.create_product(...)
  product_id = response['data']['product_id']
  
  response = self.ams_api.submit_subscription(product_id, ...)  # response被覆盖
  apply_id = response['data']['apply_id']
  ```

#### 13.2 中间状态验证（集成测试特有）
- 每个步骤执行后，必须立即验证该步骤的结果
- 不能只在流程最后验证，必须验证每个中间状态
- 中间状态验证包括：
  - 接口返回的 code 和 message
  - 关键数据字段的存在性和有效性
  - 业务状态的正确性
- **为什么需要中间状态验证**：
  - 快速定位问题（知道在哪个步骤失败）
  - 验证业务逻辑的每个环节
  - 确保数据正确传递到下一步

#### 13.3 数据一致性验证（集成测试特有）
- 在流程的关键节点，验证数据的一致性
- 例如：
  - 转账后验证双方余额变化
  - 申购后验证产品份额和用户持仓
  - 订单创建后验证订单列表和订单详情一致
- 一致性验证应使用独立的查询接口，而不是依赖前置步骤的返回
- **为什么需要一致性验证**：
  - 验证数据在多个服务/接口之间同步正确
  - 发现数据不一致的bug
  - 确保业务逻辑的完整性

##### 13.3.1 数据一致性校验层级（引用 `data-validation` skill）

> **核心规范引用**：详细的数据一致性与准确性校验方法参见 `data-validation` skill 的 [data-consistency.md](../../data-validation/references/data-consistency.md)

**校验层级架构**：

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                           数据校验层级架构                                    │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│  Level 1: 字段级校验（基础）                                                 │
│           └─→ 类型校验、范围校验、枚举校验、非空校验                          │
│                                                                             │
│  Level 2: 记录级校验（本规范）                                               │
│           └─→ 字段间关系、业务规则约束                                       │
│                                                                             │
│  Level 3: 跨源一致性校验（本规范 - 数据一致性）★ 集成测试必须                 │
│           ├─→ API与API一致性                                                │
│           ├─→ DB与DB一致性                                                  │
│           └─→ API与DB一致性                                                 │
│                                                                             │
│  Level 4: 计算准确性校验（本规范 - 数据准确性）★ 集成测试推荐                 │
│           ├─→ 聚合值校验                                                    │
│           ├─→ 指标计算校验                                                  │
│           └─→ 业务公式校验                                                  │
│                                                                             │
│  Level 5: 事务一致性校验（本规范 - 数据一致性）                              │
│           └─→ ACID特性、异常恢复、状态回滚                                   │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘
```

##### 13.3.2 API与API一致性校验（必须）

**定义**：同一指标在不同API返回值中保持一致

| 场景 | 说明 | 示例 |
|------|------|------|
| 列表与详情一致 | 列表接口返回的摘要信息应与详情接口返回的对应字段一致 | 产品列表中的净值 = 产品详情中的净值 |
| 不同角色查询一致 | 同一数据被不同角色查询时，核心指标应一致 | 管理人看到的份额 = 投资人看到的份额 |
| 聚合与明细一致 | 聚合接口的汇总值应等于明细接口的数据之和 | 账户总资产 = 各币种资产之和 |

**代码示例**：

```python
# 列表与详情一致性校验
def test_list_detail_consistency(self, ams_api, test_data):
    # 1. 查询列表
    list_response = ams_api.get_product_list()
    list_item = list_response['data']['list'][0]
    
    # 2. 查询详情
    detail_response = ams_api.get_product_detail(list_item['product_id'])
    detail_data = detail_response['data']
    
    # 3. 校验一致性
    checker = DataConsistencyChecker()
    results = checker.check_field_consistency(
        list_item, detail_data,
        field_mapping={
            'product_name': 'name',
            'nav_per_share': 'nav',
            'total_shares': 'shares'
        },
        source1_name="列表接口",
        source2_name="详情接口"
    )
    
    # 4. 断言
    for result in results:
        assert result['is_consistent'], \
            f"字段不一致: {result['field_name']}, {result['error_message']}"
```

##### 13.3.3 计算准确性校验（推荐）

**定义**：验证业务指标的计算公式正确性

**AMS常用指标公式**：

| 指标 | 计算公式 | 校验方法 |
|------|---------|---------|
| 单位净值 | 资产净值 / 总份额 | `check_nav_accuracy(net_asset, total_shares, actual_nav)` |
| 累计净值 | 单位净值 + 累计分红 | `check_accumulated_nav(nav, dividend, actual_acc_nav)` |
| 收益率 | (当前净值 - 初始净值) / 初始净值 × 100% | `check_return_rate(current_nav, initial_nav, actual_rate)` |
| 持仓价值 | 持有份额 × 单位净值 | `check_position_value(shares, nav, actual_value)` |
| 投资人数 | COUNT(有效投资记录) | `check_count(records, actual_count)` |

**代码示例**：

```python
# 持仓价值计算准确性校验
def test_position_value_accuracy(self, ams_api, mysql_handle, test_data):
    # 1. 查询持仓数据
    position = ams_api.get_investor_position(test_data.investor_uid)['data']
    
    # 2. 校验持仓价值计算
    checker = DataConsistencyChecker()
    expected_value = Decimal(str(position['shares'])) * Decimal(str(position['nav']))
    
    result = checker.check_formula_accuracy(
        formula_name="持仓价值",
        expected_value=expected_value,
        actual_value=Decimal(str(position['position_value'])),
        formula_description=f"持仓价值 = 份额({position['shares']}) × 净值({position['nav']})"
    )
    
    # 3. 断言
    assert result['is_accurate'], \
        f"持仓价值计算不准确: {result['error_message']}"
```

##### 13.3.4 集成测试数据校验规范（必须遵守）

> ⚠️ **强制要求**：集成测试中涉及写操作（POST）的用例，必须包含数据一致性校验

**必须校验的场景**：

| 操作类型 | 必须校验项 | 校验方法 |
|---------|-----------|---------|
| 申购 | 申购记录创建、份额变化 | API与DB一致性 |
| 赎回 | 赎回记录创建、份额扣减 | API与DB一致性 |
| 转账 | 双方余额变化 | 聚合与明细一致性 |
| 分红 | 分红记录、份额/余额变化 | 公式计算准确性 |
| 更新设置 | 设置生效验证 | 多次查询一致性 |

**校验时机**：

```
执行写操作前
    ↓
记录操作前状态（快照）
    ↓
执行写操作
    ↓
执行一致性校验  ←── 必须步骤
    ↓
执行准确性校验  ←── 推荐步骤
    ↓
清理数据
```

**代码模板**：

```python
@pytest.mark.integration
def test_write_operation_with_consistency_check(self, prepare_data):
    """写操作测试模板 - 包含数据一致性校验"""
    ams_api = prepare_data.ams_api
    mysql_handle = prepare_data.mysql_handle
    
    # === 步骤1：记录操作前状态 ===
    pre_state = ams_api.get_current_state()
    logger.info(f"操作前状态: {pre_state}")
    
    # === 步骤2：执行写操作 ===
    write_response = ams_api.do_write_operation()
    assert write_response['code'] == 0, "写操作失败"
    
    # === 步骤3：数据一致性校验（必须）===
    # 3.1 API与API一致性
    api_data = ams_api.get_updated_data()
    list_data = ams_api.get_list_data()
    checker = DataConsistencyChecker()
    results = checker.check_field_consistency(api_data, list_data, {'key': 'key'})
    for r in results:
        assert r['is_consistent'], f"API一致性校验失败: {r['error_message']}"
    
    # === 步骤4：数据准确性校验（推荐）===
    # 4.1 聚合值校验
    expected_sum = sum(item['value'] for item in list_data['items'])
    actual_sum = api_data['total']
    result = checker.check_aggregate_consistency(actual_sum, [expected_sum], '总和')
    assert result['is_consistent'], f"聚合值校验失败: {result['error_message']}"
    
    logger.info("✅ 数据一致性与准确性校验通过")
```

##### 13.3.5 数据一致性校验检查点设计（必须严格遵守）🆕

> **重要**：集成测试必须设计全面的数据一致性校验检查点，确保数据的一致性和准确性。

**检查点设计原则**：

1. **操作前快照原则**：在执行写操作前，必须记录操作前的数据快照
2. **多维度验证原则**：从API与API、DB与DB、API与DB、事务一致性等多个维度验证
3. **关键检查点原则**：必须在校验关键业务操作后立即校验数据一致性和准确性
4. **完整性校验原则**：必须校验所有相关的数据变化，不能遗漏关键字段

**必须校验的检查点清单**：

#### 检查点1：操作前数据快照（必须）

**检查内容**：
- [ ] 用户余额快照
- [ ] 产品余额快照
- [ ] 用户份额快照
- [ ] 产品总份额快照
- [ ] 订单数量快照
- [ ] 状态字段快照

**实现示例**：
```python
# === 步骤1：记录操作前快照（必须）===
pre_snapshot = {
    'user_balance': ams_api.get_user_balance(user_id),
    'product_balance': ams_api.get_product_balance(product_id),
    'user_shares': ams_api.get_user_shares(user_id, product_id),
    'product_total_shares': ams_api.get_product_total_shares(product_id),
    'order_count': ams_api.get_order_count(user_id, product_id),
    'product_status': ams_api.get_product_status(product_id),
}
logger.info(f"操作前快照: {pre_snapshot}")
```

#### 检查点2：API与API一致性校验（必须）

**检查内容**：
- [ ] 列表接口与详情接口的一致性
- [ ] 不同角色查询的一致性
- [ ] 聚合接口与明细接口的一致性

**必须校验的字段**：
- [ ] 核心业务字段（净值、份额、余额等）
- [ ] 状态字段
- [ ] 金额字段
- [ ] 时间字段（如果涉及）

**实现示例**：
```python
# === 步骤2：API与API一致性校验（必须）===
from common.data_consistency_checker import APIConsistencyChecker

api_checker = APIConsistencyChecker()

# 2.1 列表与详情一致性
list_response = ams_api.get_product_list()
detail_response = ams_api.get_product_detail(product_id)
list_detail_results = api_checker.check_list_detail_consistency(
    list_item=list_response['data']['items'][0],
    detail_data=detail_response['data'],
    field_mapping={
        'net_value': 'net_value',
        'total_amount': 'total_amount',
        'status': 'status',
    }
)
for r in list_detail_results:
    assert r.is_consistent, f"列表-详情一致性失败: {r.field_name} - {r.error_message}"

# 2.2 聚合与明细一致性
aggregate_response = ams_api.get_account_total_balance(user_id)
detail_list_response = ams_api.get_account_balance_list(user_id)
aggregate_result = api_checker.check_aggregate_detail_consistency(
    aggregate_value=aggregate_response['data']['total_balance'],
    detail_values=[item['balance'] for item in detail_list_response['data']['items']],
    field_name='账户总资产',
    aggregate_func=sum
)
assert aggregate_result.is_consistent, \
    f"聚合-明细一致性失败: {aggregate_result.error_message}"
```

#### 检查点3：API与DB一致性校验（必须）

**检查内容**：
- [ ] 写操作后API返回数据与DB数据的一致性
- [ ] 查询接口返回数据与DB数据的一致性
- [ ] 状态字段的一致性

**必须校验的字段**：
- [ ] 写操作涉及的所有字段
- [ ] 核心业务字段
- [ ] 状态字段

**实现示例**：
```python
# === 步骤3：API与DB一致性校验（必须）===
from common.data_consistency_checker import APIDBConsistencyChecker

api_db_checker = APIDBConsistencyChecker(mysql_handle)

# 3.1 写操作后一致性
api_data = ams_api.get_product_detail(product_id)['data']
api_db_results = api_db_checker.check_api_db_consistency(
    api_data=api_data,
    table_name='product',
    db_conditions={'id': product_id},
    field_mapping={
        'product_id': 'id',
        'name': 'name',
        'status': 'status',
        'total_amount': 'total_amount',
        'net_value': 'net_value',
    }
)
for r in api_db_results:
    assert r.is_consistent, f"API-DB一致性失败: {r.field_name} - {r.error_message}"
```

#### 检查点4：DB与DB一致性校验（必须）

**检查内容**：
- [ ] 跨表指标一致性（如产品净值在product表和product_valuation表中一致）
- [ ] 冗余字段一致性（如product表中的冗余字段与源表一致）
- [ ] 快照表与主表一致性（如investor_snapshot与investor_product一致）
- [ ] 引用完整性（如外键引用的有效性）

**必须校验的场景**：
- [ ] 写操作涉及的所有跨表指标
- [ ] 所有冗余字段
- [ ] 所有快照表

**实现示例**：
```python
# === 步骤4：DB与DB一致性校验（必须）===
from common.data_consistency_checker import DBConsistencyChecker

db_checker = DBConsistencyChecker(mysql_handle)

# 4.1 跨表指标一致性
cross_table_result = db_checker.check_cross_table_consistency(
    table1='product',
    table1_condition={'id': product_id},
    table1_field='net_value',
    table2='product_valuation',
    table2_condition={'product_id': product_id},
    table2_field='net_value',
    field_name='产品单位净值'
)
assert cross_table_result.is_consistent, \
    f"跨表一致性失败: {cross_table_result.error_message}"

# 4.2 快照表一致性
snapshot_result = db_checker.check_snapshot_consistency(
    main_table='investor_product',
    main_condition={'user_id': user_id, 'product_id': product_id},
    main_field='total_unit',
    snapshot_table='investor_snapshot',
    snapshot_condition={'user_id': user_id, 'product_id': product_id},
    snapshot_field='latest_unit',
    field_name='投资人持有份额'
)
assert snapshot_result.is_consistent, \
    f"快照一致性失败: {snapshot_result.error_message}"

# 4.3 引用完整性
reference_result = db_checker.check_reference_integrity(
    source_table='investor_product',
    source_field='product_id',
    source_condition={'user_id': user_id},
    target_table='product',
    target_field='id'
)
assert reference_result.is_consistent, \
    f"引用完整性失败: {reference_result.error_message}"
```

#### 检查点5：数据准确性校验（推荐）

**检查内容**：
- [ ] 聚合值准确性（如账户总资产 = 各币种资产之和）
- [ ] 指标计算准确性（如净值 = 总价值 / 总份额）
- [ ] 业务公式准确性（如总量守恒、份额分配等）

**必须校验的计算**：
- [ ] 所有聚合计算
- [ ] 所有业务指标计算
- [ ] 所有业务公式

**实现示例**：
```python
# === 步骤5：数据准确性校验（推荐）===
from decimal import Decimal

# 5.1 聚合值准确性
total_balance = Decimal(str(aggregate_response['data']['total_balance']))
calculated_total = sum(
    Decimal(str(item['balance'])) 
    for item in detail_list_response['data']['items']
)
precision = Decimal('0.00000001')
diff = abs(total_balance - calculated_total)
assert diff <= precision, \
    f"聚合值不准确: 总资产 {total_balance}，明细之和 {calculated_total}，差异 {diff}"

# 5.2 指标计算准确性
net_value = Decimal(str(product_data['net_value']))
total_value = Decimal(str(product_data['total_value']))
total_shares = Decimal(str(product_data['total_shares']))
expected_net_value = total_value / total_shares
diff = abs(net_value - expected_net_value)
assert diff <= precision, \
    f"净值计算不准确: 期望 {expected_net_value}，实际 {net_value}，差异 {diff}"

# 5.3 业务公式准确性（总量守恒）
total_before = pre_snapshot['user_balance'] + pre_snapshot['product_balance']
total_after = post_snapshot['user_balance'] + post_snapshot['product_balance']
assert total_before == total_after, \
    f"总量不守恒: 操作前 {total_before}，操作后 {total_after}"
```

#### 检查点6：事务一致性校验（必须，针对异常场景）

**检查内容**：
- [ ] 原子性（异常后数据完全回滚）
- [ ] 一致性（操作前后数据满足业务约束）
- [ ] 隔离性（并发操作不相互影响）
- [ ] 持久性（成功的操作永久保存）

**必须校验的场景**：
- [ ] 写操作失败后的回滚
- [ ] 并发操作的数据隔离
- [ ] 操作成功后的持久化

**实现示例**：
```python
# === 步骤6：事务一致性校验（必须，针对异常场景）===
from common.data_consistency_checker import TransactionConsistencyChecker

transaction_checker = TransactionConsistencyChecker(mysql_handle, ams_api)

# 6.1 原子性校验（异常后回滚）
try:
    response = ams_api.subscribe(user_id, product_id, 1000)
    # 模拟失败
    raise Exception("模拟操作失败")
except Exception:
    pass

# 验证数据完全回滚
post_failure_snapshot = {
    'user_balance': ams_api.get_user_balance(user_id),
    'product_balance': ams_api.get_product_balance(product_id),
}
assert pre_snapshot['user_balance'] == post_failure_snapshot['user_balance'], \
    "用户余额应完全回滚"
assert pre_snapshot['product_balance'] == post_failure_snapshot['product_balance'], \
    "产品余额应完全回滚"
```

**检查点设计检查清单**：

- [ ] 是否在操作前记录了完整的数据快照？
- [ ] 是否设计了API与API一致性校验检查点？
- [ ] 是否设计了API与DB一致性校验检查点？
- [ ] 是否设计了DB与DB一致性校验检查点？
- [ ] 是否设计了数据准确性校验检查点？
- [ ] 是否设计了事务一致性校验检查点？
- [ ] 是否识别了所有需要校验的核心字段？
- [ ] 是否识别了所有需要校验的计算公式？
- [ ] 是否使用了相应的校验工具类？
- [ ] 是否遵循了数据库只读原则？

##### 13.3.6 不同操作类型的校验检查点（必须参考）🆕

> **重要**：不同操作类型需要校验的检查点不同，必须根据操作类型设计相应的校验检查点。

#### 申购操作校验检查点

**必须校验的检查点**：
- [ ] **操作前快照**：用户余额、产品余额、用户份额、产品总份额
- [ ] **API与API一致性**：申购接口返回的订单ID与订单列表中的订单ID一致
- [ ] **API与DB一致性**：申购接口返回的订单数据与DB中的订单数据一致
- [ ] **DB与DB一致性**：订单表中的产品ID引用完整性、用户ID引用完整性
- [ ] **数据准确性**：用户余额减少量 = 申购金额、产品余额增加量 = 申购金额、用户份额增加量 = 申购金额 / 净值
- [ ] **总量守恒**：操作前总资金 = 操作后总资金

#### 赎回操作校验检查点

**必须校验的检查点**：
- [ ] **操作前快照**：用户余额、产品余额、用户份额、产品总份额
- [ ] **API与API一致性**：赎回接口返回的订单ID与订单列表中的订单ID一致
- [ ] **API与DB一致性**：赎回接口返回的订单数据与DB中的订单数据一致
- [ ] **DB与DB一致性**：订单表中的产品ID引用完整性、用户ID引用完整性
- [ ] **数据准确性**：用户份额减少量 = 赎回份额、用户余额增加量 = 赎回份额 * 净值、产品余额减少量 = 赎回份额 * 净值
- [ ] **总量守恒**：操作前总资金 = 操作后总资金

#### 转账操作校验检查点

**必须校验的检查点**：
- [ ] **操作前快照**：转出账户余额、转入账户余额
- [ ] **API与API一致性**：转账接口返回的转账记录ID与转账列表中的记录ID一致
- [ ] **API与DB一致性**：转账接口返回的转账数据与DB中的转账数据一致
- [ ] **DB与DB一致性**：转账表中的转出账户ID引用完整性、转入账户ID引用完整性
- [ ] **数据准确性**：转出账户余额减少量 = 转账金额、转入账户余额增加量 = 转账金额
- [ ] **总量守恒**：操作前总资金 = 操作后总资金

#### 分红操作校验检查点

**必须校验的检查点**：
- [ ] **操作前快照**：用户余额、用户份额、产品总份额、分红记录数量
- [ ] **API与API一致性**：分红接口返回的分红记录ID与分红列表中的记录ID一致
- [ ] **API与DB一致性**：分红接口返回的分红数据与DB中的分红数据一致
- [ ] **DB与DB一致性**：分红表中的产品ID引用完整性、用户ID引用完整性
- [ ] **数据准确性**：分红金额 = 用户份额 * 分红比例、用户余额增加量 = 分红金额、用户份额变化（如果是红利再投）
- [ ] **公式准确性**：产品总分红 = 各用户分红之和

#### 更新设置操作校验检查点

**必须校验的检查点**：
- [ ] **操作前快照**：设置项的当前值
- [ ] **API与API一致性**：更新设置接口返回的设置值与查询设置接口返回的设置值一致
- [ ] **API与DB一致性**：更新设置接口返回的设置值与DB中的设置值一致
- [ ] **DB与DB一致性**：设置表中的产品ID引用完整性（如果涉及）
- [ ] **数据准确性**：设置值 = 更新请求中的值

#### 13.4 异常恢复验证（集成测试特有）
- 异常流程测试应验证系统的恢复能力
- 验证异常发生后，数据状态是否正确回滚或保持一致
- 验证异常发生后，后续操作是否能正常进行
- **为什么需要异常恢复验证**：
  - 确保系统在异常情况下不会产生脏数据
  - 验证事务和回滚机制
  - 确保系统的健壮性

#### 13.5 并发和顺序验证（可选，针对复杂场景）
- 对于涉及并发的业务流程，验证并发操作的正确性
- 对于有严格顺序要求的业务流程，验证顺序错误时的处理

## 重要原则（必须严格遵守）

> **继承通用规范**：以下原则1-3继承自 `pytest_framework_general_rules.mdc`，原则4-7为集成测试特有

### 1. 严格保持向前兼容（继承自通用规范）
- 禁止删除或修改已有的测试用例
- 禁止修改已有用例的参数、断言逻辑、验证点
- 新增用例时，不得影响已有用例的执行

### 2. case_id 和 case_name 约束规则（继承自通用规范）
- **case_id 约束**：
  - `case_id` 为可选参数，默认不填（None）
  - 如果填写了 `case_id`，必须保证唯一性
  - 已有用例的 `case_id` 一旦生成，禁止修改
  - 新增用例如需填写 `case_id`，必须生成新的唯一值（12位随机字符串）
- **case_name 约束和命名规则**：
  - **唯一性约束**：
    - `case_name` 必须保证唯一性，不能与已有用例重复
    - 已有用例的 `case_name` 禁止修改
    - 新增用例必须使用新的唯一 `case_name`
  
  - **命名格式规范**（集成测试特有）：
    - **格式**：`{业务流程描述}-集成-{用例类型}`
    - **业务流程描述**（必须，放在最前面）：
      - 清晰描述完整的业务流程，如：`产品申购完整流程`、`资金转账完整流程`、`管理人申请到清退完整流程` 等
      - 使用中文，简洁明了
      - 长度建议在 10-40 个字符之间
    - **用例类型**（必须）：
      - `正向`：正向流程用例
      - `异常`：异常流程用例
      - `边界`：边界场景用例
  
  - **命名示例**：
    ```python
    # ✅ 正确示例（集成测试）
    ('产品申购完整流程-集成-正向', ...)
    ('产品申购完整流程-集成-异常', ...)
    ('资金转账完整流程-集成-正向', ...)
    ('管理人申请到清退完整流程-集成-正向', ...)
    
    # ❌ 错误示例
    ('产品申购完整流程', ...)  # 缺少"集成"和用例类型
    ('产品申购完整流程-集成', ...)  # 缺少用例类型
    ('集成-产品申购完整流程-正向', ...)  # 业务流程描述应放在最前面
    ('产品申购完整流程_集成_正向', ...)  # 使用了错误的分隔符（应使用-）
    ```

### 3. 禁止修改接口的返回（继承自通用规范，核心原则）
- **严格禁止在 API 方法中修改接口的返回数据**
- **严格禁止对 `response.json()` 进行任何修改、过滤、转换或包装**
- API 方法必须原样返回接口的原始响应数据
- 所有对 response 的处理和验证都应在测试用例中进行

### 4. 数据隔离原则（集成测试特有）
- 每个测试用例必须使用独立的测试数据
- 测试数据应具有可识别性（使用 UUID 或特殊标识）
- 禁止多个测试用例共享同一个测试数据
- 禁止测试用例依赖外部数据或其他测试用例的数据

### 5. 清理机制原则（集成测试特有）
- 每个测试用例必须实现清理机制
- 清理必须在测试完成后执行，无论测试成功还是失败
- 清理失败不应影响测试结果的判断
- 清理操作应记录日志，便于排查问题

### 6. 幂等性原则（集成测试特有）
- 测试用例应设计为可重复执行
- 多次执行同一个测试用例，结果应一致
- 测试用例不应依赖执行顺序
- 测试用例不应依赖外部环境的特定状态

### 7. 独立性原则（集成测试特有）
- 每个测试用例应独立执行，不依赖其他测试用例
- 测试用例的执行顺序不应影响测试结果
- 测试用例的准备和清理应在用例内部完成

### 8. Checker 强制执行原则（集成测试特有，v1.2新增）

> ⚠️ **强制要求**：每次对 Python 测试文件进行修改后，必须执行 Checker 过程

- **触发条件**：以下任何一种情况都必须执行 Checker 过程
  - 新增测试用例文件
  - 新增测试方法
  - 修改已有测试方法的断言逻辑
  - 修改 fixture 数据准备逻辑
  - 修改测试步骤或验证点
  - 修改预期值（expected_code、expected_message 等）
  
- **执行范围**
  - 运行被修改文件中的所有测试用例
  - 如果修改了 conftest.py，运行依赖该 fixture 的所有测试用例
  
- **执行流程**（必须完整执行）
  1. 运行测试用例 → 2. 解析结果 → 3. 修正预期值 → 4. 更新代码 → 5. 重新运行验证 → 6. 同步更新 Markdown 文档
  
- **完成标准**
  - Category A 用例全部通过（PASSED）
  - Category B 用例标记为 skipped，显示疑似Bug原因
  - Markdown 文档与代码保持一致
  - 如有修正，必须在代码注释中说明修正原因和分类
  - 生成 Checker 结果报告
  
- **禁止行为**
  - ❌ 禁止修改 Python 文件后不执行 Checker 过程
  - ❌ **禁止盲目修正预期值以使测试通过**（必须先分析是否为Bug）
  - ❌ 禁止对疑似Bug（Category B）自动修正预期值
  - ❌ 禁止只修正代码而不同步更新 Markdown 文档
  - ❌ 禁止跳过重新运行验证步骤
  - ❌ 禁止跳过 Checker 结果报告生成

### 9. Fixture 禁止回退原则（集成测试特有，v1.3新增，v1.6优化）

> ⚠️ **强制要求**：Fixture 数据准备必须明确成功或失败，禁止使用回退逻辑

**核心原则**：
- Fixture 数据准备是测试的前置条件，必须**明确成功**或**明确失败**
- **禁止使用回退逻辑**（fallback）来"补救"失败的数据准备
- 回退逻辑会导致测试数据不可控，可能使用不满足前置条件的数据
- **前置失败必须标记为测试失败（FAILED）**，而不是跳过（SKIPPED），避免错过问题

**为什么禁止回退**：
1. **数据不可控**：回退数据可能不满足测试前置条件（如产品已被使用过）
2. **错误被掩盖**：回退逻辑掩盖了真正的问题（如创建失败的根因）
3. **测试不可靠**：使用回退数据的测试结果不可信
4. **调试困难**：难以判断失败是因为回退数据还是真正的Bug

**为什么前置失败用 FAILED 而不是 SKIPPED**（v1.6 更新）：
1. **问题可见性**：SKIPPED 状态容易被忽略，而 FAILED 会引起关注
2. **CI/CD 友好**：测试失败会阻止流水线，确保问题被及时处理
3. **责任明确**：前置条件失败本身就是需要解决的问题
4. **避免遗漏**：SKIPPED 用例可能长期被忽视，导致测试覆盖不完整

**正确做法**：

```python
# ❌ 错误示例：使用回退逻辑
@pytest.fixture
def prepare_test_data():
    try:
        product_id = create_new_product()
    except Exception as e:
        # ❌ 禁止：回退到配置中的产品
        product_id = config.get('fallback_product_id')
    yield {'product_id': product_id}

# ✅ 正确示例：明确成功或失败
@pytest.fixture
def prepare_test_data():
    setup_failed = False
    setup_error_msg = ""
    product_id = None
    
    try:
        response = create_new_product()
        if response.get('code') == 0:
            product_id = response['data']['product_id']
        else:
            setup_failed = True
            setup_error_msg = f"创建产品失败: {response.get('message')}"
    except Exception as e:
        setup_failed = True
        setup_error_msg = f"创建产品异常: {str(e)}"
    
    yield {
        'product_id': product_id,
        'setup_failed': setup_failed,
        'setup_error_msg': setup_error_msg
    }
```

**测试用例中的处理**：

```python
def test_example(self, prepare_test_data):
    # 【规范】检查 fixture 数据准备是否成功，失败则标记为测试失败
    # 注意：使用 pytest.fail() 而不是 pytest.skip()，确保问题不会被错过
    if prepare_test_data.setup_failed:
        pytest.fail(f"[Fixture Setup Failed] {prepare_test_data.setup_error_msg}")
    
    # fixture 成功，继续测试
    product_id = prepare_test_data.product_id
    # ... 测试逻辑
```

**或者使用断言方式（推荐）**：

```python
def test_example(self, prepare_test_data):
    # 【规范】检查 fixture 数据准备是否成功，失败则断言失败
    assert not prepare_test_data.setup_failed, \
        f"[Fixture Setup Failed] {prepare_test_data.setup_error_msg}"
    
    # fixture 成功，继续测试
    product_id = prepare_test_data.product_id
    # ... 测试逻辑
```

**Dataclass 定义示例**：

```python
@dataclass
class TestData:
    """测试数据类"""
    product_id: Optional[int]  # 可能为 None（创建失败时）
    setup_failed: bool = False  # fixture 数据准备是否失败
    setup_error_msg: str = ""   # fixture 失败时的错误信息
    ams_api: AMSApiHandle = None
    mysql_handle: MysqlAMSHandle = None
```

**禁止行为**：
- ❌ 禁止在 fixture 中使用 `try...except` 后回退到配置数据
- ❌ 禁止在数据创建失败时静默使用备用数据
- ❌ 禁止在 fixture 中忽略错误继续执行
- ❌ 禁止使用可能已被其他测试污染的共享数据作为回退
- ❌ 禁止使用 `pytest.skip()` 跳过前置失败的测试（会导致问题被忽略）

**允许行为**：
- ✅ 允许在 fixture 中记录 `setup_failed` 状态
- ✅ 允许在测试方法开头检查 `setup_failed` 并使用 `pytest.fail()` 或断言失败
- ✅ 允许记录详细的失败原因便于调试
- ✅ 允许在 Checker 报告中说明 fixture 失败的情况
- ✅ 允许在错误信息中包含 `[Fixture Setup Failed]` 前缀，便于识别问题类型

### 10. 测试数据准备优先自行构建原则（集成测试特有，v1.7新增）

> ⚠️ **强制要求**：测试数据准备应优先通过 API 或工具自行构建，避免依赖配置中的预置数据

**核心原则**：
- **优先自行构建**：测试数据应优先通过 API 接口或测试工具动态创建
- **避免依赖预置数据**：禁止依赖配置文件中的预置数据（如 `config.get('test_product_id')`）
- **确保数据可控**：自行构建的数据完全可控，满足测试前置条件
- **保证数据隔离**：每个测试用例构建独立的数据，避免数据污染

**为什么优先自行构建**：
1. **数据可控性**：自行构建的数据完全符合测试需求，状态可控
2. **数据隔离性**：每个测试用例使用独立数据，避免相互影响
3. **测试可靠性**：不依赖外部环境状态，测试结果更可靠
4. **可重复性**：每次执行都能获得相同的数据状态
5. **避免数据污染**：预置数据可能被其他测试修改，导致测试不稳定

**数据准备优先级**（从高到低）：
1. **优先级1（推荐）**：通过 API 接口动态创建
   - 使用业务 API 创建测试数据（如创建产品、创建用户）
   - 数据完全符合业务规则，状态可控
   - 示例：`ams_api.create_product(...)`、`qc_tool_makers.gen_user_by_name_and_deposit()`
   
2. **优先级2（次选）**：通过测试工具创建
   - 使用测试工具类创建测试数据（如 `test_tool/create_data/` 中的工具）
   - 工具封装了数据创建逻辑，便于复用
   - 示例：`create_test_product()`、`create_test_user()`
   
3. **优先级3（不推荐）**：使用配置中的预置数据
   - 仅在特殊场景下使用（如测试只读查询接口）
   - 必须确保数据不会被其他测试修改
   - 必须添加注释说明为什么使用预置数据

**正确做法**：

```python
# ✅ 正确示例1：优先通过 API 动态创建
@pytest.fixture(scope="function")
def prepare_test_product(integration_ams_api):
    """准备测试产品 - 通过 API 动态创建"""
    logger.info("=== 开始创建测试产品 ===")
    
    # 使用 API 动态创建产品
    product_name = f"测试产品_{uuid.uuid4().hex[:8]}"
    response = integration_ams_api.create_product(
        manager_uid=manager_uid,
        product_name=product_name,
        product_type="fixed_income"
    )
    
    assert response['code'] == 0, f"创建产品失败: {response.get('message')}"
    product_id = response['data']['product_id']
    
    logger.info(f"✅ 测试产品创建成功: product_id={product_id}")
    
    yield {'product_id': product_id}
    
    # 清理逻辑...

# ✅ 正确示例2：通过测试工具创建
@pytest.fixture(scope="function")
def prepare_test_user():
    """准备测试用户 - 通过测试工具创建"""
    logger.info("=== 开始创建测试用户 ===")
    
    # 使用测试工具创建用户
    user_id = qc_tool_makers.gen_user_by_name_and_deposit(
        user_name=f"test_user_{uuid.uuid4().hex[:8]}",
        deposit_amount=10000
    )
    
    logger.info(f"✅ 测试用户创建成功: user_id={user_id}")
    
    yield {'user_id': user_id}
    
    # 清理逻辑...

# ✅ 正确示例3：特殊场景使用预置数据（需说明原因）
@pytest.fixture(scope="function")
def prepare_readonly_test_data():
    """
    准备只读测试数据 - 使用配置中的预置数据
    
    注意：此 fixture 使用预置数据的原因：
    - 测试的是只读查询接口，不涉及数据修改
    - 预置数据由管理员维护，状态稳定
    - 测试场景不需要特定的数据状态
    """
    # 仅在只读测试场景下使用预置数据
    product_id = common_config.get('readonly_test_product_id')
    
    yield {'product_id': product_id}
```

**错误做法**：

```python
# ❌ 错误示例1：直接使用配置中的预置数据
@pytest.fixture(scope="function")
def prepare_test_product():
    """准备测试产品 - 错误：使用预置数据"""
    # ❌ 禁止：直接使用配置中的预置数据
    product_id = common_config.get('test_product_id')
    yield {'product_id': product_id}

# ❌ 错误示例2：回退到预置数据
@pytest.fixture(scope="function")
def prepare_test_product(integration_ams_api):
    """准备测试产品 - 错误：回退到预置数据"""
    try:
        response = integration_ams_api.create_product(...)
        product_id = response['data']['product_id']
    except Exception:
        # ❌ 禁止：回退到配置中的预置数据
        product_id = common_config.get('fallback_product_id')
    yield {'product_id': product_id}

# ❌ 错误示例3：使用可能被污染的共享数据
@pytest.fixture(scope="module")
def prepare_shared_product():
    """准备共享产品 - 错误：多个测试共享同一数据"""
    # ❌ 禁止：多个测试用例共享同一数据，可能导致数据污染
    product_id = common_config.get('shared_test_product_id')
    yield {'product_id': product_id}
```

**数据构建最佳实践**：

1. **使用唯一标识**：
   - 使用 UUID 或时间戳确保数据唯一性
   - 示例：`product_name = f"测试产品_{uuid.uuid4().hex[:8]}"`

2. **完整的数据准备**：
   - 不仅创建数据，还要设置必要的状态
   - 确保数据满足测试前置条件

3. **数据验证**：
   - 创建后立即验证数据是否正确
   - 验证关键字段和状态

4. **清理机制**：
   - 自行构建的数据必须实现清理机制
   - 确保测试完成后数据被清理

5. **错误处理**：
   - 数据创建失败时，明确标记为测试失败
   - 记录详细的错误信息便于调试

**禁止行为**：
- ❌ 禁止直接使用配置中的预置数据作为测试数据（除非只读测试且明确说明原因）
- ❌ 禁止在数据创建失败时回退到预置数据
- ❌ 禁止多个测试用例共享同一个预置数据
- ❌ 禁止使用可能被其他测试修改的共享数据
- ❌ 禁止在 fixture 中静默使用预置数据而不说明原因

**允许行为**：
- ✅ 允许通过 API 接口动态创建测试数据
- ✅ 允许通过测试工具类创建测试数据
- ✅ 允许在只读测试场景下使用预置数据（需明确说明原因）
- ✅ 允许使用配置中的基础数据（如 `manager_uid`、`investor_uid`）作为参数
- ✅ 允许在数据创建失败时明确标记为测试失败

**与 Fixture 禁止回退原则的关系**：
- 本原则与"Fixture 禁止回退原则"相辅相成
- 禁止回退原则禁止在失败时回退到预置数据
- 本原则强调优先自行构建，从根本上避免回退场景
- 两个原则共同确保测试数据的可控性和可靠性

## Checker 过程（测试用例验证和缺陷识别）

> ⚠️ **强制要求（v1.2）**：每次对 Python 测试文件进行修改后，必须执行 Checker 过程。这是集成测试规范的核心强制要求，不可跳过。

> ⚠️ **重要**：Checker过程已提取为独立规范，详见 **《AMS测试用例Checker规范》**（`ams_test_checker.mdc`）

> ⚠️ **【强制要求】集成测试的Checker流程必须按照端到端测试的Checker规范执行！**
> - 集成测试的Checker流程必须参考 `ams_e2e_test.mdc` 中的Checker规范执行
> - 包括：工作流识别检查、工作流链路完整性检查、跨工作流数据依赖检查等
> - 完整规范参考：详见 `ams_e2e_test.mdc` 的"Checker过程"章节

### 规范引用

本文档的Checker过程完全遵循 `ams_test_checker.mdc` 规范，包括：

1. **触发条件**：任何对 `test_*.py` 或 `test_*.md` 文件的改动都必须执行Checker
2. **核心原则**：缺陷检测优先、合理怀疑、分类处理（Category A/B/C/D）
3. **检查流程**：基础规范合规检查 → Markdown文档检查 → Python代码检查 → 运行测试 → 自动修复 → 循环检查 → 结果报告
4. **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回和业务理解智能修复 🆕
5. **结果报告**：必须生成Checker结果报告（包含自动修复统计和循环检查状态）🆕

### 集成测试Checker特化内容

除了 `ams_test_checker.mdc` 中的通用Checker流程，集成测试还需要注意以下特殊场景：

#### Category D - 时序问题（集成测试特有）

集成测试涉及多个接口的顺序调用，可能遇到时序问题：
- 异步操作未完成
- 状态延迟更新
- 处理方式：添加等待机制，不修改预期值

#### 特殊场景处理

| 场景 | 说明 | 处理方式 |
|------|------|---------|
| 数据依赖问题 | 前置步骤失败导致后续步骤失败 | 先分析前置步骤是否有Bug |
| 清理失败 | 测试数据清理失败 | 记录日志但不影响测试结果 |
| 状态不一致 | 多个接口返回的状态不一致 | 标记为Category B，人工分析 |
| 部分流程失败 | 某个中间步骤失败 | 首先怀疑业务逻辑问题 |

### 快速参考

**执行Checker的命令**：
```bash
# 使用.venv虚拟环境（优先）
.venv/bin/pytest test_cases/ams_integration/{category}/test_{flow_name}.py -v --tb=short

# 使用本地环境
pytest test_cases/ams_integration/{category}/test_{flow_name}.py -v --tb=short
```

**分类处理决策**：

| 分析结论 | 类别 | 处理方式 | 是否可自动处理 |
|---------|------|---------|---------------|
| 业务状态转换不符合设计 | Category B | 标记为疑似Bug | ❌ 必须人工确认 |
| 前置数据不满足条件 | Category C | 修复测试数据 | ✅ 可自动处理 |
| 异步操作未完成 | Category D | 添加等待机制 | ✅ 可自动处理 |
| 预期值与确认的业务设计不符 | Category A | 修正预期值 | ✅ 可自动处理 |

**完整Checker流程请参考**：`ams_test_checker.mdc`

### Checker 详细执行步骤（必须严格遵守）

> ⚠️ **强制执行**：每次修改 `test_*.py` 或 `test_*.md` 文件后，必须按照以下步骤完整执行 Checker 过程

#### 步骤1：静态检查（必须）

**1.1 Markdown 文档格式检查**（如涉及 `.md` 文件）：
- [ ] 检查缩进格式：必须使用 Tab 字符（\t），禁止使用空格
- [ ] 检查层级结构：用例分类（无缩进）→ 用例名称（1个Tab）→ 前置条件（2个Tab）→ 测试步骤（3个Tab）→ 预期结果（4个Tab）
- [ ] 检查步骤与预期结果1v1对应：每个步骤后必须紧跟对应的预期结果
- [ ] 检查前置条件：每个用例必须有且只有1条前置条件
- [ ] 检查空行控制：用例部分（`## 测试用例` 到下一个 `##` 之间）严格禁止空行
- [ ] 检查禁止格式：禁止使用 Markdown 表格、多级标题描述用例结构

**1.2 Python 代码静态检查**（如涉及 `.py` 文件）：
- [ ] 检查命名规范：类名、方法名、变量名符合 PEP8 和项目规范
- [ ] 检查装饰器：集成测试用例必须同时使用 `@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression`
- [ ] 检查断言格式：断言信息包含步骤编号和清晰的错误描述
- [ ] 检查日志使用：关键步骤使用 `logger.info()` 记录
- [ ] 检查 fixture 使用：fixture 必须定义在 `conftest.py` 中，不在测试文件中定义

**执行命令**：
```bash
# 检查 Markdown 格式（手动检查或使用工具）
# 检查 Python 代码（使用 linter）
.venv/bin/pylint test_cases/ams_integration/{category}/test_{flow_name}.py
```

#### 步骤2：运行测试（必须）

**2.1 执行测试用例**：
```bash
# 使用.venv虚拟环境（优先）
.venv/bin/pytest test_cases/ams_integration/{category}/test_{flow_name}.py -v --tb=short

# 或使用本地环境
pytest test_cases/ams_integration/{category}/test_{flow_name}.py -v --tb=short
```

**2.2 记录测试结果**：
- 记录所有测试用例的执行结果（PASSED / FAILED / SKIPPED）
- 记录失败用例的详细错误信息
- 记录警告信息（如 `PytestUnknownMarkWarning`）

#### 步骤3：三步分析失败原因（必须）

> ⚠️ **核心原则**：测试失败的第一反应应该是"被测系统是否存在Bug？"，而不是"预期值写错了"

**3.1 第一步：分析失败原因**
对每个失败的测试用例，分析失败原因：
- 接口返回的 `code` 和 `message` 是什么？
- 失败发生在哪个步骤？
- 失败是预期的（如异常用例）还是意外的？

**3.2 第二步：判断是否为 Bug**
根据失败原因，判断是否为 Bug：
- **Category A（设计决策）**：接口行为符合业务设计，但预期值不正确
  - 示例：接口返回 `code=10017`（Product not found），这是符合设计的错误码
  - 处理：修正预期值，确保测试用例正确验证接口行为
- **Category B（疑似Bug）**：接口行为不符合业务设计，可能是Bug
  - 示例：申购成功后，产品份额未增加
  - 处理：**标记为疑似Bug，必须人工确认**，不得自动修正预期值
- **Category C（测试数据问题）**：测试数据不满足前置条件
  - 示例：使用的 `product_id` 不存在或已被删除
  - 处理：修复测试数据，不修改预期值
  - **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回提示和业务理解持续调整 🆕
- **Category D（时序问题）**：异步操作未完成或状态延迟更新（集成测试特有）
  - 示例：创建订单后立即查询，订单状态还未更新
  - 处理：添加等待机制（如 `time.sleep()` 或轮询），不修改预期值

**3.3 第三步：分类处理**
根据分类结果，采取相应的处理方式：
- **Category A**：修正预期值，更新代码和 Markdown 文档
- **Category B**：在代码中添加注释说明疑似Bug，标记为 `pytest.skip()` 或 `pytest.mark.skip(reason="疑似Bug: ...")`，生成 Checker 报告
- **Category C**：修复测试数据（如使用正确的 `product_id`），重新运行测试
  - **正向用例**：不限制循环次数，根据接口返回和业务理解智能修复 🆕
  - **反向用例/其他用例**：按常规流程修复，最多5次循环
- **Category D**：添加等待机制，重新运行测试

#### 步骤4：修正代码和文档（如需要）

**4.1 修正 Python 代码**（仅限 Category A）：
- 修正断言中的预期值（如 `expected_code`、`expected_message`）
- 在代码注释中说明修正原因和分类
- 示例：
  ```python
  # 【Checker修正】Category A：接口返回 code=10017 符合业务设计（产品不存在）
  # 修正前：assert response['code'] == 0
  # 修正后：assert response['code'] == 10017
  assert response['code'] == 10017, \
      f"步骤X失败：期望code为10017，实际为{response.get('code')}"
  ```

**4.2 同步更新 Markdown 文档**（仅限 Category A）：
- 更新对应的测试步骤和预期结果
- 确保 Markdown 文档与代码保持一致
- 保持 Tab 缩进格式

**4.3 标记疑似Bug**（Category B）：
- 在代码中添加注释说明疑似Bug
- 使用 `pytest.skip()` 或 `pytest.mark.skip()` 标记用例
- 示例：
  ```python
  # 【Checker分析】Category B：疑似Bug
  # 问题：申购成功后，产品份额未增加（期望增加10000，实际未变化）
  # 需要人工确认：是否为业务逻辑Bug
  pytest.skip("疑似Bug: 申购成功后产品份额未增加，需要人工确认")
  ```

#### 步骤5：重新运行验证（必须）

**5.1 重新运行测试**：
```bash
# 重新运行所有测试用例
.venv/bin/pytest test_cases/ams_integration/{category}/test_{flow_name}.py -v --tb=short
```

**5.2 验证结果**：
- [ ] 所有 Category A 用例应 PASSED
- [ ] 所有 Category B 用例应 SKIPPED（标记为疑似Bug）
- [ ] 所有 Category C 用例应 PASSED（数据问题已修复）
- [ ] 所有 Category D 用例应 PASSED（时序问题已处理）

#### 步骤6：生成 Checker 结果报告（必须）

**6.1 报告格式**：
```markdown
# Checker 结果报告

## 检查文件
- Python文件：`test_cases/ams_integration/{category}/test_{flow_name}.py`
- Markdown文件：`test_cases/ams_integration/{category}/test_{flow_name}.md`

## 静态检查结果
- [ ] Markdown 格式检查：通过 / 失败（如失败，列出问题）
- [ ] Python 代码检查：通过 / 失败（如失败，列出问题）

## 测试执行结果
- 总用例数：X
- 通过用例数：Y
- 失败用例数：Z
- 跳过用例数：W

## 失败用例分析

### 用例1：test_xxx_success
- **失败原因**：步骤X失败，期望code为0，实际为10017
- **分析结果**：Category A - 设计决策
- **处理方式**：修正预期值为10017，更新代码和文档
- **修正后结果**：PASSED

### 用例2：test_xxx_exception
- **失败原因**：步骤Y失败，申购成功后产品份额未增加
- **分析结果**：Category B - 疑似Bug
- **处理方式**：标记为疑似Bug，需要人工确认
- **修正后结果**：SKIPPED（标记为疑似Bug）

## 最终状态
- [ ] 所有 Category A 用例：PASSED
- [ ] 所有 Category B 用例：SKIPPED（标记为疑似Bug）
- [ ] 所有 Category C 用例：PASSED
- [ ] 所有 Category D 用例：PASSED
- [ ] Markdown 文档与代码保持一致
```

**6.2 报告要求**：
- 必须包含所有失败用例的分析和处理结果
- 必须说明每个用例的分类（Category A/B/C/D）
- 必须记录修正前后的对比
- 必须记录最终测试状态

### Checker 执行检查清单

每次执行 Checker 时，必须完成以下检查：

- [ ] **步骤1**：静态检查完成（Markdown格式、Python代码）
- [ ] **步骤2**：运行测试完成，记录所有结果
- [ ] **步骤3**：三步分析完成，所有失败用例已分类
- [ ] **步骤4**：代码和文档已修正/标记（如需要）
- [ ] **步骤5**：重新运行验证完成，所有用例状态正确
- [ ] **步骤6**：Checker 结果报告已生成

### 禁止行为

- ❌ **禁止只创建/修改文件，不执行 Checker**
- ❌ **禁止执行测试但不分析失败原因**
- ❌ **禁止不生成 Checker 结果报告就结束任务**
- ❌ **禁止盲目修正预期值以使测试通过**（必须先分析是否为Bug）
- ❌ **禁止对疑似Bug（Category B）自动修正预期值**
- ❌ **禁止只修正代码而不同步更新 Markdown 文档**
- ❌ **禁止跳过重新运行验证步骤**

## 注意事项

> **规范继承说明**：本章节分为两部分
> - **通用注意事项**：完全继承自 `pytest_framework_general_rules.mdc`
> - **集成测试特有注意事项**：集成测试独有的注意事项

### 通用注意事项（继承自通用规范）

> **详细说明请参考**：`pytest_framework_general_rules.mdc` 的"最佳实践"和相关章节

- 所有生成的代码必须符合项目现有代码风格
- case_id 为可选参数，如填写则需唯一，不能重复
- case_name 必须唯一，已有case不允许修改
- 确保导入语句正确
- 确保配置数据从正确的位置获取
- **生成测试用例后必须运行 Checker 过程**
- **严格遵守增量向前兼容原则**
- **【核心原则】测试步骤与预期结果必须严格1v1对应**
- **Markdown 文件必须使用 Tab 字符（\t）进行缩进**
- **Markdown 文档中的步骤和预期结果必须单行显示**
- **每个用例必须包含前置条件，且有且只能有1条前置条件**
- **Python 文件中的作者名必须从 git config user.name 获取**
- **change_log 必须按时间顺序记录所有改动**
- **【核心原则】严格禁止修改任何接口的 response 数据**

### 集成测试特有注意事项
- **【强制要求】遵循业务工作流定义**（v1.8 新增）：
  - **必须参考《AMS业务工作流规范》**（`ams_business_workflow.mdc`）中定义的工作流
  - 测试用例设计必须遵循工作流定义的步骤和验证点
  - 端到端测试应覆盖完整的工作流链路
  - 验证点必须与工作流定义一致
- **明确业务流程**：在编写测试用例前，必须清楚理解完整的业务流程（参考业务工作流规范）
- **数据依赖管理**：明确标注每个步骤的数据来源和传递（按照工作流定义）
- **中间状态验证**：不能只验证最终结果，必须验证每个中间步骤
- **清理机制**：必须实现清理机制，确保测试可重复执行
- **数据隔离**：每个测试用例使用独立的测试数据
- **【强制要求】测试数据准备优先自行构建**（v1.7 新增）：
  - **优先通过 API 接口动态创建**测试数据，确保数据可控和隔离
  - **禁止直接使用配置中的预置数据**（除非只读测试且明确说明原因）
  - **禁止在数据创建失败时回退到预置数据**
  - 使用 UUID 或时间戳确保数据唯一性
- **幂等性**：测试用例应设计为可重复执行
- **独立性**：测试用例不应依赖其他测试用例或外部状态
- **日志完整**：记录每个步骤的执行和响应，便于排查问题
- **异常处理**：异常流程测试应验证系统的恢复能力
- **性能考虑**：集成测试涉及多个接口调用，注意测试执行时间
- **依赖检查**：运行前检查所有依赖的 API 方法是否存在
- **环境准备**：确保测试环境中有必要的基础数据（如测试用户、测试产品等），但测试数据应优先自行构建
- **【强制要求】标记使用**：
  - **必须同时使用三个标记**：`@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression`
  - 这三个标记是集成测试用例的必要标识，缺一不可
  - 可选标记：`@pytest.mark.engine_regression`（引擎改动回归）、`@pytest.mark.P0/P1/P2/P3`（优先级）
- **【强制要求】Checker 执行**（v1.2 新增）：
  - **每次修改 Python 测试文件后，必须执行 Checker 过程**
  - 包括：新增用例、修改用例、修改 fixture、修改断言等任何代码变更
  - Checker 过程必须完整执行：运行测试 → 修正预期值 → 更新文档 → 重新验证
  - **完成标准**：所有用例 PASSED，Markdown 文档与代码保持一致
  - **禁止行为**：禁止修改代码后不执行 Checker，禁止 Checker 未通过就结束任务

## 生成流程

> **基础流程继承自通用规范**，集成测试增加业务流程分析和数据依赖设计步骤

当用户提供集成测试需求时：
1. **分析业务流程**（集成测试特有）
   - 理解完整的业务流程和目标
   - 识别涉及的接口和角色
   - 确定数据流和依赖关系
2. **检查依赖的 API 方法**（继承自通用规范）
   - 确认所有需要的 API 方法是否存在
   - 如果不存在，按单接口测试规则生成 API 方法
3. **设计测试用例结构**（集成测试特化）
   - 确定测试用例的分类（正向、异常、边界）
   - **设计测试数据准备和清理策略**（集成测试重点，使用Fixture）
   - 设计验证点和断言
4. **生成测试用例 Python 文件**（遵循通用规范的文件结构）
   - 生成完整的测试类和测试方法
   - **生成测试数据准备的 fixture**（集成测试重点）
   - **添加清理机制**（集成测试重点）
5. **生成测试用例 Markdown 文档**（继承自通用规范）
   - 生成完整的业务流程说明
   - 生成测试用例描述
   - **缩进格式**：使用 Tab 字符（\t）
6. **【强制】运行 Checker 过程**（v1.3 强化要求）
   > ⚠️ **此步骤为强制步骤，每次修改 Python 测试文件后必须执行**
   > 
   > **规范依据**：必须严格遵循 `ams_test_checker.mdc` 规范的完整检查流程
   
   **Checker 完整执行流程**（遵循 `ams_test_checker.mdc`）：
   
   6.1 **基础规范合规检查**（静态检查）
   - pytest规范检查（`pytest_framework_general_rules.mdc`）
   - 用例设计规范检查（`ams_test_design_methodology.mdc`）
   - 输出静态检查报告
   
   6.2 **Markdown文档格式检查**（如涉及md文件）
   - 缩进格式检查（必须使用Tab字符，禁止空格）
   - 层级结构检查（用例分类/用例名称/前置条件/步骤/预期结果的层级）
   - 步骤与预期结果1v1对应检查
   - 前置条件格式检查
   - 空行控制检查（用例部分禁止空行）
   - 输出格式检查报告
   
   6.3 **Python代码静态检查**（如涉及py文件）
   - 命名规范检查（文件名、类名、方法名）
   - 装饰器检查（`@allure_author`、`@allure.feature`、`@allure.story`、`@report_case`）
   - 集成测试特有标记检查（`@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression`）
   - 断言格式检查（必须包含失败信息，遵循断言失败回显输出规范）
   - 日志规范检查（使用logger记录关键信息）
   - 输出代码检查报告
   
   6.4 **运行测试用例**（动态检查）
   - 环境检测（优先使用虚拟环境：`.venv` > `venv` > `env` > `.env`）
   - 执行命令：`pytest {test_file} -v --tb=short`
   - 捕获测试结果（通过/失败/跳过）
   
   6.5 **数据一致性与准确性校验**（集成测试特有，如涉及）
   - API一致性校验（同一指标在不同API返回值一致）
   - DB一致性校验（主从表聚合、引用完整性）
   - API-DB一致性校验（接口返回与数据库字段一致）
   - 事务一致性校验（ACID特性、异常恢复、最终一致性）
   - 业务计算准确性校验（聚合值、业务公式、指标计算）
   - 输出数据校验报告
   
   6.6 **分析失败原因**（三步分析法）
   - **第一步：怀疑被测系统**（优先级最高）
     - ❓ 接口返回值是否符合业务逻辑和设计文档？
     - ❓ 错误码和错误消息是否合理、有意义？
     - ❓ 是否存在未处理的边界情况或异常情况？
     - 🔍 **如果发现可疑行为**，立即标记为"疑似Bug（Category B）"，不修改预期值
   - **第二步：检查测试数据和环境**
     - ❓ 测试数据是否满足前置条件？
     - ❓ 依赖数据是否存在和有效？
     - ❓ 测试环境是否正确配置？
     - 🔧 **如果是数据问题（Category C）或时序问题（Category D）**，修复测试数据或添加等待机制，不修改预期值
   - **第三步：评估预期值**（仅当前两步排除后）
     - ❓ 预期值的设计依据是什么？
     - ❓ 是否有**明确的设计文档**支持当前的接口行为？
     - ✅ **只有在确认是Category A（确认的设计决策）时**，才修正预期值
   
   6.7 **业务限制自主识别与处理**（⚠️ 新增要求，必须自主执行）🆕
   - **阶段1：怀疑业务限制**：在三步分析的第一步.5中合理怀疑业务限制
   - **阶段2：确认业务限制**：通过多次验证、边界测试确认
   - **阶段3：自主记录业务限制**：
     - **必须自动识别项目特定的业务限制规范文件**（如AMS项目的 `ams-test-object-analysis` skill）
     - **必须自动生成业务限制记录**（限制ID、限制描述、限制条件、测试设计要点等）
     - **必须自动保存到规范文件**（保持文件格式和结构一致性）
     - **必须在测试文件的 change_log 中记录业务限制识别情况**
   - **阶段4：应用业务限制**：根据规范更新测试用例，添加限制处理逻辑
   - **阶段5：验证业务限制覆盖**：重新运行测试验证限制被正确覆盖
   - **详细流程**：参考 `bug-identification-management` skill 的 [business-constraints.md](../bug-identification-management/references/business-constraints.md)
   
   6.8 **自动修复**（Category A/C/D）🆕
   - **Category C（测试数据问题）**：必须自动修复
     - **正向用例特殊处理**：不限制循环次数，可根据接口返回提示和业务理解持续调整 🆕
       - 根据接口返回调整：分析 `code` 和 `message`，识别具体的数据问题，动态调整修复策略
       - 结合业务理解调整：理解业务规则和上下文，选择最合适的修复方案（动态获取 > 动态创建 > 调整参数 > 添加步骤）
       - 智能终止条件：仅在测试通过、问题未改善或达到安全上限时终止修复
     - **反向用例/其他用例**：按常规流程修复，最多5次循环
     - 动态获取有效测试数据（如：有足够持仓的用户/产品、符合状态的数据）
     - 添加数据准备逻辑（如：数据初始化、状态转换、依赖数据创建）
     - 更新测试用例代码
   - **Category A（设计决策）**：修正预期值（仅限确认的设计决策）
     - 更新Python测试文件（保留原始预期值信息，添加注释说明修正原因）
   - **Category D（时序问题）**：添加等待机制（集成测试特有）
     - 添加等待逻辑（如：`time.sleep()`、轮询检查、重试机制）
     - 添加异步操作等待（如：等待定时任务完成、等待状态变更）
   - **记录修复内容**：所有修复必须记录到 change_log
   
   6.9 **同步更新 Markdown 文档**（如涉及修复）
   - **必须同时更新原始md文件和增量md文件**（如果存在）
   - 保持测试步骤与预期结果的1v1对应关系
   - **必须使用Tab字符缩进**
   
   6.10 **循环检查判断**🆕
   - 检查是否仍有可自动修复的问题
   - **正向用例的 Category C 问题**：不限制循环次数，根据接口返回和业务理解持续调整 🆕
   - **反向用例/其他用例**：检查是否达到最大循环次数（默认5次）
   - 如果仍有问题且未达上限：返回步骤6.1继续检查
   - 如果无问题或达上限：继续步骤6.11
   
   6.11 **重新运行验证**
   - 确保所有Category A用例通过（PASSED）
   - 确保所有Category C用例通过（PASSED，数据问题已自动修复）🆕
   - 确保所有Category D用例通过（PASSED，时序问题已自动修复）🆕
   - Category B用例标记为skipped，显示疑似Bug原因
   - **验证清理机制是否正常工作**（集成测试特有）
   
   6.12 **生成Checker结果报告**🆕
   - 静态检查结果（pytest规范、用例设计、Markdown格式、Python代码）
   - 动态测试结果（总用例数、通过数、失败数、分类统计）
   - 失败用例分析（三步分析法结果、分类决策）
   - **自动修复统计**（循环检查次数、修复次数、修复内容）🆕
   - **循环检查状态**（是否完成、未解决问题）🆕
   - 疑似Bug清单（Category B用例列表）
   - 文档同步状态（原始md文件、增量md文件）
   
   **完成标准**：
   - ✅ 所有静态检查项通过（或违规项已修复）
   - ✅ Category A用例全部通过（PASSED）
   - ✅ Category C用例全部通过（PASSED，数据问题已自动修复）🆕
   - ✅ Category D用例全部通过（PASSED，时序问题已自动修复）🆕
   - ✅ Category B用例标记为skipped，显示疑似Bug原因
   - ✅ Markdown文档与代码保持一致
   - ✅ 如有修正，必须在代码注释中说明修正原因和分类
   - ✅ **自动修复的问题已记录到 change_log**🆕
   - ✅ **循环检查已完成（无问题或达到上限）**🆕
   - ✅ 生成Checker结果报告（**必须包含动态测试结果和自动修复统计**）🆕
   
   **禁止行为**：
   - ❌ 禁止修改Python文件后不执行Checker过程
   - ❌ **禁止测试脚本生成后不自主执行Checker流程**（必须自动触发）🆕
   - ❌ **禁止盲目修正预期值以使测试通过**（必须先分析是否为Bug）
   - ❌ 禁止对疑似Bug（Category B）自动修正预期值
   - ❌ 禁止只修正代码而不同步更新Markdown文档
   - ❌ 禁止跳过重新运行验证步骤
   - ❌ 禁止跳过Checker结果报告生成
   - ❌ **禁止发现 Category C 问题后不进行自动修复**🆕
   - ❌ **禁止修复后不进行循环检查验证**🆕
   - ❌ **禁止修复后不更新 change_log**🆕
   - ❌ **禁止识别到业务限制后不自主记录到项目特定的业务限制规范**🆕

7. 确保所有文件符合项目规范（继承自通用规范）

### 生成流程检查清单

每次生成或修改测试用例时，必须完成以下检查：

- [ ] 步骤 1-5：完成代码生成/修改
- [ ] 步骤 6.1：基础规范合规检查（pytest规范、用例设计规范）
- [ ] 步骤 6.2：Markdown文档格式检查（Tab缩进、1v1对应、空行控制等）
- [ ] 步骤 6.3：Python代码静态检查（命名、装饰器、断言、日志）
- [ ] 步骤 6.4：运行测试用例（使用虚拟环境，执行pytest命令）
- [ ] 步骤 6.5：数据一致性与准确性校验（如涉及集成测试数据验证）
- [ ] 步骤 6.6：分析失败原因（三步分析法：怀疑系统 → 检查数据 → 评估预期值）
- [ ] 步骤 6.7：业务限制识别与处理（如识别到业务限制，补充到规范）
- [ ] 步骤 6.8：预期值修正（仅限Category A，同步更新代码和文档）
- [ ] 步骤 6.9：重新运行验证（确保所有Category A用例通过）
- [ ] 步骤 6.10：生成Checker结果报告（包含静态检查、动态测试、失败分析、疑似Bug清单）
- [ ] 步骤 7：最终确认 - 代码和文档一致

## 集成测试最佳实践

> **规范继承说明**：
> - 本章节基于通用规范的"最佳实践"章节
> - 增加了集成测试特有的最佳实践
> - 通用最佳实践（代码质量、测试效率、可维护性等）请参考 `pytest_framework_general_rules.mdc`

### 1. 流程设计最佳实践（集成测试特有）
- **从简单到复杂**：先实现基本的正向流程，再添加异常和边界场景
- **关注关键路径**：优先测试最常用、最重要的业务流程
- **覆盖异常分支**：充分测试异常处理和恢复机制
- **避免过度集成**：不要在一个测试用例中测试过多的接口，保持合理的测试粒度

### 2. Fixture 使用最佳实践（扩展自通用规范的Fixture使用规范，集成测试重点强化）

- **【强制】Fixture 必须定义在 conftest.py 中统一管理**：
  - **禁止在测试文件中定义 fixture**：所有 fixture 必须集中在 `conftest.py` 文件中
  - **conftest.py 层级结构**：
    - `test_cases/conftest.py`：根级别，定义全局共享的 fixture（如 `ams_api`、`mysql_handle`）
    - `test_cases/ams_integration/conftest.py`：集成测试专用 fixture（如 `prepare_new_user`、`prepare_manager_apply_data`）
    - 子目录 conftest.py（如需要）：特定业务模块的 fixture
  - **fixture 返回数据应包含依赖项**：
    - fixture 返回的字典应包含 `ams_api`、`mysql_handle` 等依赖项
    - 测试方法从 fixture 返回值中获取依赖，而不是使用 `self.xxx`
  - **示例**：
    ```python
    # test_cases/ams_integration/conftest.py
    @pytest.fixture(scope="function")
    def prepare_new_user(integration_ams_api, integration_mysql_handle):
        user_id = qc_tool_makers.gen_user_by_name_and_deposit()
        apply_uuid = str(uuid.uuid4())
        
        test_data = {
            'user_id': user_id,
            'apply_uuid': apply_uuid,
            'ams_api': integration_ams_api,  # 包含依赖项
            'mysql_handle': integration_mysql_handle  # 包含依赖项
        }
        yield test_data
        # 清理逻辑（遵循只读原则，不执行 DELETE）
    
    # 测试文件中使用
    def test_example(self, prepare_new_user):
        test_data = prepare_new_user
        ams_api = test_data['ams_api']  # 从 fixture 获取
        mysql_handle = test_data['mysql_handle']  # 从 fixture 获取
    ```

- **【推荐】使用 Fixture 管理所有测试数据**：
  - 测试数据的准备和清理统一通过 fixture 管理
  - 提高测试的专业性和稳定性
  - 便于维护和复用
  
- **合理设计 Fixture 层级**：
  - **基础层**：session/module 级别的配置、客户端、账号（在 conftest.py）
  - **中间层**：class 级别的只读共享数据（如基础产品）
  - **测试层**：function 级别的测试数据（可修改、需隔离）
  
- **善用 Fixture 组合**：
  - 将复杂流程拆分为多个小 fixture
  - 通过依赖关系组合成高级 fixture
  - 示例：`approved_subscription` -> `subscription_apply` -> `test_product`
  
- **工厂模式的应用**：
  - 需要创建多个资源时使用工厂
  - 工厂返回创建函数，提供灵活配置
  - 工厂统一管理批量清理
  
- **Fixture 文档和命名**：
  - 清晰的命名表达用途（如 `approved_subscription`, `product_factory`）
  - 完整的文档字符串（作用域、依赖、返回值、清理）
  - 提供使用示例（复杂 fixture）

### 3. 数据管理最佳实践（扩展自通用规范的测试数据管理规范）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"测试数据管理规范"章节

**集成测试扩展**：
- **【强制】优先自行构建数据**（v1.7 新增）：
  - **优先级1（推荐）**：通过 API 接口动态创建测试数据
    - 使用业务 API 创建数据（如 `ams_api.create_product()`）
    - 数据完全符合业务规则，状态可控
    - 示例：
      ```python
      # ✅ 推荐：通过 API 动态创建
      product_response = ams_api.create_product(
          manager_uid=manager_uid,
          product_name=f"测试产品_{uuid.uuid4().hex[:8]}",
          product_type="fixed_income"
      )
      product_id = product_response['data']['product_id']
      ```
  
  - **优先级2（次选）**：通过测试工具创建数据
    - 使用测试工具类创建数据（如 `qc_tool_makers.gen_user_by_name_and_deposit()`）
    - 工具封装了数据创建逻辑，便于复用
    - 示例：
      ```python
      # ✅ 次选：通过测试工具创建
      user_id = qc_tool_makers.gen_user_by_name_and_deposit(
          user_name=f"test_user_{uuid.uuid4().hex[:8]}",
          deposit_amount=10000
      )
      ```
  
  - **优先级3（不推荐）**：使用配置中的预置数据
    - 仅在特殊场景下使用（如只读查询接口测试）
    - 必须添加注释说明使用原因
    - 必须确保数据不会被其他测试修改
    - 示例：
      ```python
      # ⚠️ 不推荐：仅在只读测试场景下使用，需说明原因
      # 注意：此测试为只读查询接口，不涉及数据修改，使用预置数据
      product_id = common_config.get('readonly_test_product_id')
      ```

- **使用 UUID 或时间戳**：测试数据添加唯一标识，便于追踪和清理
- **避免硬编码**：测试数据优先动态生成，不要硬编码在代码中
- **数据隔离通过 Fixture**：每个测试通过 fixture 获取独立数据
- **数据快照**：对于需要验证数据变化的场景，保存初始状态快照

### 4. 清理机制最佳实践（扩展自通用规范的Setup/Teardown规范）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"Setup和Teardown规范"章节

**集成测试扩展**：
- **【推荐】使用 Fixture 的 Yield 机制**：
  - yield 前是准备，yield 后是清理
  - 清理代码始终执行，即使测试失败
  - 代码结构清晰，易于维护
  
- **多阶段清理**：
  - 使用列表记录清理任务
  - 按逆序执行清理（reversed）
  - 每个清理任务独立 try-except
  
- **清理失败处理**：
  - 清理失败记录 logger.error
  - 不影响测试结果判断
  - 可选：实现清理重试机制
  
- **批量清理**：
  - 工厂模式统一管理批量清理
  - 记录清理进度（如 [1/5]）
  - 对于大量数据，考虑使用批量清理接口

### 5. 验证策略最佳实践（扩展自通用规范的断言规范）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"断言规范"章节

**集成测试扩展**：
- **逐步验证**：每个步骤执行后立即验证，不要只在最后验证
- **多维度验证**：从返回值、状态、数据一致性等多个维度验证
- **使用独立查询**：验证数据一致性时，使用独立的查询接口
- **清晰的断言信息**：断言失败时，提供清晰的错误信息和上下文
- **步骤编号**：断言信息包含步骤编号，便于定位问题

### 6. 日志记录最佳实践（扩展自通用规范的日志规范）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"日志规范"章节

**集成测试扩展**：
- **Fixture 日志**：记录 fixture 的创建和清理过程
  - 创建：`logger.info("=== 创建测试产品 ===")`
  - 清理：`logger.info("=== 清理测试产品 ===")`
  - 成功：`logger.info("✅ 产品创建成功")`
  - 失败：`logger.error("❌ 产品创建失败")`
  
- **步骤日志**：记录每个步骤的执行和结果
  - 执行：`logger.info(f"步骤{X}响应: {response}")`
  - 验证：`logger.info(f"✅ 步骤{X}：验证通过")`
  
- **关键数据记录**：记录关键数据的提取和传递
- **分隔符**：使用 `===` 区分不同阶段
- **统一格式**：成功用 ✅，失败用 ❌

### 7. 性能优化最佳实践（扩展自通用规范的测试效率章节）

> **基础知识请参考**：`pytest_framework_general_rules.mdc` 的"最佳实践 - 测试效率"章节

**集成测试扩展**：
- **并行执行**：如果测试用例之间独立，可以并行执行（继承自通用规范）
- **【推荐】复用数据通过 Fixture**（集成测试强化）：
  - 不可变数据使用 class/module 作用域
  - 在 fixture 级别复用，而不是测试级别
  - 减少重复创建，提高测试效率
  
- **减少查询**（集成测试特有）：只在必要时查询数据，避免冗余查询
- **超时设置**（继承自通用规范）：为接口调用设置合理的超时时间
- **批量操作**（集成测试特有）：使用批量接口代替循环调用

## 示例：完整的集成测试用例

### 示例：产品申购完整流程

```python
# description：产品申购完整流程集成测试
# author：Auto Generated
# date：2024-01-15
# change_log:
# 2024-01-15：初始版本
import json
import uuid
import allure
from gate_atf_utils.log_util import logger
import pytest

from apis.ams.ams_api_handle import AMSApiHandle
from config import config
from test_cases.conftest import report_case

common_config = config.get('ams').get('ams_test_case_config').get('common')

@allure.feature("产品申购完整流程")
class TestProductSubscriptionFlow:
    case_set_name = "产品申购集成测试"
    case_set_id = 10001
    ams_api = AMSApiHandle()
    
    manager_uid = common_config.get('manager_uid')
    investor_uid = common_config.get('investor_uid')
    
    @pytest.fixture(scope="function")
    def prepare_product(self):
        """准备测试产品"""
        logger.info("=== 开始准备测试产品 ===")
        
        # 创建测试产品
        product_name = f"测试产品_{uuid.uuid4().hex[:8]}"
        product_response = self.ams_api.create_product(
            manager_uid=self.manager_uid,
            product_name=product_name,
            product_type="fixed_income"
        )
        assert product_response['code'] == 0, f"创建产品失败: {product_response}"
        product_id = product_response['data']['product_id']
        
        logger.info(f"测试产品创建完成: product_id={product_id}")
        
        yield {'product_id': product_id}
        
        # 清理：删除测试产品
        logger.info("=== 开始清理测试产品 ===")
        try:
            delete_response = self.ams_api.delete_product(
                manager_uid=self.manager_uid,
                product_id=product_id
            )
            logger.info(f"测试产品清理完成: {delete_response}")
        except Exception as e:
            logger.error(f"清理测试产品失败: {e}")
    
    @allure.story("正向流程-产品申购成功")
    @pytest.mark.integration      # 必须：集成测试标记
    @pytest.mark.sit             # 必须：SIT环境标记
    @pytest.mark.regression      # 必须：回归测试标记
    @pytest.mark.engine_regression  # 可选：引擎回归测试标记
    @report_case(case_name="产品申购完整流程-正向", set_name=case_set_name, set_id=case_set_id)
    def test_product_subscription_success(self, prepare_product):
        """
        正向用例：产品申购完整流程
        
        业务流程：
        1. 投资者提交申购申请
        2. 管理人审批申购申请
        3. 系统确认申购
        4. 验证产品份额和持仓
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：投资者提交申购申请 -> 预期结果1：申请提交成功，返回申请ID
        2. 步骤2：验证申购申请状态 -> 预期结果2：申请状态为"待审批"
        3. 步骤3：管理人审批申购申请 -> 预期结果3：审批通过，返回成功
        4. 步骤4：查询申购状态 -> 预期结果4：申购状态变为"已确认"
        5. 步骤5：查询产品份额 -> 预期结果5：产品份额正确增加
        6. 步骤6：查询用户持仓 -> 预期结果6：用户持仓中包含该产品
        """
        logger.info("=== 开始测试：产品申购完整流程 ===")
        product_id = prepare_product['product_id']
        apply_amount = 10000
        
        # 步骤1：投资者提交申购申请
        step1_response = self.ams_api.submit_subscription(
            investor_uid=self.investor_uid,
            product_id=product_id,
            amount=apply_amount
        )
        logger.info(f"步骤1响应: {step1_response}")
        # 预期结果1：申请提交成功，返回申请ID
        assert step1_response['code'] == 0, \
            f"步骤1失败：申购申请提交失败，响应: {step1_response}"
        assert 'apply_id' in step1_response['data'], \
            "步骤1失败：响应中应包含申请ID"
        apply_id = step1_response['data']['apply_id']
        
        # 步骤2：验证申购申请状态
        step2_response = self.ams_api.query_subscription_status(
            investor_uid=self.investor_uid,
            apply_id=apply_id
        )
        logger.info(f"步骤2响应: {step2_response}")
        # 预期结果2：申请状态为"待审批"
        assert step2_response['code'] == 0, \
            f"步骤2失败：查询申购状态失败，响应: {step2_response}"
        assert step2_response['data']['status'] == 'pending_approval', \
            f"步骤2失败：期望状态为'pending_approval'，实际为'{step2_response['data'].get('status')}'"
        
        # 步骤3：管理人审批申购申请
        step3_response = self.ams_api.approve_subscription(
            manager_uid=self.manager_uid,
            apply_id=apply_id,
            approve_result='approved'
        )
        logger.info(f"步骤3响应: {step3_response}")
        # 预期结果3：审批通过，返回成功
        assert step3_response['code'] == 0, \
            f"步骤3失败：审批失败，响应: {step3_response}"
        
        # 步骤4：查询申购状态
        step4_response = self.ams_api.query_subscription_status(
            investor_uid=self.investor_uid,
            apply_id=apply_id
        )
        logger.info(f"步骤4响应: {step4_response}")
        # 预期结果4：申购状态变为"已确认"
        assert step4_response['code'] == 0, \
            f"步骤4失败：查询申购状态失败，响应: {step4_response}"
        assert step4_response['data']['status'] == 'confirmed', \
            f"步骤4失败：期望状态为'confirmed'，实际为'{step4_response['data'].get('status')}'"
        
        # 步骤5：查询产品份额
        step5_response = self.ams_api.query_product_shares(
            product_id=product_id
        )
        logger.info(f"步骤5响应: {step5_response}")
        # 预期结果5：产品份额正确增加
        assert step5_response['code'] == 0, \
            f"步骤5失败：查询产品份额失败，响应: {step5_response}"
        assert step5_response['data']['total_shares'] >= apply_amount, \
            f"步骤5失败：产品份额应至少增加{apply_amount}，实际为{step5_response['data'].get('total_shares')}"
        
        # 步骤6：查询用户持仓
        step6_response = self.ams_api.query_user_position(
            investor_uid=self.investor_uid,
            product_id=product_id
        )
        logger.info(f"步骤6响应: {step6_response}")
        # 预期结果6：用户持仓中包含该产品
        assert step6_response['code'] == 0, \
            f"步骤6失败：查询用户持仓失败，响应: {step6_response}"
        assert step6_response['data']['shares'] == apply_amount, \
            f"步骤6失败：期望持仓份额为{apply_amount}，实际为{step6_response['data'].get('shares')}"
        
        logger.info("✅ 产品申购完整流程验证通过")
```

对应的 Markdown 文档：
```markdown
# 产品申购完整流程 - 集成测试用例文档

## 业务流程说明
产品申购是投资者购买资产管理产品的核心流程。完整流程包括：
1. 投资者提交申购申请
2. 管理人审批申购申请
3. 系统确认申购并分配份额
4. 更新产品总份额和用户持仓

涉及的接口：
- 提交申购申请接口
- 查询申购状态接口
- 审批申购申请接口
- 查询产品份额接口
- 查询用户持仓接口

## 测试用例

正向流程
	产品申购完整流程-正向
		前置条件：准备测试产品，测试产品创建成功且状态为可申购
			投资者提交申购申请
				接口返回 code=0，申请提交成功，返回申请ID
			验证申购申请状态
				申请状态为'pending_approval'（待审批）
			管理人审批申购申请
				接口返回 code=0，审批通过
			查询申购状态
				申购状态变为'confirmed'（已确认）
			查询产品份额
				产品总份额正确增加，至少增加申购金额对应的份额
			查询用户持仓
				用户持仓中包含该产品，持仓份额等于申购金额
			清理测试数据
				测试产品和申购记录清理成功
```

注意：Markdown 文档中的缩进必须使用 Tab 字符（\t）。

---

## 规范总结

### 规范层级关系

本集成测试规范建立在pytest测试框架通用规范之上，形成清晰的层级关系：

```
基础规范层（pytest_framework_general_rules.mdc）
    ├── 项目结构规范
    ├── 命名规范
    ├── 测试用例编写规范
    ├── Setup和Teardown规范
    ├── Fixture使用规范
    ├── 参数化测试规范
    ├── 断言规范
    ├── 日志规范
    ├── 标记使用规范
    ├── 配置文件规范
    ├── 测试数据管理规范
    ├── 测试报告规范
    └── 最佳实践
    
             ↓ 继承和扩展
             
集成测试规范层（ams_integration_test.mdc）- 本文档
    ├── 集成测试定义（集成测试特有）
    ├── 业务流程设计（集成测试特有）
    ├── 数据依赖管理（集成测试特有）
    ├── 清理机制规范（扩展自Setup/Teardown规范）
    ├── 流程步骤命名（集成测试特有）
    ├── 中间状态验证（集成测试特有）
    ├── 数据一致性验证（集成测试特有）
    ├── 异常恢复验证（集成测试特有）
    ├── Fixture高级应用（扩展自Fixture使用规范）
    └── 集成测试最佳实践（扩展自通用最佳实践）
```

### 继承关系说明

1. **完全继承**（直接使用，无需在本规范中重复定义）
   - 项目结构规范
   - 基础命名规范
   - 基础参数化测试规范
   - 基础断言规范
   - 基础日志规范
   - 标记使用规范
   - 配置文件规范
   - 测试报告规范

2. **继承并扩展**（使用通用规范的基础，增加集成测试特定内容）
   - 测试用例编写规范 → 增加业务流程测试结构
   - Setup和Teardown规范 → 增加多步骤清理机制
   - Fixture使用规范 → 增加工厂模式、高级组合、多阶段清理
   - 测试数据管理规范 → 增加数据依赖管理、数据隔离原则
   - 最佳实践 → 增加流程设计、验证策略、性能优化

3. **集成测试特有**（本规范新增内容）
   - 集成测试定义和特点
   - 业务流程设计原则
   - 数据依赖管理
   - 流程步骤命名规范
   - 中间状态验证
   - 数据一致性验证
   - 异常恢复验证
   - 数据隔离原则
   - 幂等性原则
   - 独立性原则

### 使用指南

#### 编写集成测试时的规范查询顺序

1. **第一步**：查阅 `pytest_framework_general_rules.mdc`
   - 了解pytest测试框架的基础规范
   - 熟悉项目结构、命名规范、基础用法
   - 掌握Setup/Teardown、Fixture、断言、日志等基础知识

2. **第二步**：查阅本规范（`ams_integration_test.mdc`）
   - 了解集成测试的定义和特点
   - 学习业务流程设计方法
   - 掌握数据依赖管理和清理机制
   - 学习集成测试特有的最佳实践

3. **第三步**：结合两份规范编写测试
   - 遵循通用规范的基础规范（命名、结构、断言等）
   - 应用集成测试的特有规范（流程设计、数据依赖、清理机制）
   - 优先使用Fixture管理测试数据（通用规范推荐 + 集成测试强化）

#### 快速参考

**通用规范中必须查阅的章节**：
- Setup和Teardown规范 → 了解前置和后置操作的基础
- Fixture使用规范 → 了解Fixture的基础用法和作用域
- 断言规范 → 了解断言的基础规范和失败信息格式
- 日志规范 → 了解日志级别和格式要求
- 测试数据管理规范 → 了解数据来源和隔离策略

**集成测试规范中的核心章节**：
- 集成测试定义 → 理解什么是集成测试
- 集成测试流程设计 → 学习如何设计业务流程测试（必须参考业务工作流规范）
- 关键规范 → 掌握集成测试的核心规范
- 集成测试最佳实践 → 学习Fixture高级应用和清理机制

**业务工作流规范中的核心章节**：
- 核心业务工作流定义 → 理解AMS系统的核心业务流程
- 工作流步骤和状态转换 → 了解工作流的详细步骤和状态变化
- 工作流在测试中的应用 → 学习如何在测试中应用工作流定义

### 规范更新和维护

- **通用规范**：适用于所有测试类型，变更较少，相对稳定
- **集成测试规范**：针对集成测试特点，可能根据项目实践持续优化
- **规范同步**：当通用规范更新时，检查集成测试规范是否需要同步更新

### 关键提示

1. **优先使用Fixture**（继承自通用规范 + 集成测试强化）
   - 通用规范推荐使用Fixture代替setup/teardown
   - 集成测试强烈推荐使用Fixture管理所有测试数据
   - Fixture的yield机制完美适配集成测试的清理需求

2. **测试步骤与预期结果1v1对应**（继承自通用规范）
   - 这是所有测试（包括集成测试）的核心原则
   - 详细定义在通用规范中，集成测试完全遵循

3. **数据隔离和清理**（集成测试特有）
   - 集成测试涉及多个接口和数据创建
   - 必须实现完善的数据隔离和清理机制
   - 确保测试可重复执行

4. **中间状态验证**（集成测试特有）
   - 不能只验证最终结果
   - 必须验证每个中间步骤
   - 便于快速定位问题

5. **标记使用要求**（集成测试特有，强制）
   - 所有集成测试用例必须同时使用三个标记
   - `@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression`
   - 这是集成测试用例的识别标准，便于筛选和运行

### 总结

通过建立清晰的规范层级关系，我们实现了：
- ✅ **避免重复**：通用内容在基础规范中定义，集成测试规范只关注特有内容
- ✅ **清晰引用**：明确标注哪些内容继承自通用规范，哪些是集成测试特有
- ✅ **易于维护**：通用规范更新时，集成测试规范自动继承更新
- ✅ **便于学习**：新成员先学习通用规范，再学习集成测试规范
- ✅ **规范一致**：所有测试类型遵循统一的基础规范，保证代码风格一致

遵循本规范体系，可以构建高质量、易维护、可扩展的集成测试用例。
