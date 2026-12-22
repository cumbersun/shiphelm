## 数据一致性与准确性校验设计方法

> **重要提示**：数据一致性与准确性校验是**集成测试**和**端到端测试**的核心设计方法，必须重点覆盖。单接口测试主要关注参数验证和异常处理，而集成测试和端到端测试必须关注数据一致性和准确性的完整验证。

> **参考规范**：详细的数据一致性与准确性校验方法参见 `data-validation` skill

### 设计目标

数据一致性与准确性校验旨在验证：
- **数据一致性**：同一数据在不同来源/系统中保持一致
- **数据准确性**：数据计算结果符合业务规则和公式
- **事务一致性**：数据处理在异常场景下仍满足ACID特性
- **业务规则符合性**：数据满足业务约束和规则

### 数据一致性校验设计方法

#### 1. API与API一致性校验

**设计目标**：验证同一指标在不同API返回值中保持一致

**校验场景**：

| 场景 | 说明 | 设计要点 |
|------|------|---------|
| **列表与详情一致** | 列表接口返回的摘要信息应与详情接口返回的对应字段一致 | 必须校验核心业务字段（如净值、份额、余额等） |
| **不同角色查询一致** | 同一数据被不同角色查询时，核心指标应一致 | 必须校验业务核心指标，允许权限相关字段不同 |
| **聚合与明细一致** | 聚合接口的汇总值应等于明细接口的数据之和 | 必须校验聚合计算逻辑的正确性 |

**设计方法**：

```python
# API与API一致性校验用例设计
api_consistency_test_cases = [
    # 场景1：列表与详情一致性
    ('一致性-产品列表与详情净值一致', {
        'step1': '调用产品列表接口，获取产品A的净值',
        'step2': '调用产品详情接口，获取产品A的净值',
        'verify': '列表中的净值 = 详情中的净值',
        'fields': ['net_value'],
    }),
    
    # 场景2：不同角色查询一致性
    ('一致性-管理人查询与投资者查询份额一致', {
        'step1': '管理人角色查询产品持仓，获取份额',
        'step2': '投资者角色查询产品持仓，获取份额',
        'verify': '管理人查询的份额 = 投资者查询的份额',
        'fields': ['total_unit'],
    }),
    
    # 场景3：聚合与明细一致性
    ('一致性-账户总资产与各币种资产之和一致', {
        'step1': '调用账户总资产接口，获取总资产',
        'step2': '调用账户明细接口，获取各币种资产列表',
        'verify': '总资产 = 各币种资产之和',
        'fields': ['total_balance'],
        'aggregate_func': 'sum',
    }),
]

# 实现示例
def test_api_consistency(self, ams_api):
    """API与API一致性校验示例"""
    from common.data_consistency_checker import APIConsistencyChecker
    
    checker = APIConsistencyChecker()
    
    # 步骤1：获取列表数据
    list_response = ams_api.get_product_list()
    assert list_response['code'] == 0
    list_item = list_response['data']['items'][0]
    
    # 步骤2：获取详情数据
    detail_response = ams_api.get_product_detail(list_item['product_id'])
    assert detail_response['code'] == 0
    detail_data = detail_response['data']
    
    # 步骤3：校验一致性
    field_mapping = {
        'net_value': 'net_value',  # 列表字段 -> 详情字段
        'total_amount': 'total_amount',
    }
    results = checker.check_list_detail_consistency(
        list_item=list_item,
        detail_data=detail_data,
        field_mapping=field_mapping
    )
    
    # 步骤4：验证所有字段一致性
    for result in results:
        assert result.is_consistent, \
            f"字段 {result.field_name} 不一致: {result.error_message}"
```

**检查点设计清单**：

- [ ] 是否识别了所有需要校验的API对（列表-详情、聚合-明细等）？
- [ ] 是否识别了每个API对中需要校验的核心字段？
- [ ] 是否考虑了不同角色查询的一致性校验？
- [ ] 是否考虑了聚合值与明细值的一致性校验？
- [ ] 是否使用了 `APIConsistencyChecker` 工具类进行校验？

#### 2. DB与DB一致性校验

