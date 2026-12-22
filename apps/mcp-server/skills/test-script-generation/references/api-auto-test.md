# API自动化测试规范（通用规范）

> **本文件是《测试类型规范》的一部分，专注于API自动化测试（单接口测试）**
> 
> 主规范文件：[../SKILL.md](../SKILL.md)
> 
> 其他测试类型：
> - [integration-test.md](integration-test.md) - 集成测试规范
> - [e2e-test.md](e2e-test.md) - 端到端测试规范
> - [test-case-to-automation.md](test-case-to-automation.md) - 转自动化测试规范

## 📋 规范层级说明

**本规范基于以下规范**：
- **《测试开发基础规范》**（`test-development-foundation`）- 核心开发原则（SOLID、KISS、DRY等）和pytest测试框架规范
- **《测试用例设计规范》**（`test-case-design`）- 用例设计方法
- **《Bug识别与管理规范》**（`bug-identification-management`）- Bug识别和管理流程
- **《测试对象分析规范》**（`test-object-analysis` skill）- 通用的业务限制分析方法；**接口术语与定义对齐**见该规范的 references/interface-terminology-alignment.md
- 项目特定的业务限制规范应在项目定制部分定义（如AMS项目的 `ams-test-object-analysis` skill）

**接口 path/method/参数对齐**：脚本中的请求 URL path、HTTP method、请求体/查询/请求头字段名、断言中的响应字段名**须与需求文档及接口定义（OpenAPI、Apifox 等）严格一致**，不使用简称或自拟别名。详见《测试对象分析规范》的 references/interface-terminology-alignment.md。

### 规范继承关系图

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                      第0层：核心规范层 (Core Layer)                          │
├─────────────────────────────────────────────────────────────────────────────┤
│                    test-development-foundation                              │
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
│ test-development-foundation       │ test-case-design                        │
│ (pytest通用规范)                  │ (测试用例设计方法论)                       │
│ • 项目结构、命名规范             │ • 核心设计原则（Myers/Google/FIRST）      │
│ • Fixture、断言、日志            │ • 等价类划分法                           │
│ • Setup/Teardown                 │ • 边界值分析法                           │
│ • 参数化测试规范                 │ • 正向/反向/安全用例设计                  │
│                                  │ • 组合测试设计                           │
│                                  │ • 用例文档输出格式                       │
└──────────────────────────────────┴──────────────────────────────────────────┘
                                     ↓
                               继承 + 扩展
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第2层：api-auto-test.md (本文档)                         │
│                    (单接口测试专项规范 - 应用规范层)                          │
├─────────────────────────────────────────────────────────────────────────────┤
│  继承核心规范 + 通用规范 + 测试设计方法论的全部内容 +                         │
│                                                                             │
│  单接口测试特有/扩展内容：                                                   │
│  ✓ OpenAPI规范解析                                                         │
│  ✓ API方法生成规则                                                         │
│  ✓ 测试用例生成规则                                                        │
│  ✓ 增量补充原则                                                            │
└─────────────────────────────────────────────────────────────────────────────┘
                                     ↓
                                   引用
                                     ↓
┌─────────────────────────────────────────────────────────────────────────────┐
│                    第3层：bug-identification-management skill               │
│                    (Checker检查规范 - 检查层)                                │
├─────────────────────────────────────────────────────────────────────────────┤
│  执行检查：Python代码质量、pytest规范、用例设计规范、Markdown格式            │
│  触发条件：**/test_cases/**/*.py, **/test_cases/**/*.md                     │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 如何使用本规范

1. **代码质量**：遵循 `test-development-foundation` skill
   - SOLID原则（单一职责、开闭原则等）
   - KISS、DRY、YAGNI原则
   - 函数设计、命名规范、认知负荷

2. **测试用例设计**：遵循 `test-case-design` skill
   - 使用等价类划分法划分参数
   - 使用边界值分析法确定边界测试点
   - 按照正向、反向、安全用例分类设计

3. **测试代码编写**：遵循 `test-development-foundation` skill
   - 命名规范、结构规范
   - Fixture、断言、日志规范

4. **单接口测试特有流程**：遵循本规范
   - OpenAPI解析、API方法生成
   - 增量补充原则

5. **执行Checker检查**：遵循 `bug-identification-management` skill
   - 静态检查：代码质量、pytest规范、用例设计规范
   - 动态检查：运行测试、分类处理
   - 预期值修正：仅限Category A
   - **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回和业务理解智能修复 🆕

---

## 🎯 触发条件

> ⚠️ **本规范在以下情况下自动应用**：
> 
> 1. **用户提供 OpenAPI 规范文件**（`.yaml` 或 `.yml` 格式）
>    - 文件路径匹配：`**/*api*.yaml`, `**/*api*.yml`, `**/*openapi*.yaml`, `**/*openapi*.yml`
>    - 文件内容包含 `openapi:` 或 `swagger:` 字段
> 
> 2. **编辑或创建 API Handle 文件**
>    - `apis/{service}/{service}_api_handle.py`
> 
> 3. **编辑或创建 API URI 常量文件**
>    - `common/{service}_api_uri.py`
> 
> 4. **编辑或创建单接口测试用例文件**
>    - `test_cases/{project}/**/*.py`
>    - `test_cases/{project}/**/*.md`
> 
> 5. **编辑或创建 Request Model 文件**
>    - `models/**/*_req.py`
> 
> 6. **用户明确要求生成 API 测试用例、实现 API 方法或处理测试用例**

> ⚠️ **重要提醒**：
> - 本规范**仅适用于单接口测试**（API 自动化测试）
> - **项目特定的配置**（如接口类型识别、响应格式、路径处理规则等）应在项目专属 Skill 中定义（如 AMS 项目的 `ams-test-script-generation` skill 的 `references/ams-api-auto-test.md`）
> - 集成测试和端到端测试请参考：`test-script-generation` skill 的 [integration-test.md](integration-test.md) 和 [e2e-test.md](e2e-test.md)
> - 生成或修改测试用例后，**必须执行完整的 Bug识别与管理 流程**（参考 `bug-identification-management` skill）

---

## 项目概述

这是一个基于 pytest 的自动化测试项目，用于测试 RESTful API 接口。

**核心原则**：本项目是自动化测试项目，**严格禁止修改任何接口的 response 数据**。测试的目的是验证接口的实际行为，而不是改变接口的返回结果。所有 API 方法必须原样返回接口的原始响应数据。

> **注意**：项目特定的配置（如接口类型识别、响应格式、路径处理规则等）应在项目专属 Skill 中定义（如 AMS 项目的 `ams-test-script-generation` skill）。

## 接口类型识别与配置

### 接口类型分类方法

根据接口路径前缀和描述自动识别接口类型。**项目特定的接口类型识别规则应在项目专属 Skill 中定义**。

**通用方法**：
- 分析接口路径前缀（如 `/api/v1/`, `/service/` 等）
- 分析接口描述中的关键词
- 根据项目特定的规则进行识别

**示例**（项目特定配置应在项目专属 Skill 中定义）：
- 项目A接口：路径以 `/project-a/` 开头
- 项目B接口：路径以 `/project-b/` 开头

### 接口类型配置映射

**项目特定的接口配置应在项目专属 Skill 中定义**。以下为通用配置模板：

#### 通用接口配置模板

- **API Handle 文件**：`apis/{service}/{service}_api_handle.py`
- **API Handle 类名**：`{Service}ApiHandle`
- **API URI 文件**：`common/{service}_api_uri.py`
- **测试用例目录**：`test_cases/{project}/{category}/`（按项目特定规则分类）
- **配置路径**：`config.get('{service}').get('test_case_config').get('common')`
- **响应格式**：根据项目特定规范定义（如 `code=0, message='ok'` 或 `code=200, message='success'`）
- **成功预期值**：根据项目特定规范定义

> **项目特定配置**：具体的响应格式、成功预期值、目录结构等应在项目专属 Skill 中定义（如 AMS 项目的 `ams-test-script-generation` skill 的 `references/ams-api-auto-test.md`）。

## 测试用例生成规范

### 当用户提供 OpenAPI 规范时，需要按以下步骤生成测试用例：

#### 1. 分析 OpenAPI 规范
- 解析接口路径、方法、参数、响应结构
- 识别接口所属的角色（**项目特定的角色分类应在项目专属 Skill 中定义**）
- 确定接口的业务含义和测试场景

#### 2. 生成 API 方法（apis/{service}/{service}_api_handle.py）
- 方法命名：使用下划线命名，如 `get_user_spot_account`
- 添加 `@allure.step` 装饰器，描述为中文
- 参数：根据 OpenAPI parameters 定义，header 参数（如 `X-User-Id`，**项目特定的 header 参数名称应在项目专属 Skill 中定义**）通过 headers 传递，query 参数通过 params 传递
- 返回：`response.json()` **（必须原样返回，禁止任何修改、过滤、转换或包装）**
- 添加断言：`assert response.status_code == 200`
- 添加完整的 docstring，包括参数说明和示例
- **重要**：严格禁止在 API 方法中修改 response 数据，必须原样返回接口的原始响应

示例：
```python
@allure.step("获取用户信息")
def get_user_info(self, user_id, param=None):
    """
    获取用户信息接口
    
    Args:
        user_id (int): 用户ID
        param (str, optional): 可选参数
        
    Returns:
        dict: 用户信息响应数据
        
    示例:
        >>> api_client = ServiceApiHandle()
        >>> result = api_client.get_user_info(12345, 'info')
        >>> print(result)
        {
            "code": 0,
            "message": "ok",
            "data": {
                "user_id": 12345,
                "username": "test_user",
                "email": "test@example.com"
            }
        }
    """
    headers = {
        "X-User-Id": str(user_id),
        "Content-Type": "application/json"
    }
    params = {}
    if param is not None:
        params["param"] = param
    response = self.get({service}_api_uri.GET_USER_INFO, headers=headers, params=params)
    assert response.status_code == 200
    return response.json()
```

> **注意**：项目特定的 header 参数名称（如 `X-Gate-User-Id`）和接口路径应在项目专属 Skill 中定义。

**Response 结构完整展开规范**（必须严格遵守）：

> ⚠️ **docstring 中的示例 response 必须完整展开所有字段，禁止使用 `{...}` 或 `[...]` 省略**

1. **完整展开要求**：
   - docstring 中的 `示例` 部分必须展示完整的 response 结构
   - 所有嵌套对象（如 `data`）必须展开显示全部字段
   - 所有数组字段必须展示至少一个元素的完整结构
   - 禁止使用 `{...}`、`[...]`、`...` 等省略符号

