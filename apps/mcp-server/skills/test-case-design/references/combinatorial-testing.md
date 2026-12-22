## 组合测试设计

### 设计目标

测试多个参数组合时的交互效果，发现单参数测试无法发现的缺陷。

### 组合测试方法

#### 1. 全组合测试（Exhaustive Testing）

适用于参数较少、取值范围较小的情况。

```python
# 全组合示例
# 参数 A: [a1, a2]
# 参数 B: [b1, b2]
# 参数 C: [c1, c2]
# 全组合: 2 * 2 * 2 = 8 个测试用例

full_combination_cases = [
    ('组合-a1+b1+c1', a1, b1, c1),
    ('组合-a1+b1+c2', a1, b1, c2),
    ('组合-a1+b2+c1', a1, b2, c1),
    ('组合-a1+b2+c2', a1, b2, c2),
    ('组合-a2+b1+c1', a2, b1, c1),
    ('组合-a2+b1+c2', a2, b1, c2),
    ('组合-a2+b2+c1', a2, b2, c1),
    ('组合-a2+b2+c2', a2, b2, c2),
]
```

#### 2. 成对组合测试（Pairwise Testing）

当参数较多时，使用成对组合减少测试用例数量，同时保证任意两个参数的组合都被测试到。

```python
# 成对组合示例
# 参数 A: [a1, a2, a3]
# 参数 B: [b1, b2, b3]
# 参数 C: [c1, c2, c3]
# 全组合: 3 * 3 * 3 = 27 个
# 成对组合: 约 9 个（覆盖所有两两组合）

pairwise_combination_cases = [
    ('组合-a1+b1+c1', a1, b1, c1),
    ('组合-a1+b2+c2', a1, b2, c2),
    ('组合-a1+b3+c3', a1, b3, c3),
    ('组合-a2+b1+c2', a2, b1, c2),
    ('组合-a2+b2+c3', a2, b2, c3),
    ('组合-a2+b3+c1', a2, b3, c1),
    ('组合-a3+b1+c3', a3, b1, c3),
    ('组合-a3+b2+c1', a3, b2, c1),
    ('组合-a3+b3+c2', a3, b3, c2),
]
```

#### 3. 正交表测试

使用正交表进行参数组合，保证均匀覆盖。

```python
# 正交表 L9(3^4) 示例
# 4个参数，每个参数3个取值，使用9个测试用例

orthogonal_array_L9 = [
    # A, B, C, D
    (1, 1, 1, 1),
    (1, 2, 2, 2),
    (1, 3, 3, 3),
    (2, 1, 2, 3),
    (2, 2, 3, 1),
    (2, 3, 1, 2),
    (3, 1, 3, 2),
    (3, 2, 1, 3),
    (3, 3, 2, 1),
]
```

### 组合测试示例

```python
# 接口：GET /api/v1/resource/list（**项目特定的接口路径应在项目专属 Skill 中定义**）
# 参数：status (active/inactive), type (type1/type2), page (1-100), size (10/20/50)（**项目特定的参数值应在项目专属 Skill 中定义**）

# 关键参数组合（状态 x 类型）
status_type_combinations = [
    # status x type 的所有组合
    ('查询运行中现货产品', 'running', 'spot'),
    ('查询运行中合约产品', 'running', 'futures'),
    ('查询清退中现货产品', 'stopping', 'spot'),
    ('查询清退中合约产品', 'stopping', 'futures'),
    ('查询已终止现货产品', 'stopped', 'spot'),
    ('查询已终止合约产品', 'stopped', 'futures'),
]

# 分页参数组合（page x size 的边界值组合）
pagination_combinations = [
    ('分页-首页+最小页大小', 1, 10),
    ('分页-首页+最大页大小', 1, 50),
    ('分页-末页+最小页大小', last_page, 10),
    ('分页-末页+最大页大小', last_page, 50),
]

    # 完整组合生成函数
def generate_combination_test_cases():
    """生成组合测试用例"""
    cases = []
    
    for status, type_ in [('running', 'spot'), ('running', 'futures'), 
                          ('stopping', 'spot'), ('stopping', 'futures'),
                          ('stopped', 'spot'), ('stopped', 'futures')]:
        for page, size in [(1, 10), (1, 50), (5, 20)]:
            case_name = f'组合-{status}_{type_}_page{page}_size{size}'
            cases.append((case_name, status, type_, page, size, 0))
    
    return cases
```

---

