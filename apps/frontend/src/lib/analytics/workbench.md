# 工作台事件口径

使用已有 `reportCollectRequest` 链路；工作台业务通过 `reportWorkbenchEvent` 附加事件信封。不会新增采集 SDK 或重复自动页面访问。公共字段：`event` 为事件名，`page=workbench`，`module=codrive_workbench`，`action` 见下表，`role` 为当前用户 `roles` 排序后用逗号连接（无角色为 `unknown`），`ts` 为毫秒 Unix 整数。

| 事件名（均以 codrive_ 开头） | action | 额外字段与触发口径 |
| --- | --- | --- |
| board_expose | expose | 数据就绪且看板页签/浏览器页面可见时记录 `lane_counts`、`active_filter`；进入、切回看板或成功刷新重新记录，普通渲染及乐观缓存变更不重复；统计使用服务端 column.count，不用当前已加载卡片数 |
| tab_switch | switch | 实际切换工作看板/待回复消息，`from_tab/to_tab=board/mentions`；点击当前页签不重复 |
| message_item_click | click | 点击待回复消息；`message_type=objectType`，`remind_type=type`（当前为 mention），不上传消息正文 |
| filter_select | select | 选择快捷筛选，`filter_key` 为生效的筛选key；取消当前项回到 all |
| card_click | click | 点击卡片打开入口，`lane` 使用卡片当前status；不把编辑排期/标题当作卡片点击 |
| requirement_title_click | click | 点击需求分组标题，`req_title` 为标题；限200字符，允许标题中的问号等普通字符，不采集正文 |
| detail_open | open | URL实际选中并挂载详情时，`entity_type`、`task_kind`、`target`、`lane`；任务先完成类型确认，失败不报详情打开；同一详情刷新不重复，关闭再开重新记录；target为requirement_drawer/task_drawer/bug_drawer/project_drawer/feedback_page；不适用或来源未知的task_kind/lane为空字符串 |
| abee_open | open | 仅工作台页面上从悬浮球打开Abee时，`entry=fab`；现有待回复消息没有Abee入口，不新增UI或伪造message_tab事件 |
| abee_feedback | feedback | 工作台打开详情里的任务进展建议赞/踩；`feedback=up/down`，`entity_type`，`insight_type`使用origin.type，缺失回退task_progress；取消已有反馈不计赞/踩，不重复点击进行中请求 |
| abee_comment_send_result | send_success | 工作台详情中@Abee的用户评论/回复成功落库；`entity_type`，不上传评论内容；跳过创建的编辑后续流不重复，不代表Abee回复生成成功 |
| schedule_update_result | update_success | 看板排期接口成功后；`entity_type`、`schedule_state=scheduled/unscheduled`，存在开始/结束日期即scheduled；乐观更新和失败不报成功 |
| card_drag_start | drag_start | 有效拖拽开始；`entity_type`、`task_kind`、`from_lane` |
| card_drag_drop_result | drop_success | 跨泳道接口成功后，记录`entity_type`、`task_kind`、`from_lane`、`to_lane`、`changed=true`、`reorder_only=false`；原泳道放下为false/false；取消、非法目标和接口失败不报成功。现有看板未实现同泳道排序，不虚构reorder_only=true |

`lane_counts` 仅允许 `pending/in_progress/pending_review/completed` 四个键，值为非负安全整数，缺失或非法值归零。字段保持对象类型，不转JSON字符串，不将其他业务对象送入采集器。

Abee/activity是公共组件，仅在实际工作台路径 `/` 归入本工作台漏斗；其他页面的相同行为不冒充工作台事件。现有全局Agent事件保留，它与工作台事件是不同事件名，不能相加当作同一漏斗。

验证采集方法见 [使用指南](./README.md#怎么确认上报成功)。自动化测试隔离SDK与接口，不向真实平台制造测试事件；SDK接收并不代表平台入库。
