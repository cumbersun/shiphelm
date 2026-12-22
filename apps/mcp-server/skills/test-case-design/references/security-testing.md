## 安全用例设计

### 设计目标

验证接口的安全性，包括认证授权、注入攻击防护、敏感数据保护等。

### 安全用例分类

#### 1. 认证授权测试

```python
# 认证测试用例
authentication_cases = [
    # 未登录访问
    ('安全-未登录访问', None, 1001, 'Not logged in'),
    ('安全-空token访问', '', 1001, 'Not logged in'),
    ('安全-无效token访问', 'invalid_token', 1001, 'Invalid token'),
    ('安全-过期token访问', expired_token, 1001, 'Token expired'),
]

# 授权测试用例
authorization_cases = [
    # 权限不足
    ('安全-普通用户访问管理员接口', normal_user_token, 1003, 'Permission denied'),
    ('安全-访问他人资源', other_user_id, 1003, 'Access denied'),
    ('安全-跨产品访问', other_product_id, 1003, 'Access denied'),
]
```

#### 2. 注入攻击测试

```python
# SQL注入测试用例
sql_injection_cases = [
    # 常见SQL注入模式
    ('安全-SQL注入(单引号)', "' OR '1'='1", -1, None),
    ('安全-SQL注入(注释)', "1; --", -1, None),
    ('安全-SQL注入(UNION)', "1 UNION SELECT * FROM users", -1, None),
    ('安全-SQL注入(DROP)', "1; DROP TABLE users;", -1, None),
    ('安全-SQL注入(分号)', "1; SELECT * FROM users", -1, None),
]

# XSS攻击测试用例
xss_attack_cases = [
    # 常见XSS模式
    ('安全-XSS攻击(script标签)', '<script>alert("xss")</script>', -1, None),
    ('安全-XSS攻击(事件处理)', '<img src=x onerror=alert("xss")>', -1, None),
    ('安全-XSS攻击(编码绕过)', '&#60;script&#62;alert("xss")&#60;/script&#62;', -1, None),
    ('安全-XSS攻击(javascript协议)', 'javascript:alert("xss")', -1, None),
]

# 命令注入测试用例
command_injection_cases = [
    ('安全-命令注入(分号)', '; ls -la', -1, None),
    ('安全-命令注入(管道)', '| cat /etc/passwd', -1, None),
    ('安全-命令注入(反引号)', '`whoami`', -1, None),
    ('安全-命令注入($())', '$(whoami)', -1, None),
]
```

#### 3. 输入验证测试

```python
# 超长输入测试
long_input_cases = [
    ('安全-超长字符串(1KB)', 'A' * 1024, -1, None),
    ('安全-超长字符串(10KB)', 'A' * 10240, -1, None),
    ('安全-超长字符串(1MB)', 'A' * 1048576, -1, None),
]

# 特殊字符测试
special_char_cases = [
    ('安全-特殊字符(空字节)', 'test\x00injection', -1, None),
    ('安全-特殊字符(换行符)', 'test\ninjection', -1, None),
    ('安全-特殊字符(回车符)', 'test\rinjection', -1, None),
    ('安全-特殊字符(制表符)', 'test\tinjection', -1, None),
    ('安全-Unicode字符', 'test\u0000injection', -1, None),
]

# 编码攻击测试
encoding_attack_cases = [
    ('安全-URL编码攻击', '%27%20OR%20%271%27%3D%271', -1, None),
    ('安全-双重URL编码', '%2527%2520OR%2520%25271%2527%253D%25271', -1, None),
    ('安全-Unicode编码攻击', '%u0027%u0020OR%u0020%u00271%u0027%u003D%u00271', -1, None),
]
```

#### 4. 敏感数据保护测试

```python
# 敏感数据测试
sensitive_data_cases = [
    # 验证不应返回敏感信息
    ('安全-错误响应不应包含堆栈信息', invalid_input, verify_no_stack_trace),
    ('安全-错误响应不应包含SQL语句', invalid_input, verify_no_sql_in_response),
    ('安全-响应不应包含密码', valid_input, verify_no_password_in_response),
    ('安全-响应不应包含内部路径', valid_input, verify_no_internal_path),
]
```

### 安全用例设计模板

```python
# ==================== 安全用例 ====================
security_case_param_list = [
    # === 认证授权测试 ===
    ('安全-user_id为None', None, valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    ('安全-user_id为字符串', 'invalid_user', valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    ('安全-user_id为空字符串', '', valid_sub_user_id, valid_key, 1001, 'Not logged in'),
    
    # === 注入攻击测试 ===
    ('安全-SQL注入(单引号闭合)', valid_user_id, valid_sub_user_id, "' OR '1'='1", -1, None),
    ('安全-SQL注入(注释)', valid_user_id, valid_sub_user_id, "1; --", -1, None),
    ('安全-XSS攻击', valid_user_id, valid_sub_user_id, '<script>alert("xss")</script>', -1, None),
    
    # === 超长输入测试 ===
    ('安全-key超长字符串(1000字符)', valid_user_id, valid_sub_user_id, 'A' * 1000, -1, None),
    
    # === 特殊字符测试 ===
    ('安全-sub_user_id包含SQL注入字符', valid_user_id, "1' OR '1'='1", valid_key, -1, None),
]
```

---

