# test-script-generation 模块文档

[根目录](../../CLAUDE.md) > [skills](../) > **test-script-generation**

---

## 变更记录 (Changelog)

### 2026-02-06
- 初始化 AI 上下文文档
- 补充模块架构与接口说明

---

## 模块职责

测试脚本生成模块提供完整的测试脚本生成规范体系，涵盖从单接口测试到端到端测试的全流程规范，以及 AI 自主测试工作流程。

### 核心能力

1. **测试类型规范定义**
   - API 自动化测试规范（单接口测试）
   - 集成测试规范（单个业务流程）
   - 端到端测试规范（完整业务生命周期）
   - 转自动化测试规范（Markdown → Python）

2. **AI 自主测试工作流程**
   - 从需求分析到测试报告生成的完整流程
   - 测试脚本生成后的自主调试与自愈
   - 业务限制识别与记录机制

3. **规范层级体系**
   - 第 0 层：核心规范层（test-development-foundation）
   - 第 1 层：基础规范层（pytest 框架、测试用例设计）
   - 第 2 层：应用规范层（本模块，4 种测试类型）
   - 第 3 层：检查规范层（bug-identification-management）

### 在测试流程中的位置

**第 5 步**：测试脚本生成（位于测试断言生成之后、脚本调试之前）

```
测试对象分析 → 测试用例设计 → 测试数据生成 → 测试断言生成
→ 【测试脚本生成】 → 脚本调试与自愈 → 测试报告生成
```

---

## 入口与启动

### 技能触发

当用户请求包含以下关键词时触发本技能：

**脚本生成关键词**：
- "生成测试脚本"、"自动化测试脚本"、"创建测试代码"
- "API 测试"、"集成测试"、"端到端测试"、"E2E 测试"
- "测试用例转换"、"Markdown 转 Python"、"自动化转换"

**测试类型识别**：
- "单接口测试" → api-auto-test.md
- "业务流程测试" → integration-test.md
- "完整生命周期测试" → e2e-test.md
- "测试用例文档转换" → test-case-to-automation.md
- "AI 自主测试" → ai-autonomous-testing-workflow.md

### 工作流程

#### 标准脚本生成流程

```
1. 识别测试类型
   ├─ 单接口测试 → API 自动化测试规范
   ├─ 单个业务流程 → 集成测试规范
   ├─ 完整生命周期 → 端到端测试规范
   └─ 文档转换 → 转自动化测试规范

2. 应用规范生成脚本
   ├─ 遵循 test-development-foundation 基础规范
   ├─ 应用对应测试类型的特定规范
   └─ 确保代码结构与命名符合规范

3. 执行 Bug 识别与管理（强制）
   ├─ 静态检查（格式、命名、结构）
   ├─ 动态检查（运行测试）
   ├─ 三步分析法（怀疑被测系统 → 测试数据 → 预期值）
   ├─ 自动修复（Category C/A/D）
   └─ 生成报告

4. 自主调试与自愈（如有问题）
   ├─ 使用 test-script-debugging-healing 规范
   ├─ 循环检查直到通过或达到上限
   └─ 记录修复内容

5. 业务限制识别与记录（如发现）
   ├─ 阶段 1-2：怀疑并确认业务限制
   ├─ 阶段 3：记录到项目特定规范
   ├─ 阶段 4：更新测试用例
   └─ 阶段 5：验证覆盖
```

#### AI 自主测试工作流程

```
1. 需求分析
   ├─ 理解测试对象
   ├─ 识别测试类型
   └─ 明确测试范围

2. 测试设计
   ├─ 应用测试用例设计规范
   ├─ 设计测试数据
   └─ 定义测试断言

3. 脚本生成
   ├─ 选择对应测试类型规范
   ├─ 生成测试脚本
   └─ 应用代码规范

4. 自主调试
   ├─ 执行 Bug 识别与管理
   ├─ 自动修复问题
   └─ 循环检查

5. 报告生成
   ├─ 生成 Checker 报告
   └─ 生成 AI 测试报告
```

