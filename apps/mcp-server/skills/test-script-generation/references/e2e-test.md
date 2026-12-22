# 端到端测试规范（通用规范）

> **本文件是《测试类型规范》的一部分，专注于端到端测试自动化用例规则**
> 
> 主规范文件：[../SKILL.md](../SKILL.md)
> 
> 其他测试类型：
> - [integration-test.md](integration-test.md) - 集成测试规范
> - [test-case-to-automation.md](test-case-to-automation.md) - 转自动化测试规范

> ⚠️ **【核心要求】创建或修改 test_*.py / test_*.md 文件后，必须执行 Checker 过程！**
> 
> Checker 过程详见：`ams_test_checker.mdc`

## 📋 规范层级说明

**本规范基于以下规范**：

### 核心规范（第0层）
- **《Python开发基础规范》**（`python_development_standards.mdc`）- Python开发核心原则和最佳实践
  - SOLID原则、KISS、DRY、代码可读性、函数设计、类设计、命名规范、错误处理等
  - **继承关系**：端到端测试代码必须遵循Python开发基础规范的所有原则

### 基础规范（第1层）
- **《pytest测试框架通用规范》**（`pytest_framework_general_rules.mdc`）- pytest测试框架通用规范
  - 项目结构、命名规范、Fixture使用、断言规范、日志规范、标记使用等
  - **继承关系**：端到端测试继承pytest框架通用规范的全部内容
- **《测试用例设计方法论规范》**（`ams_test_design_methodology.mdc`）- 测试用例设计方法论
  - 等价类划分、边界值分析、正向/反向用例设计、用例文档格式等
  - **继承关系**：端到端测试用例设计必须遵循测试设计方法论

### 应用规范（第2层）
- **《集成测试规范》**（[integration-test.md](integration-test.md)）- **端到端测试继承集成测试规范的全部内容** ★
  - 流程设计、数据依赖、清理机制、中间状态验证等
  - **继承关系**：端到端测试完全继承集成测试规范的全部内容
- **《测试对象分析规范》**（`test-object-analysis` skill）- 通用的业务工作流分析方法
- 项目特定的业务工作流规范应在项目定制部分定义（如AMS项目的 `ams-test-object-analysis` skill）★★ **端到端测试必须覆盖完整工作流链路**
  - 工作流定义、步骤、状态转换、数据依赖、验证点等
  - **引用关系**：端到端测试必须严格遵循业务工作流规范中定义的端到端工作流链路

### 检查规范（第3层）
- **《Bug识别与管理规范》**（`bug-identification-management`）- Checker检查流程 ⚠️ **强制执行**
  - 静态检查、动态检查、三步分析、自动修复、循环检查、结果报告等
  - **引用关系**：生成py、md文件后，必须严格按照此规范执行完整Checker流程

### 规范继承关系图

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第0层：核心规范层 (Core Layer)                            │
├─────────────────────────────────────────────────────────────────────────────┤
│                    python_development_standards.mdc                         │
│                    Python开发基础规范                                        │
│  ────────────────────────────────────────────────────────────────────────   │
│  理论基础：SOLID、KISS、DRY、YAGNI、Clean Code、重构、认知心理学             │
│  核心内容：代码可读性、函数设计、类设计、命名规范、错误处理                    │
└─────────────────────────────────────────────────────────────────────────────┘
                                     │
                                     │ 继承
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第1层：基础规范层 (Foundation Layer)                     │
├─────────────────────────────────────────────────────────────────────────────┤
│  ┌──────────────────────────────┐  ┌──────────────────────────────────┐  │
│  │ pytest_framework_general_    │  │ ams_test_design_methodology.mdc   │  │
│  │ rules.mdc                    │  │ 测试用例设计方法论规范              │  │
│  │ pytest测试框架通用规范        │  │                                  │  │
│  └──────────────────────────────┘  └──────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────────┘
                                     │
                                     │ 继承
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第2层：应用规范层 (Application Layer)                    │
├─────────────────────────────────────────────────────────────────────────────┤
│                    第2层：ams_integration_test.mdc                         │
│                    (集成测试专项规范 - 应用规范层)                            │
│  ────────────────────────────────────────────────────────────────────────   │
│  继承：核心规范 + 基础规范的全部内容                                        │
│  集成测试特有：流程设计、数据依赖、清理机制、中间状态验证等                  │
└─────────────────────────────────────────────────────────────────────────────┘
                                     ↓
                                继承 + 扩展
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第2层：e2e-test.md (本文档)                               │
│                    (端到端测试专项规范 - 应用规范层)                          │
├─────────────────────────────────────────────────────────────────────────────┤
│  继承集成测试规范的全部内容 +                                                 │
│                                                                             │
│  端到端测试特有/扩展内容：                                                   │
│  ✓ 端到端测试定义和特点（与集成测试的区别）                                 │
│  ✓ 工作流链路设计原则  ←── 引用 ams_business_workflow.mdc                    │
│  ✓ 跨工作流数据传递 (特有)                                                  │
│  ✓ 跨角色协作验证 (特有)                                                    │
│  ✓ 跨模块数据一致性验证 (特有)                                              │
│  ✓ 长期数据一致性验证 (特有)                                                │
│  ✓ 端到端清理机制 (扩展)                                                    │
│  ✓ 端到端测试标记 (特有)                                                    │
└─────────────────────────────────────────────────────────────────────────────┘
                                     │
                                     │ 引用
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第3层：检查规范层 (Checker Layer)                        │
├─────────────────────────────────────────────────────────────────────────────┤
│                    ams_test_checker.mdc                                    │
│                    AMS测试用例Checker规范 ⚠️ 强制执行                       │
│  ────────────────────────────────────────────────────────────────────────   │
│  生成py、md文件后，必须严格按照此规范执行完整Checker流程                     │
└─────────────────────────────────────────────────────────────────────────────┘
```

**规范关系**：
- 本规范**继承**核心规范（`test-development-foundation`）的**全部原则**
- 本规范**继承**基础规范（`test-development-foundation`、`test-case-design`）的**全部内容**
- 本规范**继承**集成测试规范（[integration-test.md](integration-test.md)）的**全部内容**
- 本规范**扩展**端到端测试特有的内容（工作流链路、跨工作流数据传递、跨角色协作等）
- 本规范**引用**通用的《测试对象分析规范》（`test-object-analysis` skill）提供分析方法
- 具体的业务工作流定义应在项目定制部分（如AMS项目的 `ams-test-object-analysis` skill）定义端到端工作流链路（端到端测试必须遵循）
- 本规范**引用**Checker规范（`bug-identification-management`）执行检查 ⚠️ **强制执行**

---

## 📝 更新记录

| 版本 | 日期 | 更新内容 | 更新人 |
|-----|------|---------|--------|
| v1.0 | 2026-01-21 | 初始版本：建立在集成测试规范基础上的端到端测试专项规范 | AI Agent |
| v1.1 | 2026-01-21 | 优化版本：补充Python、pytest规范引用关系；强化Checker流程；增强工作流识别能力 | AI Agent |
| v1.2 | 2026-01-21 | 精准度优化版本：强化工作流ID标识要求（格式、位置、检查清单）；删除重复Checker内容；更新示例代码；增强AI Agent使用指南（具体步骤、检查清单、常见错误） | AI Agent |
| v1.3 | 2026-01-27 | 新增：E2E测试资源隔离规范，明确要求每个case创建的资源进行隔离，禁止场景之间互用资源（**项目特定的资源类型应在项目专属 Skill 中定义**） | AI Agent |

---

## 目录

1. [端到端测试定义](#端到端测试定义)
2. [端到端测试设计原则](#端到端测试设计原则)
3. [端到端测试特有规范](#端到端测试特有规范)
4. [标记使用规范](#标记使用规范)
5. [目录结构规范](#目录结构规范)
6. [Checker过程](#checker过程)
7. [示例：完整资源生命周期端到端测试](#示例完整资源生命周期端到端测试)（**项目特定的示例应在项目专属 Skill 中定义**）

---

## 端到端测试定义

### 什么是端到端测试

端到端测试是验证**完整业务生命周期**的测试，覆盖**多个业务工作流的完整链路**。

### 端到端测试 vs 集成测试

| 维度 | 集成测试 | 端到端测试 |
|-----|---------|-----------|
| **测试范围** | 单个业务流程（一个工作流） | 完整业务生命周期（多个工作流的组合） |
| **工作流数量** | 1个工作流 | 多个工作流（完整链路） |
| **角色数量** | 通常1-2个角色 | 多个角色（**项目特定的角色应在项目专属 Skill 中定义**） |
| **模块数量** | 通常1-2个模块 | 跨多个业务模块 |
| **时间跨度** | 短期（单次操作） | 长期（多个周期、多个时间点） |
| **数据一致性** | 单工作流内数据一致性 | 跨工作流、跨模块、跨时间点的数据一致性 |

### 端到端测试的特点

1. **跨工作流链路**：覆盖多个业务工作流的完整链路
2. **跨角色验证**：涉及多个角色的协作（**项目特定的角色应在项目专属 Skill 中定义**）
3. **跨模块验证**：验证不同业务模块之间的数据一致性
4. **完整生命周期**：从创建到终止的完整业务生命周期
5. **长期数据一致性**：验证跨时间点的数据一致性

### 端到端测试的适用场景

1. **完整资源生命周期测试**（**项目特定的资源类型应在项目专属 Skill 中定义**）
   - 工作流1 → 工作流2 → 工作流3 → 工作流4 → 工作流5 → 工作流6（**项目特定的工作流链路应在项目专属 Skill 中定义**）
2. **跨角色协作测试**（**项目特定的角色应在项目专属 Skill 中定义**）
   - 角色A创建资源，角色B操作资源，角色A处理资源（**项目特定的角色和操作应在项目专属 Skill 中定义**）
3. **跨模块数据一致性测试**（**项目特定的模块应在项目专属 Skill 中定义**）
   - 模块A、模块B、模块C之间的数据一致性（**项目特定的模块应在项目专属 Skill 中定义**）
4. **长期业务流程测试**
   - 涉及多个处理周期、多个操作周期（**项目特定的周期类型应在项目专属 Skill 中定义**）

---

## 端到端测试设计原则

> ⚠️ **【重要】业务工作流遵循原则**
> 
> 端到端测试的流程设计**必须遵循《AMS业务工作流规范》**（`ams_business_workflow.mdc`）中定义的端到端工作流：
> - 测试用例应按照端到端工作流定义的链路设计
> - 验证点必须与工作流定义一致
> - 覆盖工作流的正常路径和异常分支
> - **工作流ID标识**：代码中必须明确标识每个工作流的ID（WORKFLOW-XXX-001），便于Agent识别

### 设计原则

1. **遵循业务工作流规范**：必须参考 `ams_business_workflow.mdc` 中定义的端到端工作流
2. **工作流链路完整性**：覆盖完整的工作流链路，不能遗漏关键工作流
3. **工作流ID标识**：代码中必须明确标识每个工作流的ID（WORKFLOW-XXX-001），便于Agent识别和验证
4. **数据依赖管理**：管理跨工作流的数据依赖关系
5. **状态转换验证**：验证跨工作流的状态转换
6. **数据一致性验证**：验证跨工作流、跨模块的数据一致性
7. **清理机制**：实现跨工作流的清理机制

### 工作流识别规范（Agent识别增强）🆕

> ⚠️ **【重要】工作流识别要求**
> 
> 为了让Agent能够准确识别工作流，避免跑偏，代码中**必须严格遵循**以下规范：

#### 1. 工作流ID标识要求（强制要求）⚠️

**必须标识位置**（缺一不可）：
- ✅ **类文档字符串**：在类文档字符串中列出所有覆盖的工作流ID，格式为 `工作流名称（WORKFLOW-XXX-001）`
- ✅ **方法文档字符串**：在测试方法的docstring中列出工作流链路，包含工作流ID，格式为 `工作流N：工作流名称（WORKFLOW-XXX-001）`
- ✅ **代码注释**：在每个工作流执行代码前添加分隔注释，明确标识工作流ID

**标识格式（必须严格遵循）**：
```python
# ✅ 正确示例：类文档字符串
class TestResourceLifecycleE2E:  # 项目特定的测试类名应在项目专属 Skill 中定义
    """
    端到端测试：完整资源生命周期工作流（**项目特定的资源类型应在项目专属 Skill 中定义**）
    
    覆盖工作流链路：
    1. 工作流1（WORKFLOW-XXX-001，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    2. 工作流2（WORKFLOW-XXX-002，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    3. 工作流3（WORKFLOW-XXX-003，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    4. 工作流4（WORKFLOW-XXX-004，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    5. 工作流5（WORKFLOW-XXX-005，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    6. 工作流6（WORKFLOW-XXX-006，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    
    注：本测试类使用的 fixture 定义在 `test_cases/{project}_e2e/conftest.py` 中（**项目特定的目录结构应在项目专属 Skill 中定义**）
    """