2. **Response 结构获取流程**：
   
   **步骤1：检查 OpenAPI 规范**
   - 首先从用户提供的 OpenAPI 规范中提取 response schema
   - 如果 OpenAPI 规范中已完整定义 response 结构，直接使用
   
   **步骤2：执行测试用例校正（推荐方式）**
   - 如果 OpenAPI 规范中 response 结构不完整（存在 `{}` 或未定义的字段）
   - **优先通过执行对应接口的正向测试用例来获取实际 response 结构**：
     ```bash
     # 执行正向测试用例获取实际响应
     cd /Users/corbin/Corbin/pyproject/aws-auto-test
     .venv/bin/pytest test_cases/{project}/{role}/test_{api_name}.py::{TestClass}::{test_method_success} -v --tb=short --capture=no 2>&1 | head -150
     ```
   - 从测试日志中提取 `response body:` 后的完整 JSON 结构
   - 将实际响应结构更新到 API 方法的 docstring 示例中
   - **此方式的优点**：
     - 使用真实的测试数据和测试环境
     - 响应结构与实际接口行为完全一致
     - 可以验证测试用例本身的正确性
   
   **步骤3：直接调用接口获取（备选方式）**
   - 如果没有现成的测试用例，或测试用例执行失败
   - 尝试通过实际调用接口获取完整的 response 结构：
     ```python
     # 使用配置中的测试数据调用接口
     from apis.{service}.{service}_api_handle import {Service}ApiHandle
     from config import config
     
     api_client = {Service}ApiHandle()
     common_config = config.get('{service}').get('test_case_config').get('common')
     
     # 调用接口获取实际响应
     response = api_client.{api_method}({测试参数})
     print(json.dumps(response, indent=4, ensure_ascii=False))
     ```
   - 将实际响应结构记录到 docstring 示例中
   
   **步骤4：补充测试用例并执行（如果所有正向用例都无法返回完整 response）**
   - 如果现有的所有正向测试用例都返回空数据或不完整数据
   - **必须按照自动化测试规范补充新的正向测试用例**：
     1. 在测试用例 Python 文件中添加新的正向用例参数
     2. 更新对应的测试用例 Markdown 文档
     3. 执行新增的测试用例获取完整 response
   - 补充用例示例：
     ```python
     # 在 success_param_list 中添加能获取完整数据的测试参数
     success_param_list = [
         # 原有用例...
         ('正向-获取完整响应数据-预期成功', {有效的测试参数}, 0),
     ]
     ```
   
   **步骤5：引导人工提供（最后手段）**
   - 如果通过上述所有方式都无法获取完整的 response 结构
   - 必须向用户请求提供完整的 response 结构：
     ```
     ⚠️ 无法自动获取接口 {api_path} 的完整 response 结构。
     
     已尝试的方式：
     1. ❌ OpenAPI 规范中 response schema 不完整
     2. ❌ 执行正向测试用例返回空数据或数据不完整
     3. ❌ 直接调用接口失败或返回空数据
     
     请提供以下信息之一：
     1. 完整的 response JSON 示例
     2. 接口文档中的 response schema 定义
     3. 实际调用接口的返回结果
     
     或者，请确认测试环境中存在有效的测试数据后，我可以重新尝试。
     ```
   - **禁止在未获取完整 response 结构的情况下生成 API 方法**

3. **数组字段展开规则**：
   - 如果字段是数组类型，必须展示数组中元素的完整结构
   - 示例：
     ```python
     "data": {
         "list": [
             {
                 "id": 1,
                 "name": "示例产品",
                 "status": "active",
                 "created_at": "2024-01-01T00:00:00Z"
             }
         ],
         "total": 100,
         "page": 1,
         "page_size": 10
     }
     ```

4. **嵌套对象展开规则**：
   - 所有嵌套对象必须递归展开
   - 示例：
     ```python
     "data": {
         "user": {
             "id": 38656494,
             "name": "测试用户",
             "profile": {
                 "avatar": "https://example.com/avatar.png",
                 "bio": "这是简介"
             }
         },
         "products": [
             {
                 "id": "prod_001",
                 "detail": {
                     "nav": "1.0000",
                     "total_amount": "1000000.00"
                 }
             }
         ]
     }
     ```

5. **检查清单**：
   - [ ] response 中所有 `data` 字段已完整展开
   - [ ] 所有嵌套对象已递归展开
   - [ ] 所有数组字段已展示元素结构
   - [ ] 未使用任何省略符号（`{...}`、`[...]`、`...`）
   - [ ] 字段值使用真实或合理的示例数据
   - [ ] 已通过执行正向测试用例验证 response 结构的准确性
   - [ ] 如果补充了新的测试用例，已同步更新测试用例 Markdown 文档

#### 3. 添加 API URI 常量（common/{service}_api_uri.py）
- 常量命名：使用大写字母和下划线，如 `GET_USER_SPOT_ACCOUNT`
- 格式：`GET_USER_INFO="/api/v1/user/info"`（**项目特定的路径格式应在项目专属 Skill 中定义**）

#### 3.1 POST 请求 Request Model 构建规范（models/目录）

> ⚠️ **对于 POST/PUT/PATCH 请求，必须构建 Request Model 以便于后期维护和复用**

##### Model 文件位置和命名

- **文件位置**：`models/` 目录下
- **文件命名**：`{业务域}_{操作}_req.py`，如 `product_create_req.py`、`manager_apply_req.py`
- **类命名**：使用驼峰命名，如 `ProductReq`、`UserApplyReq`（**项目特定的模型类名应在项目专属 Skill 中定义**）

##### Model 基础结构

所有 Request Model 必须继承 `BaseModel` 基类：

```python
# models/base_model.py - 基类定义（已存在）
from dataclasses import dataclass, asdict
from typing import Optional
import json

@dataclass
class BaseModel:
    """基础模型类，提供通用的序列化方法"""
    
    def to_dict(self) -> dict:
        """将实例转换为字典"""
        return asdict(self)
    
    def to_json(self, ensure_ascii: bool = False, indent: int = None) -> str:
        """将实例转换为 JSON 字符串"""
        return json.dumps(self.to_dict(), ensure_ascii=ensure_ascii, indent=indent)
```

##### Model 定义规范

**完整示例（通用模型示例）**：

```python
# models/resource_create_req.py
from dataclasses import dataclass, asdict
from typing import Optional
import random
import uuid
from models.base_model import BaseModel


# 1. 嵌套对象必须单独定义为 dataclass
@dataclass
class Metadata(BaseModel):
    """元数据信息"""
    key: Optional[str] = None      # 键
    value: Optional[str] = None    # 值
    
    def to_dict(self) -> dict:
        """确保字段始终存在（即使值为None）"""
        return {
            "key": self.key,
            "value": self.value
        }


@dataclass
class Config(BaseModel):
    """配置信息"""
    setting1: str   # 配置项1
    setting2: str   # 配置项2
    enabled: bool   # 是否启用


# 2. 主请求体 Model
@dataclass
class ResourceReq(BaseModel):
    """创建资源请求体"""
    
    # ===== 必填字段（无默认值或默认值为None但实际必须提供）=====
    name: Optional[str] = None              # 资源名称
    type: Optional[str] = None              # 资源类型
    
    # ===== 可选字段 =====
    description: Optional[str] = None       # 描述
    metadata: Optional[Metadata] = None     # 元数据（嵌套对象）
    config: Optional[Config] = None         # 配置信息（嵌套对象）
    
    # ===== 枚举值常量（用于生成随机数据）=====
    TYPES = ["type1", "type2", "type3"]
    
    def to_dict(self) -> dict:
        """
        重写 to_dict 方法，处理嵌套对象的序列化
        
        注意：嵌套对象需要调用其 to_dict() 方法
        """
        result = {}
        
        # 处理基本字段
        if self.name is not None:
            result['name'] = self.name
        if self.type is not None:
            result['type'] = self.type
        if self.description is not None:
            result['description'] = self.description
        
        # 处理嵌套对象
        if self.metadata is not None:
            result['metadata'] = self.metadata.to_dict()
        if self.config is not None:
            result['config'] = self.config.to_dict()
        
        return result
    
    @classmethod
    def generate_random(
        cls,
        name: Optional[str] = None,
        type: Optional[str] = None,
        # ... 其他参数
    ) -> 'ResourceReq':
        """
        生成随机的请求数据（用于测试）
        
        Args:
            name: 资源名称，如果为None则随机生成
            type: 资源类型，如果为None则随机生成
            
        Returns:
            ResourceReq: 生成的随机请求数据模型
        """
        if type is None:
            type = random.choice(cls.TYPES)
        
        if name is None:
            name = f"TestResource_{uuid.uuid4().hex[:8]}"
        
        # ... 其他字段生成逻辑
        
        return cls(
            name=name,
            type=type,
            # ... 其他字段
        )
```

> **注意**：项目特定的数据模型（如 AMS 项目的 `AMSProductReq`）应在项目专属 Skill 中定义（如 `ams-test-script-generation` skill 的 `references/ams-api-auto-test.md`）。

##### Model 字段定义规范

1. **字段注释**：每个字段必须有注释说明用途
   ```python
   @dataclass
   class ProductReq(BaseModel):
       """创建产品请求体"""
       currency: Optional[str] = None  # 币种：BTC/USDT/ETH
       amount: Optional[str] = None    # 金额（字符串格式，支持小数）
   ```

2. **类型提示**：
   - 必填字段：`field_name: str`
   - 可选字段：`field_name: Optional[str] = None`
   - 嵌套对象：`nested_obj: Optional[NestedClass] = None`
   - 数组字段：`items: Optional[List[ItemClass]] = None`

3. **字段命名**：使用下划线命名（snake_case），与接口请求体字段名保持一致

##### to_dict() 方法规范

1. **基本原则**：
   - 只输出非 None 的字段（除非业务要求字段必须存在）
   - 嵌套对象必须递归调用 `to_dict()`
   - 数组中的对象也需要转换

2. **嵌套对象处理**：
   ```python
   def to_dict(self) -> dict:
       result = {}
       # 基本字段
       if self.field is not None:
           result['field'] = self.field
       
       # 嵌套对象
       if self.nested_obj is not None:
           result['nested_obj'] = self.nested_obj.to_dict()
       
       # 数组字段（元素也是对象）
       if self.items is not None:
           result['items'] = [item.to_dict() for item in self.items]
       
       return result
   ```

3. **特殊情况 - 字段必须存在**：
   ```python
   # 某些接口要求字段必须存在（即使值为null）
   def to_dict(self) -> dict:
       return {
           "fundpass": self.fundpass,  # 必须存在
           "totp": self.totp           # 必须存在
       }
   ```

##### generate_random() 方法规范

> 提供随机数据生成方法，便于测试用例快速生成有效数据

1. **方法签名**：
   ```python
   @classmethod
   def generate_random(
       cls,
       field1: Optional[str] = None,  # 允许外部指定
       field2: Optional[int] = None,
       # ... 所有字段都应可选
   ) -> 'ClassName':
   ```

2. **生成逻辑**：
   - 如果参数不为 None，使用传入的值
   - 如果参数为 None，随机生成合理的值
   - 使用类级别的常量作为随机选项

3. **枚举值常量**：
   ```python
   @dataclass
   class ProductReq(BaseModel):
       # 在类中定义枚举选项
       CURRENCIES = ["BTC", "USDT", "ETH"]
       DIVIDEND_TYPES = [1, 2]
       
       @classmethod
       def generate_random(cls, currency=None, ...):
           if currency is None:
               currency = random.choice(cls.CURRENCIES)
           # ...
   ```

##### API 方法中使用 Model

**在 {service}_api_handle.py 中调用 POST 接口**：

```python
from models.resource_create_req import ResourceReq, Metadata

@allure.step("创建资源")
def create_resource(self, user_id: int, resource_req: ResourceReq):
    """
    创建资源接口
    
    Args:
        user_id (int): 用户ID
        resource_req (ResourceReq): 资源创建请求体Model
        
    Returns:
        dict: 接口响应数据
    """
    headers = {
        "X-User-Id": str(user_id),
        "Content-Type": "application/json"
    }
    # 使用 Model 的 to_dict() 方法转换为请求体
    response = self.post(
        {service}_api_uri.CREATE_RESOURCE, 
        headers=headers, 
        json=resource_req.to_dict()  # ⬅️ 关键：调用 to_dict()
    )
    assert response.status_code == 200
    return response.json()
```

> **注意**：项目特定的 header 参数名称和接口路径应在项目专属 Skill 中定义。

##### 测试用例中使用 Model

```python
from models.resource_create_req import ResourceReq, Metadata

class TestCreateResource:
    api_client = {Service}ApiHandle()
    
    def test_create_resource_success(self):
        # 方式1：使用 generate_random() 生成随机数据
        resource_req = ResourceReq.generate_random(
            type="type1",  # 指定特定字段
            # 其他字段随机生成
        )
        
        # 方式2：手动构造请求体
        resource_req = ResourceReq(
            type="type1",
            name="测试资源",
            description="资源描述",
            metadata=Metadata(key="key1", value="value1")
        )
        
        # 调用接口
        response = self.api_client.create_resource(user_id, resource_req)
        assert response['code'] == 0
    
    def test_create_resource_negative(self):
        # 反向用例：缺少必填字段
        resource_req = ResourceReq(
            type=None,  # 故意设为None
            name="测试资源"
        )
        response = self.api_client.create_resource(user_id, resource_req)
        assert response['code'] != 0
```