---

## 对外接口

### 规范引用接口

| 规范文件 | 测试类型 | 主要内容 |
|---------|---------|---------|
| `references/api-auto-test.md` | API 自动化测试 | 单接口测试规范，基于 OpenAPI 生成 |
| `references/integration-test.md` | 集成测试 | 单业务流程测试，工作流链路规范 |
| `references/e2e-test.md` | 端到端测试 | 完整生命周期测试，多工作流协同 |
| `references/test-case-to-automation.md` | 转自动化测试 | Markdown 文档 → Python 代码转换规则 |
| `references/ai-autonomous-testing-workflow.md` | AI 自主测试 | 完整的 AI Agent 自主测试流程 |

### 测试类型对比

| 维度 | API 自动化 | 集成测试 | 端到端测试 | 转自动化 |
|-----|----------|---------|----------|---------|
| **测试范围** | 单个接口 | 单个业务流程 | 完整业务生命周期 | 文档转代码 |
| **工作流数量** | 无工作流 | 1 个工作流 | 多个工作流 | 支持全部类型 |
| **角色数量** | 通常 1 个 | 1-2 个 | 多个角色 | 根据用例确定 |
| **时间跨度** | 瞬时 | 短期 | 长期（多周期） | 一次性转换 |
| **数据一致性** | 接口返回校验 | 单工作流内一致性 | 跨工作流、跨模块一致性 | 转换后执行 Checker |

### 规范依赖关系

```mermaid
graph TD
    A[test-development-foundation<br/>测试开发基础] --> B[test-script-generation<br/>本模块]
    C[test-case-design<br/>测试用例设计] --> B
    D[test-object-analysis<br/>测试对象分析] --> B

    B --> E[bug-identification-management<br/>Bug识别与管理]
    B --> F[test-script-debugging-healing<br/>脚本调试与自愈]
    B --> G[test-report-generation<br/>测试报告生成]
```

---

## 关键依赖

### 前置依赖（必须先应用）

1. **test-development-foundation**（测试开发基础）
   - Python 开发规范（SOLID、KISS、DRY）
   - pytest 框架规范（命名、装饰器、断言）
   - 代码质量标准

2. **test-case-design**（测试用例设计）
   - 等价类、边界值、正反向用例设计
   - 用例命名规范（case_id、case_name）
   - 测试覆盖率分析

3. **test-object-analysis**（测试对象分析）
   - 业务工作流分析（六步法）
   - 业务限制识别
   - 接口术语对齐

### 后置依赖（强制执行）

1. **bug-identification-management**（Bug 识别与管理）⚠️ **强制执行**
   - 静态检查（格式、命名、结构）
   - 动态检查（运行测试）
   - 三步分析法与自动修复
   - 业务限制识别与记录

2. **test-script-debugging-healing**（脚本调试与自愈）
   - 动态检查规范
   - 自动修复机制
   - 循环检查直到通过

3. **test-report-generation**（测试报告生成）
   - Checker 报告格式
   - AI 测试报告格式
   - 报告输出规范

### 外部依赖

- **Python 3.8+**
- **pytest**（测试框架）
- **allure-pytest**（测试报告，可选）
- **项目特定 API Handle**（如 `{Service}ApiHandle`）

---

## 数据模型

### 测试类型枚举

```python
class TestType:
    """测试类型枚举"""
    API_AUTO = "api-auto-test"          # API 自动化测试
    INTEGRATION = "integration-test"    # 集成测试
    E2E = "e2e-test"                   # 端到端测试
    AUTOMATION = "test-case-to-automation"  # 转自动化测试
```

### 测试脚本结构