# ✅ 正确示例：方法文档字符串
def test_resource_lifecycle_e2e_success(self, ...):  # 项目特定的测试方法名应在项目专属 Skill 中定义
    """
    正向用例：完整资源生命周期端到端测试（**项目特定的用例名称应在项目专属 Skill 中定义**）
    
    工作流链路：
    1. 工作流1（WORKFLOW-XXX-001，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    2. 工作流2（WORKFLOW-XXX-002，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    3. 工作流3（WORKFLOW-XXX-003，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    4. 工作流4（WORKFLOW-XXX-004，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    5. 工作流5（WORKFLOW-XXX-005，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    6. 工作流6（WORKFLOW-XXX-006，**项目特定的工作流名称应在项目专属 Skill 中定义**）
    ...
    """

# ✅ 正确示例：代码注释（必须使用分隔线格式）
# ==================== 工作流1：资源创建工作流（WORKFLOW-RESOURCE-CREATE-001）====================
# 步骤2：工作流1-资源创建（**项目特定的工作流名称应在项目专属 Skill 中定义**）
workflow1_response = api_client.workflow1_create(...)  # 项目特定的 API 调用应在项目专属 Skill 中定义
assert workflow1_response['code'] == 0, f"步骤2失败：工作流1执行失败"
workflow1_resource_id = workflow1_response['data']['resource_id']  # 项目特定的字段名应在项目专属 Skill 中定义
logger.info(f"✅ 步骤2：工作流1执行成功，resource_id={workflow1_resource_id}")

# ==================== 工作流2：资源创建工作流（WORKFLOW-RESOURCE-CREATE-001）====================
# 步骤3：工作流2-资源创建（使用工作流1的输出）
workflow2_response = api_client.workflow2_create(
    resource_id=workflow1_resource_id,  # 使用工作流1的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
    ...
)
```

**❌ 错误示例（禁止使用）**：
```python
# ❌ 错误：类文档字符串缺少工作流ID
class TestResourceLifecycleE2E:  # 项目特定的测试类名应在项目专属 Skill 中定义
    """
    覆盖工作流链路：
    1. 工作流1  # 缺少 WORKFLOW-XXX-001（**项目特定的工作流名称应在项目专属 Skill 中定义**）
    2. 工作流2    # 缺少 WORKFLOW-XXX-002（**项目特定的工作流名称应在项目专属 Skill 中定义**）
    """

# ❌ 错误：代码注释缺少工作流ID
# 步骤2：资源创建（**项目特定的工作流名称应在项目专属 Skill 中定义**）
workflow1_response = api_client.workflow1_create(...)  # 缺少 WORKFLOW-RESOURCE-CREATE-001（**项目特定的 API 调用应在项目专属 Skill 中定义**）

# ❌ 错误：分隔注释格式不正确
# 工作流1：资源创建  # 缺少分隔线和完整格式（**项目特定的工作流名称应在项目专属 Skill 中定义**）
```

#### 2. 工作流分隔注释要求（强制格式）⚠️

**必须使用以下分隔注释格式**（不得简化）：
```python
# ==================== 工作流N：工作流名称（WORKFLOW-XXX-001）====================
# 步骤M：工作流N-操作描述（使用工作流X的输出）
```

**格式说明**：
- 分隔线必须使用 `===` 符号，长度至少50个字符
- 工作流编号必须明确（工作流1、工作流2...）
- 工作流ID必须包含（WORKFLOW-XXX-001格式）
- 步骤注释必须说明数据依赖关系（如"使用工作流1的输出"）

**示例**：
```python
# ✅ 正确格式
# ==================== 工作流1：资源创建工作流（WORKFLOW-RESOURCE-CREATE-001）====================
# 步骤2：工作流1-资源创建（**项目特定的工作流名称应在项目专属 Skill 中定义**）

# ==================== 工作流2：项目创建工作流（WORKFLOW-ITEM-CREATE-001）====================
# 步骤3：工作流2-项目创建（使用工作流1的输出，**项目特定的工作流名称应在项目专属 Skill 中定义**）

# ❌ 错误格式
# 工作流1：资源创建  # 缺少分隔线和ID（**项目特定的工作流名称应在项目专属 Skill 中定义**）
# 步骤2：资源创建    # 缺少工作流编号和ID（**项目特定的工作流名称应在项目专属 Skill 中定义**）
```

#### 3. 工作流规范引用要求（关键步骤必须引用）

**关键步骤必须引用工作流规范**：
```python
# ✅ 正确示例：引用工作流规范
# 步骤9：工作流6-清理前处理任务执行（**项目特定的工作流名称应在项目专属 Skill 中定义**）
# 注意：估值依赖引擎每30分/整点快照数据，快照生成时间往往会延迟15分钟左右
# 根据工作流规范 WORKFLOW-XXX-006 步骤5，这是清理前的最后一次处理（**项目特定的工作流名称应在项目专属 Skill 中定义**）
xxl_job_handle.exec_valuation(...)

# ✅ 正确示例：引用业务限制
# 步骤5：工作流4-处理工作流（使用工作流2的输出，**项目特定的工作流名称应在项目专属 Skill 中定义**）
# 注意：处理功能仅限特定角色使用，这是业务限制（参考项目特定的业务限制规范，如AMS项目的 `ams-test-object-analysis` skill）
if workflow4_response['code'] != 0:
    logger.warning("处理申请失败（业务限制：非白名单角色，**项目特定的业务限制应在项目专属 Skill 中定义**）")
```

#### 4. 变量命名规范（强制要求）⚠️

**工作流输出变量命名必须清晰反映工作流来源**：
```python
# ✅ 正确：变量名包含工作流编号
workflow1_resource_id = ...      # 工作流1的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
workflow2_item_id = ...           # 工作流2的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
workflow3_subscription_id = ...  # 工作流3的输出
workflow4_dividend_id = ...      # 工作流4的输出
workflow5_redemption_id = ...    # 工作流5的输出
workflow6_liquidation_id = ...   # 工作流6的输出

