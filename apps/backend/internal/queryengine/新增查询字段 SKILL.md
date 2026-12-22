# QueryEngine 新增字段技能说明（AI 执行版）

使用 `新增查询字段 SKILL.md` 为 `entity=<资源>` 新增字段：`key=<字段key>`、`displayName=<中文名>`、`dataType=<类型>`、`resolver=<解析方式>`、`operators=<操作符列表>`、`valueProvider=<endpoint+optionMapping(可选)>`。请按技能文档步骤仅在 `queryengine` 内部同步更新相关代码与 README，并输出变更文件清单与一致性校验结果。

## 1. 目标
本技能用于指导 AI 在 QueryEngine 中新增一个可筛选字段，并保证当前目录内代码定义与说明文档保持自洽。

本技能默认涉及以下文件（按当前目录结构）：
- `resource.go`
- `field.go`
- `resolver.go`
- `operator/operator.go`
- `fieldtype/fieldtype.go`
- `sources/requirement/fields.go`
- `sources/requirement/resover.go`
- `operator/README.md`
- `fieldtype/README.md`

适用场景：
- 新增 `requirement/requirement_bug/project/bug/work_item` 的查询字段
- 为已有字段补充/调整操作符
- 为候选值驱动字段补充 `ValueProvider`

---

## 2. 输入（AI 执行前必须拿到）
新增字段任务至少需要以下输入：

| 输入项 | 必填 | 说明 |
|---|---|---|
| `entity` | 是 | 资源标识，如 `requirement` |
| `key` | 是 | 字段唯一标识，如 `priority` |
| `displayName` | 是 | 字段中文名，如“优先级” |
| `dataType` | 是 | 字段类型，如 `text/enum/user/date/relation/other` |
| `resolver` | 是 | 字段取值方式（直列/JOIN/聚合） |
| `capability` | 是 | `filterable/filterUIVisible/sortable/groupable/aggregatable` |
| `operators` | 是 | 操作符元信息列表（`operator/displayName/predicate`） |
| `valueProvider` | 否 | 需要候选值列表时必填（`endpoint + optionMapping`） |

---

## 3. AI 执行步骤（标准顺序）

1. **更新资源字段定义**
   - 在 `sources/<entity>/fields.go` 中新增字段定义。
   - 保持字段结构一致，特别是 `ValueProvider`、`FieldCapability`、`Operators`。
   - `Filterable` 与 `FilterUIVisible` 按 [`AGENTS.md`](./AGENTS.md) 显式设置，不能省略。

2. **更新 resolver 定义**
   - 若是直列字段，优先复用 `queryengine.DirectColumnResolver`（定义在 `resolver.go`）。
   - 若是 JOIN/聚合字段，在 `sources/<entity>/resover.go` 增加专属 resolver 实现。
   - 保证 `ResolveContext.ResourceAlias` 的使用一致，避免硬编码别名不可复用。

3. **操作符并集检查**
   - 检查 `operator/operator.go` 是否已有所需操作符。
   - 若缺失，补齐：
     - `OperatorType`
     - `OpXxxMeta`
     - `OperatorMetas` 映射
     - `XxxOperator.Build` 实现
     - `operatorRegistry` 注册
     - 参数校验约束

4. **字段类型检查**
   - 若 `dataType` 已存在于 `fieldtype/fieldtype.go`，直接复用。
   - 若新增类型，必须在 `FieldType` 与 `FieldTypeCatalog` 中补齐条目。

5. **公共模型检查**
   - 确认字段使用的公共定义来自：
     - `field.go`（`Field`、`FieldCapability`、`ValueProvider`）
     - `resource.go`（`Resource`）
     - `resolver.go`（`FieldResolver`、`ResolvedField`、基础 resolver）
   - 禁止在 `sources/<entity>` 里重复定义同名公共结构。

6. **说明文档同步**
   - 如果新增/调整操作符，更新 `operator/README.md`。
   - 如果新增/调整字段类型，更新 `fieldtype/README.md`。

---

## 4. 输出（AI 必须给出的结果）
AI 完成后必须输出：

1. **变更文件列表**
   - 修改了哪些代码/README 文件

2. **新增字段摘要**
   - 字段 `entity/key/displayName/dataType`
   - resolver 说明（直列/专属）
   - capability 配置
   - operators 列表
   - valueProvider（如有）

3. **一致性确认**
   - 是否已完成 `sources`、`operator`、`fieldtype`、公共模型定义的同步
   - 若未完成，必须明确缺失项

---

## 5. 校验清单（AI 自检）
- [ ] `key` 在同一 `entity` 内唯一
- [ ] `operators` 均来自 `operator.OperatorMeta` 单一真源
- [ ] `ValueProvider.OptionMapping` 与目标接口响应结构对齐
- [ ] `Resolver` 返回的 `Expression/Joins` 可执行且别名一致
- [ ] 无重复公共定义（`Field/Resource/Resolver` 只在公共文件维护）
- [ ] 新增操作符已在 `operatorRegistry` 注册

---

## 6. 禁忌项
- 不要只改 `fields.go`，必须检查关联 `resolver/operator/fieldtype`。
- 不要新增未定义操作符后直接使用。
- 不要让调用方猜候选值结构；需要候选值时必须给 `OptionMapping`。
- 不要在 `sources/<entity>` 重复定义公共结构，避免分叉。
- 不要引入与现有命名冲突的同义字段（如同语义重复 key）。