##### Model 文件检查清单

- [ ] 文件位于 `models/` 目录下
- [ ] 类继承 `BaseModel`
- [ ] 使用 `@dataclass` 装饰器
- [ ] 所有字段都有类型提示
- [ ] 所有字段都有注释说明
- [ ] 嵌套对象单独定义为 dataclass
- [ ] `to_dict()` 方法正确处理嵌套对象
- [ ] 提供 `generate_random()` 类方法（如果需要生成测试数据）
- [ ] 枚举值定义为类常量
- [ ] 字段命名与接口请求体字段名一致

##### 何时需要创建 Model

| 情况 | 是否需要创建 Model |
|------|-------------------|
| POST/PUT/PATCH 请求，请求体有 3+ 字段 | ✅ 必须创建 |
| POST/PUT/PATCH 请求，请求体有嵌套对象 | ✅ 必须创建 |
| 请求体在多个接口复用 | ✅ 必须创建 |
| GET 请求，只有 query 参数 | ❌ 不需要 |
| DELETE 请求，只有 path 参数 | ❌ 不需要 |
| POST 请求，请求体只有 1-2 个简单字段 | ⚠️ 可选（建议创建）|

#### 4. 生成测试用例 Python 文件（test_cases/{project}/{role}/test_{api_name}.py）

**作者名获取**：通过运行 `git config user.name` 命令获取 Git 配置的用户名作为作者名。如果获取失败，使用默认值 "Auto Generated"。

**change_log 增量补充规则**：
- 初始版本：`# {日期}：初始版本`
- 增量更新：在 change_log 中追加新行，格式为 `# {日期}：{改动描述}`
- 改动描述应清晰说明本次改动内容，如：
  - `# {日期}：新增参数 {参数名} 的测试用例`
  - `# {日期}：修正用例预期值（Checker过程）`
  - `# {日期}：新增反向用例 {用例名称}`
- 保持时间顺序，最新的改动在最下方

**测试步骤与预期结果1v1对应原则（必须严格遵守）**：
- **核心原则**：每个测试步骤必须有且仅有一个明确的预期结果，测试步骤与预期结果必须严格1v1对应
- **测试步骤定义**：每个独立的操作或验证点视为一个测试步骤
- **预期结果定义**：每个测试步骤执行后，必须有明确的、可验证的预期结果
- **对应关系要求**：
  1. 每个测试步骤后必须立即跟随其对应的预期结果验证
  2. 禁止一个测试步骤对应多个预期结果（应拆分为多个步骤）
  3. 禁止多个测试步骤共享一个预期结果（每个步骤应有独立预期）
  4. 每个断言语句必须对应一个明确的测试步骤
  5. 在代码中，每个测试步骤的注释后必须紧跟对应的断言验证
- **代码结构要求**：
  - 测试步骤与预期结果验证必须成对出现
  - 使用清晰的注释标识每个测试步骤和对应的预期结果
  - 格式：`# 步骤X：{操作描述}` 后紧跟 `# 预期结果X：{预期结果描述}` 和对应的断言
- **Markdown文档要求**：
  - 每个用例必须包含前置条件（三级标题），且**有且只能有1条前置条件**
  - 前置条件必须在测试步骤之前（用例名称之后）
  - 如果没有前置条件则写"前置条件：无"
  - 禁止一个用例有多条前置条件
  - 每个测试步骤（四级标题）必须明确标注其对应的预期结果（五级标题）
  - 使用层级结构清晰展示步骤与结果的对应关系
  - 格式：前置条件（三级标题）-> 测试步骤（四级标题）-> 预期结果（五级标题）

文件结构：
```python
# description：{接口描述}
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

from apis.{service}.{service}_api_handle import {Service}ApiHandle
from config import config
from test_cases.conftest import report_case, allure_author

common_config=config.get('{service}').get('test_case_config').get('common')

@allure_author("{作者名}")  # 从文件头部 # author: 获取，显示在Allure报告的Owner字段
@allure.feature("{接口功能描述}")
class Test{ClassName}:
    case_set_name="{测试集名称}"
    case_set_id={测试集ID}  # 需要用户提供或使用默认值
    api_client = {Service}ApiHandle()
    
    # 从配置获取测试数据
    user_id = common_config.get('user_id')  # 项目特定的配置项应在项目专属 Skill 中定义
    # 其他需要的配置数据...
    
    # ==================== 正向用例 ====================
    success_param_list = [
        ('{用例名称}', {参数列表}, 0),
    ]
    
    @pytest.mark.parametrize('case_name, {参数列表}, expected_code', success_param_list)
    @report_case(case_name=lambda *args: args[0], set_name=case_set_name, set_id=case_set_id)
    @allure.story("{正向用例描述}")
    @pytest.mark.engine_regression
    def test_{api_name}_success(self, case_name, {参数列表}, expected_code):
        """
        正向用例：{接口描述}
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：调用接口 -> 预期结果1：接口返回HTTP 200状态码
        2. 步骤2：验证响应code字段 -> 预期结果2：code字段等于expected_code
        3. 步骤3：验证响应message字段 -> 预期结果3：message字段等于'ok'
        4. 步骤4：验证响应data字段存在 -> 预期结果4：data字段不为None
        5. 步骤5：验证必要字段存在 -> 预期结果5：响应数据包含必要字段（根据接口定义）
        """
        logger.info(f"【正向用例】{case_name} - {参数日志}")
        
        # 步骤1：调用接口
        response = self.api_client.{api_method}({参数})
        logger.info(f"response: {response}")
        # 预期结果1：接口返回HTTP 200状态码（在API方法中已通过assert response.status_code == 200验证）
        
        # 步骤2：验证响应code字段
        # 预期结果2：code字段等于expected_code
        assert response['code'] == expected_code, \
            f"步骤2失败：期望code为{expected_code}，实际为{response.get('code')}, 错误信息: {response.get('message', 'Unknown error')}"
        
        # 步骤3：验证响应message字段
        # 预期结果3：message字段等于'ok'
        assert response['message'] == 'ok', \
            f"步骤3失败：期望message为'ok'，实际为'{response.get('message')}'"
        
        # 步骤4：验证响应data字段存在
        # 预期结果4：data字段不为None
        assert response['data'] is not None, \
            "步骤4失败：响应data字段不应为空"
        
        # 步骤5：验证必要字段存在（根据接口响应结构定义）
        # 预期结果5：响应数据包含必要字段
        # 根据响应结构验证字段...
        # 示例：assert 'field_name' in response['data'], "步骤5失败：响应数据中应包含field_name字段"
        
        logger.info(f"✅ {接口名称}验证通过")
    
    # ==================== 反向用例 ====================
    negative_case_param_list = [
        # 参数异常场景
        ('反向-{参数名}为None', {参数列表}, -1, 'field "{参数名}" is not set'),
        ('反向-{参数名}为空字符串', {参数列表}, -1, 'field "{参数名}" is not set'),
        ('反向-{参数名}为负数', {参数列表}, 0, 'ok'),
        ('反向-{参数名}为0', {参数列表}, 0, 'ok'),
        ('反向-{参数名}为无效值', {参数列表}, 0, 'ok'),
        # 根据接口特点添加更多反向用例
    ]
    
    @pytest.mark.parametrize('case_name, {参数列表}, expected_code, expected_message', negative_case_param_list)
    @report_case(case_name=lambda *args: args[0], set_name=case_set_name, set_id=case_set_id)
    @allure.story("反向用例-参数异常场景")
    def test_{api_name}_negative(self, case_name, {参数列表}, expected_code, expected_message):
        """
        反向用例：测试参数异常场景
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：调用接口 -> 预期结果1：接口返回HTTP 200状态码
        2. 步骤2：验证响应code字段 -> 预期结果2：code字段等于expected_code
        3. 步骤3：验证响应message字段（如果expected_message不为None） -> 预期结果3：message字段包含或等于expected_message
        4. 步骤4：验证响应message字段存在（如果expected_code != 0且expected_message为None） -> 预期结果4：message字段存在且不等于'ok'
        """
        logger.info(f"【反向用例】{case_name} - {参数日志}")
        
        # 步骤1：调用接口
        response = self.api_client.{api_method}({参数})
        logger.info(f"response: {response}")
        # 预期结果1：接口返回HTTP 200状态码（在API方法中已通过assert response.status_code == 200验证）
        
        # 步骤2：验证响应code字段
        # 预期结果2：code字段等于expected_code
        assert response['code'] == expected_code, \
            f"步骤2失败：期望错误码为{expected_code}，实际为{response.get('code')}, 响应: {response}"
        
        # 步骤3：验证响应message字段（如果expected_message不为None）
        if expected_message is not None:
            # 预期结果3：message字段包含或等于expected_message
            assert 'message' in response, \
                "步骤3失败：响应中应包含message字段"
            assert expected_message in response['message'] or response['message'] == expected_message, \
                f"步骤3失败：期望错误消息包含或等于'{expected_message}'，实际为'{response.get('message')}'"
            logger.info(f"✅ 步骤3验证通过: {response['message']}")
        else:
            # 步骤4：验证响应message字段存在（如果expected_code != 0且expected_message为None）
            if expected_code != 0:
                # 预期结果4：message字段存在且不等于'ok'
                assert 'message' in response, \
                    "步骤4失败：响应中应包含message字段"
                assert response['message'] != 'ok', \
                    "步骤4失败：错误场景不应返回'ok'"
                logger.info(f"✅ 步骤4验证通过: {response['message']}")
    
    # ==================== 安全用例 ====================
    security_case_param_list = [
        # 权限异常场景
        ('安全-user_id为None', None, {其他参数}, 1001, 'Not logged in'),
        ('安全-user_id为字符串', 'invalid_user', {其他参数}, 1001, 'Not logged in'),
        # 注入攻击场景
        ('安全-{参数名}包含SQL注入字符', {参数列表}, -1, None),
        ('安全-{参数名}包含XSS字符', {参数列表}, -1, None),
        ('安全-{参数名}超长字符串', {参数列表}, -1, None),
    ]
    
    @pytest.mark.parametrize('case_name, {参数列表}, expected_code, expected_message', security_case_param_list)
    @report_case(case_name=lambda *args: args[0], set_name=case_set_name, set_id=case_set_id)
    @allure.story("安全用例-权限和注入攻击场景")
    def test_{api_name}_security(self, case_name, {参数列表}, expected_code, expected_message):
        """
        安全用例：测试权限验证和注入攻击防护
        
        测试步骤与预期结果（严格1v1对应）：
        1. 步骤1：调用接口 -> 预期结果1：接口返回HTTP 200状态码或抛出异常（安全场景可能抛出异常）
        2. 步骤2：验证响应code字段（如果接口未抛出异常） -> 预期结果2：code字段等于expected_code
        3. 步骤3：验证响应message字段（如果expected_message不为None且接口未抛出异常） -> 预期结果3：message字段包含或等于expected_message
        4. 步骤4：验证异常处理（如果接口抛出异常） -> 预期结果4：异常被正确捕获和处理
        """
        logger.info(f"【安全用例】{case_name} - {参数日志}")
        
        # 步骤1：调用接口
        try:
            response = self.api_client.{api_method}({参数})
            logger.info(f"response: {response}")
            # 预期结果1：接口返回HTTP 200状态码（在API方法中已通过assert response.status_code == 200验证）
            
            # 步骤2：验证响应code字段
            # 预期结果2：code字段等于expected_code
            assert response['code'] == expected_code, \
                f"步骤2失败：安全场景应返回错误码{expected_code}，实际为{response.get('code')}, 响应: {response}"
            
            # 步骤3：验证响应message字段（如果expected_message不为None）
            if expected_message is not None:
                # 预期结果3：message字段包含或等于expected_message
                assert 'message' in response, \
                    "步骤3失败：响应中应包含message字段"
                assert expected_message in response['message'] or response['message'] == expected_message, \
                    f"步骤3失败：期望错误消息包含或等于'{expected_message}'，实际为'{response.get('message')}'"
            
            logger.info(f"✅ 安全验证通过: {response.get('message', 'No message')}")
            
        except Exception as e:
            # 步骤4：验证异常处理
            # 预期结果4：异常被正确捕获和处理（某些安全场景可能会抛出异常，这也是预期的）
            logger.info(f"✅ 步骤4验证通过：安全场景正确抛出异常: {str(e)}")
            assert True, f"步骤4验证通过：安全场景异常处理: {str(e)}"
```