# ❌ 错误：变量名不清晰，无法识别工作流来源
resource_id = ...      # 无法识别是哪个工作流的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
item_id = ...          # 无法识别是哪个工作流的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
subscription_id = ...  # 无法识别是哪个工作流的输出
```

**命名规则**：
- 格式：`workflow{N}_{数据名称}`
- N：工作流编号（1, 2, 3...）
- 数据名称：使用下划线命名（snake_case）

#### 5. 工作流验证要求（每个工作流必须验证）⚠️

**每个工作流完成后必须执行以下验证**（缺一不可）：
- ✅ **验证工作流执行成功**：接口返回 `code=0`
- ✅ **验证工作流输出数据存在**：关键输出字段不为 `None` 或空
- ✅ **验证工作流状态转换正确**：状态字段符合预期（如资源状态从 `active` 变为 `inactive`，**项目特定的状态值应在项目专属 Skill 中定义**）
- ✅ **验证工作流数据一致性**：跨工作流的数据一致性（如资源总量与用户持有量一致，**项目特定的数据字段应在项目专属 Skill 中定义**）

**验证代码示例**：
```python
# ✅ 正确示例：完整验证
# ==================== 工作流2：项目创建工作流（WORKFLOW-ITEM-CREATE-001）====================
workflow2_response = api_client.workflow2_create(...)  # 项目特定的 API 调用应在项目专属 Skill 中定义
# 验证1：执行成功
assert workflow2_response['code'] == 0, f"步骤3失败：工作流2执行失败，响应: {workflow2_response}"
# 验证2：输出数据存在
workflow2_item_id = workflow2_response['data']['item_id']  # 项目特定的字段名应在项目专属 Skill 中定义
assert workflow2_item_id is not None, "步骤3失败：item_id 为空"
# 验证3：状态转换（如需要）
item_status = workflow2_response['data'].get('status')  # 项目特定的字段名应在项目专属 Skill 中定义
assert item_status == 'active', f"步骤3失败：项目状态应为 active，实际为 {item_status}"  # 项目特定的状态值应在项目专属 Skill 中定义
logger.info(f"✅ 步骤3：工作流2执行成功，item_id={workflow2_item_id}, status={item_status}")
```

#### 6. 工作流识别检查清单（Agent必须检查）⚠️

**生成或修改端到端测试代码后，Agent必须检查以下项**：

- [ ] **类文档字符串检查**：是否列出所有工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）
- [ ] **方法文档字符串检查**：是否列出工作流链路和ID（格式：`工作流N：工作流名称（WORKFLOW-XXX-001）`）
- [ ] **代码注释检查**：每个工作流前是否有分隔注释，包含工作流ID
- [ ] **分隔注释格式检查**：是否使用 `===` 分隔线格式，长度≥50字符
- [ ] **变量命名检查**：工作流输出变量是否使用 `workflow{N}_{数据名称}` 格式
- [ ] **数据依赖检查**：步骤注释是否说明数据依赖关系（如"使用工作流1的输出"）
- [ ] **工作流验证检查**：每个工作流是否执行了4项验证（执行成功、数据存在、状态转换、数据一致性）
- [ ] **工作流顺序检查**：工作流顺序是否符合业务逻辑
- [ ] **工作流完整性检查**：是否覆盖了完整的工作流链路，无遗漏

---

## 端到端测试特有规范

### 1. 工作流链路设计（端到端测试特有）

**设计步骤**：
1. **识别端到端工作流链路**：参考 `ams_business_workflow.mdc` 中定义的端到端工作流示例
2. **确定工作流顺序**：按照业务逻辑确定工作流的执行顺序
3. **识别数据依赖**：明确每个工作流的输入输出，以及跨工作流的数据传递
4. **设计验证点**：在每个工作流完成后验证状态和数据一致性

**示例：完整资源生命周期工作流链路**（**项目特定的资源类型应在项目专属 Skill 中定义**）

```
工作流1：资源创建工作流（**项目特定的工作流名称应在项目专属 Skill 中定义**）
  ↓ 输出：resource_id（资源ID，**项目特定的字段名应在项目专属 Skill 中定义**）
  
工作流2：项目创建工作流（**项目特定的工作流名称应在项目专属 Skill 中定义**）
  ↓ 输入：resource_id（**项目特定的字段名应在项目专属 Skill 中定义**）
  ↓ 输出：item_id（项目ID，**项目特定的字段名应在项目专属 Skill 中定义**）
  
工作流3：操作工作流（可多次，**项目特定的工作流名称应在项目专属 Skill 中定义**）
  ↓ 输入：item_id（**项目特定的字段名应在项目专属 Skill 中定义**）
  ↓ 输出：operation_id（操作ID）、quantity（数量，**项目特定的字段名应在项目专属 Skill 中定义**）
  
工作流4：处理工作流（可多次，**项目特定的工作流名称应在项目专属 Skill 中定义**）
  ↓ 输入：item_id（**项目特定的字段名应在项目专属 Skill 中定义**）
  ↓ 输出：process_id（处理ID，**项目特定的字段名应在项目专属 Skill 中定义**）
  
工作流5：部分操作工作流（**项目特定的工作流名称应在项目专属 Skill 中定义**）
  ↓ 输入：item_id、quantity（**项目特定的字段名应在项目专属 Skill 中定义**）
  ↓ 输出：partial_operation_id（部分操作ID，**项目特定的字段名应在项目专属 Skill 中定义**）
  
工作流6：清理工作流（**项目特定的工作流名称应在项目专属 Skill 中定义**）
  ↓ 输入：item_id（**项目特定的字段名应在项目专属 Skill 中定义**）
  ↓ 输出：cleanup_id（清理ID，**项目特定的字段名应在项目专属 Skill 中定义**）
```

### 2. 跨工作流数据传递（端到端测试特有）

**数据传递原则**：
- 使用变量保存每个工作流的输出数据
- 变量命名应清晰反映数据来源，如：`workflow1_user_id`、`workflow2_item_id`（**项目特定的字段名应在项目专属 Skill 中定义**）
- 在后续工作流中使用前置工作流的输出数据

**代码示例**：
```python
# 工作流1：资源创建（**项目特定的工作流名称应在项目专属 Skill 中定义**）
workflow1_response = api_client.workflow1_create(...)  # 项目特定的 API 调用应在项目专属 Skill 中定义
workflow1_resource_id = workflow1_response['data']['resource_id']  # 项目特定的字段名应在项目专属 Skill 中定义

# 工作流2：项目创建（使用工作流1的输出，**项目特定的工作流名称应在项目专属 Skill 中定义**）
workflow2_response = api_client.workflow2_create(
    resource_id=workflow1_resource_id,  # 使用工作流1的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
    ...
)
workflow2_item_id = workflow2_response['data']['item_id']  # 项目特定的字段名应在项目专属 Skill 中定义

# 工作流3：操作工作流（使用工作流2的输出，**项目特定的工作流名称应在项目专属 Skill 中定义**）
workflow3_response = api_client.workflow3_create(
    item_id=workflow2_item_id,  # 使用工作流2的输出（**项目特定的字段名和 API 调用应在项目专属 Skill 中定义**）
    ...
)
```

### 3. 跨角色协作验证（端到端测试特有）

**验证要点**：
- 验证不同角色的操作是否正确协作
- 验证角色权限是否正确
- 验证跨角色的数据一致性

**示例**：
- 角色A创建资源 → 角色B操作资源 → 角色A处理资源 → 角色B部分操作（**项目特定的角色和操作应在项目专属 Skill 中定义**）
- 验证：角色A能看到资源信息，角色B能看到持有信息，处理后双方数据一致（**项目特定的验证点应在项目专属 Skill 中定义**）

### 4. 跨模块数据一致性验证（端到端测试特有）

**验证要点**：
- 验证模块A、模块B、模块C之间的数据一致性（**项目特定的模块应在项目专属 Skill 中定义**）
- 验证跨模块的聚合值一致性
- 验证跨模块的引用完整性

**示例**：
- 产品总份额 = 各用户持仓份额之和
- 产品总资产 = 各用户持仓价值之和
- 用户账户余额变化 = 申购金额 + 赎回金额 + 分红金额

### 5. 长期数据一致性验证（端到端测试特有）

**验证要点**：
- 验证跨时间点的数据一致性（如多个估值周期）
- 验证历史数据的准确性
- 验证数据快照的一致性

**示例**：
- 估值前：记录产品净值、用户份额
- 估值后：验证净值更新、份额不变
- 多次估值：验证净值历史记录的一致性

### 6. 端到端清理机制（扩展自集成测试）

**清理原则**：
- 按照工作流的逆序清理（后创建的先清理）
- 清理所有工作流创建的数据
- 清理失败不影响测试结果判断

**清理顺序示例**：
```
清理顺序（逆序）：
1. 清理工作流6：产品清退相关数据
2. 清理工作流5：赎回记录
3. 清理工作流4：分红记录
4. 清理工作流3：申购记录
5. 清理工作流2：产品数据
6. 清理工作流1：管理人申请数据
```

### 7. E2E测试产品隔离规范（强制要求）⚠️

> ⚠️ **【核心原则】每个E2E测试用例必须使用专有产品，禁止场景之间互用产品！**

#### 7.1 产品隔离原则（强制要求）

**核心要求**：
- ✅ **每个测试用例必须使用唯一的场景标识（scene_identifier）**
- ✅ **每个场景标识对应一个专有产品，一个场景对应一个产品**
- ✅ **禁止多个测试用例共享同一个产品**
- ✅ **禁止场景之间互用产品**

**资源隔离判断规则**（**项目特定的资源类型应在项目专属 Skill 中定义**）：
- 资源状态 = 指定状态（默认 `active`，**项目特定的状态值应在项目专属 Skill 中定义**）
- 资源描述包含场景唯一标识信息（**项目特定的字段名应在项目专属 Skill 中定义**）
- 资源所有者 = 指定用户ID（E2E测试使用 `user_id_e2e`，**项目特定的字段名应在项目专属 Skill 中定义**）

#### 7.2 场景唯一标识规范（强制要求）

**命名规范**：
- **格式**：`{场景类型}_{测试类型}_{场景编号}`
- **示例**：
  - `valuation_e2e_base02`（估值端到端测试base场景02）
  - `valuation_e2e_base04`（估值端到端测试base场景04）
  - `product_lifecycle_regression_e2e`（产品生命周期回归端到端测试）

**唯一性要求**：
- ✅ **每个测试用例必须使用不同的 `scene_identifier`**
- ✅ **禁止多个测试用例使用相同的 `scene_identifier`**
- ✅ **禁止修改其他测试用例的 `scene_identifier`**

#### 7.3 产品创建/查找规范（强制要求）

**必须使用 `find_or_create_e2e_product` 函数**：

```python
# ✅ 正确示例：每个测试用例使用唯一的 scene_identifier
def test_valuation_e2e_two_investors_subscription_only_base02(self, ...):
    """估值端到端测试base场景02"""
    # 场景唯一标识：每个测试用例必须唯一
    scene_identifier = "valuation_e2e_two_investors_subscription_only_base02"
    workflow_id = "WORKFLOW-VALUATION-E2E-BASE-02-001"
    
    # 使用 find_or_create_e2e_product 获取专有产品
    e2e_product = find_or_create_e2e_product(
        ams_api=ams_api,
        mysql_handle=mysql_ams_handle,
        manager_uid=manager_uid,  # 必须使用 manager_uid_e2e
        scene_identifier=scene_identifier,  # 场景唯一标识
        workflow_id=workflow_id,
        status='running',
        currency='USDT',
        min_subscription='100'
    )
    
    product_id = e2e_product['product_id']
    # 使用专有产品进行测试