**设计目标**：验证同一指标在同一个库的不同表中保持一致，防止多业务协同导致的数据不一致问题

**校验场景**：

| 场景 | 说明 | 设计要点 |
|------|------|---------|
| **跨表指标一致** | 同一业务指标在不同表中应保持一致 | 必须校验核心业务指标（如产品净值、用户份额等） |
| **冗余字段一致** | 为性能优化而冗余的字段应与源数据一致 | 必须校验冗余字段与源字段的一致性 |
| **快照与主表一致** | 快照表的数据应与主表当前状态一致 | 必须校验快照表的实时性 |
| **关联数据一致** | 通过外键关联的数据应保持引用完整性 | 必须校验外键引用的有效性 |

**设计方法**：

```python
# DB与DB一致性校验用例设计
db_consistency_test_cases = [
    # 场景1：跨表指标一致性
    ('一致性-产品净值在product表和product_valuation表中一致', {
        'table1': 'product',
        'table1_field': 'net_value',
        'table1_condition': {'id': product_id},
        'table2': 'product_valuation',
        'table2_field': 'net_value',
        'table2_condition': {'product_id': product_id},
        'field_name': '产品单位净值',
    }),
    
    # 场景2：快照与主表一致性
    ('一致性-投资人持有份额在主表和快照表中一致', {
        'main_table': 'investor_product',
        'main_field': 'total_unit',
        'main_condition': {'user_id': user_id, 'product_id': product_id},
        'snapshot_table': 'investor_snapshot',
        'snapshot_field': 'latest_unit',
        'snapshot_condition': {'user_id': user_id, 'product_id': product_id},
        'field_name': '投资人持有份额',
    }),
    
    # 场景3：引用完整性
    ('一致性-产品持仓的产品ID引用完整性', {
        'source_table': 'investor_product',
        'source_field': 'product_id',
        'source_condition': {'user_id': user_id},
        'target_table': 'product',
        'target_field': 'id',
    }),
]

# 实现示例
def test_db_consistency(self, mysql_handle):
    """DB与DB一致性校验示例"""
    from common.data_consistency_checker import DBConsistencyChecker
    
    checker = DBConsistencyChecker(mysql_handle)
    
    # 步骤1：校验跨表指标一致性
    result = checker.check_cross_table_consistency(
        table1='product',
        table1_condition={'id': product_id},
        table1_field='net_value',
        table2='product_valuation',
        table2_condition={'product_id': product_id},
        table2_field='net_value',
        field_name='产品单位净值'
    )
    assert result.is_consistent, \
        f"跨表一致性校验失败: {result.error_message}"
    
    # 步骤2：校验快照一致性
    result = checker.check_snapshot_consistency(
        main_table='investor_product',
        main_condition={'user_id': user_id, 'product_id': product_id},
        main_field='total_unit',
        snapshot_table='investor_snapshot',
        snapshot_condition={'user_id': user_id, 'product_id': product_id},
        snapshot_field='latest_unit',
        field_name='投资人持有份额'
    )
    assert result.is_consistent, \
        f"快照一致性校验失败: {result.error_message}"
    
    # 步骤3：校验引用完整性
    result = checker.check_reference_integrity(
        source_table='investor_product',
        source_field='product_id',
        source_condition={'user_id': user_id},
        target_table='product',
        target_field='id'
    )
    assert result.is_consistent, \
        f"引用完整性校验失败: {result.error_message}"
```

**检查点设计清单**：

- [ ] 是否识别了所有需要校验的跨表指标？
- [ ] 是否识别了所有冗余字段与源字段的对应关系？
- [ ] 是否识别了所有快照表与主表的对应关系？
- [ ] 是否识别了所有外键引用关系？
- [ ] 是否使用了 `DBConsistencyChecker` 工具类进行校验？
- [ ] 是否遵循了数据库只读原则（仅执行SELECT查询）？

#### 3. API与DB一致性校验

**设计目标**：验证同一指标在API返回值与数据库中保持一致

**校验场景**：