#### 5. 生成测试用例 Markdown 文档（test_cases/{project}/{role}/test_{api_name}.md）

文档结构（增量文件）：
  ```markdown
  # {接口名称} {请求方法} {请求路径} - 增量测试用例文档（{日期}）
  
  ## 新增用例
  
  正向用例
  	{新增用例名称}
  		前置条件：{前置条件描述，如果没有则为"无"}
  			调用接口 `{api_method}`
  				接口返回 code=0，message='ok'
  			...
  异常用例
  	反向-{参数名}为{异常值}
  		传入有效的{其他参数}和{异常值}作为{参数名}
  			调用接口 `{api_method}`
  				接口返回 code={实际返回的code值}
  			...
  安全用例
  	安全-{安全场景}
  		传入{安全场景描述}
  			调用接口 `{api_method}`
  				接口返回 code={实际返回的code值}
  			...
  ```
- 原文件保持不变，新增用例记录在增量文件中
- 增量文件格式必须与原文件格式完全一致，使用相同的缩进层级和描述方式

文档结构（新文件，严格遵循测试步骤与预期结果1v1对应）：
```markdown
# {接口名称} {请求方法} {请求路径} - 测试用例文档
正向用例
	{用例名称}
		前置条件：{前置条件描述，如果没有则为"无"}
			调用接口 `{api_method}`
				接口返回 code=0，message='ok'
			验证返回数据格式正确
				返回数据中包含 data 字段，且 data 不为空
			验证数据包含必要字段
				返回数据中包含 {字段名1} 字段
			验证字段值类型正确
				{字段名1} 字段为{类型描述}类型
异常用例
	反向-{参数名}为None
		传入有效的{其他参数}和None作为{参数名}
			调用接口 `{api_method}`
				接口返回 code=-1
			验证接口返回错误信息
				错误信息包含: field "{参数名}" is not set
	反向-{参数名}为空字符串
		传入有效的{其他参数}和空字符串作为{参数名}
			调用接口 `{api_method}`
				接口返回 code={实际返回的code值}
			验证接口返回错误信息
				错误信息包含: {实际返回的message值}
安全用例
	安全-user_id为None
		传入None作为user_id、有效的{其他参数}
			调用接口 `{api_method}`
				接口返回 code=1001
			验证接口返回错误信息
				错误信息包含: Not logged in
			验证不应返回敏感数据
				不应返回敏感数据
	安全-{参数名}包含SQL注入字符
		传入有效的{其他参数}和包含SQL注入字符的{参数名}（`'; SELECT * FROM table--`）
			调用接口 `{api_method}`
				接口返回 code=-1
			验证接口是否正确防护SQL注入攻击
				不应执行SQL注入，不应返回敏感数据，返回错误信息（message不为'ok'）
```

**注意**：上述示例中的缩进必须使用 Tab 字符（\t），而不是空格。在代码中生成时，必须使用 `\t` 来表示 Tab。

### Markdown 文档格式强制约束（必须严格遵守）

> ⚠️ **格式约束是强制性的，违反将导致文档不符合规范**

#### 缩进层级定义（必须使用 Tab 字符）

- **一级（用例分类）**：无缩进，如 `正向用例`、`异常用例`、`安全用例`
- **二级（用例名称）**：1个 Tab，如 `\t获取用户账户资金成功`
- **三级（前置条件/步骤描述）**：2个 Tab，格式：`\t\t前置条件：{描述}` 或直接描述操作
- **四级（测试步骤）**：3个 Tab，如 `\t\t\t调用接口 \`api_method\``
- **五级（预期结果）**：4个 Tab，如 `\t\t\t\t接口返回 code=0，message='ok'`

#### 禁止使用的格式（严格禁止）

**❌ 禁止使用 Markdown 表格格式描述测试步骤**：
```markdown
<!-- ❌ 错误示例：禁止使用表格 -->
| 步骤 | 操作 | 预期结果 |
|------|------|----------|
| 步骤1 | 调用接口 | 返回 code=0 |
```

**❌ 禁止使用多级 Markdown 标题描述用例**：
```markdown
<!-- ❌ 错误示例：禁止使用标题层级 -->
### 用例1：获取用户账户资金

**用例ID**: abc123

**测试步骤**:
```

**❌ 禁止使用空格缩进**：
```markdown
<!-- ❌ 错误示例：禁止使用空格 -->
正向用例
    获取用户账户资金成功  <!-- 4个空格，错误 -->
```

#### 空行控制规则（严格禁止）

> ⚠️ **用例部分严格禁止空行**

**空行控制原则**：
- **用例分类之间禁止空行**（如 `正向用例` 和 `异常用例` 之间）
- **同一分类下的用例之间禁止空行**
- **用例内部（前置条件、步骤、预期结果之间）禁止空行**

**❌ 错误示例：用例部分有空行**：
```markdown
正向用例
	获取用户账户资金成功
		前置条件：...
			调用接口 `get_user_spot_account`
				接口返回 code=0
                              <!-- ❌ 禁止：用例内部不能有空行 -->
异常用例                          <!-- ❌ 禁止：分类之间不能有空行 -->
```

#### 正确格式示例

**✅ 正确示例：使用 Tab 缩进，无空行**：
```markdown
正向用例
	获取用户账户资金成功
		前置条件：用户已登录，账户中有资金
			调用接口 `get_user_spot_account`
				接口返回 code=0，message='ok'
			验证返回数据格式正确
				返回数据中包含 data 字段，且 data 不为空
	获取指定币种账户资金成功
		前置条件：用户已登录，账户中有BTC资金
			调用接口 `get_user_spot_account`，传入 currency='BTC'
				接口返回 code=0，message='ok'
异常用例
	反向-currency为None
		传入有效的user_id和None作为currency
			调用接口 `get_user_spot_account`
				接口返回 code=-1
			验证接口返回错误信息
				错误信息包含: field "currency" is not set
```

#### 格式检查清单

- [ ] 用例分类（正向用例/异常用例/安全用例）无缩进
- [ ] 用例名称使用 1 个 Tab 缩进
- [ ] 前置条件使用 2 个 Tab 缩进
- [ ] 测试步骤使用 3 个 Tab 缩进
- [ ] 预期结果使用 4 个 Tab 缩进
- [ ] **未使用 Markdown 表格格式描述测试步骤**
- [ ] **未使用多级标题（###）描述用例结构**
- [ ] **只使用 Tab 字符缩进，未使用空格**
- [ ] **用例部分无空行**（分类之间、用例之间、用例内部均无空行）

### 关键规范

1. **测试步骤与预期结果1v1对应原则**（必须严格遵守）：
   - **核心要求**：每个测试步骤必须有且仅有一个明确的预期结果，测试步骤与预期结果必须严格1v1对应
   - **测试步骤定义**：每个独立的操作或验证点视为一个测试步骤，步骤必须编号（步骤1、步骤2...）
   - **预期结果定义**：每个测试步骤执行后，必须有明确的、可验证的预期结果，预期结果必须编号（预期结果1、预期结果2...）
   - **对应关系要求**：
     - 步骤编号与预期结果编号必须一一对应（步骤1对应预期结果1，步骤2对应预期结果2）
     - 每个测试步骤后必须立即跟随其对应的预期结果验证
     - 禁止一个测试步骤对应多个预期结果（应拆分为多个步骤）
     - 禁止多个测试步骤共享一个预期结果（每个步骤应有独立预期）
     - 每个断言语句必须对应一个明确的测试步骤和预期结果
   - **代码实现要求**：
     - 测试步骤与预期结果验证必须成对出现
     - 使用清晰的注释标识每个测试步骤和对应的预期结果
     - 格式：`# 步骤X：{操作描述}` 后紧跟 `# 预期结果X：{预期结果描述}` 和对应的断言
     - 断言失败信息中应包含步骤编号，便于定位问题
   - **Markdown文档要求**：
     - 每个用例必须包含前置条件（三级标题），且**有且只能有1条前置条件**
     - 前置条件必须在测试步骤之前（用例名称之后）
     - 如果没有前置条件则写"前置条件：无"
     - 禁止一个用例有多条前置条件
     - 每个测试步骤（四级标题，3个Tab）必须紧跟其对应的预期结果（五级标题，4个Tab）
     - 使用层级结构清晰展示步骤与结果的对应关系
     - 格式：`前置条件：{前置条件描述}`（2个Tab）-> `{操作描述}`（3个Tab）-> `{预期结果描述}`（4个Tab）（必须单行，禁止多行）
     - **步骤和预期结果不使用编号**（如"步骤1"、"预期结果1"），直接描述操作和预期结果
     - 步骤和预期结果交替出现，每个步骤后立即跟随对应的预期结果
     - **禁止在步骤或预期结果中使用多行描述，所有内容必须在一行内完成**
     - 对于异常用例，如果前置条件与第一个步骤描述相同，可以省略"前置条件："标题，直接使用步骤描述（2个Tab）

2. **文件命名**：
   - 命名格式：`test_{请求方式}_{接口path}`，其中：
     - `请求方式`：HTTP 方法的小写形式（get, post, put, delete, patch 等）
     - `接口path`：将接口路径中的 `/` 替换为 `_`，去掉开头的 `/`
     - **项目特定的路径处理规则**（如去掉特定前缀）应在项目专属 Skill 中定义
     - 示例（通用格式）：
       - GET /api/v1/user/info -> `test_get_api_v1_user_info.py`
       - POST /api/v1/resource/create -> `test_post_api_v1_resource_create.py`
       - PUT /api/v1/user/{user_id}/update -> `test_put_api_v1_user_user_id_update.py`
   - Python 文件：`test_{请求方式}_{接口path}.py`，使用下划线
   - Markdown 文件：`test_{请求方式}_{接口path}.md`
   - 类名：`Test{ClassName}`，使用驼峰命名（根据接口功能命名，如 `TestGetUserInfo`）

> **注意**：项目特定的路径处理规则（如去掉 `/ams/` 前缀）应在项目专属 Skill 中定义（如 AMS 项目的 `ams-test-script-generation` skill 的 `references/ams-api-auto-test.md`）。

4. **角色分类**：
   - **项目特定的角色分类应在项目专属 Skill 中定义**
   - 通用方法：根据接口路径、描述或业务规则识别角色
   - 示例（项目特定）：
     - 项目A：`role_a`, `role_b`, `role_c`
     - 项目B：`manager_role`, `investor_role`, `other_role`

5. **测试数据来源**：
   - 从 `config.get('{service}').get('test_case_config').get('common')` 获取
   - **项目特定的配置项应在项目专属 Skill 中定义**（如 `manager_uid`, `product_id` 等）

6. **装饰器使用**：
   - `@allure_author`: **作者信息装饰器（必须添加）**，用于在Allure报告中显示Owner字段
   - `@allure.feature`: 接口功能描述
   - `@allure.story`: 用例分组描述
   - `@pytest.mark.engine_regression`: 回归测试标记
   - `@report_case`: 服务端关联装饰器
   
   **装饰器顺序**（从上到下）：
   ```python
   @allure_author("{作者名}")  # 第一个，作者信息
   @allure.feature("{功能描述}")  # 第二个，功能模块
   class TestXxx:
       ...
   ```

7. **断言规范**：
   - 每个断言必须对应一个明确的测试步骤和预期结果
   - 断言失败信息中应包含步骤编号，便于定位问题
   - 格式：`assert condition, f"步骤X失败：{详细错误信息}"`
   - 必须验证 `code` 和 `message`
   - 验证 `data` 不为空
   - 根据响应结构验证必要字段

