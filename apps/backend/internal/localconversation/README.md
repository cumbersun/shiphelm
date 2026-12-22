# Local Conversation Backend Domain

本模块实现本地 CLI 会话的 PostgreSQL 领域核心。

## 文件

- `state_machine.go`：冻结的 Run 合法转换、终态与同会话 active-slot 判定。
- `events.go`：`run_id + seq` Event hash、连续累计 ACK 与 lifecycle/session/terminal 投影。
- `repository.go`：所有 Conversation 查询强制 `user_id`，Message+Run 原子事务、state_version CAS、Event 持久化后 ACK、90 天 Event 小批清理。
- `*_test.go`：状态机、migration、私有查询、事务回滚、幂等重试、CAS、Event 投影与 ACK 测试。

Schema 位于 `apps/backend/sql/migrations/add_local_cli_conversation_v1.sql`。应用代码不得使用 AutoMigrate。

## 不变量

- `dispatched|running|running_unconfirmed|stopping` 每个 Conversation 最多一个，由 PostgreSQL 部分唯一索引保证。
- user Message 与 queued Run 在同一事务创建；`client_request_id` 重试返回原记录。
- terminal Event、最终 assistant Message 与累计 ACK 在同一事务提交后才对 Gateway 返回。
- Event 清理只处理终态且最终投影完整的 Run。

## 验证

```bash
cd apps/backend
GOCACHE=/tmp/gateai-aicp-go-cache go test ./internal/localconversation
```