| 场景 | 说明 | 设计要点 |
|------|------|---------|
| **写操作后一致性** | 写操作后，API返回的数据应与数据库中的数据一致 | 必须在校验写操作后立即校验 |
| **查询结果一致性** | 查询接口返回的数据应与数据库中的数据一致 | 必须校验核心业务字段 |
| **状态一致性** | API返回的状态应与数据库中的状态一致 | 必须校验状态字段的一致性 |

**设计方法**：

```python
# API与DB一致性校验用例设计
api_db_consistency_test_cases = [
    # 场景1：写操作后一致性
    ('一致性-创建产品后API与DB数据一致', {
        'operation': 'create_product',
        'operation_params': {'name': '测试产品', 'amount': 1000},
        'api_fields': ['product_id', 'name', 'status', 'total_amount'],
        'db_table': 'product',
        'db_fields': ['id', 'name', 'status', 'total_amount'],
        'field_mapping': {
            'product_id': 'id',
            'name': 'name',
            'status': 'status',
            'total_amount': 'total_amount',
        },
    }),
    
    # 场景2：查询结果一致性
    ('一致性-查询产品详情API与DB数据一致', {
        'query_api': 'get_product_detail',
        'query_params': {'product_id': product_id},
        'api_fields': ['net_value', 'total_amount', 'status'],
        'db_table': 'product',
        'db_condition': {'id': product_id},
        'db_fields': ['net_value', 'total_amount', 'status'],
        'field_mapping': {
            'net_value': 'net_value',
            'total_amount': 'total_amount',
            'status': 'status',
        },
    }),
]

# 实现示例
def test_api_db_consistency(self, ams_api, mysql_handle):
    """API与DB一致性校验示例"""
    from common.data_consistency_checker import APIDBConsistencyChecker
    
    checker = APIDBConsistencyChecker(mysql_handle)
    
    # 步骤1：执行写操作
    create_response = ams_api.create_product(name='测试产品', amount=1000)
    assert create_response['code'] == 0
    product_id = create_response['data']['product_id']
    
    # 步骤2：通过API查询数据
    api_response = ams_api.get_product_detail(product_id)
    assert api_response['code'] == 0
    api_data = api_response['data']
    
    # 步骤3：校验API与DB一致性
    field_mapping = {
        'product_id': 'id',
        'name': 'name',
        'status': 'status',
        'total_amount': 'total_amount',
    }
    results = checker.check_api_db_consistency(
        api_data=api_data,
        table_name='product',
        db_conditions={'id': product_id},
        field_mapping=field_mapping
    )
    
    # 步骤4：验证所有字段一致性
    for result in results:
        assert result.is_consistent, \
            f"字段 {result.field_name} API-DB不一致: {result.error_message}"
```

**检查点设计清单**：

- [ ] 是否在校验写操作后立即校验API与DB一致性？
- [ ] 是否识别了所有需要校验的字段映射关系？
- [ ] 是否考虑了数值类型的精度问题？
- [ ] 是否使用了 `APIDBConsistencyChecker` 工具类进行校验？

#### 4. 事务一致性校验

**设计目标**：确保数据处理在异常场景下仍满足ACID特性

**校验场景**：

| ACID特性 | 说明 | 设计要点 |
|---------|------|---------|
| **A - 原子性** | 操作要么全部成功，要么全部失败 | 异常后检查数据是否完全回滚 |
| **C - 一致性** | 操作前后数据满足业务约束 | 操作后验证业务规则约束 |
| **I - 隔离性** | 并发操作不相互影响 | 并发测试验证数据隔离 |
| **D - 持久性** | 成功的操作永久保存 | 操作后查询验证数据持久化 |

**设计方法**：