8. **日志规范**：
   - 使用 `logger.info` 记录用例执行信息
   - 使用 `logger.info(f"✅ ...")` 记录验证通过信息

9. **作者名获取规范**：
   - 生成 Python 文件时，必须通过运行 `git config user.name` 命令获取 Git 配置的用户名
   - 如果命令执行失败或返回空值，使用默认值 "test_team"（**项目特定的默认值应在项目专属 Skill 中定义**）
   - 实现方式：使用 `subprocess.run(['git', 'config', 'user.name'], capture_output=True, text=True)` 获取
   - **作者名来源优先级**（用于 `@allure_author` 装饰器）：
     1. **文件注释**：优先从文件头部 `# author: xxx` 或 `# author：xxx` 注释中获取
     2. **Git 提交者**：如果没有文件注释，从该文件最近的 git commit 记录获取提交者
     3. **默认值**：如果以上都没有，使用默认值 `test_team`（**项目特定的默认值应在项目专属 Skill 中定义**）
   - **`@allure_author` 装饰器**：
     - 必须在测试类上添加，用于在 Allure 报告中显示 Owner 字段
     - 从 `test_cases.conftest` 导入：`from test_cases.conftest import allure_author`
     - 使用方式：`@allure_author("{作者名}")`
     - 装饰器位置：放在 `@allure.feature` 装饰器之前

10. **Markdown 文件缩进规范**（必须严格遵守）：
   - **必须使用 Tab 字符（\t）进行缩进，禁止使用空格**
   - **每个步骤和预期结果必须在一行内完成，禁止出现多行内容**
   - 缩进层级：
     - 一级（用例分类）：无缩进（如：`正向用例`、`异常用例`、`安全用例`）
     - 二级（用例名称）：1个 Tab（如：`	管理人获取产品赎回信息成功`）
     - 三级（前置条件或步骤描述）：2个 Tab（格式：`前置条件：{前置条件描述}` 或直接描述操作，必须单行）
     - 四级（测试步骤）：3个 Tab（格式：直接描述操作，不使用"步骤X"编号，必须单行）
     - 五级（预期结果）：4个 Tab（格式：直接描述预期结果，不使用"预期结果X"编号，必须单行）
   - **前置条件层级是必须的**：
     - 每个用例必须包含前置条件，且**有且只能有1条前置条件**
     - 前置条件必须在测试步骤之前（用例名称之后）
     - 如果没有前置条件则写"前置条件：无"
     - 禁止一个用例有多条前置条件
     - 对于异常用例，如果前置条件与第一个步骤描述相同，可以省略"前置条件："标题，直接使用步骤描述（2个Tab）
   - **测试步骤与预期结果1v1对应**：
     - 每个测试步骤（四级标题，3个Tab）必须紧跟对应的预期结果（五级标题，4个Tab）
     - 步骤和预期结果交替出现，每个步骤后立即跟随对应的预期结果
     - **步骤和预期结果不使用编号**（如"步骤1"、"预期结果1"），直接描述操作和预期结果
     - 禁止一个步骤对应多个预期结果，禁止多个步骤共享一个预期结果
     - **禁止在步骤或预期结果中使用多行描述，所有内容必须在一行内完成**
   - 在生成或更新 Markdown 文件时，必须确保所有缩进都是 Tab 字符
   - 禁止混用空格和 Tab
   - 在代码中生成时，使用 `\t` 来表示 Tab 字符

11. **增量 Markdown 文件规范**：
    - 如果已存在对应的 Markdown 文件，对于新增用例，必须创建增量文件
    - 增量文件命名：`test_{请求方式}_{接口path}_增量_{日期YYYYMMDD}.md`
    - 增量文件只包含新增用例的描述
    - 原文件保持不变，不进行任何修改

### 重要原则（必须严格遵守）

在生成或修改测试用例时，必须严格遵守以下原则：

1. **严格保持向前兼容，不得随意修改已有case**
   - 禁止删除或修改已有的测试用例
   - 禁止修改已有用例的参数、断言逻辑、验证点
   - 如需调整已有用例，必须经过充分评估，确保不影响现有测试覆盖
   - 新增用例时，不得影响已有用例的执行

2. **⚠️ 必须测试旧请求兼容性（核心原则，强制执行）**
   - **这是接口改动时的核心测试要求，违反此原则将导致生产环境兼容性问题**
   - 当接口发生任何改动时（新增参数、修改参数、删除参数、参数类型变化、请求体结构变化等），**必须验证旧请求格式仍然能够正常工作**
   - **新增参数时**：必须添加测试用例，验证不传新参数的旧请求格式仍能正常调用并返回预期结果
   - **修改参数时**：必须添加测试用例，验证旧参数格式（如果仍支持）仍能正常处理
   - **参数类型变化时**：必须添加测试用例，验证旧类型参数（如果仍支持）仍能被正确处理
   - **请求体字段变化时**：必须添加测试用例，验证不包含新字段的旧请求体仍能正常处理
   - **删除参数时**：必须验证不传已删除参数的旧请求格式仍能正常工作（如果接口仍支持向后兼容）
   - 旧请求兼容性测试用例命名规范：`{对象}-兼容性-旧请求格式验证` 或 `{对象}-兼容性-不传{新参数名}`
   - **严禁跳过旧请求兼容性测试**：这是接口改动时的必测项，不得以任何理由跳过
   - **旧请求兼容性测试用例必须执行并通过**：在生成测试用例后，必须执行这些用例并确保通过，验证接口确实向后兼容

3. **case_name 约束和命名规则**：
     - **唯一性约束**：
       - `case_name` 必须保证唯一性，不能与已有用例重复
       - 已有用例的 `case_name` 禁止修改
       - 新增用例必须使用新的唯一 `case_name`
       - 在合并或更新用例时，必须检查 `case_name` 的唯一性
     
     - **命名格式规范**：
       - **格式**：`{对象}-{用例类型}-{用例描述}`
       - **对象**（必须，放在最前面）：
         - 测试对象或接口功能描述，如：`获取用户账户资金`、`创建产品`、`删除apikey`、`获取申购赎回记录` 等
         - 使用中文，简洁明了，通常为接口的核心功能
         - 长度建议在 4-20 个字符之间
       - **用例类型**（必须）：
         - `正向`：正向用例，测试正常业务流程
         - `反向`：反向用例，测试异常场景和错误处理
         - `安全`：安全用例，测试权限验证和注入攻击防护
         - `边界`：边界用例，测试边界值和极限值
         - `组合`：组合用例，测试多个参数组合
       - **用例描述**（必须）：
         - 清晰描述测试场景和预期结果
         - 使用中文，简洁明了
         - 避免使用特殊字符（如 `_`、`-` 等，分隔符 `-` 除外）
         - 长度建议在 4-30 个字符之间
       - **完整命名长度建议**：15-60 个字符
     
     - **命名示例**：
       ```python
       # ✅ 正确示例
       ('获取用户账户资金-正向-成功', ...)
       ('获取申购赎回记录-反向-page为None', ...)
       ('删除apikey-反向-key为None', ...)
       ('获取用户账户资金-安全-user_id为None', ...)
       ('删除apikey-安全-key包含SQL注入字符', ...)
       ('获取申购赎回记录-边界-page最小值为1', ...)
       ('获取产品列表-组合-status_running_type_spot_page1_size10', ...)
       
       # ❌ 错误示例
       ('获取用户账户资金', ...)  # 缺少用例类型和用例描述
       ('获取用户账户资金-正向', ...)  # 缺少用例描述
       ('正向-获取用户账户资金-成功', ...)  # 对象应放在最前面
       ('获取用户账户资金_正向_成功', ...)  # 使用了错误的分隔符（应使用-）
       ('获取用户账户资金-正向-成功_验证', ...)  # 用例描述中不应使用下划线
       ('get_user_account-正向-success', ...)  # 不应使用英文
       ```

3. **增量补充原则（针对已实现的接口）**
   - 对于已实现的接口，必须先识别改动点：
     - 检查是否已存在对应的测试文件：`test_cases/{project}/{role}/test_{请求方式}_{接口path}.py`（命名规则见"文件命名"规范）
     - 检查是否已存在对应的 API 方法：`apis/{service}/{service}_api_handle.py` 中的方法
     - 对比 OpenAPI 规范与现有实现，识别新增、修改、删除的参数
   - 只针对改动的点，增量补充相应case：
     - **新增参数**：只添加测试新参数的用例（正向、反向、安全）
     - **修改参数**：只添加测试参数变更的用例（如参数类型变化、必填性变化）
     - **删除参数**：不删除已有用例，但可以添加注释说明参数已废弃
     - **接口行为变化**：只添加测试新行为的用例
   - 严格遵守增量向前兼容原则：
     - 不修改已有用例的参数列表
     - 不修改已有用例的预期值（除非通过 Checker 过程验证后修正）
     - 不删除已有用例
     - 新增用例必须与已有用例兼容，不影响已有用例的执行
   - **⚠️ 必须测试旧请求兼容性**（详见"重要原则"第2条）：
     - 当接口发生任何改动时，必须添加旧请求兼容性测试用例
     - 旧请求兼容性测试用例命名规范：`{对象}-兼容性-旧请求格式验证` 或 `{对象}-兼容性-不传{新参数名}`
     - 严禁跳过旧请求兼容性测试，这是接口改动时的必测项

5. **禁止修改接口的返回（核心原则，必须严格遵守）**
   - **这是自动化测试项目的核心原则，违反此原则将导致测试结果不准确**
   - 自动化测试的目的是验证接口的实际行为，而不是改变接口的返回结果
   - **严格禁止在 API 方法（`apis/{service}/{service}_api_handle.py`）中修改接口的返回数据**
   - **严格禁止对 `response.json()` 进行任何修改、过滤、转换或包装**
   - **严格禁止对 `response` 对象进行任何修改操作**
   - API 方法必须原样返回接口的原始响应数据，不得有任何改动
   - 如果需要对返回数据进行处理或验证，应在测试用例中进行，而不是在 API 方法中
   - **禁止的操作示例**：
     - ❌ 修改 response 数据：`data['new_field'] = 'value'`
     - ❌ 过滤 response 数据：`{k: v for k, v in data.items() if k != 'field'}`
     - ❌ 转换 response 数据：`data = transform(data)`
     - ❌ 包装 response 数据：`return {'result': data}`
     - ❌ 删除 response 字段：`del data['field']`
     - ❌ 修改 response 字段值：`data['field'] = 'new_value'`
   - **正确的做法**：
     ```python
     # ✅ 正确：原样返回接口响应
     def get_user_info(self, user_id, param=None):
         response = self.get({service}_api_uri.GET_USER_INFO, headers=headers, params=params)
         assert response.status_code == 200
         return response.json()  # 直接返回原始响应，不做任何修改
     
     # ❌ 错误：修改了接口返回
     def get_user_info(self, user_id, param=None):
         response = self.get({service}_api_uri.GET_USER_INFO, headers=headers, params=params)
         assert response.status_code == 200
         data = response.json()
         # 禁止：修改返回数据
         data['modified'] = True  # ❌ 禁止
         return data
     
     # ❌ 错误：过滤了接口返回
     def get_user_info(self, user_id, param=None):
         response = self.get({service}_api_uri.GET_USER_INFO, headers=headers, params=params)
         assert response.status_code == 200
         data = response.json()
         # 禁止：过滤返回数据
         return {k: v for k, v in data.items() if k != 'field'}  # ❌ 禁止
     ```

#### 增量补充示例

