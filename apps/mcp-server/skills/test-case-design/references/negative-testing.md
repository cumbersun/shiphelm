## 反向用例设计

### 设计目标

验证接口能够正确处理异常输入，返回适当的错误信息，不会导致系统崩溃或数据异常。

### 业务限制考虑 🆕

> **重要**：在设计反向用例时，必须考虑项目特定的业务限制规范（如AMS项目的 `ams-test-object-analysis` skill）中定义的业务限制。

**业务限制识别与处理完整流程**：

> ⚠️ **在 Checker 过程中识别到业务限制时，必须执行完整5阶段流程**：
> 
> **详细流程请参考**：《AMS测试用例Checker规范》（`ams_test_checker.mdc`）第7.4.1节
> 
> **流程概要**：
> 1. **阶段1：怀疑业务限制** - 在自查自纠过程中，检查错误消息是否包含限制关键词，查看现有规范
> 2. **阶段2：确认业务限制** - 多次验证、边界测试、对比分析，确认是否为业务限制
> 3. **阶段3：记录业务限制**⚠️ 必须 - 补充到项目特定的业务限制规范（如AMS项目的 `ams-test-object-analysis` skill）（按照规范模板）
> 4. **阶段4：应用业务限制**⚠️ 必须 - 更新测试用例（正向用例添加限制检查，反向用例覆盖限制场景）
> 5. **阶段5：验证业务限制覆盖**⚠️ 必须 - 重新运行测试，验证限制被正确覆盖
> 
> **执行检查清单**：每个阶段都有检查点，必须全部完成（见 `ams_test_checker.mdc` 第7.4.1节）

**业务限制测试要点**：
- ✅ **识别业务限制**：参考项目特定的业务限制规范（如AMS项目的 `ams-test-object-analysis` skill），识别接口相关的业务限制
- ✅ **覆盖限制场景**：反向用例必须覆盖所有业务限制场景，验证限制的正确性
- ✅ **验证限制有效性**：确保限制是有效的，不满足限制条件的应不被限制
- ✅ **边界条件验证**：验证限制的边界条件和例外情况（如果有）
- ✅ **规范一致性**：测试用例中的错误码和消息必须与规范记录一致

**业务限制测试示例**：
```python
# 示例：产品分红方式修改限制
# 限制：不允许从 dividend_type=2 改为 dividend_type=1
# 参考：项目特定的业务限制规范（如AMS项目的 `ams-test-object-analysis` skill）- CONSTRAINT-PRODUCT-DIVIDEND-TYPE-001

negative_param_list = [
    # 业务限制场景：不允许从2改为1
    ('修改产品信息-反向-不允许从现金分红或红利再投改为现金分红', manager_uid, product_id, 
     # 前置条件：当前分红方式为2，尝试改为1
     # 预期：返回错误码10002，错误消息"Invalid parameter"
     1, 10002, 'Invalid parameter'),
]
```

### 反向用例分类

#### 1. 无效值测试

```python
# 无效值测试用例
invalid_value_cases = [
    # None/空值
    ('反向-{参数名}为None', None, -1, 'field "{参数名}" is not set'),
    ('反向-{参数名}为空字符串', '', -1, 'field "{参数名}" is required'),
    
    # 类型错误
    ('反向-{参数名}为字符串(应为整数)', 'abc', -1, 'invalid type'),
    ('反向-{参数名}为浮点数(应为整数)', 123.45, -1, 'invalid type'),
    ('反向-{参数名}为数组(应为字符串)', ['a', 'b'], -1, 'invalid type'),
    ('反向-{参数名}为对象(应为字符串)', {'key': 'value'}, -1, 'invalid type'),
    
    # 格式错误
    ('反向-{参数名}格式不正确', 'invalid_format', -1, 'invalid format'),
    
    # 范围错误
    ('反向-{参数名}超出范围(过大)', 9999999999, -1, 'out of range'),
    ('反向-{参数名}超出范围(过小)', -1, -1, 'out of range'),
    
    # 不存在的值
    ('反向-{参数名}不存在', 'nonexistent', -1, 'not found'),
]
```

#### 2. 缺失必填字段测试