```python
# 事务一致性校验用例设计
transaction_consistency_test_cases = [
    # 场景1：原子性校验
    ('事务一致性-申购失败后数据完全回滚', {
        'operation': 'subscribe',
        'operation_params': {'product_id': product_id, 'amount': 1000},
        'failure_point': 'after_freeze',  # 在冻结资金后模拟失败
        'verify_points': [
            'user_balance_rolled_back',  # 用户余额回滚
            'product_balance_unchanged',  # 产品余额未变化
            'order_status_cancelled',  # 订单状态为已取消
        ],
    }),
    
    # 场景2：一致性校验
    ('事务一致性-申购后业务规则约束满足', {
        'operation': 'subscribe',
        'operation_params': {'product_id': product_id, 'amount': 1000},
        'business_rules': [
            'user_balance >= 0',  # 用户余额不能为负
            'product_total_amount >= subscribe_amount',  # 产品总金额应大于等于申购金额
            'user_shares > 0',  # 用户份额应大于0
        ],
    }),
    
    # 场景3：隔离性校验
    ('事务一致性-并发申购数据隔离', {
        'concurrent_operations': [
            {'user_id': user1, 'amount': 1000},
            {'user_id': user2, 'amount': 2000},
        ],
        'verify_points': [
            'no_overselling',  # 无超卖
            'balance_consistency',  # 余额一致性
            'order_integrity',  # 订单完整性
        ],
    }),
    
    # 场景4：持久性校验
    ('事务一致性-申购成功后数据持久化', {
        'operation': 'subscribe',
        'operation_params': {'product_id': product_id, 'amount': 1000},
        'verify_points': [
            'order_persisted',  # 订单已持久化
            'balance_persisted',  # 余额已持久化
            'shares_persisted',  # 份额已持久化
        ],
    }),
]

# 实现示例
def test_transaction_consistency(self, ams_api, mysql_handle):
    """事务一致性校验示例"""
    from common.data_consistency_checker import TransactionConsistencyChecker
    
    checker = TransactionConsistencyChecker(mysql_handle, ams_api)
    
    # 步骤1：记录操作前快照
    pre_snapshot = {
        'user_balance': ams_api.get_user_balance(user_id),
        'product_balance': ams_api.get_product_balance(product_id),
        'user_shares': ams_api.get_user_shares(user_id, product_id),
    }
    
    # 步骤2：执行操作（模拟失败）
    try:
        response = ams_api.subscribe(user_id, product_id, 1000)
        # 模拟失败：在某个点抛出异常
        raise Exception("模拟操作失败")
    except Exception:
        pass
    
    # 步骤3：校验原子性（数据应完全回滚）
    post_snapshot = {
        'user_balance': ams_api.get_user_balance(user_id),
        'product_balance': ams_api.get_product_balance(product_id),
        'user_shares': ams_api.get_user_shares(user_id, product_id),
    }
    
    # 验证数据完全回滚
    assert pre_snapshot['user_balance'] == post_snapshot['user_balance'], \
        "用户余额应完全回滚"
    assert pre_snapshot['product_balance'] == post_snapshot['product_balance'], \
        "产品余额应完全回滚"
    assert pre_snapshot['user_shares'] == post_snapshot['user_shares'], \
        "用户份额应完全回滚"
```

**检查点设计清单**：

- [ ] 是否设计了原子性校验用例（异常后数据回滚）？
- [ ] 是否设计了一致性校验用例（业务规则约束）？
- [ ] 是否设计了隔离性校验用例（并发操作）？
- [ ] 是否设计了持久性校验用例（数据持久化）？
- [ ] 是否使用了 `TransactionConsistencyChecker` 工具类进行校验？

### 数据准确性校验设计方法

#### 1. 聚合值校验

**设计目标**：验证聚合接口的汇总值等于明细数据之和

**设计方法**：

