# requirement_bug 默认条件

`requirement_id` 是隐藏默认条件，不出现在 schema 字段列表。查询时必须传 `requirementId`，SQL 为 `b.requirement_id::text = ?`，只返回该需求下的缺陷。不使用 `space_id` 做空间隔离。

`bug_seq` 仅用于排序，解析到已有数值列 `b.bug_seq`，避免按展示编号文本排序；不开放该内部序号的筛选和列展示。状态选项与 `bug` 资源共用正式枚举，通过 `/api/query/options?entity=requirement_bug&fieldKey=status` 获取。