```python
# 文件头（必需）
# description: {模块功能描述}
# author: {作者名}
# date: {创建日期 YYYY-MM-DD}

# 导入（必需）
import pytest
from gate_atf_utils.log_util import logger
from apis.{service}.{service}_api_handle import {Service}ApiHandle

# 测试类（必需）
@allure.feature("{功能模块名称}")
class Test{ClassName}:
    """测试类说明"""
    case_set_name = "{测试集名称}"
    case_set_id = {测试集ID}
    api_handle = {Service}ApiHandle()

    # 参数化列表
    success_param_list = [
        ('{case_name}', None, {参数}, {expected_code}),
    ]

    # 测试方法
    @pytest.mark.parametrize('case_name, case_id, ...params, expected_code', success_param_list)
    @allure.story("{用例描述}")
    @pytest.mark.P0
    def test_{function_name}_success(self, case_name, case_id=None, ...params, expected_code):
        """
        测试步骤与预期结果（严格 1v1 对应）：
        1. 步骤1：{描述} -> 预期结果1：{描述}
        2. 步骤2：{描述} -> 预期结果2：{描述}
        """
        logger.info(f"【正向用例】{case_name}")

        # 步骤1
        response = self.api_handle.{method}({参数})
        # 预期结果1

        # 步骤2：验证响应
        # 预期结果2
        assert response['code'] == expected_code, \
            f"步骤2失败：期望code为{expected_code}，实际为{response.get('code')}"
```

### 工作流标识（集成/E2E 测试）

```python
# ==================== 工作流1：{工作流名称} ====================
# 工作流ID: workflow1_{unique_id}
# 工作流描述: {描述}

# [步骤1] {步骤描述}
workflow1_param1 = {value}

# [步骤2] 调用接口
workflow1_response = self.api_handle.{method}(workflow1_param1)
workflow1_result_id = workflow1_response['data']['id']
```

---

## 测试与质量

### 自检清单

生成脚本后必须通过以下检查：

#### 静态检查（必须）
- [ ] 文件头完整（description、author、date）
- [ ] 导入语句正确且无冗余
- [ ] 类命名符合规范（`Test{ClassName}`）
- [ ] 测试方法命名符合规范（`test_{function}_{scenario}`）
- [ ] 装饰器完整（`@pytest.mark`、`@allure.story`）
- [ ] 参数化格式正确
- [ ] case_name 格式符合规范（`{对象}-{类型}-{描述}`）
- [ ] docstring 包含测试步骤与预期结果（1v1 对应）
- [ ] 断言包含失败信息和步骤编号
- [ ] 日志完整（用例开始、关键步骤、结果验证）

#### 动态检查（必须，Python 文件）⚠️ **强制执行**
- [ ] 运行 pytest 测试（`pytest {test_file} -v --tb=short`）
- [ ] 捕获测试结果（通过/失败/跳过）
- [ ] 解析失败原因
- [ ] 三步分析法（怀疑被测系统 → 测试数据 → 预期值）
- [ ] 问题分类（Category A/B/C/D）
- [ ] 自动修复（Category C/A/D）
- [ ] 循环检查直到通过或达到上限

#### 业务限制检查（如发现）
- [ ] 阶段 1：怀疑业务限制
- [ ] 阶段 2：确认业务限制
- [ ] 阶段 3：记录到项目特定规范 ⚠️ **必须**
- [ ] 阶段 4：更新测试用例 ⚠️ **必须**
- [ ] 阶段 5：验证覆盖 ⚠️ **必须**

### 质量保障

- **代码覆盖率**：生成的测试脚本应覆盖正向、反向、边界、安全等用例类型
- **规范合规性**：100% 遵循 test-development-foundation 基础规范
- **自动化测试**：生成后必须运行测试验证可执行性
- **持续改进**：将调试经验沉淀到 test-debugging-exception-knowledge

---

## 常见问题 (FAQ)

### Q1: 如何选择合适的测试类型？

**A**: 根据测试范围选择：
- **单个接口**：使用 api-auto-test.md（API 自动化测试）
- **单个业务流程**（1 个工作流）：使用 integration-test.md（集成测试）
- **完整业务生命周期**（多个工作流）：使用 e2e-test.md（端到端测试）
- **已有测试用例文档**：使用 test-case-to-automation.md（转自动化测试）

### Q2: 生成脚本后必须执行哪些检查？

