# Local Conversation Contract

本模块是 Backend 与 Local Gateway 之间 Platform WebSocket v1 的 Go 共享契约事实源。

## 包

- `protocol`：统一 envelope、snake_case payload、消息类型、事件类型、错误码、限额和 Golden fixture。
- `testkit`：可注入断线、丢帧、重复帧和连接替换的内存 Fake Platform WebSocket。

Backend 与 Gateway 通过各自 `go.mod` 的本地 `replace` 引用本模块，禁止在应用内复制一套同名 wire struct。

## 验证

```bash
cd packages/local-conversation-contract
GOCACHE=/tmp/gateai-aicp-go-cache go test ./...
```

## 大结果扩展（result_chunks_v1）

- Backend 在 `hello.ack.capabilities` 宣告 `result_chunks_v1`。Gateway 未收到此能力时保留大结果，继续同步其他可上传任务；不把引用终态发给旧服务端。
- 小终态仍用原有 `final_text`。单事件编码后超过 512 KiB 时，Gateway 在同一 SQLite 事务内写入连续 `result.chunk`（`event_type=result`）和原终态；终态改用 `final_text_ref={first_seq,count,bytes,sha256}`。
- 分块正文按 UTF-8 字节切分，每块最多 48 KiB，不切断字符；限制检查按完整 JSON 编码字节计算。每块携带从 0 起的 `index` 和整段正文的 SHA-256。分块不属于 `text.delta`，不能作为第二份流式回复展示。
- 后端确认所有块的顺序、数量、总字节与摘要后，才在同一个 PostgreSQL 事务提交最终正文、助手消息、状态和累计水位。已提交块可以跨连接、跨后端进程补传，未提交 Mongo 尾部不能当作已确认数据。
- 旧版已落盘的超大终态只在远端对账确认前缀、且该事件是唯一未确认终态后缀时转换。原始 payload、seq、hash、boot 与时间保存到本机 `oversized_result_archive`；已能合法上传的事件不允许改写。旧协议在持久化前拒绝超限事件，因此该转换不会覆盖一个合法的远端事件。
- 非结果类超大事件不截断、不删除；隔离该 Run 的发送并记录诊断，其他 Run 继续同步。服务端拒绝当前事件批次时，保留原件并延后 30 秒重试该 Run。

发布顺序：执行 `apps/backend/sql/migrations/add_local_execution_reliability.sql` → 发布 Backend → 发布 Gateway 和前端。SQLite 升为 v2；不支持直接将旧 Gateway 二进制指向 v2 数据库回退，回退前须排空并同步、保留数据库及 WAL 备份。SQL 增量列和 `result` 枚举保留，不在回退时删除结果数据。