```

**函数工作原理**：
1. **查找阶段**：根据 `scene_identifier` 查询是否存在专有产品
   - 查询条件：`status = 'running'` AND `invest_strategy_desc LIKE '%{scene_identifier}%'` AND `user_id = manager_uid_e2e`
2. **创建阶段**：如果不存在，创建新产品
   - 产品描述格式：`[E2E-TEST][{scene_identifier}] {workflow_id}`
   - 确保每个场景有唯一的产品

#### 7.4 禁止行为（严重违规）❌

**以下行为严格禁止**：

1. ❌ **禁止多个测试用例使用相同的 `scene_identifier`**
   ```python
   # ❌ 错误示例：两个测试用例使用相同的 scene_identifier
   # test_valuation_e2e_base02.py
   scene_identifier = "valuation_e2e_base02"  # 错误：与其他用例重复
   
   # test_valuation_e2e_base03.py
   scene_identifier = "valuation_e2e_base02"  # 错误：与base02重复
   ```

2. ❌ **禁止直接使用硬编码的 `product_id`**
   ```python
   # ❌ 错误示例：直接使用硬编码的 product_id
   product_id = "12345"  # 错误：硬编码，可能导致场景互用产品
   ```

3. ❌ **禁止多个测试用例共享同一个产品**
   ```python
   # ❌ 错误示例：多个测试用例使用同一个产品
   # test_case_1.py
   product_id = "12345"
   
   # test_case_2.py
   product_id = "12345"  # 错误：与test_case_1使用同一个产品
   ```

4. ❌ **禁止修改其他测试用例的 `scene_identifier`**
   ```python
   # ❌ 错误示例：修改其他测试用例的场景标识
   # 原本是 "valuation_e2e_base02"，修改为 "valuation_e2e_base02_modified"
   # 这会导致找不到原有产品，或创建重复产品
   ```

#### 7.5 产品隔离检查清单（Agent必须检查）⚠️

**生成或修改E2E测试代码后，Agent必须检查以下项**：

- [ ] **scene_identifier唯一性检查**：是否与其他测试用例的 `scene_identifier` 重复
- [ ] **find_or_create_e2e_product调用检查**：是否使用 `find_or_create_e2e_product` 函数获取产品
- [ ] **硬编码product_id检查**：是否存在硬编码的 `product_id`（禁止）
- [ ] **场景标识格式检查**：`scene_identifier` 是否符合命名规范（`{场景类型}_{测试类型}_{场景编号}`）
- [ ] **manager_uid检查**：是否使用 `manager_uid_e2e` 配置（E2E测试专用）
- [ ] **产品描述检查**：创建的产品描述是否包含场景唯一标识
- [ ] **产品复用检查**：是否存在多个测试用例使用同一个产品的情况

#### 7.6 产品隔离验证方法

**验证产品隔离的方法**：

1. **代码静态检查**：
   - 检查所有E2E测试用例的 `scene_identifier` 是否唯一
   - 检查是否都使用了 `find_or_create_e2e_product` 函数
   - 检查是否存在硬编码的 `product_id`

2. **数据库查询验证**：
   ```sql
   -- 查询所有E2E测试产品，检查是否有重复的场景标识
   SELECT 
       id,
       product_name,
       invest_strategy_desc,
       user_id,
       status
   FROM product
   WHERE invest_strategy_desc LIKE '%[E2E-TEST]%'
     AND status = 'running'
   ORDER BY invest_strategy_desc;
   ```

3. **运行时验证**：
   - 运行测试时，检查日志中是否有产品创建/查找的记录
   - 验证每个测试用例使用的 `product_id` 是否不同

#### 7.7 相关规范引用

**产品隔离规范依赖以下规范**：
- **《测试数据管理规范》**（`test-data-generation` skill 的 [test-data-management.md](../../test-data-generation/references/test-data-management.md)）- 数据管理规范，包含 `find_or_create_e2e_product` 函数说明
- **《pytest Fixture管理规范》**（`test-development-foundation` skill 的 [fixture-management.md](../../test-development-foundation/references/fixture-management.md)）- Fixture管理规范，包含场景化数据准备说明

**实现位置**：
- `test_cases/valuation/conftest.py` - `find_or_create_e2e_product` 函数实现
- `test_cases/valuation/test_valuation_e2e_base02.py` - 正确使用示例
- `test_cases/valuation/test_valuation_e2e_base04.py` - 正确使用示例

---

## 标记使用规范

### 必须使用的标记

所有端到端测试用例**必须同时使用以下四个标记**：

1. **`@pytest.mark.integration`**（必须，继承自集成测试）
   - 标识这是集成测试用例
   
2. **`@pytest.mark.sit`**（必须，继承自集成测试）
   - SIT (System Integration Test) - 系统集成测试标记
   
3. **`@pytest.mark.regression`**（必须，继承自集成测试）
   - 回归测试标记
   
4. **`@pytest.mark.e2e`**（必须，端到端测试特有标记）🆕
   - 标识这是端到端测试用例
   - 用于筛选运行所有端到端测试

### 可选标记

- `@pytest.mark.engine_regression`：引擎改动回归测试
- `@pytest.mark.P0/P1/P2/P3`：优先级标记

### 标记使用示例

```python
@pytest.mark.integration    # 必须
@pytest.mark.sit           # 必须
@pytest.mark.regression    # 必须
@pytest.mark.e2e           # 必须（端到端测试特有）
@pytest.mark.engine_regression  # 可选
@pytest.mark.P0            # 可选
def test_product_lifecycle_e2e(self, prepare_test_data):
    """端到端测试用例"""
    pass
```

### 运行端到端测试

```bash
# 运行所有端到端测试
pytest -m e2e

# 运行SIT环境的端到端测试
pytest -m "sit and e2e"

# 运行回归测试中的端到端测试
pytest -m "regression and e2e"
```

---

## 目录结构规范

### 目录结构

```
test_cases/
  └── ams_e2e/                    # 端到端测试根目录
      ├── product_lifecycle/      # 产品生命周期端到端测试
      │   └── test_product_lifecycle_e2e.py
      ├── cross_role/            # 跨角色端到端测试
      │   └── test_cross_role_e2e.py
      ├── cross_module/          # 跨模块端到端测试
      │   └── test_cross_module_e2e.py
      └── conftest.py            # 端到端测试专用 fixture
```

### 文件命名规范

- **测试文件**：`test_{e2e_workflow_name}.py`
- **示例**：
  - `test_product_lifecycle_e2e.py`（完整产品生命周期端到端测试）
  - `test_manager_investor_collaboration_e2e.py`（管理人投资者协作端到端测试）

---

## Checker过程 ⚠️ **强制执行**

> ⚠️ **【核心要求】生成py、md文件后，必须严格按照规范执行完整Checker流程！**
> 
> **Checker过程已提取为独立规范，详见《AMS测试用例Checker规范》**（`ams_test_checker.mdc`）

> ⚠️ **【强制要求】集成测试和端到端测试的Checker流程必须按照端到端测试的Checker规范执行！**
> - 集成测试（`@pytest.mark.integration`）和端到端测试（`@pytest.mark.e2e`）的Checker流程必须参考本规范（`ams_e2e_test.mdc`）执行
> - 包括：工作流识别检查、工作流链路完整性检查、跨工作流数据依赖检查等
> - 这是为了确保集成测试和端到端测试都能正确识别和验证工作流链路

### 规范引用

端到端测试的Checker过程**完全遵循** `ams_test_checker.mdc` 规范，包括：

#### 1. 静态检查（必须执行）
- ✅ **Python代码规范检查**：遵循 `python_development_standards.mdc` 和 `pytest_framework_general_rules.mdc`
  - Import语句组织（标准库 → 第三方库 → 项目内部）
  - 代码结构、命名规范、注释规范
  - 装饰器和标记使用
  - 断言格式、日志规范
- ✅ **用例设计规范检查**：遵循 `ams_test_design_methodology.mdc`
  - 步骤与预期结果1v1对应
  - 用例分类、覆盖度检查
- ✅ **Markdown文档格式检查**：遵循 `ams_test_checker.mdc` 中的格式要求
  - Tab缩进、层级结构、1v1对应、无空行

#### 2. 动态检查（Python文件必须执行）⚠️
- ✅ **强制要求**：对于 `test_*.py` 文件，**必须运行测试**，执行 `pytest {test_file} -v --tb=short`
- ✅ **禁止跳过**：不得以"环境问题"、"依赖缺失"等理由跳过动态检查
- ✅ **结果捕获**：必须捕获测试结果（通过/失败/跳过统计）

#### 3. 三步分析（必须执行）
- ✅ **怀疑系统**：测试失败的第一反应应该是"被测系统是否存在Bug？"
- ✅ **怀疑业务限制**：判断是否为业务限制（非Bug）
- ✅ **检查数据**：检查测试数据是否正确
- ✅ **评估预期值**：只有在明确确认接口行为符合设计时，才修正预期值

#### 4. 自动修复（必须执行）
- ✅ **Category A**：确认的设计决策 → 可自动修正预期值
- ✅ **Category C**：测试数据问题 → **必须自动修复**（动态获取数据、添加数据准备）
- ✅ **Category D**：时序问题 → 添加等待机制（可自动修复）
- ⚠️ **Category B**：疑似Bug → **禁止自动修复**，必须人工确认

#### 5. 循环检查（必须执行）
- ✅ **修复后重新检查**：修复后必须重新执行完整Checker流程
- ✅ **循环终止条件**：所有可自动修复的问题已修复，所有Category A/C用例通过测试
- ✅ **最大循环次数**：默认最多5次（正向用例的Category C问题不限制循环次数）

#### 6. 结果报告（必须生成）
- ✅ **生成Checker报告**：必须生成完整的Checker结果报告
- ✅ **报告内容**：静态检查结果、动态检查结果、工作流识别检查、代码质量检查、改进建议等

### 端到端测试Checker特化内容

除了通用Checker流程，端到端测试还需要注意：

#### 工作流识别检查（端到端测试特有）🆕
- ✅ **工作流ID标识检查**：检查代码中是否明确标识了所有工作流ID（WORKFLOW-XXX-001）
  - 类文档字符串中是否列出工作流ID
  - 方法文档字符串中是否列出工作流链路和ID
  - 代码注释中是否标识工作流ID
- ✅ **工作流分隔注释检查**：检查是否使用明显的分隔注释标识每个工作流
- ✅ **工作流规范引用检查**：检查关键步骤是否引用了工作流规范
- ✅ **变量命名检查**：检查工作流输出变量命名是否清晰反映工作流来源

#### 工作流链路完整性检查
- ✅ **工作流覆盖检查**：检查是否覆盖了完整的工作流链路
- ✅ **工作流顺序检查**：检查工作流顺序是否正确
- ✅ **跨工作流数据传递检查**：检查跨工作流的数据传递是否正确

#### 跨工作流数据依赖检查
- ✅ **前置工作流输出检查**：检查前置工作流的输出是否被正确使用
- ✅ **数据格式检查**：检查数据格式和类型是否符合要求
- ✅ **数据一致性检查**：检查数据一致性（跨工作流）

#### 长期数据一致性检查
- ✅ **跨时间点数据一致性**：检查跨时间点的数据一致性
- ✅ **历史数据准确性**：检查历史数据的准确性
- ✅ **数据快照一致性**：检查数据快照的一致性

**完整Checker流程请参考**：`ams_test_checker.mdc`

### 端到端测试Checker特化检查项（必须执行）⚠️

除了通用Checker流程，端到端测试**必须额外执行**以下检查：

#### 工作流识别检查（端到端测试特有，必须执行）🆕
- ✅ **工作流ID标识检查**：检查代码中是否明确标识了所有工作流ID（WORKFLOW-XXX-001）
  - 类文档字符串中是否列出工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）
  - 方法文档字符串中是否列出工作流链路和ID（格式：`工作流N：工作流名称（WORKFLOW-XXX-001）`）
  - 代码注释中是否标识工作流ID（格式：`# ==================== 工作流N：工作流名称（WORKFLOW-XXX-001）====================`）
