# Query Engine 导航

## 核心职责

统一查询平台：为 `/api/query/search`、`/api/query/groups`、视图元数据提供 entity 字段解析、运算符、列字典与多数据源聚合（requirement、requirement_bug、schedule、project 等）。

## 关键文件与入口 (Files & Entrypoints)

- [`resource.go`](./resource.go) / [`field.go`](./field.go) — 实体与字段注册
- [`column_dicts.go`](./column_dicts.go) — 列展示字典
- [`field_resolver.go`](./field_resolver.go) / [`column_display_resolver.go`](./column_display_resolver.go) — 字段解析与展示
- [`operator/`](./operator/) — 比较、包含、空值等运算符
- [`fieldtype/`](./fieldtype/) — 字段类型（日期、枚举、用户等）
- [`columnresolver/`](./columnresolver/) — 按 entity 的列解析（如 `requirement.go`）
- [`sources/`](./sources/) — 各 entity 数据源与 SQL 组装（含 `requirement_bug`：需求内缺陷，默认条件为 `requirement_id`）
- [`新增查询字段 SKILL.md`](./新增查询字段%20SKILL.md) — 扩展字段的操作指引
- [`AGENTS.md`](./AGENTS.md) — `Filterable` 与 `FilterUIVisible` 的约束，改字段必须遵守

## 典型业务调用链 / 全栈映射 (Flow / Mapping)

```text
POST /api/query/search { entity, filters, columns }
  → logic/query_* → queryengine.Execute
  → sources/<entity> + columnresolver
  → PostgreSQL → 行集 + 显示字段

POST /api/query/groups → 分组聚合
GET  /api/query/schema|options → 前端筛选项与列配置
```

前端：`project-space` 需求列表、资源日历（`entity=schedule`）、工作台。Logic 入口：`logic/query_view_*.go`。上级：[`../../entry.md`](../../entry.md)

## 视图组合分组（2026-10-22）

视图通过 `GET /api/query/schema?entity=requirement&viewGrouping=true` 获取关联分组投影，普通实体 Schema 保持原样。`sources/requirement/view_group_fields.go` 提供关联任务（需求下工作项）、BUG、项目字段，`ViewGroupProjection` 只用于分组，不扩展查询列和普通筛选。

`logic/query_view_grouping.go` 使用相关子查询对属性取值去重聚合，避免 JOIN 放大后同一需求落入多个组；关联 BUG/项目的默认范围、软删除和权限与原查询同源。`query_groups_logic.go` 支持最多三级树，`query_groups_sort.go` 逐级排序。组合模式与旧普通分组分离，不改变生产实体既有多值筛选语义。

需求状态排序复用已有的状态映射，不新增映射或数据迁移，不改变展示、筛选与分组逻辑。`current_visible_node` 仅在排序时按固定流程排列：新建 → 设计中 → 待评审 → 排期中 → 开发中 → 测试中 → 预发测试中 → 发布中 → 已完成 → 已终止。降序反转整套状态，因此已终止、已完成排在最前。自定义状态升序位于发布中之后、已完成之前，降序随整套序号一起反转；空值在两种方向均排最后。视图方向文案为「升序 / 降序」，请求仍为 asc / desc。

### 名称与编号筛选

需求和临时任务的名称使用 `WorkItemTitleResolver`：包含/不包含及排序沿用名称与编号组合；等于/不等于同时兼容纯名称和历史保存的名称+编号精确值，空值只检查名称。普通 UUID 字段仍只用于 ID 集合，不追加文本运算符。反馈业务线和当前处理人保持专用 resolver/值选择器，不能仅按 FieldText 批量覆盖。

### 数字筛选

项目需求数、项目周期和任务估分提供九项数字比较；计算字段保留 `other`，任务估分保留已有 `number`。查询入口按字段类型与比较能力校验单值和范围：允许有限数字及历史数字字符串，区间含两端且最小值不得大于最大值。空值只判断 NULL，0 不为空；计数子查询无关联时返回 0，软删除条件保持原范围。不等于仍不包含 NULL。数值始终作为 SQL 参数绑定，类型或区间不合法时在构建 SQL 前返回错误。

