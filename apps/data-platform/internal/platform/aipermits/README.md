# TaskEngine 跨节点 AI 并发许可

## 配置与作用

所有 TaskEngine 节点使用同一个 Redis 实例、DB、redisKey 和 limit。不同环境建议使用不同 DB 或不同 key，避免占用彼此配额。

```yaml
platform:
  redis:
    enabled: true
    addr: redis.example:6379
    username: ""
    password: "${TASK_ENGINE_REDIS_PASSWORD}"
    db: 0
modules:
  taskEngine:
    aiConcurrency:
      limit: 5
      redisKey: gateai-aicp:task-engine:ai-permits
    schedule:
      timezone: Asia/Shanghai
      hour: 8
      minute: 0
      pageSize: 100
```

以上是合并到现有配置的片段，不能替代 Backend/OpenAI 等已有配置。省略 aiConcurrency 时默认 limit=5、redisKey 如上；显式 limit<=0 或空 key 会拒绝启动。开启 TaskEngine 后必须配置并启用 Redis，Context-only 实例不受影响。

limit 控制整个集群同时执行的 AI 任务数，不是每节点 worker 数。为避免领取后占着数据库租约等待，先申请许可再领取 AI Job；因此上下文读取、复用检查与结果保存也占用许可，是对真实模型请求数的保守上限。许可满时任务保留原状态，由现有 worker 后续重试领取，不消耗任务失败次数，不保证严格 FIFO。每个 worker 仍可继续处理固定规则。没有 AI 待办时立即归还许可，Redis key 可能只短暂存在。

## 过期、安全和故障

- 单任务从申请许可前开始最多处理 100 秒；模型配置 timeout 更短时，以更早到期为准。
- Redis ZSET member 为随机许可 token，score 为 Redis TIME 计算的过期时间（Unix 毫秒）。许可有效期固定 110 秒，其中 10 秒为超时取消缓冲，不是额外任务运行时间；没有续期线程。
- Lua 原子执行清理过期成员、检查数量、插入许可；新许可不会修改旧成员的过期时间。整个 key 的 TTL 会随新许可刷新，用于崩溃后的最终清理，不代表成员续期。
- 正常结束按 token 删除自己的许可，重复或延迟释放不会删除其他任务。任务取消/超时后保留许可到自然到期，防止立即放行替代请求；数据库中已领取但未完成的 AI Job 沿用原有租约恢复和重试逻辑。
- Redis 不可用时不允许 AI 绕过限流；启动时校验连接，运行时报告错误。释放失败等待许可自然到期。Redis 需要允许 PING、EVAL、TIME、ZREMRANGEBYSCORE、ZCARD、ZADD、PEXPIRE、ZREM。
- 该限制依赖单一权威 Redis 数据集。Redis 数据丢失/主从切换丢写、手动删除 key、旧版实例绕过许可、长时间进程暂停，以及模型服务在客户端取消后仍继续推理，不能由客户端租约提供严格上限保证。若要求模型服务端推理数在这些故障下也绝不超限，必须由模型网关实现并发控制及服务端取消/超时。

每日扫描不使用 AI 许可。默认是北京时间每天早上 08:00，当天过点启动可补跑；没有修改现有调度补偿逻辑。补齐此配置并不能证明已修复 test 环境 09-11 未触发的问题，仍须核实部署版本和实例日志。

## 发布与检查

无需数据库迁移。先准备 Redis 配置，停止旧的、不受许可限制的 TaskEngine 实例，再部署全部新实例；混跑不能保证集群上限。不要删除正在使用的许可 key。修改上限应协调所有节点统一切换，等待旧任务及许可结束。

启动日志应包含 `TaskEngine AI concurrency: limit=5`、`renewal=false` 和 `daily schedule timezone="Asia/Shanghai" hour=8 minute=0`。

在服务实际使用的 Redis DB 执行只读检查：

```redis
TYPE gateai-aicp:task-engine:ai-permits
PTTL gateai-aicp:task-engine:ai-permits
ZRANGE gateai-aicp:task-engine:ai-permits 0 -1 WITHSCORES
TIME
```

有任务时 TYPE 为 zset；任务完成后 key 不存在是正常情况。score 大于 Redis 当前时间的成员才是有效许可，ZCARD 可能暂含已过期但尚未被下一次申请清理的成员。不要手动续期或删除。

## 自动验证

```bash
cd apps/data-platform
go test ./internal/config ./internal/platform/aipermits ./internal/service/taskengine ./internal/consumer/taskengine ./internal/app -count=1
go test -race ./internal/platform/aipermits ./internal/service/taskengine -count=1
```

许可集成测试需要 PATH 中有 redis-server，启动临时 Unix socket 实例，不使用 Docker、不读取本地真实服务配置、不连接共享 Redis；测试后停止实例并清理临时目录。没有 redis-server 时会明确跳过许可集成测试，不得视为该集成验证通过。

覆盖：3 个独立客户端竞争 30 次、上限 1/3/5、满额后等待下一轮、释放后补位、重复释放、崩溃过期回收、不续期、Redis 故障/调用取消不放行；服务测试用 Fake 许可与 SQL Mock 验证不领取、不消耗重试及超时传播；配置测试校验默认值、严格解析与无效配置拒绝。