**A**: 必须执行完整的 Bug 识别与管理流程（参考 bug-identification-management skill）：
1. 静态检查（格式、命名、结构）
2. 动态检查（运行测试）⚠️ **Python 文件强制执行**
3. 三步分析法
4. 自动修复（Category C/A/D）
5. 业务限制处理（如发现）
6. 生成报告

### Q3: 什么是业务限制？如何处理？

**A**: 业务限制是指系统设计层面的业务规则约束（如：最小申购金额、充值金额限制）。

**识别标志**：
- 接口返回特定错误码（如 `code=10011`）
- 错误消息包含业务规则描述（如 "Subscription amount below minimum required"）
- 非系统异常或数据问题

**处理流程**（5 个阶段，全部必须执行）：
1. 怀疑业务限制
2. 确认业务限制
3. 记录到项目特定规范 ⚠️ **必须**
4. 更新测试用例 ⚠️ **必须**
5. 验证覆盖 ⚠️ **必须**

详细参考：bug-identification-management skill 的 `references/business-constraints.md`

### Q4: Category A/B/C/D 问题分别如何处理？

**A**:
- **Category A**（确认的设计决策）：可自动修正预期值
- **Category B**（疑似 Bug）：标记为疑似 Bug，**禁止自动修复**，必须人工确认
- **Category C**（测试数据问题）：可自动修复测试数据，正向用例可循环修复
- **Category D**（时序问题）：可自动添加等待机制

### Q5: 转自动化场景有什么特殊要求？

**A**: 转自动化场景必须执行预防性检查（参考 bug-identification-management skill 的 `references/static-checks.md`）：

**生成前预防性检查**（10 项）：
- 文件头模板准备
- 导入语句检查清单
- 装饰器配置清单
- 命名规范验证
- 等

**生成后快速自检**（14 项）：
- 文件头完整性
- 导入完整性
- 装饰器完整性
- 断言格式规范性
- 等

### Q6: 集成测试和端到端测试的主要区别？

**A**:

| 维度 | 集成测试 | 端到端测试 |
|-----|---------|----------|
| 工作流数量 | 1 个 | 多个（完整链路） |
| 测试范围 | 单个业务流程 | 完整业务生命周期 |
| 数据一致性 | 单工作流内 | 跨工作流、跨模块 |
| 时间跨度 | 短期 | 长期（多个周期） |
| 角色数量 | 1-2 个 | 多个 |

### Q7: 如何确保生成的脚本符合规范？

**A**: 使用以下工具和方法：
1. **静态检查脚本**：bug-identification-management skill 的 `scripts/check_static.py`
2. **动态检查脚本**：bug-identification-management skill 的 `scripts/run_tests.py`
3. **命名验证工具**：test-development-foundation skill 的 `scripts/validate_naming.py`
4. **格式检查工具**：test-development-foundation skill 的 `scripts/check_format.py`

---

## 相关文件清单

### 核心文件
- `SKILL.md` - 技能定义与快速导航
- `CLAUDE.md` - AI 上下文文档（本文件）

### 规范文件（references/）
- `api-auto-test.md` - API 自动化测试规范（单接口）
- `integration-test.md` - 集成测试规范（单业务流程）
- `e2e-test.md` - 端到端测试规范（完整生命周期）
- `test-case-to-automation.md` - 转自动化测试规范
- `ai-autonomous-testing-workflow.md` - AI 自主测试工作流程

### 依赖 Skills
- `test-development-foundation` - 测试开发基础规范
- `test-case-design` - 测试用例设计规范
- `test-object-analysis` - 测试对象分析规范
- `bug-identification-management` - Bug 识别与管理规范（强制执行）
- `test-script-debugging-healing` - 脚本调试与自愈规范
- `test-report-generation` - 测试报告生成规范

### 工具脚本
无独立脚本，使用依赖 Skills 的工具脚本。

---

**最后更新**：2026-02-06
**文档版本**：v1.0.0
**维护者**：QC-Skill Project Team
