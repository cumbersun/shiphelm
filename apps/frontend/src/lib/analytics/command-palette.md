# CmdK 全局搜索埋点

统计 ⌘K 全局搜索（`CommandPalette`）的使用情况。事件常量为 `COMMAND_PALETTE_EVENTS`（[commandPalette.ts](./events/commandPalette.ts)），上报逻辑集中在 [useCommandPaletteAnalytics.ts](../../components/command-palette/useCommandPaletteAnalytics.ts)。通用规则与公共属性见 [README](./README.md)。

## 会话

一次打开到关闭是一个会话。每次打开生成新的 `session_id`，同一会话内的搜索和操作事件都带这个值。重复按 ⌘K 关闭后再打开，算新会话。

## 事件

### `codrive_cmdk_open`：打开 CmdK

每次面板从关闭变为打开时记录一次。

| 属性 | 类型 | 说明 |
| --- | --- | --- |
| `session_id` | 字符串 | 本次会话标识 |
| `source` | 字符串 | `shortcut`：⌘K 快捷键；`sidebar`：侧栏「搜索」按钮 |

### `codrive_cmdk_search_result`：远程搜索返回

`/api/global-search` 实际请求结束后记录一次，覆盖成功与失败。以下情况不记录：

- 关键词为空，且没有状态、优先级、人员筛选（只选了范围的浏览）。
- 命中 15 秒缓存，没有发出新请求。
- 防抖期间被新输入取消的请求。
- 当前对象识别、收藏补全等内部查询。

| 属性 | 类型 | 说明 |
| --- | --- | --- |
| `session_id` | 字符串 | 本次会话标识 |
| `search_status` | 字符串 | `success`：所有来源都返回；`partial_fail`：部分来源失败；`all_fail`：请求失败，或所有来源都失败 |
| `result_count` | 数字 | 接口返回的业务对象数（需求、任务、BUG、项目、视图），不含本地页面和快捷操作；请求失败时为 0 |
| `unavailable_count` | 数字 | 失败的来源数（`unavailableSources` 的长度）；请求失败时为 0 |
| `scope` | 字符串 | `all`：混合搜索；其他值为限定范围，如 `requirement`、`task`、`bug`、`project`、`query_view`、`resource_calendar_view` |
| `keyword_length` | 数字 | 关键词长度。不上报关键词原文 |
| `filter_count` | 数字 | 状态、优先级、人员筛选条件的总数 |
| `mode` | 字符串 | `search`：普通搜索；`command_target`：`/` 命令选目标时的搜索 |

混合搜索后端并发查 5 个来源（projects、requirements、bugs、tasks、views），限定范围只查 1 个。失败来源数达到该数量时，记为 `all_fail`。

### `codrive_cmdk_action_result`：完成一次操作

操作有明确结果时记录，成功和失败都记。

| `action_type` | 触发时机 | 能否失败 |
| --- | --- | --- |
| `open` | 打开搜索结果、收藏、最近访问或页面（含 `/` 命令里的「打开」「新标签页打开」） | 否 |
| `create` | 点击「新建需求」「新建 BUG」并跳转 | 否 |
| `view_all` | 点击「查看更多」，跳转到完整列表 | 否 |
| `copy` | 复制链接、编号、标题或引用 | 是，剪贴板写入失败 |
| `favorite` | 收藏或取消收藏 | 是，接口失败 |
| `switch_space` | 通过 `/` 命令切换到另一个空间 | 否 |

以下操作不记录：

- 选择搜索范围、筛选条件。
- 使用「我的任务」等预设筛选。
- 点击禁用项。
- 选择当前已在的空间。

| 属性 | 类型 | 说明 |
| --- | --- | --- |
| `session_id` | 字符串 | 本次会话标识 |
| `action_type` | 字符串 | 见上表 |
| `result` | 字符串 | `success` / `fail` |
| `elapsed_ms` | 数字 | 从打开 CmdK 到本次操作完成的毫秒数 |
| `is_first_success` | 布尔 | 是否是本会话第一次成功操作。失败的操作始终为 `false` |
| `target_type` | 字符串 | 操作对象类型，如 `requirement`、`task`、`page`、`space`、`create_requirement`；无对象时不传 |
| `new_tab` | 布尔 | 仅 `open`、`create` 有：是否在新标签页打开 |
| `with_keyword` | 布尔 | 操作时输入框是否有关键词。`false` 表示从首页的收藏、最近访问或快捷操作直接进入 |

## 指标口径

| 优先级 | 指标 | 计算方式 |
| --- | --- | --- |
| P0 | 周使用渗透率 | 本周 `codrive_cmdk_open` 去重 `user_id` 数 ÷ 本周 `codrive_page_view` 去重 `user_id` 数（`is_login=Y`） |
| P0 | 有效操作会话率 | `codrive_cmdk_action_result` 中 `result=success` 的去重 `session_id` 数 ÷ `codrive_cmdk_open` 的去重 `session_id` 数 |
| P0 | 搜索零结果率 | `codrive_cmdk_search_result` 中 `search_status=success` 且 `result_count=0` 的次数 ÷ `search_status=success` 的次数 |
| P1 | 首次有效操作耗时 | `codrive_cmdk_action_result` 中 `is_first_success=true` 的 `elapsed_ms`，统计 P50、P95 |
| P1 | 搜索异常率 | `codrive_cmdk_search_result` 中 `search_status` 为 `partial_fail`、`all_fail` 的次数 ÷ 全部次数；两种状态分别展示 |

说明：

- 渗透率的分母用 `codrive_page_view` 近似「可使用该功能的活跃人数」。CmdK 挂在全局布局上，登录后访问任意页面都能使用。
- 零结果率只看业务对象。混合搜索时，本地页面和快捷操作仍可能出现在列表里，但不计入 `result_count`。
- 零结果率和异常率可按 `scope`、`mode`、`filter_count` 拆分。例如只看普通搜索时，筛选 `mode=search`。
- 首次有效操作耗时包含用户输入和思考的时间，不等于接口耗时。

## 验证方法

1. 本地启动前端，打开控制台调试日志，筛选 `[埋点]`。
2. 按 ⌘K 打开，确认出现 `codrive_cmdk_open`，且 `source=shortcut`。点击侧栏「搜索」打开，确认 `source=sidebar`。
3. 输入关键词并等待结果，确认出现一条 `codrive_cmdk_search_result`。继续输入，每次返回都会再记一条；删回之前的关键词命中缓存，不会重复记录。
4. 回车打开一个结果，确认出现 `codrive_cmdk_action_result`，且 `action_type=open`、`is_first_success=true`、`elapsed_ms` 有值。
5. 再次打开 CmdK，确认 `session_id` 已经变化。
