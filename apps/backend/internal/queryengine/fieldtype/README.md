# QueryEngine FieldType 使用说明

本说明用于给后端开发者快速理解 `fieldtype.go` 的职责和使用方式。  
对应实现文件：`apps/backend/internal/queryengine/fieldtype/fieldtype.go`

## 1. 文件定位

`fieldtype.go` 是 QueryEngine 字段类型的单一真源，统一定义：

- `FieldType`：字段基础类型枚举
- `FieldTypeMeta`：字段类型的展示元信息
- `FieldTypeCatalog`：`FieldType -> FieldTypeMeta` 映射

该定义用于支撑：
- 资源字段配置（`Field.DataType`）
- Schema 下发的字段分组/展示文案
- 前端 Query Builder 组件映射（如 `text/enum/user/date`）

## 2. 当前支持类型

| 常量 | 协议值 | 展示名 | 说明 |
|---|---|---|---|
| `FieldText` | `text` | 文本 | 自由文本字段，常用于 `contains/equals` |
| `FieldEnum` | `enum` | 选择 | 枚举字段，常用于 `equals/in` |
| `FieldUser` | `user` | 人员 | 人员维度字段，常用于 `equals/in`，也可按名称匹配启用 `contains/not_contains` |
| `FieldDate` | `date` | 时间 | 时间字段（`2026-07-16`），常用于 `between/gte/lte`，纯字符串比较 |
| `FieldTimestamptz` | `timestamptz` | 时间戳 | 时间戳字段（对应数据库 `timestamptz`，含时区/时分秒），常用于 `between/gte/lte` |
| `FieldRelation` | `relation` | 关系 | 跨实体关系字段，通常需要 JOIN |
| `FieldOther` | `other` | 其他 | 计算/聚合等特殊字段 |

## 3. 代码结构说明

### 3.1 类型枚举

```go
type FieldType string
```

通过常量保证协议值稳定，避免在多处硬编码字符串。

### 3.2 元信息结构

```go
type FieldTypeMeta struct {
    DataType    FieldType
    DisplayName string
    Description string
}
```

用于在 Schema 场景下给前端提供可直接展示的类型信息。

### 3.3 类型目录

```go
var FieldTypeCatalog = map[FieldType]FieldTypeMeta{ ... }
```

作为类型元信息的统一出口，调用层应从这里读取，而不是重复定义。

## 4. 使用建议

- 字段定义时始终使用 `FieldType` 常量（如 `FieldText`），不要直接写 `"text"`。
- Schema 组装时通过 `FieldTypeCatalog[field.DataType]` 获取展示名和说明。
- 新增字段类型时必须同步更新：
  1. `FieldType` 常量
  2. `FieldTypeCatalog`
  3. 前端类型映射与文档（`docs/product/筛选功能/field_type.md`）

## 5. 相关文档

- 产品文档：`docs/product/筛选功能/field_type.md`
- 技术方案：`docs/product/筛选功能/技术方案.md`
- 字段定义示例：`docs/product/筛选功能/requirements.md`

## 6. Requirement `user` 字段（参与角色）

- `entity`: `requirement`
- `key`: `user`
- `dataType`: `FieldUser`
- 当前 capability：`filterable=true`，其余能力为 `false`
- 当前操作符：`contains`、`not_contains`、`equals`
- resolver：`UserPendingResolver`（解析方式待定）