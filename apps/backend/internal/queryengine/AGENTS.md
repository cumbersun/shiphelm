# QueryEngine 字段能力约束

遵循仓库根 [AGENTS.md](../../../../AGENTS.md) 与 Backend [AGENTS.md](../../AGENTS.md)。

新增或修改 `sources/<entity>/fields.go` 的字段时必须遵守。`Filterable` 和 `FilterUIVisible` 都要显式写出，不能省略后靠零值。

Go 字段名为 `FilterUIVisible`，JSON 名为 `filterUIVisible`，不要加 `omitempty`。没写时 JSON 会输出 `false`。

## Filterable

后端是否接受筛选。为 `true` 时，这个字段可以出现在 `/api/query/search` 的 `filter` 里。为 `false` 时，查询直接拒绝：`field <key> does not support filter`。

它只表示后端能不能筛。具体允许 `equals`、`in`、`contains` 还是别的，由 `Operators` 决定。`Filterable: true` 但 `Operators` 里没有本次用到的操作符，一样会被拒绝。内部代码复用查询引擎时也走这套校验，例如人员排期用 `id` / `in` 判断需求是否可见，`id` 的 `Operators` 里就必须有 `in`。

## FilterUIVisible

筛选下拉是否展示。前端只把 `filterable == true` 且 `filterUIVisible == true` 的字段放进筛选下拉。缺一个都不展示。

列展示用 `Columnable`，与这个开关无关。

## 两个值的区别

| | `Filterable` | `FilterUIVisible` |
|---|---|---|
| 管什么 | 后端接不接受这段筛选 | 筛选下拉里出不出现 |
| `true` | `/api/query/search` 和内部复用查询可以筛 | 与 `Filterable: true` 同时成立时出现在下拉 |
| `false` | 查询被拒绝 | 下拉不展示 |

两边都要单独设：

- `Filterable: true`、`FilterUIVisible: false`：接口和内部查询仍可筛，筛选下拉不展示。
- `FilterUIVisible: true`、`Filterable: false`：下拉不展示，查询也会被拒绝。

## 编写要求

- 两个开关都显式写成 `true` 或 `false`。未写都是 `false`。
- 改 `Operators` 时核对现有调用，包括查询引擎内部再次发起的 `Search`。拿掉某个操作符前，先确认没有调用方还在用。
