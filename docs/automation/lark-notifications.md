# Lark 自动化通知方案

## 目标与边界

通过一个 Lark 群自定义机器人，把自动化中需要人处理或值得知晓的变化发到群里。MVP 由只读巡检脚本和 systemd user timer 组成，不新增服务端、不启动 Agent。通知只是信息出口，不触发合并 PR、关闭 Issue、修改状态或重跑任务。

“任务”指一个 GitHub Issue 及其唯一关联的 MultiCA Issue；PR 合并代表代码进入 `main`，不代表任务已通过人类 dev 验收或 GitHub Issue 已关闭。

## 事件口径

| 通知 | 唯一事实源与触发口径 | 边界 |
| --- | --- | --- |
| PR 已合并 | GitHub PR `mergedAt` 非空且 `baseRefName == main`；按 PR + `mergedAt` 唯一通知。 | 不把 PR 合并计作 Issue 验收完成。 |
| 任务阻塞 | GitHub Issue 的 `task-blocked` 标签新增事件触发；MultiCA `blocked` 仅补充状态。首次部署记录事件游标，不追发历史通知。 | 不从自然语言评论猜测是否需人介入；`task-failed` 单独不触发。 |
| 无可分派任务 | Dispatcher 没有分派动作且存在被依赖、质量门禁或其他派单门禁拦截的 `task-todo` 候选时，为每个 Issue 写入一个本地事件；同一 Issue、同一原因在 5 分钟内只产生一个事件。 | 完全没有 `task-todo` 候选时不通知；纯并发槽位不足不通知。 |
| 配额等待 | quota-recover 为一个失败 Run 新建等待记录时产生事件；每个 Run 一次。 | 不提供 Provider 剩余额度；计划重试时间不代表 Provider 承诺。 |
| 配额恢复 | 同一 Run 成功触发 `rerun-task` 时通知，含义是恢复 Run 已启动。 | 不误报成任务已完成或已恢复。 |
| 配额等待超时 | quota-recover 达到等待上限并转人工时产生一次升级通知。 | 不把一般失败归因于额度。 |
| 每日摘要 | UTC 自然日内事件数与日终状态数分开展示。 | 不把 PR 合并称为任务完成或验收通过。 |

阻塞事件读取 GitHub Issue Events API 中的标签事件并按 GitHub event ID 去重，不只比较两轮当前标签。每 5 分钟轮询，事件与游标在同一次原子状态写入中持久化。首次部署时以当前事件游标为基线，不补发历史状态。

## 统计定义

每日摘要每天 **09:00 UTC** 发送，统计前一个 UTC 自然日：

- **窗口内发生**：新建 Issue、合并到 main 的 PR、新增 `task-blocked` 事件、配额等待开始/恢复 Run 启动/超时升级次数。每次重新添加 `task-blocked` 都是一个事件。
- **日报生成时仍开放（状态快照）**：发送时刻读取的 `task-todo`、`task-agent-doing`、`task-reviewing`、`task-blocked` 数量，以及 quota-recover 中等待的 Issue/Autopilot 数量。日报于 09:00 UTC 生成，状态数不是前一日 00:00 UTC 的历史快照。
- `task-reviewing` 包含待审查、待合并或待人类 dev 验收；`task-todo` 是待派单，不称为进行中。MVP 不统计“已完成”任务。

## 实现与可靠性

1. Lark 群自定义机器人启用关键词校验，关键词固定为 `ShipHelm`。
2. Webhook URL 放入本机 systemd `EnvironmentFile`，权限 `0600`；不得进仓库、进程参数、日志或通知正文。
3. `scripts/shiphelm/lark-notify.py` 通过 `gh`/MultiCA 只读采集状态，用 Python 标准库 HTTPS 发送。仓库固定为 `cumbersun/shiphelm`。
4. 通知状态、采集游标、outbox 和发送结果保存在 `/data/home/.local/state/shiphelm-lark-notify.json`。发现事件后先将事件与游标原子落盘，再尝试发送。
5. 收到 HTTP 成功且 Lark 业务成功后才标记 sent。失败保留在 outbox 并退避；每轮最多发 20 条，按发生时间先旧后新，不丢弃积压。
6. quota-recover 把等待、恢复尝试和升级事件写入独立目录 `/data/home/.local/state/shiphelm-lark-events/`。通知器发送成功后归档到 `sent/`，不与 quota-recover 共写同一个 JSON。
7. 重启后 pending 事件继续发送。若 Lark 已接收但本机还没记为 sent，重启后可能重复；不承诺 exactly-once。
8. dry-run 预览消息且不推进游标；test-message 发一条不消费事件的测试消息。数据源查询失败时不生成看似完整的日报。