**场景1：接口新增可选参数**
```python
# 原接口：get_user_spot_account(user_id, currency=None)
# 新接口：get_user_spot_account(user_id, currency=None, include_frozen=None)  # 新增 include_frozen 参数

# ⚠️ 必须：保留已有用例（测试旧请求格式兼容性）
# 已有用例保持不变，这些用例验证了不传新参数的旧请求格式仍能正常工作：
existing_case_param_list = [
    ('获取账户资金-正向-成功', user_id, 'BTC', 0),  # 旧格式：不传 include_frozen
    # ... 其他已有用例
]

# 只添加新参数的测试用例：
new_case_param_list = [
    ('获取账户资金-正向-包含冻结资金', user_id, 'BTC', True, 0),
    ('获取账户资金-正向-不包含冻结资金', user_id, 'BTC', False, 0),
    # ⚠️ 必须：添加旧请求兼容性测试用例
    ('获取账户资金-兼容性-不传include_frozen参数', user_id, 'BTC', 0),  # 验证旧请求格式仍能正常工作
    # ... 其他新参数的测试用例
]
```

**场景2：接口参数类型变化**
```python
# 原接口：get_resource_detail(user_id, resource_id)
# 新接口：get_resource_detail(user_id, resource_id, include_details=True)  # 新增布尔参数

# ⚠️ 必须：保留已有用例（测试旧请求格式兼容性）
# 已有用例保持不变，这些用例验证了不传新参数的旧请求格式仍能正常工作：
existing_case_param_list = [
    ('获取资源详情-正向-成功', user_id, resource_id, 0),  # 旧格式：不传 include_details
    # ... 其他已有用例
]

# 只添加新参数的测试用例：
new_case_param_list = [
    ('获取资源详情-正向-包含详细信息', user_id, resource_id, True, 0),
    ('获取资源详情-正向-不包含详细信息', user_id, resource_id, False, 0),
    # ⚠️ 必须：添加旧请求兼容性测试用例
    ('获取资源详情-兼容性-不传include_details参数', user_id, resource_id, 0),  # 验证旧请求格式仍能正常工作
]
```

**场景2-1：参数类型从旧类型变为新类型（需要兼容旧类型）**
```python
# 原接口：create_order(amount: str)  # amount 为字符串类型
# 新接口：create_order(amount: decimal.Decimal)  # amount 改为 decimal 类型

# ⚠️ 必须：如果接口仍支持旧类型，必须添加旧类型兼容性测试
# 已有用例保持不变（测试旧类型参数）：
existing_case_param_list = [
    ('创建订单-正向-成功', '100.50', 0),  # 旧格式：字符串类型
    # ... 其他已有用例
]

# 添加新类型的测试用例：
new_case_param_list = [
    ('创建订单-正向-使用decimal类型', Decimal('100.50'), 0),
    # ⚠️ 必须：添加旧类型兼容性测试用例（如果接口仍支持）
    ('创建订单-兼容性-使用旧字符串类型', '100.50', 0),  # 验证旧类型参数仍能正常工作
]
```

**场景3：接口响应结构变化**
```python
# 原接口返回：{'code': 0, 'message': 'ok', 'data': {...}}
# 新接口返回：{'code': 0, 'message': 'ok', 'data': {...}, 'timestamp': 1234567890}  # 新增 timestamp 字段

# ⚠️ 必须：已有用例保持不变，这些用例验证了旧请求格式的响应结构仍能被正确处理
# 已有用例的断言保持不变，验证旧响应结构字段仍存在且正确：
existing_case_param_list = [
    ('获取用户信息-正向-成功', user_id, 0),  # 验证 code, message, data 字段
    # ... 其他已有用例
]

# 只添加验证新字段的用例：
new_case_param_list = [
    ('获取用户信息-正向-验证timestamp字段', user_id, 0),  # 验证新增的 timestamp 字段
    # ⚠️ 必须：添加旧请求兼容性测试用例
    ('获取用户信息-兼容性-旧请求格式验证', user_id, 0),  # 验证旧请求格式仍能正常工作，响应结构向后兼容
]
```

**场景4：请求体字段变化（POST/PUT/PATCH）**
```python
# 原接口请求体：{'name': 'product', 'price': '100.00'}
# 新接口请求体：{'name': 'product', 'price': '100.00', 'description': 'product desc'}  # 新增 description 字段

# ⚠️ 必须：保留已有用例（测试旧请求体格式兼容性）
# 已有用例保持不变，这些用例验证了不包含新字段的旧请求体仍能正常工作：
existing_case_param_list = [
    ('创建产品-正向-成功', {'name': 'product', 'price': '100.00'}, 0),  # 旧格式：不包含 description
    # ... 其他已有用例
]

# 只添加新字段的测试用例：
new_case_param_list = [
    ('创建产品-正向-包含description', {'name': 'product', 'price': '100.00', 'description': 'desc'}, 0),
    # ⚠️ 必须：添加旧请求体兼容性测试用例
    ('创建产品-兼容性-不包含description字段', {'name': 'product', 'price': '100.00'}, 0),  # 验证旧请求体格式仍能正常工作
]
```

#### 检查清单

在生成或修改测试用例前，必须完成以下检查：

- [ ] 检查是否已存在测试文件：`test_cases/{project}/{role}/test_{请求方式}_{接口path}.py`（命名规则：test+请求方式+接口path）
- [ ] 检查是否已存在 API 方法：`apis/{service}/{service}_api_handle.py` 中的方法
- [ ] 如果已存在，对比 OpenAPI 规范，识别改动点
- [ ] 只针对改动点生成新的测试用例
- [ ] 确保新增用例的 `case_name` 不与已有用例重复
- [ ] 确保新增用例不影响已有用例的执行
- [ ] 确保不修改已有用例的任何内容（参数、断言、验证点）
- [ ] 确保不删除已有用例
- [ ] **⚠️ 必须：接口改动时，添加旧请求兼容性测试用例**
  - [ ] 新增参数时：已添加测试用例验证不传新参数的旧请求格式仍能正常工作
  - [ ] 修改参数时：已添加测试用例验证旧参数格式（如果仍支持）仍能正常处理
  - [ ] 参数类型变化时：已添加测试用例验证旧类型参数（如果仍支持）仍能被正确处理
  - [ ] 请求体字段变化时：已添加测试用例验证不包含新字段的旧请求体仍能正常处理
  - [ ] 删除参数时：已添加测试用例验证不传已删除参数的旧请求格式仍能正常工作（如果接口仍支持向后兼容）
- [ ] **⚠️ 必须：旧请求兼容性测试用例已执行并通过**

### 多接口批量处理规范

> ⚠️ **重要**：当用户提供多个接口的 OpenAPI 规范时，必须遵循本规范进行批量处理，防止重复定义，并正确处理接口变更。

#### 核心原则

1. **接口唯一性识别**：
   - 接口的唯一标识：`{请求方法}_{接口路径}`
   - 例如：`GET /api/v1/user/info` 的唯一标识为 `GET_/api/v1/user/info`
   - 相同唯一标识的接口视为同一个接口

2. **防止重复定义**：
   - 在处理多个接口前，必须先进行去重检查
   - 如果多个接口规范中存在相同的唯一标识，只保留第一个，后续重复的接口将被忽略并记录警告

3. **变更检测与更新策略**：
   - 对于已存在的接口，必须对比新旧规范，识别变更点
   - 只针对变更点进行增量更新，不修改未变更的部分
   - 严格遵守增量向前兼容原则

#### 多接口处理流程

**步骤1：接口去重与分类**

1. **解析所有接口规范**：
   - 从用户提供的 OpenAPI 规范中提取所有接口
   - 为每个接口生成唯一标识：`{method}_{path}`
   - 记录接口的完整信息（路径、方法、参数、响应结构等）

2. **去重检查**：
   ```python
   # 伪代码示例
   interface_map = {}  # key: 唯一标识, value: 接口信息
   duplicate_interfaces = []  # 记录重复的接口
   
   for interface in all_interfaces:
       unique_id = f"{interface.method}_{interface.path}"
       if unique_id in interface_map:
           duplicate_interfaces.append({
               "unique_id": unique_id,
               "path": interface.path,
               "method": interface.method,
               "reason": "重复定义，已存在相同接口"
           })
           logger.warning(f"⚠️ 发现重复接口: {interface.method} {interface.path}，将忽略后续定义")
       else:
           interface_map[unique_id] = interface
   ```

3. **接口分类**：
   - **新接口**：唯一标识在代码库中不存在
   - **已存在接口**：唯一标识在代码库中已存在
   - **重复接口**：在当前批次中重复定义

4. **输出处理报告**：
   ```
   接口处理报告：
   - 新接口数量：X
   - 已存在接口数量：Y
   - 重复接口数量：Z（已忽略）
   
   重复接口列表：
   1. GET /api/v1/user/info（重复定义，已忽略）
   2. POST /api/v1/resource/create（重复定义，已忽略）
   ```

**步骤2：变更检测（针对已存在接口）**

对于每个已存在的接口，执行变更检测：

1. **检查 API 方法是否存在**：
   - 检查 `apis/{service}/{service}_api_handle.py` 中是否存在对应的方法
   - 方法命名规则：`{method}_{path}` 转换为下划线命名，如 `get_user_spot_account`

2. **对比接口规范**：
   - **参数对比**：
     - 检查是否有新增参数
     - 检查是否有删除参数（标记为废弃，不删除代码）
     - 检查参数类型是否变化
     - 检查参数必填性是否变化
   - **响应结构对比**：
     - 检查是否有新增响应字段
     - 检查是否有删除响应字段（标记为废弃）
     - 检查字段类型是否变化
   - **请求体结构对比**（POST/PUT/PATCH）：
     - 检查是否有新增字段
     - 检查是否有删除字段
     - 检查字段类型是否变化
     - 检查嵌套对象结构是否变化

3. **生成变更报告**：
   ```
   接口变更检测报告：
   
   GET /api/v1/user/info（已存在）
   - 变更类型：参数新增
   - 变更内容：
     * 新增参数：include_details (bool, optional)
   - 处理策略：增量补充新参数的测试用例
   - ⚠️ 旧请求兼容性测试：必须添加测试用例验证不传 include_details 参数的旧请求格式仍能正常工作
   
   POST /api/v1/resource/create（已存在）
   - 变更类型：请求体字段修改
   - 变更内容：
     * 修改字段：amount 类型从 string 改为 decimal
   - 处理策略：添加新类型的测试用例，保留原有用例
   - ⚠️ 旧请求兼容性测试：如果接口仍支持 string 类型，必须添加测试用例验证旧类型参数仍能被正确处理
   ```

**步骤3：批量生成/更新**

按照以下顺序处理接口：

1. **优先处理新接口**：
   - 按照"生成流程"章节的步骤，完整生成新接口的所有文件
   - 包括：API 方法、API URI 常量、测试用例 Python 文件、Markdown 文档

2. **增量更新已存在接口**：
   - 对于每个已存在接口，只针对变更点进行增量更新
   - **API 方法更新**：
     - 如果方法不存在，生成完整方法
     - 如果方法存在，只添加新参数，不修改已有参数
     - 更新 docstring 中的参数说明和示例
   - **API URI 常量更新**：
     - 如果常量不存在，添加常量
     - 如果常量已存在，保持不变（即使路径有变化，也不修改，避免破坏已有用例）
   - **测试用例更新**：
     - 只添加测试新参数/新字段的用例
     - **⚠️ 必须：添加旧请求兼容性测试用例**（详见"重要原则"第2条）
     - 不修改已有用例的任何内容
     - 确保新增用例的 `case_name` 不与已有用例重复
   - **Markdown 文档更新**：
     - 如果文档不存在，生成完整文档
     - 如果文档已存在，创建增量文件

3. **批量运行 Checker**：
   - 对于所有修改的测试文件，批量运行 Checker 过程
   - 生成统一的 Checker 报告

#### 接口变更类型与处理策略

