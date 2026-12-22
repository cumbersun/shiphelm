# QueryEngine Operator 使用说明

本说明用于给后端开发者快速理解和使用 QueryEngine 的 Operator 体系。  
产品/评审语义仍以 `docs/product/筛选功能/operators.md` 为准，本文件聚焦代码落地。

## 1. 定位与边界

- 统一定义操作符枚举：`OperatorType`
- 统一定义操作符元信息：`OperatorMeta`（`operator/displayName/predicate`）
- 统一定义 SQL 构造接口：`Operator.Build(expr, value)`
- 统一定义注册映射：`operatorRegistry`（`OperatorType -> Operator`）

核心实现文件：`apps/backend/internal/queryengine/operator.go`

## 2. 当前支持操作符

| 常量 | 协议值 | 展示名 | 值形态 | SQL 语义（示例） |
|---|---|---|---|---|
| `OpEquals` | `equals` | 等于 | 单值 | `expr = ?` |
| `OpNotEquals` | `not_equals` | 不等于 | 单值 | `expr <> ?` |
| `OpContains` | `contains` | 包含 | 单值字符串 | `expr ILIKE ?` |
| `OpNotContains` | `not_contains` | 不包含 | 单值字符串 | `expr NOT ILIKE ?` |
| `OpIn` | `in` | 存在选项属于 | 数组 | `expr IN (?, ?, ...)` |
| `OpAllNotIn` | `all_not_in` | 全部选项均不属于 | 数组 | `expr NOT IN (?, ?, ...)` |
| `OpBetween` | `between` | 介于 | 长度为 2 的数组 | `expr BETWEEN ? AND ?` |
| `OpGt` | `gt` | 大于 | 单值 | `expr > ?` |
| `OpGte` | `gte` | 大于等于 | 单值 | `expr >= ?` |
| `OpLt` | `lt` | 小于 | 单值 | `expr < ?` |
| `OpLte` | `lte` | 小于等于 | 单值 | `expr <= ?` |
| `OpIsEmpty` | `is_empty` | 为空 | 无值 | `(expr IS NULL OR expr = '')` |
| `OpIsNotEmpty` | `is_not_empty` | 不为空 | 无值 | `(expr IS NOT NULL AND expr <> '')` |

## 3. 使用方式

### 3.1 根据操作符获取实现

```go
op, ok := queryengine.GetOperator(queryengine.OpContains)
if !ok {
    return fmt.Errorf("operator not supported")
}
sqlFrag, args, err := op.Build("r.title", "登录")
```

### 3.2 元信息下发（Schema）

字段能力里应引用 `OperatorMetas` 中的对象，保持 `operator/displayName/predicate` 与后端实现一致。

## 4. 参数校验约束（实现侧）

- `between` 必须是长度为 2 的数组
- `in/all_not_in` 必须是非空数组
- `contains/not_contains` 必须是字符串（可用于 `text` 字段，也可用于按名称匹配的 `user` 字段）
- `is_empty/is_not_empty` 不接受 `value`

## 4.1 Requirement `user` 字段约定

- 字段：`requirement.user`（中文名：参与角色，`FieldUser`）
- 当前允许操作符：`contains`、`not_contains`、`equals`
- 该字段的 resolver 目前为待定占位（`UserPendingResolver`），后续落地时需补齐真实表达式与 JOIN。

> 说明：`operator.go` 已做基础校验，调用层仍应在 AST Validator 做结构化校验，避免错误请求进入 SQL Builder。

## 5. 扩展一个新操作符（标准流程）

1. 新增 `OperatorType` 常量（稳定字符串值）
2. 新增 `OpXxxMeta` 并加入 `OperatorMetas`
3. 实现 `XxxOperator.Build(expr, value)`
4. 注册到 `operatorRegistry`
5. 在字段能力中声明该操作符（`FieldCapability.Operators`）
6. 确保 Schema 正确下发 `operator/displayName/predicate`
7. 补充单测（正常路径、非法参数、边界值）
8. 更新产品文档：`docs/product/筛选功能/operators.md`

## 6. 相关文档

- 产品规范：`docs/product/筛选功能/operators.md`
- 技术方案：`docs/product/筛选功能/技术方案.md`
- 字段定义示例：`docs/product/筛选功能/requirements.md`