```python
# 聚合值校验用例设计
aggregate_accuracy_test_cases = [
    # 场景1：账户总资产 = 各币种资产之和
    ('准确性-账户总资产等于各币种资产之和', {
        'aggregate_api': 'get_account_total_balance',
        'detail_api': 'get_account_balance_list',
        'aggregate_field': 'total_balance',
        'detail_field': 'balance',
        'aggregate_func': 'sum',
    }),
    
    # 场景2：产品总份额 = 各投资者份额之和
    ('准确性-产品总份额等于各投资者份额之和', {
        'aggregate_api': 'get_product_total_shares',
        'detail_api': 'get_product_investor_list',
        'aggregate_field': 'total_shares',
        'detail_field': 'shares',
        'aggregate_func': 'sum',
    }),
]

# 实现示例
def test_aggregate_accuracy(self, ams_api):
    """聚合值校验示例"""
    from common.data_consistency_checker import APIConsistencyChecker
    
    checker = APIConsistencyChecker()
    
    # 步骤1：获取聚合值
    aggregate_response = ams_api.get_account_total_balance(user_id)
    assert aggregate_response['code'] == 0
    total_balance = aggregate_response['data']['total_balance']
    
    # 步骤2：获取明细数据
    detail_response = ams_api.get_account_balance_list(user_id)
    assert detail_response['code'] == 0
    balance_list = detail_response['data']['items']
    
    # 步骤3：计算明细数据之和
    calculated_total = sum(item['balance'] for item in balance_list)
    
    # 步骤4：校验聚合值与明细之和一致
    result = checker.check_aggregate_detail_consistency(
        aggregate_value=total_balance,
        detail_values=[item['balance'] for item in balance_list],
        field_name='账户总资产',
        aggregate_func=sum
    )
    assert result.is_consistent, \
        f"聚合值校验失败: {result.error_message}"
```

**检查点设计清单**：

- [ ] 是否识别了所有聚合接口与明细接口的对应关系？
- [ ] 是否识别了聚合字段与明细字段的对应关系？
- [ ] 是否考虑了聚合函数（sum、count、avg等）的正确性？
- [ ] 是否使用了 `check_aggregate_detail_consistency` 方法进行校验？

#### 2. 指标计算校验

**设计目标**：验证业务指标的计算公式正确性

**设计方法**：

```python
# 指标计算校验用例设计
calculation_accuracy_test_cases = [
    # 场景1：净值计算准确性
    ('准确性-产品净值计算正确', {
        'formula': 'net_value = total_value / total_shares',
        'verify_fields': {
            'total_value': 'product.total_value',
            'total_shares': 'product.total_shares',
            'net_value': 'product.net_value',
        },
    }),
    
    # 场景2：收益率计算准确性
    ('准确性-产品收益率计算正确', {
        'formula': 'return_rate = (current_value - initial_value) / initial_value * 100',
        'verify_fields': {
            'current_value': 'product.current_value',
            'initial_value': 'product.initial_value',
            'return_rate': 'product.return_rate',
        },
    }),
    
    # 场景3：份额计算准确性
    ('准确性-申购份额计算正确', {
        'formula': 'shares = subscribe_amount / net_value',
        'verify_fields': {
            'subscribe_amount': 'order.amount',
            'net_value': 'product.net_value',
            'shares': 'order.shares',
        },
    }),
]

# 实现示例
def test_calculation_accuracy(self, ams_api, mysql_handle):
    """指标计算校验示例"""
    from decimal import Decimal
    
    # 步骤1：获取计算所需的数据
    product_data = ams_api.get_product_detail(product_id)['data']
    total_value = Decimal(str(product_data['total_value']))
    total_shares = Decimal(str(product_data['total_shares']))
    net_value = Decimal(str(product_data['net_value']))
    
    # 步骤2：根据公式计算预期值
    expected_net_value = total_value / total_shares
    
    # 步骤3：校验计算准确性（允许精度误差）
    precision = Decimal('0.00000001')
    diff = abs(net_value - expected_net_value)
    assert diff <= precision, \
        f"净值计算不准确: 期望 {expected_net_value}，实际 {net_value}，差异 {diff}"
```

**检查点设计清单**：

- [ ] 是否识别了所有需要校验的业务指标计算公式？
- [ ] 是否识别了公式中涉及的所有字段？
- [ ] 是否考虑了数值精度问题？
- [ ] 是否验证了计算公式的正确性？

#### 3. 业务公式校验

**设计目标**：验证业务规则和公式的正确性

**设计方法**：

