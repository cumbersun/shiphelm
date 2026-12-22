# Gateway Conversation Durable Store

`store` 是本地 CLI 会话的 SQLite 事实源。它固定使用 WAL、`synchronous=FULL`、外键和单 writer goroutine，原子维护 Run 元数据、活动进程账本、累计 seq 与未 ACK Outbox。

- 平台只使用不透明 `workspace_ref`；绝对路径仅保存在本数据库。
- terminal Event 与活动账本删除在同一事务内完成。
- 累计 ACK 与 Outbox 范围删除在同一事务内完成。
- 启动先执行 `quick_check`，损坏数据库不会被自动删除或重建。
- Provider 凭证和 Gateway device token 不得写入本数据库。