### 日期与时间筛选

`date` 与 `timestamptz` 分开处理：日期按平台既有固定 UTC+8 自然日转换，精确 ISO 时间按原时间点比较。时间字段的纯日期上界覆盖完整结束日（`< 次日零点`），精确 ISO 上界保持包含端点，旧视图不自动改写。无时区日期时间按产品 UTC+8 解释，不依赖数据库会话时区。日期/时间范围拒绝缺失、无效或倒置边界；相同日期和相同时间点有效。空值只判断 NULL，操作符 key 保持稳定。


单选、人员和关联字段使用 `equals/not_equals/in/all_not_in/is_empty/is_not_empty`。比较值传 ID/枚举 value；单值与非空数组分别校验，数组去重，空值比较不带 value。多人员否定使用相关 NOT EXISTS，不按 JOIN 展开行逐条排除。普通枚举否定不自动包含 NULL；原有 nullable 字段继续沿用含 NULL 规则。

集合字段额外提供 `contains_all`（包含全部目标，可有额外值）、`not_contains_all`（至少缺少一个目标）和 `set_equals`（有效集合完全一致，忽略顺序及重复）。目标必须是非空数组，空集合使用 `is_empty`。支持需求/BUG 标签、BUG 客户端、需求涉及角色、需求参与人及角色人员、BUG 处理人、反馈当前处理人、项目/需求协作业务线。新操作符仅由这些字段的 Schema capability 暴露，标量字段不支持。相关子查询内按有效值 COUNT DISTINCT，重复绑定不放大结果；任一命中/全部不命中使用 EXISTS/NOT EXISTS。过滤前排除作用域内软删除关联/目标。客户端 CSV 按完整 token 比较，空白/空 token 不计入集合；涉及角色沿用 OWNER/PARTICIPANT 与活动角色口径。旧标签 equals 数组继续是任一命中，不改成集合相等；反馈旧姓名条件继续兼容。


## 具名关联子项筛选（2026-10-23，7A）

`sources/related` 为需求注册 `related_bugs`、项目注册 `related_requirements`，仅 Filterable。Schema 的 `related: {entity, fields}` 声明白名单子字段；`any/none/all` 的叶子 `value` 是子实体普通条件或 AND/OR AST，不接受请求提供 SQL、表或关联路径，不递归开放关系。`is_empty/is_not_empty` 不带 value。

`logic/query_related_filter.go` 复用目标资源默认空间/软删/权限，单个 EXISTS 内编译完整子条件。ALL 要求可见集合非空，并用 `(P) IS NOT TRUE` 检查反例；NONE 对空集合为真。相关条件在 search/groups 共用，派生子表隔离父子固定 SQL 别名，避免列表倍增。现有 MCP 只透传原查询接口，不新增状态或路由。首批边界与测试见根目录 `docs/plans/query-view-related-filter-assessment-2026-10-23.md`。


## 任务关联筛选（2026-10-23，7B）

`sources/related/tasks.go` 声明需求 `workflow_tasks` 与 BUG `repair_tasks`，目标仅为工作项表中的 requirement / bug 类型。BUG 使用绑定表，解除绑定即不再参与；两类任务都排除软删并通过 `Definition.OwnerScope` 继承所属需求/BUG 的既有空间和读取条件。`Definition.Joins` 只由服务端注册，客户端不能改变关系路径。

子字段直接读取 `wi` 的名称、状态、经办人、创建人、数值工期及六项时间；专用状态选项在 `enums/workflow_task.go`。`workflow_task` 仅是子字段/选项命名，不新增顶级查询数据源，不复用含父项投影的旧 `WorkItemResource` 或独立 `missions`。EXISTS 保持同一任务作用域，重复绑定不会放大父行；ALL 保持有效集合非空。


## 节点与聚合排期筛选（2026-10-23，7C）