```python
# 业务公式校验用例设计
business_formula_test_cases = [
    # 场景1：总量守恒公式
    ('准确性-申购后资金总量守恒', {
        'formula': 'total_before = total_after',
        'verify_points': [
            'user_balance_before + product_balance_before',
            'user_balance_after + product_balance_after',
        ],
    }),
    
    # 场景2：份额分配公式
    ('准确性-产品总份额等于各投资者份额之和', {
        'formula': 'product_total_shares = sum(investor_shares)',
        'verify_points': [
            'product.total_shares',
            'sum(investor_product.total_unit)',
        ],
    }),
    
    # 场景3：收益分配公式
    ('准确性-产品总收益等于各投资者收益之和', {
        'formula': 'product_total_return = sum(investor_return)',
        'verify_points': [
            'product.total_return',
            'sum(investor_product.total_return)',
        ],
    }),
]

# 实现示例
def test_business_formula(self, ams_api, mysql_handle):
    """业务公式校验示例"""
    from decimal import Decimal
    
    # 步骤1：记录操作前总量
    pre_user_balance = Decimal(str(ams_api.get_user_balance(user_id)))
    pre_product_balance = Decimal(str(ams_api.get_product_balance(product_id)))
    total_before = pre_user_balance + pre_product_balance
    
    # 步骤2：执行申购操作
    subscribe_amount = Decimal('1000.00')
    response = ams_api.subscribe(user_id, product_id, subscribe_amount)
    assert response['code'] == 0
    
    # 步骤3：记录操作后总量
    post_user_balance = Decimal(str(ams_api.get_user_balance(user_id)))
    post_product_balance = Decimal(str(ams_api.get_product_balance(product_id)))
    total_after = post_user_balance + post_product_balance
    
    # 步骤4：校验总量守恒
    assert total_before == total_after, \
        f"资金总量不守恒: 操作前 {total_before}，操作后 {total_after}"
```

**检查点设计清单**：

- [ ] 是否识别了所有需要校验的业务公式？
- [ ] 是否识别了公式中涉及的所有数据源？
- [ ] 是否考虑了操作前后的数据变化？
- [ ] 是否验证了业务公式的正确性？

### 校验检查点设计原则

#### 1. 操作前快照原则

**原则**：在执行写操作前，必须记录操作前的数据快照

```python
# 操作前快照设计模板
def test_with_snapshot(self, ams_api, mysql_handle):
    """带快照的测试用例模板"""
    
    # === 步骤1：记录操作前快照 ===
    pre_snapshot = {
        'user_balance': ams_api.get_user_balance(user_id),
        'product_balance': ams_api.get_product_balance(product_id),
        'user_shares': ams_api.get_user_shares(user_id, product_id),
        'order_count': ams_api.get_order_count(user_id, product_id),
    }
    logger.info(f"操作前快照: {pre_snapshot}")
    
    # === 步骤2：执行写操作 ===
    response = ams_api.subscribe(user_id, product_id, 1000)
    assert response['code'] == 0
    
    # === 步骤3：记录操作后状态 ===
    post_snapshot = {
        'user_balance': ams_api.get_user_balance(user_id),
        'product_balance': ams_api.get_product_balance(product_id),
        'user_shares': ams_api.get_user_shares(user_id, product_id),
        'order_count': ams_api.get_order_count(user_id, product_id),
    }
    logger.info(f"操作后状态: {post_snapshot}")
    
    # === 步骤4：校验数据变化 ===
    assert pre_snapshot['user_balance'] - post_snapshot['user_balance'] == 1000, \
        "用户余额应减少1000"
    assert post_snapshot['product_balance'] - pre_snapshot['product_balance'] == 1000, \
        "产品余额应增加1000"
    assert post_snapshot['user_shares'] > pre_snapshot['user_shares'], \
        "用户份额应增加"
    assert post_snapshot['order_count'] == pre_snapshot['order_count'] + 1, \
        "订单数量应增加1"
```

#### 2. 多维度验证原则

**原则**：从多个维度验证数据一致性和准确性

