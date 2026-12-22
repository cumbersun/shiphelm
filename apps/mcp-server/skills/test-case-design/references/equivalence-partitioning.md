## 等价类划分法

### 定义

等价类划分是一种典型的黑盒测试方法，将所有可能的输入数据划分为若干个等价类，从每个等价类中选取一个代表性的值进行测试。

### 等价类分类

#### 1. 有效等价类（Valid Equivalence Class）

输入数据完全符合程序规格说明，程序应该能正确处理的输入集合。

```python
# 示例：用户ID参数的有效等价类
# 规格：user_id 为正整数，范围 1 ~ 2^32-1

valid_user_id_equivalence_classes = [
    # (等价类描述, 代表值, 说明)
    ('正常用户ID', 2124571987, '典型的有效用户ID'),
    ('最小有效ID', 1, '最小边界内的有效值'),
    ('较大用户ID', 2147483647, '大数值但在有效范围内'),
]
```

#### 2. 无效等价类（Invalid Equivalence Class）

输入数据不符合程序规格说明，程序应该能正确拒绝或处理的输入集合。

```python
# 示例：用户ID参数的无效等价类
invalid_user_id_equivalence_classes = [
    # (等价类描述, 代表值, 预期错误码, 说明)
    ('空值', None, 1001, '未提供user_id'),
    ('空字符串', '', 1001, 'user_id为空字符串'),
    ('零值', 0, -1, 'user_id为0'),
    ('负数', -1, -1, 'user_id为负数'),
    ('非数字字符串', 'abc', 1001, 'user_id为非数字字符串'),
    ('浮点数', 123.45, -1, 'user_id为浮点数'),
    ('超大数值', 2**64, -1, '超出有效范围'),
    ('特殊字符', '!@#$%', 1001, '包含特殊字符'),
]
```

### 等价类划分规则

| 输入条件类型 | 有效等价类 | 无效等价类 |
|-------------|-----------|-----------|
| 取值范围 [a, b] | 一个有效类：a ≤ x ≤ b | 两个无效类：x < a, x > b |
| 特定值集合 {v1, v2, v3} | n个有效类：每个值一个 | 一个无效类：不在集合中的值 |
| 布尔值 | 两个有效类：true, false | 无效类：非布尔值 |
| 字符串格式 | 一个有效类：符合格式 | 多个无效类：各种格式错误 |
| 必填字段 | 一个有效类：有值 | 两个无效类：null, 空字符串 |

### 等价类划分示例

```python
# 接口：GET /api/v1/user/info（**项目特定的接口路径应在项目专属 Skill 中定义**）
# 参数：user_id (必填), related_id (必填), key (必填)（**项目特定的参数名应在项目专属 Skill 中定义**）

# === user_id 等价类划分 ===
user_id_equivalence_classes = {
    'valid': [
        ('有效管理人ID', 2124571987),
    ],
    'invalid': [
        ('None值', None, 1001, 'Not logged in'),
        ('空字符串', '', 1001, 'Not logged in'),
        ('字符串类型', 'invalid', 1001, 'Not logged in'),
        ('零值', 0, 1001, 'Not logged in'),
        ('负数', -1, 1001, 'Not logged in'),
    ]
}

# === sub_user_id 等价类划分 ===
sub_user_id_equivalence_classes = {
    'valid': [
        ('有效子账户ID', 2124608317),
    ],
    'invalid': [
        ('None值', None, -1, 'field "sub_user_id" is not set'),
        ('零值', 0, -1, None),
        ('负数', -1, -1, None),
        ('字符串类型', 'invalid', -1, None),
        ('不存在的ID', 9999999999, -1, None),
    ]
}

# === key 等价类划分 ===
key_equivalence_classes = {
    'valid': [
        ('有效apikey', 'valid_key_from_list'),
    ],
    'invalid': [
        ('None值', None, -1, 'field "key" is not set'),
        ('空字符串', '', -1, None),
        ('不存在的key', 'nonexistent_key', -1, 'Query error'),
        ('格式错误', '!@#$%^', -1, None),
        ('超长字符串', 'A' * 1000, -1, None),
    ]
}
```

---