- ✅ **工作流分隔注释检查**：检查是否使用明显的分隔注释标识每个工作流（`===` 分隔线，长度≥50字符）
- ✅ **工作流规范引用检查**：检查关键步骤是否引用了工作流规范（如 `根据工作流规范 WORKFLOW-XXX-001 步骤N`）
- ✅ **变量命名检查**：检查工作流输出变量命名是否清晰反映工作流来源（格式：`workflow{N}_{数据名称}`）

#### 工作流链路完整性检查（必须执行）
- ✅ **工作流覆盖检查**：检查是否覆盖了完整的工作流链路，无遗漏
- ✅ **工作流顺序检查**：检查工作流顺序是否符合业务逻辑（参考 `ams_business_workflow.mdc`）
- ✅ **跨工作流数据传递检查**：检查跨工作流的数据传递是否正确（前置工作流的输出是否被正确使用）

#### 跨工作流数据依赖检查（必须执行）
- ✅ **前置工作流输出检查**：检查前置工作流的输出是否被正确使用（变量命名、数据格式）
- ✅ **数据格式检查**：检查数据格式和类型是否符合要求（如 product_id 是否为字符串）
- ✅ **数据一致性检查**：检查数据一致性（跨工作流），如产品总份额与用户持仓份额一致

#### 长期数据一致性检查（如涉及）
- ✅ **跨时间点数据一致性**：检查跨时间点的数据一致性（如多个估值周期）
- ✅ **历史数据准确性**：检查历史数据的准确性（如净值历史记录）
- ✅ **数据快照一致性**：检查数据快照的一致性（如快照生成时间）

**完整Checker流程请参考**：`ams_test_checker.mdc`

---

## 示例：完整产品生命周期端到端测试

### Python代码示例

```python
# description：完整产品生命周期端到端测试
# author：Auto Generated
# date：2026-01-21
# change_log:
# 2026-01-21：初始版本
import uuid
import allure
from gate_atf_utils.log_util import logger
import pytest

from test_cases.conftest import report_case, allure_author
from config import config

common_config = config.get('ams').get('ams_test_case_config').get('common')

@allure_author("Auto Generated")
@allure.feature("完整产品生命周期端到端测试")
class TestResourceLifecycleE2E:  # 项目特定的测试类名应在项目专属 Skill 中定义
    """
    端到端测试：完整产品生命周期工作流
    
    覆盖工作流链路：
    1. 管理人申请工作流（WORKFLOW-MANAGER-APPLY-001）
    2. 产品创建工作流（WORKFLOW-PRODUCT-CREATE-001）
    3. 投资者申购工作流（WORKFLOW-INVESTOR-SUBSCRIPTION-001）
    4. 产品分红工作流（WORKFLOW-PRODUCT-DIVIDEND-001）
    5. 投资者赎回工作流（WORKFLOW-INVESTOR-REDEMPTION-001）
    6. 产品清退工作流（WORKFLOW-PRODUCT-LIQUIDATION-001）
    
    注：本测试类使用的 fixture 定义在 test_cases/ams_e2e/conftest.py 中
    """
    case_set_name = "完整产品生命周期端到端测试"
    case_set_id = 20001
    
    manager_uid = common_config.get('manager_uid')
    investor_uid = common_config.get('investor_uid')
    
    @allure.story("完整产品生命周期-正向")
    @pytest.mark.integration      # 必须
    @pytest.mark.sit             # 必须
    @pytest.mark.regression      # 必须
    @pytest.mark.e2e             # 必须（端到端测试特有）
    @report_case(case_name="完整产品生命周期-端到端-正向", set_name=case_set_name, set_id=case_set_id)
    def test_product_lifecycle_e2e_success(self, prepare_e2e_test_data):
        """
        正向用例：完整资源生命周期端到端测试（**项目特定的用例名称应在项目专属 Skill 中定义**）
        
        工作流链路：
        1. 工作流1：管理人申请（WORKFLOW-MANAGER-APPLY-001）
        2. 工作流2：产品创建（WORKFLOW-PRODUCT-CREATE-001）
        3. 工作流3：投资者申购（WORKFLOW-INVESTOR-SUBSCRIPTION-001）
        4. 工作流4：产品分红（WORKFLOW-PRODUCT-DIVIDEND-001）
        5. 工作流5：投资者赎回（WORKFLOW-INVESTOR-REDEMPTION-001）
        6. 工作流6（WORKFLOW-XXX-006，**项目特定的工作流名称应在项目专属 Skill 中定义**）
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：检查 fixture 数据准备状态 -> 预期结果1：fixture 数据准备成功
        2. 步骤2：工作流1-管理人申请 -> 预期结果2：管理人申请成功，返回 manager_uid
        3. 步骤3：工作流2-产品创建 -> 预期结果3：产品创建成功，返回 product_id
        4. 步骤4：工作流3-投资者申购 -> 预期结果4：申购成功，返回 record_id
        5. 步骤5：工作流4-产品分红 -> 预期结果5：分红申请成功，返回 dividend_id
        6. 步骤6：工作流5-投资者赎回 -> 预期结果6：赎回申请成功，返回 record_id
        7. 步骤7：工作流6-产品清退 -> 预期结果7：产品清退成功
        8. 步骤8：验证跨工作流数据一致性 -> 预期结果8：所有工作流的数据一致性验证通过
        
        数据清理：通过 fixture 的 teardown 自动清理
        """
        logger.info("=== 开始端到端测试：完整产品生命周期 ===")
        
        # ==================== 从 fixture 获取依赖 ====================
        test_data = prepare_e2e_test_data
        ams_api = test_data['ams_api']
        mysql_handle = test_data['mysql_handle']
        
        # ==================== 工作流链路执行 ====================
        # 步骤1：检查 fixture 数据准备状态
        assert test_data is not None, "步骤1失败：fixture 数据准备失败"
        logger.info("✅ 步骤1：fixture 数据准备成功")
        
        # ==================== 工作流1：管理人申请工作流（WORKFLOW-MANAGER-APPLY-001）====================
        # 步骤2：工作流1-管理人申请
        workflow1_response = ams_api.manager_apply(
            user_id=self.manager_uid,
            company_name=f"测试公司_{uuid.uuid4().hex[:8]}"
        )
        logger.info(f"步骤2响应: {workflow1_response}")
        # 验证1：执行成功
        assert workflow1_response['code'] == 0, \
            f"步骤2失败：管理人申请失败，响应: {workflow1_response}"
        # 验证2：输出数据存在
        workflow1_manager_uid = workflow1_response['data']['manager_uid']
        assert workflow1_manager_uid is not None, "步骤2失败：manager_uid 为空"
        logger.info(f"✅ 步骤2：管理人申请成功，manager_uid={workflow1_manager_uid}")
        
# ==================== 工作流2：项目创建工作流（WORKFLOW-ITEM-CREATE-001）====================
# 步骤3：工作流2-项目创建（使用工作流1的输出，**项目特定的工作流名称应在项目专属 Skill 中定义**）
workflow2_response = api_client.workflow2_create(
    resource_id=workflow1_resource_id,  # 使用工作流1的输出（**项目特定的字段名应在项目专属 Skill 中定义**）
            product_name=f"测试产品_{uuid.uuid4().hex[:8]}",
            product_type="fixed_income"
        )
        logger.info(f"步骤3响应: {workflow2_response}")
        # 验证1：执行成功
        assert workflow2_response['code'] == 0, \
            f"步骤3失败：产品创建失败，响应: {workflow2_response}"
        # 验证2：输出数据存在
        workflow2_item_id = workflow2_response['data']['item_id']  # 项目特定的字段名应在项目专属 Skill 中定义
        assert workflow2_product_id is not None, "步骤3失败：product_id 为空"
        logger.info(f"✅ 步骤3：产品创建成功，product_id={workflow2_product_id}")
        
        # ==================== 工作流3：投资者申购工作流（WORKFLOW-INVESTOR-SUBSCRIPTION-001）====================
        # 步骤4：工作流3-投资者申购（使用工作流2的输出）
        workflow3_response = ams_api.product_subscribe(
            investor_uid=self.investor_uid,
            product_id=workflow2_product_id,  # 使用工作流2的输出
            amount=10000
        )
        logger.info(f"步骤4响应: {workflow3_response}")
        # 验证1：执行成功
        assert workflow3_response['code'] == 0, \
            f"步骤4失败：投资者申购失败，响应: {workflow3_response}"
        # 验证2：输出数据存在
        workflow3_record_id = workflow3_response['data'].get('record_id')
        assert workflow3_record_id is not None, "步骤4失败：record_id 为空"
        logger.info(f"✅ 步骤4：投资者申购成功，record_id={workflow3_record_id}")
        
        # ==================== 工作流4：产品分红工作流（WORKFLOW-PRODUCT-DIVIDEND-001）====================
        # 步骤5：工作流4-产品分红（使用工作流2的输出）
        # 注意：分红功能仅限白名单管理人使用，这是业务限制（参考项目特定的业务限制规范，如AMS项目的 `ams-test-object-analysis` skill）
        workflow4_response = ams_api.product_dividend(
            manager_uid=workflow1_manager_uid,
            product_id=workflow2_product_id,  # 使用工作流2的输出
            dividend_type="cash"
        )
        logger.info(f"步骤5响应: {workflow4_response}")
        # 验证1：执行成功（如果失败，可能是业务限制）
        if workflow4_response['code'] != 0:
            logger.warning(f"步骤5警告：产品分红申请失败（可能是业务限制：非白名单管理人），响应: {workflow4_response}")
            logger.info("⚠️ 注意：分红功能仅限白名单管理人使用，跳过分红步骤")
        else:
            # 验证2：输出数据存在
            workflow4_dividend_id = workflow4_response['data'].get('dividend_id')
            assert workflow4_dividend_id is not None, "步骤5失败：dividend_id 为空"
            logger.info(f"✅ 步骤5：产品分红成功，dividend_id={workflow4_dividend_id}")
        
        # ==================== 工作流5：投资者赎回工作流（WORKFLOW-INVESTOR-REDEMPTION-001）====================
        # 步骤6：工作流5-投资者赎回（使用工作流2的输出）
        workflow5_response = ams_api.product_redeem(
            investor_uid=self.investor_uid,
            product_id=workflow2_product_id,  # 使用工作流2的输出
            shares=5000
        )
        logger.info(f"步骤6响应: {workflow5_response}")
        # 验证1：执行成功
        assert workflow5_response['code'] == 0, \
            f"步骤6失败：投资者赎回失败，响应: {workflow5_response}"
        # 验证2：输出数据存在
        workflow5_record_id = workflow5_response['data'].get('record_id')
        assert workflow5_record_id is not None, "步骤6失败：record_id 为空"
        logger.info(f"✅ 步骤6：投资者赎回成功，record_id={workflow5_record_id}")
        
        # ==================== 工作流6：产品清退工作流（WORKFLOW-PRODUCT-LIQUIDATION-001）====================
        # 步骤7：工作流6-产品清退（使用工作流2的输出）
        workflow6_response = ams_api.product_liquidation(
            manager_uid=workflow1_manager_uid,
            product_id=workflow2_product_id  # 使用工作流2的输出
        )
        logger.info(f"步骤7响应: {workflow6_response}")
        # 验证1：执行成功
        assert workflow6_response['code'] == 0, \
            f"步骤7失败：产品清退失败，响应: {workflow6_response}"
        logger.info(f"✅ 步骤7：产品清退成功")
        
        # ==================== 步骤8：验证跨工作流数据一致性 ====================
        # 验证产品总份额 = 各用户持仓份额之和
        product_detail = ams_api.get_product_detail(product_id=workflow2_product_id)
        assert product_detail['code'] == 0, f"步骤8失败：查询产品详情失败，响应: {product_detail}"
        total_shares = product_detail['data']['total_shares']
        
        investor_position = ams_api.get_investor_position(
            investor_uid=self.investor_uid,
            product_id=workflow2_product_id
        )
        assert investor_position['code'] == 0, f"步骤8失败：查询投资者持仓失败，响应: {investor_position}"
        investor_shares = investor_position['data']['shares']
        
        # 验证数据一致性：产品总份额应大于等于用户持仓份额
        assert total_shares >= investor_shares, \
            f"步骤8失败：产品总份额({total_shares})应大于等于用户持仓份额({investor_shares})"
        logger.info(f"✅ 步骤8：跨工作流数据一致性验证通过 - 产品总份额={total_shares}, 用户持仓份额={investor_shares}")
        
        logger.info("✅ 完整产品生命周期端到端测试验证通过")
```