`sources/related/nodes.go` 为需求注册筛选专用 `related_nodes`，目标为 requirement_nodes，并继承所属需求的默认空间/读取条件。节点状态、节点负责人及同节点任务的排期 MIN/MAX/有效人员去重集合可在同一子条件作用域组合；所有未删除节点与所有未删除任务类型均按已确认口径纳入。任务须与节点同属一个需求。

`nodeScheduleUsersResolver` 实现 FilterSQLResolver，存在/排除/集合比较均针对整节点的有效人员集合；已删或无法解析用户不影响任务日期参与 MIN/MAX。没有任务/日期不会移除节点，ALL 保持非空有效节点集并正确处理 NULL。原 node_schedules 展示字段与节点自身计划字段不改写；节点状态枚举通过 `entity=requirement_node&fieldKey=status` 获取。实现与测试见根目录 `docs/plans/query-view-node-schedule-filter-scope-2026-10-23.md`。


## 反馈与同类关联筛选（2026-10-24，7D）

`sources/related/links.go` 为 feedback 注册 `linked_requirements/linked_bugs`，为 requirement 注册 `related_requirements`，为 project 注册 `related_projects`。同类关系取双向直接邻居，排除自身与已删关系；EXISTS 保持逻辑集合语义，不递归。项目的“下属需求”与“关联项目”保持独立字段。

反馈链接必须符合 suggestion→requirement / issue→bug、目标列互斥、source existing/created、有效链接与同反馈空间。BUG 自身空间优先，历史缺失回退所属需求空间。源反馈在外层鉴权，目标使用共用编译器的请求空间和既有目标读取条件；关闭/挂起反馈仍保留读取关系。所有量词共用同一有效集合，ALL 仍非空且检查 NULL 反例。不新增 relation_type 或递归子字段。详细边界与实库验证见 `docs/plans/query-view-feedback-peer-filter-scope-2026-10-24.md`。

### 富文本描述筛选（1B.2）

`RichTextResolver` 对需求/BUG 描述在 WHERE 内执行正文归一化，支持包含、不包含和空值判断，原 HTML 展示不变；BUG 历史 HTML 等于/不等于继续兼容。实体字典通过 `go generate` 重建。完整口径与验证见 [1B.2](../../../../docs/plans/query-view-rich-text-filter-scope-2026-10-26.md)。

## 需求属性查询

需求列表与自定义需求查询视图共用以下 Schema 字段，均支持列展示、筛选、排序与分组：

| 字段 key | 展示名 | 行数据路径 |
| --- | --- | --- |
| `info_review_requirement_type` | 分类 | `infoReviewRequirementType` |
| `info_review_complexity` | 复杂度 | `infoReviewComplexity` |
| `info_review_client_types` | 所属端 | `infoReviewClientTypes` |
| `info_review_sites` | 所属站点 | `infoReviewSites` |
| `review_result` | 评审结果 | `reviewResult` |

分类使用需求已保存的信息属性，不使用 `requirements.requirement_type`（PRODUCT/QUICK_OPT）。
复杂度按 L1–L4 排序；需求管理默认列表在优先级后展示复杂度。系统列表首次升级时，已有列配置即使未勾选复杂度也会补勾一次；其他列选择、顺序、宽度和筛选等设置保留，升级后主动隐藏复杂度仍可持久化。自定义保存视图不强制补列。
所属端与所属站点的多值字段按元素筛选和分组，一条需求可进入多个组；否定条件表示没有任何匹配元素，NULL/空数组支持空值筛选，排序时空值置后。
评审结果由可见 REVIEW 阶段的外审任务汇总：任一有效任务失败则为 `failed`，全部可见节点都有任务且全部通过才为 `passed`，否则为 `unreviewed`；跳过节点不读取残留任务且不能使整条需求被视为全部通过。隐藏、已删除、AI 审查与非外审任务不计入。
列表批量响应、筛选与分组复用 `sources/requirement/review_result.go` 的只读投影，不写入需求表或改变生命周期。