## 消息模板

缺失字段显示“暂不可用”或提示打开链接，不猜测。标题截断为 100 字符。阻塞摘要优先提取 Issue 正文中的 `## 阻塞原因`、`BLOCKER:` 和 `NEEDS_HUMAN:` 字段，再从最新评论补齐缺失字段；不转发整段评论，并对摘要中的常见凭据格式和本机路径做脱敏。

### PR 已合并

```text
✅ PR 已合并到 main
PR: #{{pr_number}} · {{title}}
关联任务: Issue #{{issue_number}}（{{issue_title}}）
合并人: {{merger}}
合并时间: {{merged_at}}
下一步: 代码已进入 main；这不代表人类 dev 验收已完成。
查看 PR: {{pr_url}}
查看任务: {{issue_url}}
```

无唯一关联 Issue 时省略关联任务字段，不猜测关联关系。

### 任务阻塞 / 需要人处理

```text
⚠️ 任务曾进入阻塞阶段
Issue: #{{issue_number}} · {{title}}
发生变化: 进入阻塞
原因摘要: {{BLOCKER_or_open_issue}}
需要补充/决定: {{NEEDS_HUMAN_or_open_issue}}
负责人线索: {{assignee_or_unassigned}}
发现时间: {{event_time}}
查看任务: {{issue_url}}
```

Issue 评论可使用 `BLOCKER: ...` 和 `NEEDS_HUMAN: ...` 两个字段。没有字段时提示打开 Issue 查看。

### 无可分派任务

```text
ℹ️ 当前没有可分派任务
Issue: #{{issue_number}} · {{title}}
拦截原因: {{dispatch_gate_reason}}
发现时间: {{event_time}}
查看任务: {{issue_url}}
```

### 配额等待与恢复

```text
⏳ Agent 暂停，等待额度/限流恢复
任务: Issue #{{issue_number}} · {{title}}
Provider: {{provider}} · Run: {{run_short_id}}
预计最早重试: {{next_retry_at_or_unknown}}
说明: 自动恢复等待不计作代码审查打回。
查看任务: {{issue_url}}
```

```text
🔄 Agent 恢复尝试已启动
任务: Issue #{{issue_number}} · {{title}}
Provider: {{provider}} · Run: {{run_short_id}}
启动时间: {{event_time}}
说明: 恢复 Run 已启动，任务尚未表示完成。
查看任务: {{issue_url}}
```

### 等待超时，转人工处理

```text
🚨 Agent 等待额度/限流超过 {{max_wait_hours}} 小时
任务: Issue #{{issue_number}} · {{title}}
Provider: {{provider}} · 等待开始: {{first_seen_at}}
发生变化: 已转为阻塞（task-blocked）
需要处理: 检查 Provider 可用性或决定是否手动恢复任务。
查看任务: {{issue_url}}
```

### 每日摘要

```text
📊 ShipHelm 自动化日报 · {{date}}（UTC）
统计窗口: {{window_start}}–{{window_end}}

窗口内发生
• 新建任务: {{issues_created}}
• PR 合并到 main: {{prs_merged}}
• 新增阻塞事件: {{blocked_events}}
• 配额等待开始 / 恢复尝试 / 超时转人工: {{quota_waits}} / {{quota_resumes}} / {{quota_escalations}}

日报生成时仍开放（状态快照）
• 待派单（task-todo）: {{todo_open}}
• 执行中（task-agent-doing）: {{doing_open}}
• 待审查、待合并或待人类 dev 验收（task-reviewing）: {{reviewing_open}}
• 阻塞待处理（task-blocked）: {{blocked_open}}
• 额度等待: {{quota_waiting}}

说明: PR 合并不等于人类验收完成；本摘要不统计“已完成”任务。
查看开放任务: {{issues_url}}
```

日报最多列 10 个 Issue/PR 链接，余项显示数量；计数覆盖完整窗口。

## 本机部署

Secret 配置为本机 `~/.config/shiphelm/lark-notify.env` 中的 `LARK_WEBHOOK_URL`。systemd user unit `shiphelm-lark-notify.service/timer` 每 5 分钟执行一次；timer 只有在测试消息成功后才启用。运行状态用 `systemctl --user status/list-timers` 与 journal 查看，日志不包含 Webhook URL。

## 分阶段

1. **MVP**：PR 合并、`task-blocked` 新增、无可分派任务、配额等待/恢复尝试/超时升级、每日摘要；一个机器人、一个脚本、一个 timer、持久 outbox。
2. **后续**：需要 @人员、按钮交互、消息更新/撤回或跨系统审批时，再评估 Lark 应用机器人。