```python
# 缺失必填字段测试用例
missing_required_field_cases = [
    # 单个字段缺失
    ('反向-缺少user_id', {'sub_user_id': 123, 'key': 'abc'}, -1, 'user_id is required'),
    ('反向-缺少sub_user_id', {'user_id': 123, 'key': 'abc'}, -1, 'sub_user_id is required'),
    ('反向-缺少key', {'user_id': 123, 'sub_user_id': 456}, -1, 'key is required'),
    
    # 多个字段缺失
    ('反向-缺少多个必填字段', {'user_id': 123}, -1, None),
    
    # 全部字段缺失
    ('反向-无任何参数', {}, -1, None),
]
```

#### 3. 格式错误测试

```python
# 格式错误测试用例
format_error_cases = [
    # 日期格式
    ('反向-日期格式错误(无分隔符)', '20240101', -1, 'invalid date format'),
    ('反向-日期格式错误(错误分隔符)', '2024/01/01', -1, 'invalid date format'),
    ('反向-日期格式错误(不完整)', '2024-01', -1, 'invalid date format'),
    ('反向-日期无效(月份超出)', '2024-13-01', -1, 'invalid date'),
    ('反向-日期无效(日期超出)', '2024-01-32', -1, 'invalid date'),
    
    # 邮箱格式
    ('反向-邮箱格式错误(无@符号)', 'invalidemail.com', -1, 'invalid email'),
    ('反向-邮箱格式错误(无域名)', 'invalid@', -1, 'invalid email'),
    
    # UUID格式
    ('反向-UUID格式错误', 'not-a-uuid', -1, 'invalid uuid'),
    
    # JSON格式
    ('反向-JSON格式错误', '{invalid json}', -1, 'invalid json'),
]
```

#### 4. 类型错误测试

```python
# 类型错误测试矩阵
# 针对每种期望类型，测试其他类型的输入

type_error_test_matrix = {
    # 期望整数类型
    'integer_field': [
        ('类型错误-字符串', 'abc', -1),
        ('类型错误-浮点数', 123.45, -1),
        ('类型错误-布尔值', True, -1),
        ('类型错误-数组', [1, 2, 3], -1),
        ('类型错误-对象', {'key': 'value'}, -1),
        ('类型错误-null', None, -1),
    ],
    # 期望字符串类型
    'string_field': [
        ('类型错误-整数', 123, -1),
        ('类型错误-浮点数', 123.45, -1),
        ('类型错误-布尔值', True, -1),
        ('类型错误-数组', ['a', 'b'], -1),
        ('类型错误-对象', {'key': 'value'}, -1),
        ('类型错误-null', None, -1),
    ],
    # 期望布尔类型
    'boolean_field': [
        ('类型错误-字符串', 'true', -1),
        ('类型错误-整数', 1, -1),
        ('类型错误-字符串false', 'false', -1),
    ],
    # 期望数组类型
    'array_field': [
        ('类型错误-字符串', 'not an array', -1),
        ('类型错误-整数', 123, -1),
        ('类型错误-对象', {'key': 'value'}, -1),
    ],
}
```

### 反向用例设计模板

```python
# ==================== 反向用例 ====================
negative_case_param_list = [
    # === 无效值测试 ===
    # user_id 无效值
    ('反向-user_id为None', None, valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    ('反向-user_id为空字符串', '', valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    ('反向-user_id为负数', -1, valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    ('反向-user_id为零', 0, valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    ('反向-user_id为字符串', 'invalid', valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    
    # sub_user_id 无效值
    ('反向-sub_user_id为None', valid_user_id, None, valid_key, -1, 'field "sub_user_id" is not set'),
    ('反向-sub_user_id为负数', valid_user_id, -1, valid_key, -1, None),
    ('反向-sub_user_id为零', valid_user_id, 0, valid_key, -1, None),
    ('反向-sub_user_id为字符串', valid_user_id, 'invalid', valid_key, -1, None),
    ('反向-sub_user_id不存在', valid_user_id, 9999999999, valid_key, -1, None),
    
    # key 无效值
    ('反向-key为None', valid_user_id, valid_sub_user_id, None, -1, 'field "key" is not set'),
    ('反向-key为空字符串', valid_user_id, valid_sub_user_id, '', -1, None),
    ('反向-key不存在', valid_user_id, valid_sub_user_id, 'nonexistent', -1, 'Query error'),
    
    # === 边界值测试 ===
    ('反向-key超长字符串', valid_user_id, valid_sub_user_id, 'A' * 1000, -1, None),
]
```

---

