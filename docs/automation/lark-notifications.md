# Lark 自动化通知方案

## 目标

用最少组件把 ShipHelm 自动化中需要人知道的结果发到一个 Lark 群。首版采用 **Lark 群自定义机器人 + 本机 Python 巡检脚本 + systemd user timer**：不建 Lark 应用、不申请额外权限、不新增服务端。脚本只读 GitHub 和 MultiCA 状态，命中事件后向机器人 Webhook 发一条消息。

这是通知通道，不改变现有状态机，也不允许通过 Lark 消息自动合并 PR、关闭 Issue 或重跑任务。

## 通知场景

| 场景 | 触发条件（单一事实来源） | 消息内容 | 首版策略 |
| --- | --- | --- | --- |
| PR 合并 | GitHub PR 从非 `MERGED` 变成 `MERGED`，目标分支为 `main` | PR/Issue 编号、标题、合并人、链接 | 通知每个新合并 PR；不把普通 PR 更新当成事件 |
| 任务阻塞 | MultiCA Issue 首次进入 `blocked`，或 GitHub Issue 新增 `task-blocked` | Issue 编号、标题、最近的阻塞说明、链接 | 按 Issue + 状态变更去重；从 `blocked` 恢复后再次阻塞可再通知 |
| 需要用户介入 | 任务进入 `blocked` 且最近评论/交接说明标识 `NEEDS_HUMAN`，或 `task-blocked` | 需要决策/补充的事项、负责人线索、Issue 链接 | 首版与 blocked 共用一条通知，避免双发；后续若要区别“普通失败”和“等用户答复”，统一使用明确标记 |
| Agent 5h 限额 | `multica-quota-recover` 识别到 provider 额度/限流失败，或等待超过 6 小时升级 blocked | provider、受影响任务数、预计下次重试时间（可解析时）、恢复/升级状态 | 进入等待时发一次，恢复时发一次，6h 升级时再发一次；不声称能读到精确剩余额度 |
| 每日任务统计 | 每日固定时间汇总 GitHub/MultiCA 当日状态变化 | 新建/派发、进行中、审查中、合并、阻塞、额度等待数量及链接 | 发一条摘要；只统计能从 API/CLI 状态可靠得到的数据，未确认闭环的任务不计为完成 |

## 最小实现

1. 在目标 Lark 群创建一个自定义机器人，启用关键词校验（例如固定关键词 `ShipHelm`）。
2. 在 Instabox 用户级 systemd 服务的 `EnvironmentFile` 中保存机器人 Webhook URL 和校验关键词；文件权限设为 `0600`，不进仓库、不出现在命令行、日志或通知正文。
3. 新增一个 `scripts/shiphelm/lark-notify.py`：通过现有 `gh` 与 `multica` CLI 拉取状态，执行只读比较并调用标准库 HTTPS 客户端发送 Lark 消息。不新增 Python 包或常驻进程。
4. 每 5 分钟运行一次增量巡检；同一脚本按 UTC 日界线发送每日摘要。巡检状态保存在 `/data/home/.local/state/shiphelm-lark-notify.json`，用原子写入和锁避免并发/重复发送。
5. 通知失败时保留待发送事件并记录脱敏错误，下一轮重试；消息成功后才推进对应游标。设置单轮数量上限，避免恢复后刷屏。

PR 合并和任务状态直接从 GitHub/MultiCA 读取，不需要再改 GitHub webhook 或 Cloudflare Worker。配额事件最好复用 `multica-quota-recover.py` 已识别的 failed Run 与等待状态；第一版巡检直接读取现有状态，避免把通知失败耦合进恢复逻辑。每日统计与事件通知共用一个 Webhook 和一个状态文件。

## 去重与可靠性约束

- 事件键使用稳定 ID：合并为 `repo + pr_number + mergedAt`；状态变化为 `issue_id + state + transition_time`；额度为 `provider + run_id + event_type`。
- 每日摘要按 `UTC 日期` 唯一发送。若业务希望按本地日历日统计，部署时显式配置时区，不从机器默认值猜测。
- 先成功发出消息，再确认事件已发送。Webhook 超时可能造成重复，消息带事件时间和对象链接，重复影响可识别；不宣称跨 Lark 的 exactly-once。
- Webhook 返回非成功或 Lark 返回业务错误时不推进游标；限速/网络错误走退避，达到上限后保留事件并在本机日志中提示。
- 只发摘要、编号和公开可访问链接，不发送 Issue/PR 正文、评论原文、凭据、内部路径或执行日志。

## 运行与验证边界

- systemd timer 与现有 `multica-quota-recover.timer` 同级，复用用户服务环境和机器生命周期；巡检脚本不启动 Agent，不消耗模型额度。
- GitHub 查询显式指定仓库 `cumbersun/shiphelm`；MultiCA 查询使用现有 workspace/project 配置。
- 首次部署先用 dry-run 输出待发送事件，再用单条测试消息验证机器人；之后开启 timer。dry-run 不读取或显示 Webhook Secret。
- 监控用 `systemctl --user status/list-timers` 和 journal；脚本日志只记录事件 ID、发送结果与脱敏错误。

## 尚需确定的产品口径

- Lark 目标群和每日摘要发送时间/时区。
- “需要用户介入”是否统一由 MultiCA `blocked` 表达；建议首版统一处理，避免靠自然语言猜测。
- 每日统计的统计窗口。建议按配置时区的自然日，列出“新增、合并、阻塞、仍进行中”，避免把 PR merged 误认为 Issue 已验收完成。

## 分阶段

1. **MVP**：PR 合并、blocked/需用户、额度进入等待/恢复/超时升级、每日摘要；一个机器人、一个脚本、一个 timer。
2. **后续**：若需要 @具体人员、按钮交互、消息更新/撤回或跨系统审批，再评估 Lark 应用机器人；这些能力不属于最简单首版。