### Markdown文档示例

```markdown
# 完整产品生命周期 - 端到端测试用例文档

## 业务流程说明
完整产品生命周期端到端测试覆盖从管理人申请到产品清退的完整业务链路。

工作流链路：
1. 管理人申请工作流
2. 产品创建工作流
3. 投资者申购工作流
4. 产品分红工作流
5. 投资者赎回工作流
6. 产品清退工作流

## 测试用例

正向流程
	完整产品生命周期-端到端-正向
		前置条件：fixture数据准备成功，包含 ams_api、mysql_handle
			检查 fixture 数据准备状态
				fixture 数据准备成功，包含 ams_api、mysql_handle
			工作流1-管理人申请
				接口返回 code=0，管理人申请成功，返回 manager_uid
			工作流2-产品创建
				接口返回 code=0，产品创建成功，返回 product_id
			工作流3-投资者申购
				接口返回 code=0，申购成功，返回 subscription_id
			工作流4-产品分红
				接口返回 code=0，分红成功，返回 dividend_id
			工作流5-投资者赎回
				接口返回 code=0，赎回成功，返回 redemption_id
			工作流6-产品清退
				接口返回 code=0，清退成功，返回 liquidation_id
			验证跨工作流数据一致性
				所有工作流的数据一致性验证通过，产品总份额与用户持仓份额一致
			清理测试数据
				测试数据清理成功
```

---

## 规范总结

### 与集成测试规范的关系

1. **完全继承**：端到端测试规范继承集成测试规范的全部内容
   - 项目结构、命名规范、Fixture使用、断言规范、日志规范等
   - 数据依赖管理、清理机制、中间状态验证等
   
2. **扩展内容**：端到端测试规范扩展跨工作流、跨角色、跨模块的特有内容
   - 工作流链路设计
   - 跨工作流数据传递
   - 跨角色协作验证
   - 跨模块数据一致性验证
   - 长期数据一致性验证
   - 端到端测试特有标记（`@pytest.mark.e2e`）

3. **规范标注**：
   - **继承自集成测试规范**：遵循集成测试规范的所有内容
   - **端到端测试特有**：端到端测试独有的规范，集成测试规范中不存在

### 使用指南

1. **编写端到端测试时**：
   - 先参考集成测试规范（`ams_integration_test.mdc`）了解基础规范
   - 再参考本规范了解端到端测试特有内容
   - 必须参考业务工作流规范（`ams_business_workflow.mdc`）设计工作流链路

2. **规范查询顺序**：
   - 基础规范 → 集成测试规范 → 端到端测试规范 → 业务工作流规范

---

---

## AI Agent 使用指南

> ⚠️ **【AI Agent 强制执行提醒】**
> 
> 当AI Agent需要生成或修改端到端测试用例时，**必须严格按照以下流程执行**，不得跳过任何步骤。

### 生成端到端测试用例的完整流程

#### 步骤1：理解业务工作流（必须执行）⚠️
1. ✅ **读取业务工作流规范**：`ams_business_workflow.mdc`
   - 查找端到端工作流定义
   - 理解工作流链路和顺序
2. ✅ **识别端到端工作流链路**：确定需要覆盖的工作流及其顺序
   - 列出所有工作流ID（WORKFLOW-XXX-001格式）
   - 确定工作流执行顺序（按业务逻辑）
3. ✅ **理解工作流步骤**：理解每个工作流的步骤、状态转换、数据依赖
   - 每个工作流的输入输出
   - 工作流之间的数据依赖关系
   - 状态转换规则

**检查清单**：
- [ ] 已读取 `ams_business_workflow.mdc` 规范
- [ ] 已识别所有工作流ID（格式：WORKFLOW-XXX-001）
- [ ] 已确定工作流执行顺序
- [ ] 已理解工作流之间的数据依赖关系

#### 步骤2：编写测试代码（必须遵循所有规范）⚠️

**2.1 遵循Python开发规范**：`python_development_standards.mdc`
- ✅ Import语句组织（标准库 → 第三方库 → 项目内部）
- ✅ 代码结构清晰、命名规范、注释规范（中文注释）
- ✅ 函数设计、类设计符合SOLID原则

**2.2 遵循pytest框架规范**：`pytest_framework_general_rules.mdc`
- ✅ 使用正确的装饰器和标记（`@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression`、`@pytest.mark.e2e`）
- ✅ 遵循断言格式（包含步骤编号、失败信息）
- ✅ 遵循日志规范（使用logger.info，包含✅标记）

**2.3 遵循用例设计规范**：`ams_test_design_methodology.mdc`
- ✅ 步骤与预期结果1v1对应（严格对应）
- ✅ 用例分类正确（正向/反向/边界/安全）
- ✅ 用例文档格式正确（包含前置条件、测试步骤、预期结果）

**2.4 遵循集成测试规范**：`ams_integration_test.mdc`
- ✅ 数据依赖管理（使用fixture准备数据）
- ✅ 清理机制（通过fixture的teardown自动清理）
- ✅ 中间状态验证（每个工作流完成后验证状态）

**2.5 遵循端到端测试规范**：`ams_e2e_test.mdc`（本文档）⚠️ **重点**
- ✅ **工作流ID标识**（强制要求）：
  - 类文档字符串：列出所有工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）
  - 方法文档字符串：列出工作流链路和ID（格式：`工作流N：工作流名称（WORKFLOW-XXX-001）`）
  - 代码注释：每个工作流前添加分隔注释（格式：`# ==================== 工作流N：工作流名称（WORKFLOW-XXX-001）====================`）
