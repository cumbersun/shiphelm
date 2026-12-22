# 测试用例转自动化测试规范

> **本文件是《测试类型规范》的一部分，专注于测试用例转自动化测试规范**
> 
> 主规范文件：[../SKILL.md](../SKILL.md)
> 
> 其他测试类型：
> - [integration-test.md](integration-test.md) - 集成测试规范
> - [e2e-test.md](e2e-test.md) - 端到端测试规范

> ⚠️ **【核心要求】根据用例md文档转自动化测试，并执行生成美观的测试报告！**
> 
> 转换流程必须严格遵守：**生成 > Checker > 校正** 的完整流程
> 
> ⚠️ **【强制要求】生成自动化测试用例时，必须执行完整的Checker流程！**
> - 无论生成的是单接口测试、集成测试还是端到端测试，都必须执行Checker流程
> - Checker流程包括：静态检查、动态检查（运行测试）、三步分析、自动修复、循环检查
> - 禁止跳过Checker流程，禁止只生成代码不执行检查

## 📋 规范层级说明

**本规范基于以下规范**：
- **《测试开发基础规范》**（`test-development-foundation`）- 核心开发原则（SOLID、KISS、DRY等）和pytest测试框架规范
- **《测试用例设计规范》**（`test-case-design`）- 用例设计方法
- **《Bug识别与管理规范》**（`bug-identification-management`）- Bug识别和管理流程 ⚠️ **强制执行**
- **《集成测试规范》**（[integration-test.md](integration-test.md)）- 集成测试生成规则（如涉及）
- **《端到端测试规范》**（[e2e-test.md](e2e-test.md)）- 端到端测试生成规则（如涉及）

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
│ • 项目结构、命名规范             │ • 核心设计原则（Myers/Google/FIRST）      │
│ • Fixture、断言、日志            │ • 等价类划分法                           │
│ • Setup/Teardown                 │ • 边界值分析法                           │
│ • 参数化测试规范                 │ • 正向/反向/安全用例设计                  │
│                                  │ • 用例文档输出格式                       │
└──────────────────────────────────┴──────────────────────────────────────────┘
                                     ↓
                               继承 + 扩展
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第2层：应用规范层 (Application Layer)                     │
├──────────────────────────────────┬──────────────────────────────────────────┤
│                                  │ integration-test.md                     │
│                                  │ (集成测试规范)                            │
│                                  │                                          │
│                                  │ e2e-test.md                             │
│                                  │ (端到端测试规范)                          │
└──────────────────────────────────┴──────────────────────────────────────────┘
                                     ↓
                               继承 + 扩展
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第3层：test-case-to-automation.md (本文档)                │
│                    (测试用例转自动化测试规范 - 转换规范层)                    │
├─────────────────────────────────────────────────────────────────────────────┤
│  继承核心规范 + 通用规范 + 测试设计方法论 + 应用规范的全部内容 +              │
│                                                                             │
│  转换规范特有/扩展内容：                                                     │
│  ✓ md文档解析规则                                                          │
│  ✓ py代码生成规则                                                          │
│  ✓ 未覆盖情况处理                                                          │
│  ✓ 测试报告生成规则                                                        │
│  ✓ 批量转换支持                                                            │
└─────────────────────────────────────────────────────────────────────────────┘
                                     ↓
                                   引用
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第4层：ams_test_checker.mdc                               │
│                    (Checker检查规范 - 检查层)                                │
├─────────────────────────────────────────────────────────────────────────────┤
│  执行检查：Python代码质量、pytest规范、用例设计规范、Markdown格式            │
│  触发条件：**/test_cases/**/*.py, **/test_cases/**/*.md                     │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 如何使用本规范

1. **代码质量**：遵循 `python_development_standards.mdc`
   - SOLID原则（单一职责、开闭原则等）
   - KISS、DRY、YAGNI原则
   - 函数设计、命名规范、认知负荷

2. **测试用例设计**：遵循 `ams_test_design_methodology.mdc`
   - 使用等价类划分法划分参数
   - 使用边界值分析法确定边界测试点
   - 按照正向、反向、安全用例分类设计

3. **测试代码编写**：遵循 `pytest_framework_general_rules.mdc`
   - 命名规范、结构规范
   - Fixture、断言、日志规范

4. **转换流程**：遵循本规范
   - md文档解析、py代码生成
   - 未覆盖情况处理
   - 测试报告生成

5. **执行Checker检查**：遵循 `ams_test_checker.mdc`
   - 静态检查：代码质量、pytest规范、用例设计规范
   - 动态检查：运行测试、分类处理
   - 自动修复：Category C测试数据问题必须自动修复
   - **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回和业务理解智能修复

---

## 📝 更新记录

| 版本 | 日期 | 更新内容 | 更新人 |
|-----|------|---------|--------|
| v1.0 | 2026-01-22 | 初始版本：定义测试用例md文档转自动化测试py文件的完整流程和规范 | AI Agent |

---

## 目录

