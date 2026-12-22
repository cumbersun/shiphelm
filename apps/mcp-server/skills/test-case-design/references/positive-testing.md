## 正向用例设计

### 设计目标

验证接口在正常输入条件下能够正确处理请求并返回预期结果。

### 设计方法

#### 1. 语义正确性验证

确保接口按照规格说明正确处理业务逻辑。

```python
# 正向用例设计模板
positive_test_cases = [
    # (用例名称, 参数..., expected_code, expected_message)
    
    # 基本功能验证
    ('{接口功能}-有效参数', valid_params, 0, 'ok'),
    
    # 可选参数验证
    ('{接口功能}-仅必填参数', required_params_only, 0, 'ok'),
    ('{接口功能}-全部参数', all_params, 0, 'ok'),
    
    # 默认值验证
    ('{接口功能}-使用默认值', params_with_defaults, 0, 'ok'),
]
```

#### 2. 枚举值组合覆盖

对于枚举类型参数，需要覆盖所有有效枚举值。

```python
# 枚举参数覆盖示例
# 参数 status: ['running', 'stopping', 'stopped']
# 参数 type: ['spot', 'futures', 'unified']

enum_coverage_cases = [
    # status 枚举覆盖
    ('查询运行中产品', {'status': 'running'}, 0),
    ('查询清退中产品', {'status': 'stopping'}, 0),
    ('查询已终止产品', {'status': 'stopped'}, 0),
    
    # type 枚举覆盖
    ('查询现货产品', {'type': 'spot'}, 0),
    ('查询合约产品', {'type': 'futures'}, 0),
    ('查询统一账户产品', {'type': 'unified'}, 0),
]
```

#### 3. 业务场景覆盖

根据实际业务场景设计测试用例。

```python
# 业务场景覆盖示例
business_scenario_cases = [
    # 角色权限场景
    ('管理人查询自己的产品', manager_query_own, 0),
    ('管理人查询子账户信息', manager_query_sub, 0),
    
    # 数据状态场景
    ('查询有数据的产品', product_with_data, 0),
    ('查询空数据的产品', product_empty, 0),
    
    # 分页场景
    ('分页查询-第一页', {'page': 1, 'size': 10}, 0),
    ('分页查询-最后一页', {'page': last_page, 'size': 10}, 0),
]
```

### 正向用例验证要点

```python
def verify_positive_response(response, case_name):
    """正向用例验证要点"""
    
    # 1. 验证状态码
    assert response['code'] == 0, f"期望code=0，实际为{response.get('code')}"
    
    # 2. 验证消息
    assert response['message'] == 'ok', f"期望message='ok'，实际为'{response.get('message')}'"
    
    # 3. 验证数据存在
    assert response['data'] is not None, "响应data字段不应为空"
    
    # 4. 验证数据结构（根据接口定义）
    data = response['data']
    required_fields = ['field1', 'field2', 'field3']
    for field in required_fields:
        assert field in data, f"响应数据应包含{field}字段"
    
    # 5. 验证数据类型
    assert isinstance(data['field1'], str), "field1应为字符串类型"
    assert isinstance(data['field2'], int), "field2应为整数类型"
    
    # 6. 验证业务逻辑（根据具体业务）
    # 例如：验证返回的数据与请求参数一致
```

---