- ✅ **工作流分隔注释**（强制格式）：
  - 使用 `===` 分隔线，长度≥50字符
  - 包含工作流编号、名称、ID
  - 说明数据依赖关系（如"使用工作流1的输出"）
- ✅ **变量命名**（强制格式）：
  - 工作流输出变量：`workflow{N}_{数据名称}`（如 `workflow1_manager_uid`、`workflow2_product_id`）
- ✅ **工作流验证**（每个工作流必须验证）：
  - 验证执行成功（`code=0`）
  - 验证输出数据存在（不为None）
  - 验证状态转换正确（如需要）
  - 验证数据一致性（跨工作流）

**检查清单**：
- [ ] Import语句组织正确（标准库 → 第三方库 → 项目内部）
- [ ] 类文档字符串包含所有工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）
- [ ] 方法文档字符串包含工作流链路和ID（格式：`工作流N：工作流名称（WORKFLOW-XXX-001）`）
- [ ] 每个工作流前有分隔注释（格式：`# ==================== 工作流N：工作流名称（WORKFLOW-XXX-001）====================`）
- [ ] 工作流输出变量使用 `workflow{N}_{数据名称}` 格式
- [ ] 每个工作流执行了4项验证（执行成功、数据存在、状态转换、数据一致性）
- [ ] 使用了4个必须的标记（`@pytest.mark.integration`、`@pytest.mark.sit`、`@pytest.mark.regression`、`@pytest.mark.e2e`）
- [ ] 步骤与预期结果1v1对应

#### 步骤3：生成Markdown文档（必须遵循格式规范）⚠️
1. ✅ **遵循Markdown格式规范**：`ams_test_checker.mdc`
   - Tab缩进（不使用空格）
   - 层级结构正确（正向流程 → 用例名称 → 前置条件 → 测试步骤 → 预期结果）
   - 1v1对应（每个步骤对应一个预期结果）
   - 无空行（层级之间无空行）
   - 包含工作流ID标识（在工作流名称后添加ID）

**检查清单**：
- [ ] 使用Tab缩进（不使用空格）
- [ ] 层级结构正确（正向流程 → 用例名称 → 前置条件 → 测试步骤 → 预期结果）
- [ ] 每个步骤对应一个预期结果（1v1对应）
- [ ] 层级之间无空行
- [ ] 工作流名称后包含ID（格式：`工作流N-工作流名称（WORKFLOW-XXX-001）`）

#### 步骤4：执行完整Checker流程 ⚠️ **必须执行，不得跳过**

**4.1 静态检查**（必须执行）
- ✅ **Python代码规范检查**：遵循 `python_development_standards.mdc` 和 `pytest_framework_general_rules.mdc`
- ✅ **用例设计规范检查**：遵循 `ams_test_design_methodology.mdc`
- ✅ **Markdown文档格式检查**：遵循 `ams_test_checker.mdc` 中的格式要求

**4.2 动态检查**（Python文件必须执行）⚠️ **禁止跳过**

**4.2.1 基本要求**
- ✅ **强制要求**：对于 `test_*.py` 文件，**必须运行测试**，执行 `pytest {test_file} -v --tb=short`
- ✅ **禁止跳过**：不得以"环境问题"、"依赖缺失"等理由跳过动态检查
- ✅ **结果捕获**：必须捕获测试结果（通过/失败/跳过统计）

**4.2.2 运行方式尝试策略**（必须按顺序尝试）🆕
当默认运行方式失败时，AI Agent **必须按以下顺序尝试多种运行方式**：

1. **首选方式**：`pytest {test_file} -v --tb=short`
2. **备选方式1**：`python3 -m pytest {test_file} -v --tb=short`
3. **备选方式2**：`python -m pytest {test_file} -v --tb=short`
4. **备选方式3**：⚠️ **【本地环境错误时强制使用】** 检查是否有虚拟环境，激活后运行 `pytest {test_file} -v --tb=short`
   - **触发条件**：当出现以下错误时，必须立即切换到虚拟环境：
     - `pytest: command not found` 或 `pytest: bad interpreter`
     - `ModuleNotFoundError: No module named 'xxx'`
     - `ImportError: cannot import name 'xxx'` 或 `ImportError while loading conftest`
     - `bad interpreter: /path/to/python: no such file or directory`
   - **虚拟环境检测顺序**：`.venv` → `venv` → `env` → `.env`
   - **运行命令**（Linux/macOS）：`{venv_path}/bin/pytest {test_file} -v --tb=short`
   - **运行命令**（Windows）：`{venv_path}\Scripts\pytest.exe {test_file} -v --tb=short`
5. **备选方式4**：检查项目根目录是否有 `requirements.txt` 或 `setup.py`，尝试安装依赖后运行

**4.2.3 动态检查异常处理策略**（必须执行）🆕

当运行测试出现异常时，AI Agent **必须自行解决**，不得跳过：

**异常类型1：命令不存在（如 `pytest: command not found`）**
- ✅ **自动处理**：尝试备选运行方式（见4.2.2节）
- ✅ **优先使用虚拟环境**：⚠️ **【强制】** 当出现命令不存在错误时，必须立即检测并使用虚拟环境运行，不得直接跳过
- ✅ **检查环境**：检查Python环境、pytest安装情况
- ✅ **安装依赖**：如需要，自动安装pytest：`pip install pytest` 或 `pip3 install pytest`
- ✅ **记录处理**：在Checker报告中记录异常和处理方式

**异常类型1.5：模块导入错误（如 `ModuleNotFoundError`、`ImportError`）** 🆕
- ✅ **自动处理**：⚠️ **【强制】** 当出现模块导入错误时，必须立即检测并使用虚拟环境运行
- ✅ **虚拟环境检测**：按优先级检测 `.venv`、`venv`、`env`、`.env`
- ✅ **自动切换**：如果检测到虚拟环境，自动切换到虚拟环境运行
- ✅ **记录处理**：在Checker报告中记录使用的虚拟环境路径和处理方式

**异常类型2：测试执行失败（测试用例失败）**
- ✅ **必须分析**：执行三步分析（见4.4节），判断失败原因
- ✅ **自动修复**：对于Category A/C/D问题，必须自动修复（见4.5节）
- ✅ **循环检查**：修复后重新运行测试，直到通过或达到最大循环次数（见4.6节）
- ✅ **记录分析**：在Checker报告中记录失败原因、修复措施、修复结果

**异常类型3：测试执行错误（代码错误、语法错误等）**
- ✅ **必须修复**：这是测试代码本身的问题，必须修复
- ✅ **错误分类**：
  - **代码错误**（如 `AttributeError`、`TypeError`）：必须修复代码逻辑
  - **导入错误**（如 `ModuleNotFoundError`）：检查导入路径，修复导入语句
  - **配置错误**（如配置文件缺失）：检查配置文件，补充缺失配置
- ✅ **修复验证**：修复后重新运行测试验证
- ✅ **记录修复**：在Checker报告中记录错误类型、修复方案、修复结果

**异常类型4：环境依赖问题（如数据库连接失败、API服务不可用）**
- ✅ **智能处理**：
  - 如果是测试环境问题（如测试环境不可用），记录原因，说明需要测试环境支持
  - 如果是配置问题（如配置文件路径错误），修复配置
  - 如果是依赖服务问题（如数据库连接失败），检查连接配置，修复连接问题
- ✅ **记录说明**：在Checker报告中详细记录环境问题、影响范围、处理建议

**异常类型5：超时或资源限制**
- ✅ **优化处理**：
  - 检查是否有长时间等待操作，优化等待逻辑
  - 检查是否有资源泄漏，优化资源管理
  - 如需要，增加超时设置或重试机制
- ✅ **记录优化**：在Checker报告中记录优化措施

**4.2.4 自动修复优先级**（必须遵循）🆕

当测试失败时，按以下优先级处理：

1. **优先级1：代码错误修复**（必须立即修复）
   - 语法错误、类型错误、逻辑错误等
   - 修复后重新运行测试

2. **优先级2：数据问题修复**（Category C，必须自动修复）
   - 测试数据不存在、数据格式错误等
   - 动态获取数据、添加数据准备逻辑
   - 修复后重新运行测试

3. **优先级3：预期值修正**（Category A，可自动修复）
   - 确认是设计决策，修正预期值
   - 修复后重新运行测试

4. **优先级4：时序问题处理**（Category D，可自动修复）
   - 添加等待机制、重试逻辑
   - 修复后重新运行测试

5. **优先级5：疑似Bug标记**（Category B，禁止自动修复）
   - 标记为疑似Bug，记录详细信息
   - 在Checker报告中说明，需要人工确认

**4.2.5 循环修复机制**（必须执行）🆕

- ✅ **修复后重新检查**：每次修复后必须重新运行测试
- ✅ **循环终止条件**：
  - 所有可自动修复的问题已修复
  - 测试通过或达到最大循环次数
  - 遇到Category B问题（疑似Bug），停止自动修复
- ✅ **最大循环次数**：
  - 默认最多5次循环
  - 正向用例的Category C问题不限制循环次数
  - 代码错误修复不限制循环次数（必须修复）
- ✅ **循环记录**：每次循环都记录修复内容、测试结果

**4.3 工作流识别检查**（端到端测试特有，必须执行）🆕
- ✅ **工作流ID标识检查**：
  - 类文档字符串中是否列出所有工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）
  - 方法文档字符串中是否列出工作流链路和ID（格式：`工作流N：工作流名称（WORKFLOW-XXX-001）`）
  - 代码注释中是否标识工作流ID（格式：`# ==================== 工作流N：工作流名称（WORKFLOW-XXX-001）====================`）
- ✅ **工作流分隔注释检查**：是否使用明显的分隔注释标识每个工作流（`===` 分隔线，长度≥50字符）
- ✅ **工作流规范引用检查**：关键步骤是否引用了工作流规范（如 `根据工作流规范 WORKFLOW-XXX-001 步骤N`）
- ✅ **变量命名检查**：工作流输出变量命名是否清晰反映工作流来源（格式：`workflow{N}_{数据名称}`）