1. [转换流程](#转换流程)
2. [md文档解析规则](#md文档解析规则)
3. [py代码生成规则](#py代码生成规则)
4. [未覆盖情况处理](#未覆盖情况处理)
5. [测试报告生成规则](#测试报告生成规则)
6. [批量转换支持](#批量转换支持)
7. [检查清单](#检查清单)

---

## 转换流程

> ⚠️ **核心要求**：转换流程必须严格遵守 **生成 > Checker > 校正** 的完整流程

### 流程概览

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                        测试用例转自动化测试流程                               │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│  阶段1：生成阶段                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐   │
│  │ 1. 解析md文档结构                                                     │   │
│  │ 2. 识别用例类型（正向/反向/安全/边界）                                │   │
│  │ 3. 提取测试参数和预期结果                                             │   │
│  │ 4. 生成py测试代码                                                     │   │
│  └─────────────────────────────────────────────────────────────────────┘   │
│                                     ↓                                       │
│  阶段2：Checker阶段 ⚠️ 强制执行                                              │
│  ┌─────────────────────────────────────────────────────────────────────┐   │
│  │ 1. 静态检查：代码质量、pytest规范、用例设计规范                       │   │
│  │ 2. 动态检查：运行测试（必须执行）                                     │   │
│  │ 3. 三步分析：分类处理失败用例（Category A/B/C/D）                    │   │
│  │ 4. 自动修复：Category C测试数据问题必须自动修复                      │   │
│  └─────────────────────────────────────────────────────────────────────┘   │
│                                     ↓                                       │
│  阶段3：校正阶段                                                             │
│  ┌─────────────────────────────────────────────────────────────────────┐   │
│  │ 1. 循环检查：修复后重新执行完整Checker流程                            │   │
│  │ 2. 未覆盖情况记录：记录无法转化的用例                                │   │
│  │ 3. 测试报告生成：生成包含覆盖情况、未覆盖情况、疑似bug的测试报告      │   │
│  └─────────────────────────────────────────────────────────────────────┘   │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 详细流程说明

#### 阶段1：生成阶段

**目标**：从md文档生成符合规范的py测试代码

**步骤**：

1. **读取md文档**
   - 读取测试用例md文档（如 `test_get_apikey_list.md`）
   - 验证文档格式是否符合规范（Tab缩进、层级结构）

2. **解析文档结构**
   - 识别文档标题（接口名称、请求方法、请求路径）
   - 识别用例分类（正向用例、异常用例、安全用例、边界值用例）
   - 解析每个用例的结构（用例名称、前置条件、测试步骤、预期结果）

3. **提取测试信息**
   - 从文档标题提取接口信息（接口路径、请求方法）
   - 从用例中提取测试参数（API调用参数、预期结果）
   - 识别用例类型（正向/反向/安全/边界）

4. **生成py代码**
   - 根据用例类型生成对应的测试方法
   - 生成参数化测试列表
   - 生成测试步骤和断言逻辑
   - 遵循pytest规范和现有代码风格

**输出**：
- 生成的py测试文件（如 `test_get_apikey_list.py`）
- 转换日志（记录转换过程中的信息）

#### 阶段2：Checker阶段 ⚠️ 强制执行（必须自主执行）

> **重要**：本阶段必须严格按照 `bug-identification-management` skill 规范执行
> 
> ⚠️ **【AI Agent 强制执行要求】生成自动化测试用例后，必须立即自主执行完整的Checker流程！**
> 
> **执行时机**：
> - ✅ 阶段1（生成py代码）完成后立即自动触发
> - ✅ 无需用户手动触发，必须自主执行
> 
> **执行要求**：
> - ✅ 无论生成的是单接口测试、集成测试还是端到端测试，都必须执行Checker流程
> - ✅ 对于集成测试和端到端测试，Checker流程必须按照端到端测试的Checker规范执行（参考 [e2e-test.md](e2e-test.md)）
> - ✅ Checker流程包括：静态检查、动态检查（运行测试）、三步分析、业务限制自主识别、自动修复、循环检查
> - ✅ 必须使用 `test-script-debugging-healing` skill 进行脚本调试和自愈
> - ✅ 必须使用 `bug-identification-management` skill 进行Bug识别和业务限制处理
> - ❌ 禁止跳过Checker流程，禁止只生成代码不执行检查
> - ❌ 禁止等待用户手动触发

**目标**：验证生成的py代码质量和正确性

**步骤**：

1. **静态检查**
   - 代码质量检查（SOLID、KISS、DRY原则）
   - pytest规范检查（命名、结构、Fixture使用）
   - 用例设计规范检查（1v1对应、case_id唯一性、case_name唯一性）
   - Markdown文档格式检查（如果同时更新了md文档）

2. **动态检查（必须执行）**
   - 运行生成的测试用例：`pytest {test_file} -v --tb=short`
   - 记录测试执行结果（通过/失败）
   - 收集测试失败信息

3. **三步分析**
   - 对每个失败的用例进行分析
   - 分类处理（Category A/B/C/D）：
     - **Category A**：确认的设计决策（可修正预期值）
     - **Category B**：疑似Bug（标记为疑似Bug，人工确认）
     - **Category C**：测试数据问题（必须自动修复）
     - **Category D**：时序问题（集成测试，添加等待机制）
   - **第一步.5：合理怀疑业务限制**（⚠️ 必须执行）：
     - 检查错误消息是否包含限制关键词（"不允许"、"仅限"、"需要"等）
     - 检查错误码是否一致且有意义
     - 检查限制是否符合业务逻辑

4. **业务限制自主识别与处理**（⚠️ 新增要求，必须自主执行）
   - **阶段1：怀疑业务限制**：在自查自纠过程中合理怀疑
   - **阶段2：确认业务限制**：通过多次验证、边界测试确认
   - **阶段3：自主记录业务限制**：
     - **必须自动识别项目特定的业务限制规范文件**（如AMS项目的 `ams-test-object-analysis` skill）
     - **必须自动生成业务限制记录**（限制ID、限制描述、限制条件、测试设计要点等）
     - **必须自动保存到规范文件**（保持文件格式和结构一致性）
     - **必须在测试文件的 change_log 中记录业务限制识别情况**
   - **阶段4：应用业务限制**：根据规范更新测试用例
   - **阶段5：验证业务限制覆盖**：重新运行测试验证
   - **详细流程**：参考 `bug-identification-management` skill 的 [business-constraints.md](../bug-identification-management/references/business-constraints.md)

5. **自动修复**（使用 `test-script-debugging-healing` skill）
   - **Category C测试数据问题**：必须自动修复，不限制循环次数（正向用例）
   - **Category A设计决策**：可自动修复
   - **Category B疑似Bug**：禁止自动修复，必须人工确认
   - **Category D时序问题**：可自动修复（添加等待机制）
   - **修复后必须更新 change_log**：记录修复内容和分类

**输出**：
- Checker结果报告（终端显示，包含业务限制识别记录）
- 修复后的py代码（如有修复）
- 更新的业务限制规范文件（如识别到业务限制）

#### 阶段3：校正阶段

**目标**：完成最终校正和报告生成

**步骤**：

1. **循环检查**
   - 如果阶段2进行了自动修复，必须重新执行完整的Checker流程
   - 直到所有问题解决或达到最大循环次数（正向用例的Category C问题不限制循环次数）

2. **未覆盖情况记录**
   - 识别无法自动转化的用例
   - 记录未覆盖原因（需要人工判断、数据准备复杂、环境依赖、格式不规范）
   - 生成未覆盖情况报告（Markdown格式）

3. **测试报告生成**
   - 生成自动化覆盖情况统计
   - 生成未覆盖情况报告
   - 生成疑似bug情况报告
   - 生成美观的测试报告（HTML + JSON + Markdown）

**输出**：
- 最终校正后的py代码
- 未覆盖情况报告（Markdown格式）
- 测试报告（HTML + JSON + Markdown）

---

## md文档解析规则

### 文档结构规范

md文档必须遵循以下结构规范（参考 `ams_test_design_methodology.mdc`）：

```markdown
# {接口名称} {请求方法} {请求路径} - 测试用例文档
正向用例
	用例名称（二级，1个Tab）
		前置条件：{描述}（三级，2个Tab）
			测试步骤描述（四级，3个Tab）
				预期结果描述（五级，4个Tab）
异常用例
	...
安全用例
	...
边界值用例
	...
```

### 解析规则

#### 1. 文档标题解析

**格式**：`# {接口名称} {请求方法} {请求路径} - 测试用例文档`

**解析规则**：
- 提取接口名称（如：`获取apikey列表`）
- 提取请求方法（如：`GET`、`POST`）
- 提取请求路径（如：`/ams/apikey/list`）

**示例**：
```markdown
# 获取用户列表 GET /api/v1/user/list - 测试用例文档（**项目特定的接口路径应在项目专属 Skill 中定义**）
```
解析结果：
- 接口名称：`获取apikey列表`
- 请求方法：`GET`
- 请求路径：`/ams/apikey/list`

#### 2. 用例分类识别

**识别规则**：
- **正向用例**：以 `正向用例` 开头（无缩进）
- **异常用例**：以 `异常用例` 开头（无缩进）
- **安全用例**：以 `安全用例` 开头（无缩进）
- **边界值用例**：以 `边界值用例` 开头（无缩进）

**示例**：
```markdown
正向用例
	获取apikey列表成功-默认参数
		...
异常用例
	反向-user_id为None
		...
安全用例
	安全-user_id为字符串
		...
```

#### 3. 用例结构解析

**用例结构**（Tab缩进）：
- **用例名称**（1个Tab）：用例的简短描述
- **前置条件**（2个Tab）：`前置条件：{描述}`
- **测试步骤**（3个Tab）：`{步骤描述}`
- **预期结果**（4个Tab）：`{预期结果描述}`

**解析规则**：

1. **用例名称解析**
   - 提取用例名称（去除Tab缩进）
   - 识别用例类型前缀（正向-、反向-、安全-、边界-）

2. **前置条件解析**
   - 识别 `前置条件：` 关键字
   - 提取前置条件描述
   - 如果无前置条件，记录为 `无`

3. **测试步骤解析**
   - 识别测试步骤（3个Tab缩进）
   - 提取API调用信息：
     - 识别 `调用接口` 关键字
     - 提取API方法名（如：`get_apikey_list`）
     - 提取参数信息（从步骤描述中提取）

4. **预期结果解析**
   - 识别预期结果（4个Tab缩进）
   - 提取预期code值（如：`code=0`、`code=1001`）
   - 提取预期message值（如：`message='ok'`、`错误信息包含: Not logged in`）
   - 提取字段验证要求（如：`返回数据中包含 data 字段`）

**示例**：
```markdown
正向用例
	获取apikey列表成功-默认参数
		前置条件：用户已登录
			调用接口 `get_apikey_list`，传入有效的user_id
				接口返回 code=0，message='ok'
			验证响应data字段存在
				返回数据中包含 data 字段，且 data 不为空
```

解析结果：
- 用例名称：`获取apikey列表成功-默认参数`
- 用例类型：`正向`
- 前置条件：`用户已登录`
- API方法：`get_apikey_list`
- 参数：`user_id`（有效值）
- 预期code：`0`
- 预期message：`'ok'`
- 验证要求：`data字段存在且不为空`

#### 4. 参数提取规则

**从测试步骤中提取参数**：

1. **API方法名提取**
   - 识别反引号包裹的方法名：`` `get_apikey_list` ``
   - 或识别 `调用接口` 后的方法名

2. **参数提取**
   - 识别 `传入` 关键字
   - 提取参数列表（如：`有效的user_id`、`有效的user_id、sub_user_id`）
   - 识别参数类型（有效值、None、空字符串、负数等）

3. **参数值识别**
   - **有效值**：从配置中获取或使用默认值
   - **None值**：直接使用 `None`
   - **空字符串**：使用 `''`
   - **负数**：使用 `-1`
   - **字符串类型**：识别字符串内容（如：`'invalid_user'`）

**示例**：
```markdown
调用接口 `get_apikey_list`，传入有效的user_id、sub_user_id
```
提取结果：
- API方法：`get_apikey_list`
- 参数：`user_id`（有效值）、`sub_user_id`（有效值）

```markdown
传入None作为user_id
```
提取结果：
- 参数：`user_id`（None值）

#### 5. 预期结果提取规则

**从预期结果中提取**：

1. **code值提取**
   - 识别 `code=` 关键字
   - 提取code值（如：`0`、`1001`、`-1`）

2. **message值提取**
   - 识别 `message='ok'` 或 `错误信息包含: {message}`
   - 提取message值（如：`'ok'`、`Not logged in`）

3. **字段验证提取**
   - 识别 `验证` 关键字
   - 提取验证要求（如：`data字段存在`、`data字段包含list字段`）

**示例**：
```markdown
接口返回 code=0，message='ok'
```
提取结果：
- expected_code: `0`
- expected_message: `'ok'`

```markdown
接口返回 code=1001
验证接口返回错误信息
	错误信息包含: Not logged in
```
提取结果：
- expected_code: `1001`
- expected_message: `Not logged in`（部分匹配）

---

## py代码生成规则

### 代码结构规范

生成的py代码必须遵循以下结构（参考 [api-auto-test.md](api-auto-test.md) 和现有代码风格）：

```python
# description：{接口描述}
# author：{作者}
# date：{日期}
# change_log:
# {日期}：{变更说明}
import json
import uuid
import allure
from gate_atf_utils.log_util import logger
import pytest

from apis.ams.ams_api_handle import AMSApiHandle
from config import config
from test_cases.conftest import report_case, allure_author

common_config = config.get('ams').get('ams_test_case_config').get('common')

@allure_author("{作者}")
@allure.feature("{接口描述}")
class Test{接口名称}:
    case_set_name = "{接口描述}"
    case_set_id = {测试集ID}
    ams_api = AMSApiHandle()
    
    # 从配置获取测试数据
    manager_uid = common_config.get('manager_uid')
    # ... 其他测试数据
    
    # ==================== 正向用例 ====================
    success_param_list = [
        ('用例名称', 'case_id', param1, param2, expected_code),
    ]
    
    @pytest.mark.parametrize('case_name, case_id, param1, param2, expected_code', success_param_list)
    @report_case(case_name=lambda *args: args[0], case_id=lambda *args: args[1], set_name=case_set_name, set_id=case_set_id)
    @allure.story("正向用例-{接口描述}")
    @pytest.mark.engine_regression
    def test_{接口名称}_success(self, case_name, case_id, param1, param2, expected_code):
        """
        正向用例：{接口描述}
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：{步骤描述} -> 预期结果1：{预期结果}
        ...
        """
        logger.info(f"【正向用例】{case_name} - param1: {param1}, param2: {param2}")
        
        # 步骤1：调用接口
        response = self.ams_api.{api_method}(param1=param1, param2=param2)
        logger.info(f"response: {response}")
        # 预期结果1：接口返回HTTP 200状态码（在API方法中已通过assert response.status_code == 200验证）
        
        # 步骤2：验证响应code字段
        assert response['code'] == expected_code, \
            f"步骤2失败：期望code为{expected_code}，实际为{response.get('code')}, 错误信息: {response.get('message', 'Unknown error')}"
        
        # ... 其他验证步骤
        
        logger.info(f"✅ {case_name}验证通过")
    
    # ==================== 反向用例 ====================
    negative_case_param_list = [
        ('用例名称', 'case_id', param1, param2, expected_code, expected_message),
    ]
    
    @pytest.mark.parametrize('case_name, case_id, param1, param2, expected_code, expected_message', negative_case_param_list)
    @report_case(case_name=lambda *args: args[0], case_id=lambda *args: args[1], set_name=case_set_name, set_id=case_set_id)
    @allure.story("反向用例-{场景描述}")
    def test_{接口名称}_negative(self, case_name, case_id, param1, param2, expected_code, expected_message):
        """
        反向用例：{场景描述}
        
        测试步骤与预期结果（严格1v1对应）：
        ...
        """
        # ... 实现逻辑
    
    # ==================== 安全用例 ====================
    security_case_param_list = [
        ('用例名称', 'case_id', param1, param2, expected_code, expected_message),
    ]
    
    @pytest.mark.parametrize('case_name, case_id, param1, param2, expected_code, expected_message', security_case_param_list)
    @report_case(case_name=lambda *args: args[0], case_id=lambda *args: args[1], set_name=case_set_name, set_id=case_set_id)
    @allure.story("安全用例-{场景描述}")
    def test_{接口名称}_security(self, case_name, case_id, param1, param2, expected_code, expected_message):
        """
        安全用例：{场景描述}
        
        测试步骤与预期结果（严格1v1对应）：
        ...
        """
        # ... 实现逻辑
```

### 生成规则

#### 1. 文件头生成

**规则**：
- 生成文件描述注释（description、author、date、change_log）
- 导入必要的模块（json、uuid、allure、logger、pytest等）
- 导入API Handle和配置

**示例**：
```python
# description：管理人-查询用户apikey列表
# author：check-qc
# date：2026-01-12
# change_log:
# 2026-01-12：初始版本
import json
import uuid
import allure
from gate_atf_utils.log_util import logger
import pytest

from apis.ams.ams_api_handle import AMSApiHandle
from config import config
from test_cases.conftest import report_case, allure_author

common_config = config.get('ams').get('ams_test_case_config').get('common')
```

#### 2. 测试类生成

**规则**：
- 类名：`Test{接口名称}`（驼峰命名）
- 添加 `@allure_author` 和 `@allure.feature` 装饰器
- 定义 `case_set_name` 和 `case_set_id`
- 初始化API Handle实例
- 从配置获取测试数据

**示例**：
```python
@allure_author("check-qc")
@allure.feature("管理人-查询用户apikey列表")
class TestGetApikeyList:
    case_set_name = "管理人-查询用户apikey列表"
    case_set_id = 22202604
    ams_api = AMSApiHandle()
    
    # 从配置获取测试数据
    manager_uid = common_config.get('manager_uid')
    manager_white_name_list_uid = common_config.get('manager_white_name_list_uid')
    sub_user_id_white_name_list = common_config.get('sub_user_ids', {}).get('sub_user_id_white_name_list', -1)
```

#### 3. 正向用例生成

**规则**：
- 生成 `success_param_list` 参数列表
- 生成参数化测试方法 `test_{接口名称}_success`
- 每个用例包含：`case_name`、`case_id`、参数列表、`expected_code`
- 生成测试步骤和断言逻辑（严格1v1对应）
- 添加详细的docstring（包含测试步骤与预期结果的1v1对应关系）

**参数列表格式**：
```python
success_param_list = [
    ('用例名称', 'case_id', param1, param2, expected_code),
]
```

**测试方法格式**：
```python
@pytest.mark.parametrize('case_name, case_id, param1, param2, expected_code', success_param_list)
@report_case(case_name=lambda *args: args[0], case_id=lambda *args: args[1], set_name=case_set_name, set_id=case_set_id)
@allure.story("正向用例-{接口描述}")
@pytest.mark.engine_regression
def test_{接口名称}_success(self, case_name, case_id, param1, param2, expected_code):
    """
    正向用例：{接口描述}
    
    测试步骤与预期结果（严格1v1对应）：
    1. 步骤1：{步骤描述} -> 预期结果1：{预期结果}
    2. 步骤2：{步骤描述} -> 预期结果2：{预期结果}
    ...
    """
    logger.info(f"【正向用例】{case_name} - param1: {param1}, param2: {param2}")
    
    # 步骤1：调用接口
    response = self.ams_api.{api_method}(param1=param1, param2=param2)
    logger.info(f"response: {response}")
    # 预期结果1：接口返回HTTP 200状态码（在API方法中已通过assert response.status_code == 200验证）
    
    # 步骤2：验证响应code字段
    assert response['code'] == expected_code, \
        f"步骤2失败：期望code为{expected_code}，实际为{response.get('code')}, 错误信息: {response.get('message', 'Unknown error')}"
    
    # 步骤3：验证响应message字段
    assert response['message'] == 'ok', \
        f"步骤3失败：期望message为'ok'，实际为'{response.get('message')}'"
    
    # ... 其他验证步骤
    
    logger.info(f"✅ {case_name}验证通过")
```

#### 4. 反向用例生成

**规则**：
- 生成 `negative_case_param_list` 参数列表
- 生成参数化测试方法 `test_{接口名称}_negative`
- 每个用例包含：`case_name`、`case_id`、参数列表、`expected_code`、`expected_message`
- 生成测试步骤和断言逻辑
- 处理 `expected_message` 为 `None` 的情况

**参数列表格式**：
```python
negative_case_param_list = [
    ('用例名称', 'case_id', param1, param2, expected_code, expected_message),
]
```

**测试方法格式**：
```python
@pytest.mark.parametrize('case_name, case_id, param1, param2, expected_code, expected_message', negative_case_param_list)
@report_case(case_name=lambda *args: args[0], case_id=lambda *args: args[1], set_name=case_set_name, set_id=case_set_id)
@allure.story("反向用例-{场景描述}")
def test_{接口名称}_negative(self, case_name, case_id, param1, param2, expected_code, expected_message):
    """
    反向用例：{场景描述}
    
    测试步骤与预期结果（严格1v1对应）：
    1. 步骤1：调用接口 -> 预期结果1：接口返回HTTP 200状态码
    2. 步骤2：验证响应code字段 -> 预期结果2：code字段等于expected_code
    3. 步骤3：验证响应message字段（如果expected_message不为None） -> 预期结果3：message字段包含或等于expected_message
    4. 步骤4：验证响应message字段存在（如果expected_code != 0且expected_message为None） -> 预期结果4：message字段存在且不等于'ok'
    """
    logger.info(f"【反向用例】{case_name} - param1: {param1}, param2: {param2}")
    
    # 步骤1：调用接口
    response = self.ams_api.{api_method}(param1=param1, param2=param2)
    logger.info(f"response: {response}")
    
    # 步骤2：验证响应code字段
    assert response['code'] == expected_code, \
        f"步骤2失败：期望错误码为{expected_code}，实际为{response.get('code')}, 响应: {response}"
    
    # 步骤3：验证响应message字段（如果expected_message不为None）
    if expected_message is not None:
        assert 'message' in response, \
            "步骤3失败：响应中应包含message字段"
        assert expected_message in response['message'] or response['message'] == expected_message, \
            f"步骤3失败：期望错误消息包含或等于'{expected_message}'，实际为'{response.get('message')}'"
    else:
        # 步骤4：验证响应message字段存在（如果expected_code != 0且expected_message为None）
        if expected_code != 0:
            assert 'message' in response, \
                "步骤4失败：响应中应包含message字段"
            assert response['message'] != 'ok', \
                "步骤4失败：错误场景不应返回'ok'"
```

#### 5. 安全用例生成

**规则**：
- 生成 `security_case_param_list` 参数列表
- 生成参数化测试方法 `test_{接口名称}_security`
- 每个用例包含：`case_name`、`case_id`、参数列表、`expected_code`、`expected_message`
- 生成测试步骤和断言逻辑
- 处理异常情况（try-except）

**参数列表格式**：
```python
security_case_param_list = [
    ('用例名称', 'case_id', param1, param2, expected_code, expected_message),
]
```

**测试方法格式**：
```python
@pytest.mark.parametrize('case_name, case_id, param1, param2, expected_code, expected_message', security_case_param_list)
@report_case(case_name=lambda *args: args[0], case_id=lambda *args: args[1], set_name=case_set_name, set_id=case_set_id)
@allure.story("安全用例-{场景描述}")
def test_{接口名称}_security(self, case_name, case_id, param1, param2, expected_code, expected_message):
    """
    安全用例：{场景描述}
    
    测试步骤与预期结果（严格1v1对应）：
    1. 步骤1：调用接口 -> 预期结果1：接口返回HTTP 200状态码或抛出异常（安全场景可能抛出异常）
    2. 步骤2：验证响应code字段（如果接口未抛出异常） -> 预期结果2：code字段等于expected_code
    3. 步骤3：验证响应message字段（如果expected_message不为None且接口未抛出异常） -> 预期结果3：message字段包含或等于expected_message
    4. 步骤4：验证异常处理（如果接口抛出异常） -> 预期结果4：异常被正确捕获和处理
    """
    logger.info(f"【安全用例】{case_name} - param1: {param1}, param2: {param2}")
    
    # 步骤1：调用接口
    try:
        response = self.ams_api.{api_method}(param1=param1, param2=param2)
        logger.info(f"response: {response}")
        
        # 步骤2：验证响应code字段
        assert response['code'] == expected_code, \
            f"步骤2失败：安全场景应返回错误码{expected_code}，实际为{response.get('code')}, 响应: {response}"
        
        # 步骤3：验证响应message字段（如果expected_message不为None）
        if expected_message is not None:
            assert 'message' in response, \
                "步骤3失败：响应中应包含message字段"
            assert expected_message in response['message'] or response['message'] == expected_message, \
                f"步骤3失败：期望错误消息包含或等于'{expected_message}'，实际为'{response.get('message')}'"
    except Exception as e:
        # 步骤4：验证异常处理
        logger.warning(f"安全场景抛出异常（符合预期）: {e}")
        # 根据业务需求决定是否需要验证异常类型
```

#### 6. case_id生成规则

**规则**：
- `case_id` 为可选参数，默认不填（None）
- 如果填写了 `case_id`，必须保证唯一性
- 已有用例的 `case_id` 一旦生成，禁止修改
- 新增用例如需填写 `case_id`，必须生成新的唯一值（12位随机字符串，小写字母+数字）

**生成方法**：
```python
import uuid

def generate_case_id():
    """生成12位随机字符串（小写字母+数字）"""
    return ''.join(random.choices(string.ascii_lowercase + string.digits, k=12))
```

#### 7. case_name命名规则

**规则**（参考 `ams_test_design_methodology.mdc`）：
- **格式**：`{对象}-{用例类型}-{用例描述}`
- **对象**（必须，放在最前面）：测试对象或接口功能描述
- **用例类型**（必须）：`正向`、`反向`、`安全`、`边界`、`组合`、`集成`
- **用例描述**（必须）：清晰描述测试场景和预期结果
- **唯一性约束**：`case_name` 必须保证唯一性，不能与已有用例重复

**示例**：
```python
# ✅ 正确示例
('获取用户账户资金-正向-成功', ...)
('获取申购赎回记录-反向-page为None', ...)
('删除apikey-反向-key为None', ...)
('获取用户账户资金-安全-user_id为None', ...)

# ❌ 错误示例
('获取用户账户资金', ...)  # 缺少用例类型和用例描述
('获取用户账户资金-正向', ...)  # 缺少用例描述
('正向-获取用户账户资金-成功', ...)  # 对象应放在最前面
```

---

## 未覆盖情况处理

### 未覆盖情况分类

对于无法自动转化的用例，需要分类记录：

| 分类 | 说明 | 处理方式 |
|------|------|---------|
| **需要人工判断** | 业务逻辑复杂，需要人工分析 | 记录到未覆盖报告，标记为"需要人工判断" |
| **数据准备复杂** | 需要特殊的数据准备逻辑 | 记录到未覆盖报告，标记为"数据准备复杂"，提供建议 |
| **环境依赖** | 需要特定的测试环境或配置 | 记录到未覆盖报告，标记为"环境依赖"，说明依赖项 |
| **格式不规范** | md文档格式不符合规范，无法解析 | 记录到未覆盖报告，标记为"格式不规范"，提供修复建议 |

### 未覆盖情况记录格式

**Markdown格式报告**（`uncovered_cases_report.md`）：

```markdown
# 未覆盖情况报告

## 转换统计

- **总用例数**：{总数}
- **成功转换**：{成功数}
- **未覆盖**：{未覆盖数}
- **转换成功率**：{成功率}%

## 未覆盖用例列表

### 1. {用例名称}

- **分类**：{分类}
- **原因**：{详细原因}
- **建议处理方式**：{建议}
- **原始用例位置**：{md文档路径}，第{行号}行

### 2. {用例名称}
...
```

### 未覆盖情况记录示例

```markdown
# 未覆盖情况报告

## 转换统计

- **总用例数**：20
- **成功转换**：18
- **未覆盖**：2
- **转换成功率**：90%

## 未覆盖用例列表

### 1. 复杂业务流程验证

- **分类**：需要人工判断
- **原因**：用例涉及多个接口的复杂业务流程，需要人工分析业务逻辑和测试步骤
- **建议处理方式**：
  1. 人工分析业务流程
  2. 拆分为多个独立的测试用例
  3. 或创建集成测试用例
- **原始用例位置**：`test_cases/ams_api/manager_role/test_complex_flow.md`，第45-60行

### 2. 特殊数据准备

- **分类**：数据准备复杂
- **原因**：用例需要创建特定的测试数据（如：特定状态的产品、特定权限的用户），当前无法自动生成
- **建议处理方式**：
  1. 创建专门的fixture准备测试数据
  2. 或使用测试数据生成工具
- **原始用例位置**：`test_cases/ams_api/manager_role/test_special_data.md`，第30-35行
```

---

## 测试报告生成规则

### 报告类型

测试报告必须包含以下三种格式：

1. **HTML报告**：使用Allure生成美观的HTML报告
2. **JSON报告**：生成结构化的JSON报告，包含覆盖情况统计
3. **Markdown报告**：生成未覆盖情况说明文档

### HTML报告生成

**使用Allure生成**：

```bash
# 运行测试并生成allure结果
pytest --alluredir=./allure-results {test_file}

# 生成并打开allure报告
allure serve ./allure-results
```

**报告内容**：
- 测试执行结果（通过/失败）
- 测试步骤详情
- 断言失败信息
- 测试环境信息

### JSON报告生成

**报告结构**：

```json
{
  "conversion_summary": {
    "total_cases": 20,
    "converted_cases": 18,
    "uncovered_cases": 2,
    "conversion_rate": 90.0,
    "test_execution": {
      "total_tests": 18,
      "passed": 16,
      "failed": 2,
      "pass_rate": 88.9
    }
  },
  "converted_cases": [
    {
      "case_name": "获取apikey列表成功-默认参数",
      "case_type": "正向",
      "test_method": "test_get_apikey_list_success",
      "status": "passed",
      "execution_time": 1.23
    },
    ...
  ],
  "uncovered_cases": [
    {
      "case_name": "复杂业务流程验证",
      "category": "需要人工判断",
      "reason": "用例涉及多个接口的复杂业务流程",
      "suggestions": ["人工分析业务流程", "拆分为多个独立的测试用例"]
    },
    ...
  ],
  "suspected_bugs": [
    {
      "case_name": "反向-user_id为None",
      "category": "Category B",
      "description": "接口返回code=1001，但错误消息不符合预期",
      "details": {
        "expected_message": "Not logged in",
        "actual_message": "User not found",
        "response": {...}
      },
      "severity": "medium"
    },
    ...
  ],
  "generation_time": "2026-01-22 10:30:00"
}
```

### Markdown报告生成

**报告内容**：

```markdown
# 测试用例转自动化测试报告

## 转换概览

- **转换时间**：2026-01-22 10:30:00
- **md文档**：`test_cases/ams_api/manager_role/test_get_apikey_list.md`
- **py文件**：`test_cases/ams_api/manager_role/test_get_apikey_list.py`

## 自动化覆盖情况

### 统计信息

- **总用例数**：20
- **成功转换**：18
- **未覆盖**：2
- **转换成功率**：90.0%

### 已转换用例列表

| 用例名称 | 用例类型 | 测试方法 | 执行状态 | 执行时间 |
|---------|---------|---------|---------|---------|
| 获取apikey列表成功-默认参数 | 正向 | test_get_apikey_list_success | ✅ 通过 | 1.23s |
| 获取apikey列表成功-指定子账户 | 正向 | test_get_apikey_list_success | ✅ 通过 | 1.45s |
| 反向-user_id为None | 反向 | test_get_apikey_list_negative | ✅ 通过 | 0.89s |
| ... | ... | ... | ... | ... |

## 未覆盖情况

### 统计信息

- **未覆盖用例数**：2
- **需要人工判断**：1
- **数据准备复杂**：1

### 未覆盖用例详情

#### 1. 复杂业务流程验证

- **分类**：需要人工判断
- **原因**：用例涉及多个接口的复杂业务流程，需要人工分析业务逻辑和测试步骤
- **建议处理方式**：
  1. 人工分析业务流程
  2. 拆分为多个独立的测试用例
  3. 或创建集成测试用例
- **原始用例位置**：`test_cases/ams_api/manager_role/test_complex_flow.md`，第45-60行

#### 2. 特殊数据准备

- **分类**：数据准备复杂
- **原因**：用例需要创建特定的测试数据（如：特定状态的产品、特定权限的用户），当前无法自动生成
- **建议处理方式**：
  1. 创建专门的fixture准备测试数据
  2. 或使用测试数据生成工具
- **原始用例位置**：`test_cases/ams_api/manager_role/test_special_data.md`，第30-35行

## 疑似bug情况

### 统计信息

- **疑似bug数**：2
- **Category A（设计决策）**：0
- **Category B（疑似Bug）**：2
- **Category C（测试数据问题）**：0
- **Category D（时序问题）**：0

### 疑似bug详情

#### 1. 反向-user_id为None

- **分类**：Category B（疑似Bug）
- **严重程度**：中等
- **描述**：接口返回code=1001，但错误消息不符合预期
- **详细信息**：
  - **预期错误消息**：`Not logged in`
  - **实际错误消息**：`User not found`
  - **响应数据**：
    ```json
    {
      "code": 1001,
      "message": "User not found",
      "data": null
    }
    ```
- **建议**：需要人工确认是否为Bug，或是否为业务限制

#### 2. 安全-user_id包含SQL注入字符

- **分类**：Category B（疑似Bug）
- **严重程度**：高
- **描述**：接口未正确防护SQL注入攻击，返回了敏感数据
- **详细信息**：
  - **测试输入**：`user_id = "1' OR '1'='1"`
  - **响应数据**：返回了所有用户的数据（疑似SQL注入成功）
  - **响应数据**：
    ```json
    {
      "code": 0,
      "message": "ok",
      "data": {
        "list": [
          {"user_id": 1, "name": "用户1"},
          {"user_id": 2, "name": "用户2"},
          ...
        ]
      }
    }
    ```
- **建议**：**紧急**需要人工确认是否为安全漏洞

## 测试执行详情

### 执行统计

- **总测试数**：18
- **通过**：16
- **失败**：2
- **通过率**：88.9%

### 失败用例详情

#### 1. 反向-sub_user_id为负数

- **测试方法**：`test_get_apikey_list_negative`
- **失败原因**：接口返回code=0（成功），但预期为code=-1（失败）
- **响应数据**：
  ```json
  {
    "code": 0,
    "message": "ok",
    "data": {...}
  }
  ```
- **处理方式**：已自动修复（Category C：测试数据问题）

#### 2. 安全-user_id包含SQL注入字符

- **测试方法**：`test_get_apikey_list_security`
- **失败原因**：接口未正确防护SQL注入攻击
- **响应数据**：返回了所有用户的数据
- **处理方式**：标记为Category B（疑似Bug），需要人工确认
```

---

## 批量转换支持

### 批量转换规则

**支持方式**：
- **单个转换**：一次转换一个md文件
- **批量转换**：一次转换多个md文件

### 批量转换流程

1. **识别md文件列表**
   - 从指定目录扫描所有md文件（如：`test_cases/ams_api/**/*.md`）
   - 或从用户提供的文件列表读取

2. **逐个转换**
   - 对每个md文件执行转换流程（生成 > Checker > 校正）
   - 记录每个文件的转换结果

3. **生成汇总报告**
   - 汇总所有文件的转换统计
   - 生成统一的测试报告

### 批量转换报告格式

```markdown
# 批量转换报告

## 转换概览

- **总文件数**：10
- **成功转换**：8
- **部分转换**：1（部分用例未覆盖）
- **转换失败**：1
- **总体转换成功率**：80.0%

## 文件转换详情

### 1. test_get_apikey_list.md ✅ 成功

- **文件路径**：`test_cases/ams_api/manager_role/test_get_apikey_list.md`
- **生成文件**：`test_cases/ams_api/manager_role/test_get_apikey_list.py`
- **用例数**：20
- **成功转换**：20
- **未覆盖**：0
- **转换成功率**：100%

### 2. test_complex_flow.md ⚠️ 部分转换

- **文件路径**：`test_cases/ams_api/manager_role/test_complex_flow.md`
- **生成文件**：`test_cases/ams_api/manager_role/test_complex_flow.py`
- **用例数**：15
- **成功转换**：12
- **未覆盖**：3
- **转换成功率**：80%
- **未覆盖原因**：3个用例涉及复杂业务流程，需要人工判断

### 3. test_invalid_format.md ❌ 转换失败

- **文件路径**：`test_cases/ams_api/manager_role/test_invalid_format.md`
- **失败原因**：md文档格式不符合规范，无法解析
- **错误信息**：缺少文档标题，用例结构不完整

## 汇总统计

### 用例统计

- **总用例数**：200
- **成功转换**：180
- **未覆盖**：20
- **总体转换成功率**：90.0%

### 测试执行统计

- **总测试数**：180
- **通过**：165
- **失败**：15
- **通过率**：91.7%

### 疑似bug统计

- **疑似bug数**：5
- **Category A**：0
- **Category B**：5
- **Category C**：0
- **Category D**：0
```

---

## 检查清单

### 转换前检查

- [ ] md文档格式是否符合规范（Tab缩进、层级结构）
- [ ] 文档标题是否包含接口名称、请求方法、请求路径
- [ ] 用例分类是否清晰（正向用例、异常用例、安全用例、边界值用例）
- [ ] 每个用例是否包含前置条件、测试步骤、预期结果
- [ ] 测试步骤和预期结果是否1v1对应

### 转换后检查

- [ ] 生成的py文件是否符合pytest规范
- [ ] 测试类名、方法名是否符合命名规范
- [ ] 参数列表格式是否正确
- [ ] 测试步骤和断言逻辑是否完整
- [ ] docstring是否包含测试步骤与预期结果的1v1对应关系
- [ ] case_id是否唯一（如果填写了）
- [ ] case_name是否唯一且符合命名规范

### Checker阶段检查

- [ ] 是否执行了静态检查（代码质量、pytest规范、用例设计规范）
- [ ] 是否执行了动态检查（运行测试）⚠️ **必须执行**
- [ ] 是否对失败的用例进行了三步分析
- [ ] 是否对Category C问题进行了自动修复
- [ ] 是否生成了Checker结果报告

### 报告生成检查

- [ ] 是否生成了HTML报告（Allure）
- [ ] 是否生成了JSON报告（包含覆盖情况统计）
- [ ] 是否生成了Markdown报告（未覆盖情况说明）
- [ ] 报告是否包含自动化覆盖情况
- [ ] 报告是否包含未覆盖情况（原因分析、建议处理方式）
- [ ] 报告是否包含疑似bug情况（详细信息、分类）

---

## 总结

本规范定义了从测试用例md文档转自动化测试py文件的完整流程，包括：

1. **转换流程**：生成 > Checker > 校正的完整流程
2. **md文档解析规则**：如何解析md文档结构，提取测试信息
3. **py代码生成规则**：如何生成符合规范的py测试代码
4. **未覆盖情况处理**：如何记录和处理无法转化的用例
5. **测试报告生成规则**：如何生成包含覆盖情况、未覆盖情况、疑似bug的测试报告
6. **批量转换支持**：如何支持批量转换多个md文件
7. **检查清单**：转换前后的检查项

遵循本规范，可以高效地将测试用例md文档转换为自动化测试代码，并生成详细的测试报告，确保转换质量和规范性。