| 变更类型 | 检测方法 | 处理策略 | 是否修改已有代码 | ⚠️ 旧请求兼容性测试要求 |
|---------|---------|---------|----------------|----------------------|
| **新增接口** | 唯一标识不存在 | 完整生成所有文件 | N/A | N/A（新接口无需兼容性测试） |
| **新增参数** | 参数列表对比 | 增量添加新参数的用例 | ❌ 不修改 | ✅ **必须**：添加测试用例验证不传新参数的旧请求格式仍能正常工作 |
| **删除参数** | 参数列表对比 | 标记为废弃，不删除用例 | ❌ 不修改 | ✅ **必须**：添加测试用例验证不传已删除参数的旧请求格式仍能正常工作（如果接口仍支持向后兼容） |
| **参数类型变化** | 参数类型对比 | 添加新类型的测试用例 | ❌ 不修改 | ✅ **必须**：如果接口仍支持旧类型，添加测试用例验证旧类型参数仍能被正确处理 |
| **参数必填性变化** | 必填性对比 | 添加新必填性场景的用例 | ❌ 不修改 | ✅ **必须**：添加测试用例验证旧必填性场景（如果仍支持）仍能正常处理 |
| **新增响应字段** | 响应结构对比 | 在正向用例中添加字段验证 | ❌ 不修改 | ✅ **必须**：添加测试用例验证旧请求格式的响应结构仍能被正确处理（向后兼容） |
| **删除响应字段** | 响应结构对比 | 标记为废弃，不删除验证 | ❌ 不修改 | ✅ **必须**：添加测试用例验证旧请求格式仍能正常工作（如果接口仍支持向后兼容） |
| **请求体字段新增** | 请求体结构对比 | 添加新字段的测试用例 | ❌ 不修改 | ✅ **必须**：添加测试用例验证不包含新字段的旧请求体仍能正常处理 |
| **请求体字段删除** | 请求体结构对比 | 标记为废弃，不删除用例 | ❌ 不修改 | ✅ **必须**：添加测试用例验证不包含已删除字段的旧请求体仍能正常工作（如果接口仍支持向后兼容） |
| **路径变化** | 路径对比 | 保持原 URI 常量不变，新增新路径常量 | ❌ 不修改 | ✅ **必须**：添加测试用例验证旧路径仍能正常工作（如果接口仍支持向后兼容） |
| **方法变化** | 方法对比 | 视为新接口处理 | N/A | N/A（视为新接口） |

#### 多接口处理检查清单

在处理多个接口前，必须完成以下检查：

- [ ] 已解析所有接口规范，生成唯一标识列表
- [ ] 已执行去重检查，识别并记录重复接口
- [ ] 已分类接口（新接口、已存在接口、重复接口）
- [ ] 已生成接口处理报告（包含去重和分类结果）
- [ ] 对于已存在接口，已执行变更检测
- [ ] 已生成变更报告（包含每个接口的变更类型和内容）
- [ ] 已确定每个接口的处理策略（新增/增量更新）
- [ ] 已确保新增用例的 `case_name` 不与已有用例重复
- [ ] 已确保不修改已有用例的任何内容
- [ ] 已确保不删除已有用例
- [ ] **⚠️ 必须：对于每个有变更的接口，已添加旧请求兼容性测试用例**
  - [ ] 新增参数：已添加测试用例验证不传新参数的旧请求格式
  - [ ] 修改参数：已添加测试用例验证旧参数格式（如果仍支持）
  - [ ] 参数类型变化：已添加测试用例验证旧类型参数（如果仍支持）
  - [ ] 请求体字段变化：已添加测试用例验证旧请求体格式
- [ ] **⚠️ 必须：所有旧请求兼容性测试用例已执行并通过**

#### 多接口处理示例

**场景：用户提供包含 5 个接口的 OpenAPI 规范**

```
接口列表：
1. GET /api/v1/user/info（新接口）
2. POST /api/v1/resource/create（已存在，有变更）
3. GET /api/v1/user/info（重复，与接口1相同）
4. GET /api/v1/resource/list（新接口）
5. PUT /api/v1/user/{user_id}/update（已存在，无变更）
```

**处理流程**：

1. **去重检查**：
   ```
   发现重复接口：
   - GET /api/v1/user/info（第3个接口与第1个接口重复）
   处理：保留第1个接口，忽略第3个接口
   ```

2. **接口分类**：
   ```
   新接口（2个）：
   - GET /api/v1/user/info
   - GET /api/v1/resource/list
   
   已存在接口（2个）：
   - POST /api/v1/resource/create（有变更）
   - PUT /api/v1/user/{user_id}/update（无变更）
   
   重复接口（1个，已忽略）：
   - GET /api/v1/user/info
   ```

3. **变更检测**：
   ```
   POST /api/v1/resource/create 变更检测：
   - 新增参数：include_frozen (bool, optional)
   - 处理策略：增量添加新参数的测试用例
   
   PUT /api/v1/user/{user_id}/update 变更检测：
   - 无变更
   - 处理策略：跳过，不进行任何修改
   ```

4. **批量生成/更新**：
   ```
   处理顺序：
   1. 生成新接口 GET /api/v1/user/info（完整生成）
   2. 生成新接口 GET /api/v1/resource/list（完整生成）
   3. 增量更新 POST /api/v1/resource/create（只添加新参数的用例）
   4. 跳过 PUT /api/v1/user/{user_id}/update（无变更）
   ```

5. **批量 Checker**：
   ```
   运行 Checker 的文件：
   - test_cases/{project}/{role}/test_get_user_spot_account.py（新文件）
   - test_cases/{project}/{role}/test_get_product_list.py（新文件）
   - test_cases/{project}/{category}/test_post_resource_create.py（已存在，有更新，**项目特定的目录结构应在项目专属 Skill 中定义**）
   ```

#### 注意事项

1. **接口路径标准化**：
   - 在生成唯一标识前，必须标准化接口路径
   - 去除路径中的尾随斜杠：`/api/v1/user/` -> `/api/v1/user`
   - 统一路径参数格式：`/api/v1/user/{user_id}` -> `/api/v1/user/{user_id}`（保持大括号格式）
   - **项目特定的路径处理规则**（如去掉特定前缀）应在项目专属 Skill 中定义

2. **批量处理性能**：
   - 对于大量接口（>50个），建议分批处理
   - 每批处理完成后，生成中间报告
   - 避免一次性处理过多接口导致内存或性能问题

3. **错误处理**：
   - 如果某个接口处理失败，记录错误信息，继续处理其他接口
   - 处理完成后，生成错误报告，列出所有失败的接口及失败原因

4. **日志记录**：
   - 记录每个接口的处理状态（成功/失败/跳过）
   - 记录处理时间，便于性能分析
   - 记录变更详情，便于追溯

### 生成流程

当用户提供 OpenAPI 规范时（单接口或多接口）：

#### 流程概览

1. **接口预处理**（多接口时执行）
   - 解析所有接口规范，提取接口信息
   - 执行去重检查，识别重复接口
   - 分类接口（新接口、已存在接口、重复接口）
   - 生成接口处理报告

2. **单接口处理流程**（对每个接口执行）
   - 检查已有实现（遵守增量补充原则）
   - 确定接口角色和文件位置
   - 生成或更新 API 方法
   - 添加或更新 API URI 常量
   - 生成或增量补充测试用例
   - 生成或更新测试用例 Markdown 文档

3. **批量验证**（所有接口处理完成后执行）
   - 批量运行 Checker 过程
   - 生成统一的处理报告

#### 详细步骤

**步骤1：接口预处理（仅多接口时执行）**

如果用户提供多个接口规范，必须先执行预处理：

1. **解析所有接口规范**：
   - 从 OpenAPI 规范中提取所有接口
   - 为每个接口生成唯一标识：`{method}_{path}`
   - 标准化路径（去除尾随斜杠、统一路径参数格式）

2. **去重检查**：
   - 检查当前批次中是否存在重复的唯一标识
   - 如果存在重复，保留第一个，后续重复的接口将被忽略
   - 记录重复接口信息，生成警告日志

3. **接口分类**：
   - **新接口**：唯一标识在代码库中不存在
   - **已存在接口**：唯一标识在代码库中已存在
   - **重复接口**：在当前批次中重复定义（已忽略）

4. **生成接口处理报告**：
   ```
   接口处理报告：
   - 总接口数量：X
   - 新接口数量：Y
   - 已存在接口数量：Z
   - 重复接口数量：W（已忽略）
   
   重复接口列表：
   [列出所有重复的接口]
   ```

**步骤2：单接口处理（对每个接口执行）**

对于每个接口（新接口或已存在接口），执行以下步骤：

1. **检查已有实现**（重要：遵守增量补充原则）
   - 根据接口的请求方式和路径，确定测试文件名：`test_{请求方式}_{接口path}.py`（命名规则：test+请求方式+接口path）
   - **项目特定的路径处理规则**（如去掉特定前缀）应在项目专属 Skill 中定义
   - 检查是否已存在测试文件：`test_cases/{project}/{category}/test_{请求方式}_{接口path}.py`（**项目特定的目录结构应在项目专属 Skill 中定义**）
   - 检查是否已存在 API 方法：`apis/{service}/{service}_api_handle.py` 中的方法
   - 如果已存在，对比 OpenAPI 规范，识别改动点（新增参数、修改参数、删除参数、响应结构变化等）
   - 如果不存在，按新接口处理，生成完整测试用例

2. **确定接口角色和文件位置**
   - 根据接口路径和描述，确定接口所属角色（manager_role, investor_role, other_role）
   - 确定测试用例文件位置：`test_cases/{project}/{category}/test_{请求方式}_{接口path}.py`（**项目特定的目录结构应在项目专属 Skill 中定义**）

3. **生成或更新 API 方法**（遵守增量原则）
   - **如果方法不存在**：
     - 生成完整的 API 方法
     - 添加到 `{service}_api_handle.py`（**项目特定的文件路径应在项目专属 Skill 中定义**）
   - **如果方法已存在**：
     - 对比新旧规范，识别新增参数
     - 只添加新参数，不修改已有参数
     - 更新 docstring 中的参数说明和示例
     - 更新 `@allure.step` 描述（如果需要）

4. **添加或更新 API URI 常量**（遵守增量原则）
   - **如果常量不存在**：
     - 添加到 `{service}_api_uri.py`（**项目特定的文件路径应在项目专属 Skill 中定义**）
   - **如果常量已存在**：
     - 保持不变（即使路径有变化，也不修改，避免破坏已有用例）
     - 如果路径确实变化且需要支持新路径，可以添加新的常量（如 `GET_USER_SPOT_ACCOUNT_V2`）

5. **生成或增量补充测试用例**（严格遵守增量向前兼容原则）
   - **如果测试文件不存在**：
     - 生成完整的测试用例 Python 文件
     - 包括正向用例、反向用例、安全用例
   - **如果测试文件已存在**：
     - 读取现有测试文件，识别已有用例
     - 对比新旧规范，识别变更点
     - 只针对变更点生成新的测试用例：
       - 新增参数：添加测试新参数的用例
       - 参数类型变化：添加新类型的测试用例
       - 响应结构变化：添加验证新字段的用例
     - 确保新增用例的 `case_name` 不与已有用例重复
     - 确保不修改已有用例的任何内容（参数、断言、验证点）
     - 确保不删除已有用例

6. **生成或更新测试用例 Markdown 文档**（遵守增量原则）
   - **如果文档不存在**：
     - 生成完整的 Markdown 文档（`test_{请求方式}_{接口path}.md`）
   - **如果文档已存在**：
     - **创建增量文件**：生成新的增量 Markdown 文件（`test_{请求方式}_{接口path}_增量_{日期YYYYMMDD}.md`）
     - 增量文件只包含新增用例的描述
     - **原文件保持不变**，不进行任何修改
   - **缩进格式**：所有 Markdown 文件必须使用 Tab 字符（\t）进行缩进，禁止使用空格

**步骤3：批量验证（所有接口处理完成后执行）**