**4.4 三步分析**（必须执行）
- ✅ **怀疑系统**：测试失败的第一反应应该是"被测系统是否存在Bug？"
- ✅ **怀疑业务限制**（⚠️ 必须执行）：判断是否为业务限制（非Bug，参考项目特定的业务限制规范）
- ✅ **检查数据**：检查测试数据是否正确
- ✅ **评估预期值**：只有在明确确认接口行为符合设计时，才修正预期值

**4.5 业务限制自主识别与处理**（⚠️ 新增要求，必须自主执行）🆕
- ✅ **阶段1：怀疑业务限制**：在三步分析的第一步.5中合理怀疑业务限制
- ✅ **阶段2：确认业务限制**：通过多次验证、边界测试确认
- ✅ **阶段3：自主记录业务限制**：
  - **必须自动识别项目特定的业务限制规范文件**（如AMS项目的 `ams-test-object-analysis` skill）
  - **必须自动生成业务限制记录**（限制ID、限制描述、限制条件、测试设计要点等）
  - **必须自动保存到规范文件**（保持文件格式和结构一致性）
  - **必须在测试文件的 change_log 中记录业务限制识别情况**
- ✅ **阶段4：应用业务限制**：根据规范更新测试用例
- ✅ **阶段5：验证业务限制覆盖**：重新运行测试验证
- **详细流程**：参考 `bug-identification-management` skill 的 [business-constraints.md](../bug-identification-management/references/business-constraints.md)

**4.6 自动修复**（必须执行）
- ✅ **Category A**：确认的设计决策 → 可自动修正预期值
- ✅ **Category C**：测试数据问题 → **必须自动修复**（动态获取数据、添加数据准备）
- ✅ **Category D**：时序问题 → 添加等待机制（可自动修复）
- ⚠️ **Category B**：疑似Bug → **禁止自动修复**，必须人工确认

**4.7 循环检查**（必须执行）
- ✅ **修复后重新检查**：修复后必须重新执行完整Checker流程
- ✅ **循环终止条件**：所有可自动修复的问题已修复，所有Category A/C用例通过测试
- ✅ **最大循环次数**：默认最多5次（正向用例的Category C问题不限制循环次数）

**4.7 结果报告**（必须生成）
- ✅ **生成Checker报告**：必须生成完整的Checker结果报告
- ✅ **报告内容**：静态检查结果、动态检查结果、工作流识别检查、代码质量检查、改进建议等

**检查清单**：
- [ ] 已执行静态检查（代码规范、用例设计规范、Markdown格式）
- [ ] 已执行动态检查（运行测试 `pytest {test_file} -v --tb=short`）⚠️ **Python文件必须执行**
  - [ ] 已尝试多种运行方式（如默认方式失败）
  - [ ] 已处理运行异常（命令不存在、测试失败、代码错误等）
  - [ ] 已自动修复代码错误（如需要）
  - [ ] 已执行循环修复（如需要）
- [ ] 已执行工作流识别检查（工作流ID标识、分隔注释、变量命名）
- [ ] 已执行三步分析（怀疑系统 → 怀疑业务限制 → 检查数据 → 评估预期值）
- [ ] **已自主识别业务限制（如识别到）？** ⚠️ 必须
- [ ] **已自主记录业务限制到项目特定的业务限制规范（如识别到）？** ⚠️ 必须
- [ ] 已执行自动修复（Category A/C/D问题）
- [ ] **已更新 change_log 记录修复内容？** ⚠️ 必须
- [ ] 已执行循环检查（修复后重新检查）
- [ ] 已生成Checker结果报告（包含异常处理记录）

#### 步骤5：验证工作流识别（必须验证）⚠️

**5.1 工作流ID标识验证**
- [ ] 类文档字符串中是否列出所有工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）
- [ ] 方法文档字符串中是否列出工作流链路和ID（格式：`工作流N：工作流名称（WORKFLOW-XXX-001）`）
- [ ] 代码注释中是否标识工作流ID（格式：`# ==================== 工作流N：工作流名称（WORKFLOW-XXX-001）====================`）

**5.2 工作流分隔注释验证**
- [ ] 是否使用明显的分隔注释标识每个工作流（`===` 分隔线，长度≥50字符）
- [ ] 分隔注释是否包含工作流编号、名称、ID
- [ ] 步骤注释是否说明数据依赖关系（如"使用工作流1的输出"）

**5.3 工作流规范引用验证**
- [ ] 关键步骤是否引用了工作流规范（如 `根据工作流规范 WORKFLOW-XXX-001 步骤N`）
- [ ] 业务限制是否引用了项目特定的业务限制规范（如 `参考 ams-test-object-analysis skill`）

**5.4 变量命名验证**
- [ ] 工作流输出变量是否使用 `workflow{N}_{数据名称}` 格式
- [ ] 变量命名是否清晰反映工作流来源（如 `workflow1_manager_uid`、`workflow2_product_id`）

**5.5 工作流验证检查**
- [ ] 每个工作流是否执行了4项验证（执行成功、数据存在、状态转换、数据一致性）

### 避免跑偏的关键检查点（必须检查）⚠️

1. ✅ **工作流ID必须标识**：代码中必须明确标识每个工作流的ID（WORKFLOW-XXX-001）
   - 检查位置：类文档字符串、方法文档字符串、代码注释
   - 格式要求：`工作流名称（WORKFLOW-XXX-001）` 或 `工作流N：工作流名称（WORKFLOW-XXX-001）`

2. ✅ **工作流顺序必须正确**：必须按照业务工作流规范中定义的顺序执行
   - 参考：`ams_business_workflow.mdc` 中定义的端到端工作流链路
   - 检查：工作流执行顺序是否符合业务逻辑

3. ✅ **工作流步骤必须完整**：不能遗漏关键工作流步骤
   - 检查：是否覆盖了完整的工作流链路，无遗漏
   - 检查：每个工作流的关键步骤是否都已执行

4. ✅ **数据依赖必须正确**：前置工作流的输出必须被正确使用
   - 检查：变量命名是否清晰反映工作流来源（`workflow{N}_{数据名称}`）
   - 检查：步骤注释是否说明数据依赖关系（如"使用工作流1的输出"）
   - 检查：前置工作流的输出是否被正确传递给后续工作流

5. ✅ **状态转换必须验证**：每个工作流的状态转换必须验证
   - 检查：每个工作流是否执行了状态转换验证
   - 检查：状态转换是否符合业务规则

6. ✅ **工作流验证必须完整**：每个工作流必须执行4项验证
   - 检查：执行成功（`code=0`）
   - 检查：输出数据存在（不为None）
   - 检查：状态转换正确（如需要）
   - 检查：数据一致性（跨工作流）

### 常见错误和避免方法

**错误1：缺少工作流ID标识**
- ❌ 错误：代码中只写了工作流名称，没有ID
- ✅ 正确：必须包含工作流ID（格式：`工作流名称（WORKFLOW-XXX-001）`）

**错误2：分隔注释格式不正确**
- ❌ 错误：`# 工作流1：管理人申请`
- ✅ 正确：`# ==================== 工作流1：管理人申请工作流（WORKFLOW-MANAGER-APPLY-001）====================`

**错误3：变量命名不清晰**
- ❌ 错误：`manager_uid = ...`（无法识别是哪个工作流的输出）
- ✅ 正确：`workflow1_manager_uid = ...`（清晰反映工作流来源）

**错误4：缺少工作流验证**
- ❌ 错误：只验证了执行成功，没有验证输出数据存在
- ✅ 正确：必须执行4项验证（执行成功、数据存在、状态转换、数据一致性）

**错误5：跳过动态检查**
- ❌ 错误：只做静态检查，不运行测试
- ✅ 正确：对于 `test_*.py` 文件，必须运行测试 `pytest {test_file} -v --tb=short`

**错误6：动态检查异常时不处理**
- ❌ 错误：运行测试出现异常时，直接跳过或报错
- ✅ 正确：必须尝试多种运行方式，自动修复代码错误，循环检查直到通过或达到最大循环次数

---

---

## 动态检查异常处理补充说明 🆕

### AI Agent 动态检查异常处理流程

当AI Agent执行动态检查时，如遇到异常，**必须按照以下流程自行解决**：

#### 步骤1：尝试多种运行方式

```python
# 伪代码示例：尝试多种运行方式
run_commands = [
    f"pytest {test_file} -v --tb=short",
    f"python3 -m pytest {test_file} -v --tb=short",
    f"python -m pytest {test_file} -v --tb=short",
]

for cmd in run_commands:
    try:
        result = run_command(cmd)
        if result.success:
            break
    except CommandNotFoundError:
        continue
    except Exception as e:
        # 记录异常，继续尝试下一种方式
        log_error(f"运行命令失败: {cmd}, 错误: {e}")
        continue
```

#### 步骤2：分析测试失败原因

当测试运行成功但用例失败时，必须执行三步分析：

1. **怀疑系统**：是被测系统Bug吗？
2. **怀疑业务限制**：是业务限制吗？（参考项目特定的业务限制规范，如AMS项目的 `ams-test-object-analysis` skill）
3. **检查数据**：是测试数据问题吗？
4. **评估预期值**：是预期值错误吗？（只有在明确确认接口行为符合设计时，才修正）

#### 步骤3：自动修复代码错误

当测试出现代码错误（如 `AttributeError`、`TypeError`、`KeyError`）时：

1. **分析错误**：理解错误原因
2. **修复代码**：修复代码逻辑
3. **重新运行**：修复后重新运行测试
4. **循环检查**：直到测试通过或达到最大循环次数

**示例**：
```python
# 错误代码
workflow1_manager_uid = workflow1_response.get('data', {}).get('manager_uid')

# 如果 data 为 None，会出现 AttributeError
# 修复后代码
workflow1_data = workflow1_response.get('data')
if workflow1_data and isinstance(workflow1_data, dict):
    workflow1_manager_uid = workflow1_data.get('manager_uid') or workflow1_user_id
else:
    workflow1_manager_uid = workflow1_user_id
```

#### 步骤4：记录处理过程

在Checker报告中必须记录：
- 异常类型和错误信息
- 尝试的运行方式
- 修复措施
- 修复后的测试结果
- 循环次数和最终状态

---

**规范版本**: 1.3.0
**最后更新**: 2026-01-22
**维护者**: AMS测试团队