```python
# 多维度验证设计模板
def test_multi_dimension_verification(self, ams_api, mysql_handle):
    """多维度验证测试用例模板"""
    from common.data_consistency_checker import (
        APIConsistencyChecker,
        DBConsistencyChecker,
        APIDBConsistencyChecker
    )
    
    # === 维度1：API与API一致性 ===
    api_checker = APIConsistencyChecker()
    list_data = ams_api.get_product_list()['data']['items'][0]
    detail_data = ams_api.get_product_detail(list_data['product_id'])['data']
    api_results = api_checker.check_list_detail_consistency(
        list_item=list_data,
        detail_data=detail_data,
        field_mapping={'net_value': 'net_value'}
    )
    for r in api_results:
        assert r.is_consistent, f"API一致性失败: {r.error_message}"
    
    # === 维度2：API与DB一致性 ===
    db_checker = APIDBConsistencyChecker(mysql_handle)
    db_results = db_checker.check_api_db_consistency(
        api_data=detail_data,
        table_name='product',
        db_conditions={'id': list_data['product_id']},
        field_mapping={'net_value': 'net_value'}
    )
    for r in db_results:
        assert r.is_consistent, f"API-DB一致性失败: {r.error_message}"
    
    # === 维度3：DB与DB一致性 ===
    cross_db_checker = DBConsistencyChecker(mysql_handle)
    cross_db_result = cross_db_checker.check_cross_table_consistency(
        table1='product',
        table1_condition={'id': list_data['product_id']},
        table1_field='net_value',
        table2='product_valuation',
        table2_condition={'product_id': list_data['product_id']},
        table2_field='net_value',
        field_name='产品净值'
    )
    assert cross_db_result.is_consistent, \
        f"DB一致性失败: {cross_db_result.error_message}"
```

#### 3. 关键检查点原则

**原则**：必须在校验关键业务操作后立即校验数据一致性和准确性

**关键检查点清单**：

- [ ] **写操作后**：必须立即校验API与DB一致性
- [ ] **状态变更后**：必须校验状态字段的一致性
- [ ] **金额变化后**：必须校验金额计算的准确性
- [ ] **份额变化后**：必须校验份额计算的准确性
- [ ] **聚合查询后**：必须校验聚合值与明细值的一致性
- [ ] **异常恢复后**：必须校验数据回滚的完整性

### 数据一致性与准确性校验检查清单

#### 设计前检查

- [ ] 是否识别了所有需要校验的数据一致性场景？
- [ ] 是否识别了所有需要校验的数据准确性场景？
- [ ] 是否参考了 `data-validation` skill 规范？

#### API与API一致性检查

- [ ] 是否设计了列表与详情一致性校验用例？
- [ ] 是否设计了不同角色查询一致性校验用例？
- [ ] 是否设计了聚合与明细一致性校验用例？
- [ ] 是否识别了所有需要校验的核心字段？

#### DB与DB一致性检查

- [ ] 是否设计了跨表指标一致性校验用例？
- [ ] 是否设计了冗余字段一致性校验用例？
- [ ] 是否设计了快照与主表一致性校验用例？
- [ ] 是否设计了引用完整性校验用例？

#### API与DB一致性检查

- [ ] 是否设计了写操作后一致性校验用例？
- [ ] 是否设计了查询结果一致性校验用例？
- [ ] 是否设计了状态一致性校验用例？
- [ ] 是否识别了所有字段映射关系？

#### 事务一致性检查

- [ ] 是否设计了原子性校验用例？
- [ ] 是否设计了一致性校验用例？
- [ ] 是否设计了隔离性校验用例？
- [ ] 是否设计了持久性校验用例？

#### 数据准确性检查

- [ ] 是否设计了聚合值校验用例？
- [ ] 是否设计了指标计算校验用例？
- [ ] 是否设计了业务公式校验用例？
- [ ] 是否识别了所有计算公式？

#### 校验实现检查

- [ ] 是否使用了 `APIConsistencyChecker` 工具类？
- [ ] 是否使用了 `DBConsistencyChecker` 工具类？
- [ ] 是否使用了 `APIDBConsistencyChecker` 工具类？
- [ ] 是否使用了 `TransactionConsistencyChecker` 工具类？
- [ ] 是否遵循了数据库只读原则？

#### 检查点设计检查

- [ ] 是否在操作前记录了数据快照？
- [ ] 是否在操作后立即校验数据一致性？
- [ ] 是否从多个维度验证了数据一致性？
- [ ] 是否在校验关键业务操作后立即校验？

---