1. **批量运行 Checker 过程**：
   > ⚠️ **【强制要求】此步骤为强制步骤，每次生成或修改 Python 测试文件后必须执行完整的 Checker 流程**
   > 
   > **规范依据**：必须严格遵循 **《Bug识别与管理规范》**（`bug-identification-management` skill）的完整检查流程
   > 
   > **触发条件**：以下任何一种情况都必须执行 Checker 过程：
   > - ✅ 新增测试文件（`test_*.py`）
   > - ✅ 新增测试方法
   > - ✅ 修改测试方法（断言、步骤、验证逻辑）
   > - ✅ 修改预期值（expected_code、expected_message）
   > - ✅ 修改测试数据准备逻辑
   > - ✅ 新增/修改 Markdown 文档（`test_*.md`）
   > 
   > **执行要求**：
   > - ✅ **对于 `test_*.py` 文件**：必须执行**静态检查 + 动态检查（运行测试）**
   > - ✅ **对于 `test_*.md` 文件**：只需执行**静态检查（格式检查）**
   > - ✅ **禁止跳过任何检查步骤**
   > - ✅ **禁止以"环境问题"、"依赖缺失"等理由跳过动态检查**
   
   - 收集所有修改的测试文件路径
   - 对于每个修改的测试文件，**必须严格按照 `bug-identification-management` skill 规范执行完整的检查过程**：
     
     **1.1 基础规范合规检查**（静态检查）
     - pytest规范检查（`test-development-foundation` skill）
     - 用例设计规范检查（`test-case-design` skill）
     - 输出静态检查报告
     
     **1.2 Markdown文档格式检查**（如涉及md文件）
     - 缩进格式检查（必须使用Tab字符，禁止空格）
     - 层级结构检查（用例分类/用例名称/前置条件/步骤/预期结果的层级）
     - 步骤与预期结果1v1对应检查
     - 前置条件格式检查
     - 空行控制检查（用例部分禁止空行）
     - 输出格式检查报告
     
     **1.3 Python代码静态检查**（如涉及py文件）
     - 命名规范检查（文件名、类名、方法名）
     - 装饰器检查（`@allure_author`、`@allure.feature`、`@allure.story`、`@report_case`）
     - 断言格式检查（必须包含失败信息，遵循断言失败回显输出规范）
     - 日志规范检查（使用logger记录关键信息）
     - 输出代码检查报告
     
     **1.4 运行测试用例**（动态检查）
     - **环境检测**：自动检测虚拟环境（优先检测 `.venv`，然后检测 `venv`, `env`, `.env`），如果本地环境缺少依赖，自动切换到虚拟环境运行
     - 执行命令（使用检测到的 pytest 环境，优先使用 `.venv/bin/pytest` 或 `.venv/Scripts/pytest.exe`）：
       ```bash
       .venv/bin/pytest test_cases/{project}/{category}/test_{请求方式}_{接口path}.py -v --tb=short
       ```
     - 捕获测试结果（通过/失败/跳过）
     
     **1.5 分析失败原因**（三步分析法）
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
     
     **1.6 业务限制识别与处理**（如识别到业务限制）🆕
     > ⚠️ **强制要求**：必须执行完整5阶段流程，不得跳过任何步骤
     > 
     > **详细流程请参考**：**《Bug识别与管理规范》**（`bug-identification-management` skill）和 **《业务限制处理规范》**（`bug-identification-management` skill）
     > 
     > **流程概要**：
     > 1. **阶段1：怀疑业务限制** - 检查错误消息、错误码，查看现有规范
     > 2. **阶段2：确认业务限制** - 多次验证、边界测试、对比分析
     > 3. **阶段3：记录业务限制**⚠️ 必须 - 补充到项目特定的业务限制规范（如AMS项目的 `ams-test-object-analysis` skill）
     > 4. **阶段4：应用业务限制**⚠️ 必须 - 更新测试用例（正向用例添加限制检查，反向用例覆盖限制场景）
     > 5. **阶段5：验证业务限制覆盖**⚠️ 必须 - 重新运行测试，验证限制被正确覆盖
     > 
     > **执行检查清单**：每个阶段都有检查点，必须全部完成（见 `bug-identification-management` skill）
     
     **1.7 自动修复**（Category A/C/D）🆕
     - **Category C（测试数据问题）**：必须自动修复
       - 动态获取有效测试数据（如：有足够持仓的用户/产品）
       - 添加数据准备逻辑（如：数据初始化、状态转换）
       - 更新测试用例代码
     - **Category A（设计决策）**：修正预期值（仅限确认的设计决策）
       - 更新Python测试文件（保留原始预期值信息，添加注释说明修正原因）
     - **Category D（时序问题）**：添加等待机制（集成测试）
       - 添加等待逻辑（如：`time.sleep()`、轮询检查）
     - **记录修复内容**：所有修复必须记录到 change_log
     
     **1.8 同步更新 Markdown 文档**（如涉及修复）
     - **必须同时更新原始md文件和增量md文件**（如果存在）
     - 保持测试步骤与预期结果的1v1对应关系
     - **必须使用Tab字符缩进**
     
     **1.9 循环检查判断**🆕
     - 检查是否仍有可自动修复的问题
     - 检查是否达到最大循环次数（默认5次）
     - 如果仍有问题且未达上限：返回步骤1.1继续检查
     - 如果无问题或达上限：继续步骤1.10
     
     **1.10 重新运行验证**
     - 确保所有Category A用例通过（PASSED）
     - 确保所有Category C用例通过（PASSED，数据问题已自动修复）🆕
     - 确保所有Category D用例通过（PASSED，时序问题已自动修复）🆕
     - Category B用例标记为skipped，显示疑似Bug原因
     
     **1.11 生成Checker结果报告**🆕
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

2. **生成统一的处理报告**：
   ```
   多接口处理完成报告：
   
   处理统计：
   - 总接口数量：X
   - 成功处理：Y
   - 失败处理：Z
   - 跳过处理：W（无变更）
   
   成功处理的接口：
   [列出所有成功处理的接口]
   
   失败处理的接口：
   [列出所有失败的接口及失败原因]
   
   Checker 结果：
   [汇总所有接口的 Checker 结果]
   ```

3. **确保所有文件符合项目规范**：
   - 检查所有生成/修改的文件是否符合项目规范
   - 检查代码格式、命名规范、注释规范等

### Checker 过程（测试用例验证和缺陷识别）

> ⚠️ **【强制要求】Checker过程已提取为独立规范，必须严格按照规范执行**
> 
> **规范位置**：**《Bug识别与管理规范》**（`bug-identification-management` skill）
> 
> **触发条件**：以下任何一种情况都必须执行 Checker 过程：
> - ✅ 新增测试文件（`test_*.py`）
> - ✅ 新增测试方法
> - ✅ 修改测试方法（断言、步骤、验证逻辑）
> - ✅ 修改预期值（expected_code、expected_message）
> - ✅ 修改测试数据准备逻辑
> - ✅ 新增/修改 Markdown 文档（`test_*.md`）
> 
> **执行要求**：
> - ✅ **对于 `test_*.py` 文件**：必须执行**静态检查 + 动态检查（运行测试）**
> - ✅ **对于 `test_*.md` 文件**：只需执行**静态检查（格式检查）**
> - ✅ **禁止跳过任何检查步骤**
> - ✅ **禁止以"环境问题"、"依赖缺失"等理由跳过动态检查**

#### 规范引用

本文档的Checker过程完全遵循 `bug-identification-management` skill 规范，包括：

1. **触发条件**：任何对 `test_*.py` 或 `test_*.md` 文件的改动都必须执行Checker
2. **核心原则**：缺陷检测优先、合理怀疑、分类处理（Category A/B/C/D）
3. **检查流程**：基础规范合规检查 → Markdown文档检查 → Python代码检查 → 运行测试 → 自动修复 → 循环检查 → 结果报告
4. **自动修复机制**：对 Category C（测试数据问题）和 Category A（设计决策）必须自动修复 🆕
   - **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回和业务理解智能修复 🆕
5. **循环检查机制**：修复后必须重新执行完整 Checker 流程 🆕
   - **正向用例的 Category C 问题**：不限制循环次数，根据接口返回和业务理解持续调整 🆕
   - **反向用例/其他用例**：直到所有问题解决或达到最大循环次数（默认5次）
6. **结果报告**：必须生成Checker结果报告（包含自动修复统计和循环检查状态）🆕

#### 快速参考

> ⚠️ **重要提醒**：以下内容仅为快速参考，完整流程请严格按照 **《Bug识别与管理规范》**（`bug-identification-management` skill）执行

**执行Checker的命令**：
```bash
# 使用.venv虚拟环境（优先）
.venv/bin/pytest test_cases/{project}/{category}/test_{请求方式}_{接口path}.py -v --tb=short

# 使用本地环境（如果虚拟环境不可用）
pytest test_cases/{project}/{category}/test_{请求方式}_{接口path}.py -v --tb=short
```

**完整Checker流程参考**：
- **主规范**：`bug-identification-management` skill - Checker完整流程和核心原则
- **静态检查**：`bug-identification-management` skill - Markdown格式、Python代码检查
- **动态检查**：`bug-identification-management` skill - 测试运行、三步分析法
- **业务限制处理**：`bug-identification-management` skill - 业务限制识别与处理5阶段流程
- **自动修复**：`bug-identification-management` skill - Category C/A/D 自动修复机制
- **报告生成**：`test-reporting` skill - Checker结果报告格式

**分类处理决策**：

   | 分析结论 | 类别 | 处理方式 | 是否可自动处理 | 是否可自动修复 |
   |---------|------|---------|---------------|---------------|
| 接口行为不符合设计文档 | Category B | 标记为疑似Bug | ❌ 必须人工确认 | ❌ 禁止自动修复 |
   | 测试数据不满足前置条件 | Category C | 修复测试数据 | ✅ 可自动处理 | ✅ **必须自动修复** 🆕 |
| 预期值与确认的设计不符 | Category A | 修正预期值 | ✅ 可自动处理 | ✅ 可自动修复 |
| 时序问题（集成测试） | Category D | 添加等待机制 | ✅ 可自动处理 | ✅ 可自动修复 |

**自动修复与循环检查要求** 🆕：
- ✅ **Category C（测试数据问题）**：必须自动修复（如：动态获取有效数据、添加数据准备逻辑）
  - **正向用例特殊处理**：正向用例的 Category C 问题不限制循环次数，可根据接口返回提示和业务理解持续调整 🆕
  - **反向用例/其他用例**：按常规流程修复，最多5次循环
- ✅ **Category A（设计决策）**：可自动修复（修正预期值）
- ✅ **Category D（时序问题）**：可自动修复（添加等待机制）
- ✅ **修复后必须循环检查**：
  - **正向用例的 Category C 问题**：不限制循环次数，根据接口返回和业务理解智能修复 🆕
  - **反向用例/其他用例**：重新执行完整 Checker 流程，直到所有问题解决或达到最大循环次数（默认5次）
- ❌ **Category B（疑似Bug）**：禁止自动修复，必须人工确认

**业务限制自主识别与处理要求** 🆕：
- ✅ **必须自主执行业务限制识别流程**：在三步分析的第一步.5中合理怀疑业务限制
- ✅ **必须自主记录业务限制**：确认为业务限制后，自动补充到项目特定的业务限制规范（如AMS项目的 `ams-test-object-analysis` skill）
- ✅ **必须自主应用业务限制**：根据规范更新测试用例，添加限制检查逻辑或补充反向用例
- ✅ **必须自主验证业务限制覆盖**：重新运行测试验证限制被正确覆盖
- ❌ **禁止识别到业务限制后不记录到规范**：必须自动补充到项目特定的业务限制规范文件

**正向用例智能修复策略** 🆕：
- ✅ **根据接口返回调整**：分析接口返回的 `code` 和 `message`，识别具体的数据问题，动态调整修复策略
- ✅ **结合业务理解调整**：理解业务规则和上下文，选择最合适的修复方案（动态获取 > 动态创建 > 调整参数 > 添加步骤）
- ✅ **智能终止条件**：仅在测试通过、问题未改善或达到安全上限时终止修复

**完整Checker流程请参考**：**《Bug识别与管理规范》**（`bug-identification-management` skill）

**子规范参考**：
- **静态检查规范**：`bug-identification-management` skill
- **动态检查规范**：`bug-identification-management` skill
- **业务限制处理规范**：`bug-identification-management` skill
- **自动修复规范**：`bug-identification-management` skill
- **报告生成规范**：`test-reporting` skill