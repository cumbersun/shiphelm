# Codrive Data Platform

Codrive 公用的数据消费和处理平台。平台公共能力位于 `internal/platform`，业务消息入口位于 `internal/consumer/<module>`，业务处理位于 `internal/service/<module>`。

首个模块为 Context：

```text
internal/consumer/context  Context 消息解码、File/Retry Consumer、ACK/Retry/DLQ
internal/service/context   Context 回源、fingerprint、chunks 和投影业务
```

## 当前实现范围

已经具备：

- 只包含 `sync_file` 的 Context V1 消息契约；
- 严格 YAML 配置；
- Consumer Manager 和 Service Registry；
- 只面向文件的 Consumer、`FileSourceLoader` 和 Service 边界；
- 模块装配；
- 健康检查、Prometheus metrics 和 worker limiter；
- MongoDB 连接、原集合 `contextSearch` 索引和历史回填 Job；
- `topic_documents/topic_artifacts` 历史数据的中文单字 + 二元切词和 HTML 正文清理；
- S3 派生集合 `ctx_file_parses/ctx_file_chunks` 的模型、索引和幂等发布 Repository；
- PostgreSQL 只读连接，以及 `task_artifact`、`requirement_asset` 两类 S3 文件来源 Loader；
- S3 限长下载、SHA-256 校验和单文件隔离临时目录；
- UTF-8 文本、Markdown、JSON、HTML、PDF、DOC/DOCX、XLS/XLSX、PPT/PPTX、XMind 的解析、清洗和 Chunk；
- PDF 页码、PPTX 幻灯片号、XLSX Sheet 名和单元格坐标等定位信息；
- 可配置的图片 OCR 和扫描 PDF 空白页 OCR；
- 完整 File Pipeline：PostgreSQL 回源、S3 下载、解析/清洗/Chunk、中文检索词和 MongoDB 原子切换；
- 内存 Mock Kafka、并发 File Consumer、成功 ACK 和失败 Reject；
- 真实 Kafka File/Retry Consumer、同步 Producer confirm、手动 offset 提交和 DLQ；
- Retry 次数上限以及 5 秒起、最长 5 分钟的指数退避；
- `task_artifact/requirement_asset` 的 S3 历史批量扫描、断点输出、并发/限速和定期 Reconcile；
- Dockerfile、启动和优雅退出。

仍待环境联调：

- 旧版二进制 `.doc/.xls/.ppt`；
- Backend Publisher 代码已完成，仍需在 Backend dev 应用 Outbox DDL、开启 ContextSync 并验证自动触发；
- 目标 PostgreSQL、MongoDB 和 S3 环境的真实数据验收。

默认配置关闭 Context Kafka Consumer，因此骨架可以不依赖外部中间件直接启动查看。

当前 Mock 只替代 Kafka。启用文件消费者后，PostgreSQL、MongoDB 和 S3 仍连接真实环境，以便验证完整数据链路。

## 本地运行

```bash
cd apps/data-platform
go run ./cmd/data-platform -f etc/data-platform-local.yaml
```

访问：

```text
http://127.0.0.1:18089/healthz
http://127.0.0.1:18089/readyz
http://127.0.0.1:18089/metrics
```

## Redis 单机与集群

本地 Docker 联调可使用[三节点 Redis Cluster](../../deploy/docker/redis-cluster/README.md)，提供启动命令、宿主机连接配置和独立 Go 集成测试。

TaskEngine 的跨实例 AI 并发许可和每日扫描锁共用 `platform.redis` 客户端。启用 TaskEngine 时必须启用 Redis；连接失败会阻止 TaskEngine 启动，运行中获取许可或锁失败时不会放行任务。Context 模块无需启用 Redis。

```yaml
platform:
  redis:
    enabled: true
    type: cluster
    addr: ${REDIS_HOST} # host:port；也可填 seed1:6379,seed2:6379
    username: ${REDIS_USER}
    password: ${REDIS_PASS}
    db: 0
    tls: true
```

- `type` 支持 `node`、`cluster`，省略或留空时为单机；`tls` 默认 `false`，原有单机配置继续可用。集群模式即使只有一个配置端点，也使用集群客户端发现节点并处理路由重定向。
- 集群只支持 `db: 0`，单机支持非负 DB；非法模式、空地址、单机填写多个地址和集群填写非零 DB 都会在启动时被拒绝。
- `tls: true` 启用 TLS 1.2 或以上并校验服务器证书及域名。使用与证书匹配的 DNS 名称；私有 CA 需加入容器信任库。不会跳过证书验证。
- 可用 `DATA_PLATFORM_REDIS_ENABLED/TYPE/TLS/ADDR/USERNAME/PASSWORD/DB` 覆盖相应配置；环境变量优先于本地或 Nacos YAML。配置在启动时加载，更新后需要重启。
- 集群需要 Pod 能访问发现的各节点地址和端口。账号应允许集群拓扑发现、`PING`，以及现有许可／锁使用的 `EVAL`、`TIME`、`GET`、`SET`、`DEL`、`PEXPIRE`、`ZREMRANGEBYSCORE`、`ZCARD`、`ZADD`、`ZREM`。key 名及 Lua 逻辑保持不变，脚本每次只操作一个 key。

发布与回滚：旧二进制严格校验 YAML，不能识别新增的 `type`、`tls`。先确保目标版本支持新字段，再配套更新配置和重启；回滚旧二进制时同步恢复旧配置及兼容的单机 Redis。从独立单机切到新集群时，先停止并排空全部旧 TaskEngine 实例，再启动连接新集群的实例，避免两套 Redis 上的锁和许可同时放行。临时锁／许可无需迁移；任务、扫描检查点和幂等记录仍由 PostgreSQL 保存。同一环境的全部实例必须使用相同 Redis 和 key，多个环境共享集群时需分别配置 `aiConcurrency.redisKey`、`schedule.lockKey`。

集群故障切换使用异步复制，短暂锁状态仍有丢失窗口；本适配不提供强一致锁保证，扫描继续依靠 PostgreSQL 幂等保护。

验证：安装 `redis-server`（Redis 7+）和 `redis-cli` 后运行以下命令。测试自动启动、销毁本机隔离的三节点集群，验证单种子发现其他分片、认证、AI 并发上限，以及扫描锁的互斥、续约和安全释放；缺少 Redis 工具时集群集成测试会跳过，不代表集群验收通过。

```bash
go test ./internal/config ./internal/platform/redisconnection ./internal/platform/aipermits ./internal/platform/scanlock ./internal/app ./internal/consumer/taskengine ./internal/service/taskengine -count=1
go build ./cmd/data-platform
```

目标环境还需验证真实 TLS 证书、ACL 和全部节点的连通性，并用两个测试实例确认许可上限与扫描互斥；仅 `PING` 成功不能证明 key 路由和 Lua 权限可用。

## TaskEngine 每日调度

每日扫描使用 `robfig/cron/v3` 按 `modules.taskEngine.schedule.timezone/hour/minute` 注册 Cron 任务，不依赖进程轮询恰好命中配置时刻。服务启动时会立即检查当天是否需要补跑，并由 Cron 每分钟执行一次失败恢复检查。Cron、恢复检查和 HTTP 手动触发都只创建异步扫描 Worker；Worker 持有 `schedule.lockKey` 指定的 Redis 分布式锁并按 `lockRenewInterval` 续约，跨实例只允许一个全量扫描。`task_progress_daily_runs` 继续作为持久化分页检查点和第二层幂等保护。

扫描得到的每个有效工作项都会写入 `task_progress_jobs`，队列属性为 `job_type='DAILY_CALCULATION'`、`trigger_type='DAILY_SCAN'`、`state='READY'`。TaskEngine worker 从该表领取任务并完成计算，因此扫描完成仅表示任务已经入队，不表示全部计算完成。

## 手动触发 TaskEngine 每日扫描

启用 `modules.taskEngine.enabled` 后，可调用 Data Platform 的内部接口，无需等待每日配置时刻。鉴权使用现有 `modules.taskEngine.backend.headers.X-Service-Token`，不依赖 Context 的 `manualConsume` 开关。重启 Data Platform 加载新接口后执行：

```bash
curl --max-time 10 -X POST \
  'http://127.0.0.1:18089/internal/v1/task-progress/daily-scan' \
  -H "X-Service-Token: ${TASK_ENGINE_SERVICE_TOKEN}"
```

测试环境不直接暴露 Data Platform 时，Backend 使用 `TaskProgress.DataPlatformBaseURL` 转发同一路径。调用方改为访问 Backend Inner 地址即可，鉴权头和响应契约不变：

```bash
curl --max-time 10 -X POST \
  'http://gate-aicp.test.halftrust.xyz/internal/v1/task-progress/daily-scan' \
  -H "X-Service-Token: ${TASK_ENGINE_SERVICE_TOKEN}"
```

先在本地将 `TASK_ENGINE_SERVICE_TOKEN` 设为上述配置中的服务令牌。接口无需请求体，扫描日期取 `modules.taskEngine.schedule.timezone` 下的当天，分页大小沿用 `schedule.pageSize`。

- `202 {"accepted":true,"outcome":"scan_started"}`：Redis 抢锁成功且异步扫描 Worker 已启动；不等待分页扫描、建 Job 或后续计算完成。
- `409 / scan_in_progress`：Redis 扫描锁已由当前或其他 Data Platform 实例持有。
- `401`：服务令牌无效；`405`：未使用 POST；模块未启用时路由不存在（`404`）。
- `503 / daily_scan_trigger_failed`：Redis 不可用、模块正在停止或异步 Worker 无法启动；错误详情只写服务日志，不向调用方暴露。

Worker 按 `schedule.pageSize` 分批执行，最长运行 `schedule.executionTimeout`；超时、服务停止或 Redis 续约失败都会取消扫描并释放自己持有的锁。失败可能已经创建部分 Job，PostgreSQL 会保留最后一次成功批次的游标，数据库租约到期后由恢复任务续扫。当天已完成时允许从第一页重新扫描；已有 `(workspace_id, work_item_id, trigger_local_date)` 的每日 Job 按唯一约束去重，因此重复调用不会强制重新计算已有任务或重复生成当日评论。

定位 Data Platform 日志统一以 `TaskEngine daily scan` 开头。触发和 Worker 生命周期日志包含 `source`、`worker_id`、`lock_key`、超时、锁租期、续约次数和最终 `outcome`；每批日志包含 `local_date`、前后游标、拉取数、入队数、重复数、跳过数和累计值。Backend 转发层使用 `TaskProgress daily scan proxy` 前缀记录下游 HTTP 状态、触发耗时和失败类型。两侧均不记录 Token、DSN、任务标题或正文，Backend 也不复制下游响应正文到日志。

可在数据库查询当天 `task_progress_daily_runs.state` 是否为 `SUCCEEDED`，并检查 `task_progress_jobs` 中 `job_type='DAILY_CALCULATION'`、`trigger_local_date` 为当天的 Job 状态；HTTP `202` 只代表 Worker 已启动，不代表扫描或 Job 计算完成。

## Nacos 配置

生产启动文件 `etc/data-platform-api.yaml` 只保存 Nacos bootstrap；完整业务配置保存在
Nacos `gateai-aicp-data / DEFAULT_GROUP`（Namespace：`gateio`），对应的可上传模板是
`etc/data-platform-production.nacos.yaml`。Nacos 地址、Namespace、用户名和密码只能通过
环境变量或 Secret 注入，不写入远端业务 YAML。

本地复用 `lark-bot` 的 `dev-nat` SSH 隧道。Nacos Go SDK 同时需要 HTTP 和 gRPC，SSH
别名会把开发环境端口分别映射为 `127.0.0.1:18848` 和 `127.0.0.1:19848`：

```bash
cd ../..
make data-platform-tunnel
make data-platform-tunnel-check
make data-platform-run-nacos
```

Data 服务本地连接参数放在 `apps/data-platform/.env`：

```dotenv
NACOS_ENABLED=true
NACOS_HOST=127.0.0.1
NACOS_PORT=18848
NACOS_NAMESPACE=gateio
NACOS_USERNAME=<username>
NACOS_PASSWORD=<password>
NACOS_DATA_ID=gateai-aicp-data
NACOS_GROUP=DEFAULT_GROUP
```

SDK 会根据 HTTP 端口自动使用 `NACOS_PORT + 1000` 作为 gRPC 端口，因此本地会连接
`19848`。容器和 Kubernetes 中不能使用 `127.0.0.1:18848`，应把 `NACOS_HOST`、
`NACOS_PORT` 和凭证替换成集群内可访问的值。使用本地 YAML、不连接 Nacos 的方式保持不变：

```bash
make data-platform-run
```

配置优先级为：进程环境变量 / `.env` 中支持的覆盖项，高于 Nacos 业务 YAML；Nacos 拉取、
YAML 严格解析或配置校验失败时，进程直接拒绝启动，不会回退到空配置。

Dev 镜像必须从仓库根目录作为 Docker build context 构建，因为 Data 同时依赖
`packages/context-search` 和 `packages/data-platform-contract`：

```bash
docker build -f apps/data-platform/Dockerfile -t gateai-aicp-data:dev .
```

Dev 容器至少需要注入 `NACOS_ENABLED=true`、`NACOS_HOST`、`NACOS_PORT`、
`NACOS_NAMESPACE=gateio`、Nacos 用户名/密码、`NACOS_DATA_ID=gateai-aicp-data` 和
`NACOS_GROUP=DEFAULT_GROUP`。容器内不要注入本机 SSH 隧道地址。

## Mock Kafka 文件消费者

先在 `.env` 配置 PostgreSQL、MongoDB 和 S3，然后选择一份测试事件，并把 `object_id` 改成真实业务 ID：

```bash
cp testdata/mock-context-file-event.json /tmp/context-file-event.json
# 编辑 /tmp/context-file-event.json
go run ./cmd/data-platform \
  -f etc/data-platform-file-consumer-mock.yaml \
  -mock-event-file /tmp/context-file-event.json
```

`task_artifact` 使用 `testdata/mock-context-file-event.json`；`requirement_asset` 使用 `testdata/mock-context-requirement-asset-event.json`。

文件 Chunk 保存 `requirementId` 作为权限归属键。用户、参与人和业务范围等动态权限不复制到 MongoDB，查询层必须按当前 PostgreSQL 业务权限判断可读需求。

这条命令会在 Data 进程内部完成：

```text
Mock Kafka → Context File Consumer → PostgreSQL 回查
  → S3 下载 → Parser/Normalizer/Chunker/Tokenizer
  → MongoDB ctx_file_parses + ctx_file_chunks → ACK/Reject
```

`ACKed` 表示消息已处理完成（包含 `UNCHANGED/DELETED/UNSUPPORTED` 等终态）；`rejected` 表示本次处理失败。当前 Mock 不执行真实 Retry Topic 或 DLQ。

## 真实 Kafka 文件消费者

真实链路使用三个 Topic：`gateai-aicp-data-context-file`、
`gateai-aicp-data-context-file-retry` 和 `gateai-aicp-data-context-dlq`。启用时需要同时设置：

```yaml
platform:
  kafka:
    enabled: true
    brokers:
      - 10.1.50.9:9092

modules:
  context:
    consumer:
      enabled: true
      driver: kafka
      fileTopic: gateai-aicp-data-context-file
      fileRetryTopic: gateai-aicp-data-context-file-retry
      dlqTopic: gateai-aicp-data-context-dlq
      fileGroup: gateai-aicp-data-context-file
      retryGroup: gateai-aicp-data-context-file-retry
      retryMax: 16
      retryBackoff: 5s
      retryBackoffMax: 5m
    features:
      fileConsumer: true
```

每个 worker 独占一个 Kafka Reader，同一类 worker 共享消费组，由 Kafka 分配分区。处理成功后同步提交 offset；可重试失败先同步写 Retry Topic，不可重试或耗尽后同步写 DLQ，只有 Producer 收到 ISR 确认后才提交来源 offset。发布成功但 offset 提交失败时可能产生重复消息，因此 File Pipeline 必须继续保持幂等。

Prometheus 同步暴露 `codrive_data_platform_context_messages_total`、`codrive_data_platform_context_message_duration_seconds` 和 `codrive_data_platform_context_failures_total`，可按 File/Retry stream、处理结果、Retry/DLQ 目标、失败阶段与错误码配置告警。

## Dev 手工调用 Context Consumer

部署新镜像后，可在 dev/test Nacos 中显式开启内部调试入口。接口把 HTTP Body 原样包装成
一条内存 `Delivery`，然后直接调用与 Kafka Worker 相同的 `ConsumeDelivery` 入口：

```text
HTTP → Delivery → Context Consumer Decoder → File Pipeline → ACK / Retry / DLQ
```

它只绕过 Kafka 主 Topic 的读取，不绕过 Consumer、PostgreSQL 回源、S3 下载、解析、
MongoDB 落库和失败路由。处理失败时仍会按真实 Consumer 逻辑写入 Retry 或 DLQ Topic。

```yaml
server:
  manualConsume:
    enabled: true
    path: /internal/dev/context/consume
    maxBodyBytes: 1048576
    timeout: 3m
    token: ${DATA_PLATFORM_MANUAL_CONSUME_TOKEN}
```

部署 Secret 必须注入 `DATA_PLATFORM_MANUAL_CONSUME_TOKEN`。代码只允许在
`runtime.env=local/dev/test` 时开启；生产环境开启会导致配置校验失败并拒绝启动。

调用方式：

```bash
# 先复制事件文件，并把 event_id/trace_id 改为唯一值、object_id 改为 dev PostgreSQL
# 中真实存在且已绑定 S3 对象的 task_artifact 或 requirement_asset ID。
curl -i -X POST 'https://<data-dev-host>/internal/dev/context/consume' \
  -H "Authorization: Bearer ${DATA_PLATFORM_MANUAL_CONSUME_TOKEN}" \
  -H 'Content-Type: application/json' \
  --data-binary @testdata/kafka-e2e-success-event.json
```

Consumer 同步完成本次处理或成功路由到 Retry/DLQ 后返回 `200 OK`，响应包含
`outcome`、`stream`、`source_topic`、`key`、`event_id`、`trace_id`、`object_type`
和 `object_id`。`outcome` 可能是 `created`、`updated`、`unchanged`、`deleted`、
`unsupported`、`retry` 或 `dlq`。

接口默认根据合法事件生成 `namespace_id:object_type:object_id` Key，也可通过
`X-Kafka-Key` 模拟上游 Kafka Key。无效 JSON 也会原样进入 Consumer，以验证真实 DLQ
行为。Bearer Token 错误返回 `401`；Consumer、Retry/DLQ Producer 不可用返回 `503`；
处理超时返回 `504`。该路径只应暴露在 dev 内网，不注册公网网关；联调结束后在
Nacos 中关闭。

## 测试

```bash
cd ../../packages/data-platform-contract && go test ./...
cd ../../apps/data-platform && go test ./...
```

当前 Context V2 精简开发基线见：

```text
docs/data-platform/Codrive-Context-Data-V2-精简开发路径.md
```

MongoDB 历史回填可先 dry-run：

```bash
go run ./cmd/data-platform-backfill \
  -f etc/data-platform-local.yaml \
  -job mongo-context-search \
  -collection all \
  -batch-size 200 \
  -dry-run
```

## 异步回填任务 API

管理接口只向 MongoDB `ctx_backfill_jobs` 创建任务并立即返回 `202 Accepted`；HTTP
进程不启动 goroutine 执行回填。独立 `/app/data-platform-backfill-worker` 使用带心跳的
原子租约领取任务，按批记录进度和安全游标。worker 正常退出会把任务退回队列，异常退出后
由其他 worker 在租约过期后续跑。

```text
POST API -> MongoDB queued job -> independent worker -> existing Backfill/FilePipeline
    GET <job_id> <- status/progress/cursors/last failures <- heartbeat
```

在 Nacos 中开启内部接口和历史 worker，并通过 Secret 注入 Token：

```yaml
server:
  backfillJobs:
    enabled: true
    path: /internal/admin/data/backfill-jobs
    token: ${DATA_PLATFORM_BACKFILL_JOBS_TOKEN}
    collection: ctx_backfill_jobs
    pollInterval: 2s
    leaseDuration: 2m
    heartbeatInterval: 20s
modules:
  context:
    features:
      historicalWorker: true
```

主 Data Deployment 继续使用 `/app/data-platform`；另建一个单副本 Deployment，使用
同一镜像、Nacos 配置和 Secret，把 command/args 覆盖为：

```yaml
command: ["/app/data-platform-backfill-worker"]
args: ["-f", "/app/etc/data-platform-api.yaml"]
```

先创建 dry-run 任务（`dry_run` 未传时也安全地默认为 `true`）：

```bash
curl -i -X POST 'https://<data-dev-host>/internal/admin/data/backfill-jobs' \
  -H "Authorization: Bearer ${DATA_PLATFORM_BACKFILL_JOBS_TOKEN}" \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: dev-s3-history-dry-run-20260824' \
  -H 'X-Requested-By: bodhi' \
  -d '{
    "type": "s3-history",
    "options": {
      "source": "all",
      "batch_size": 100,
      "concurrency": 2,
      "rate_per_second": 2,
      "dry_run": true
    }
  }'
```

确认 dry-run 后创建 live 任务时必须显式传 `"dry_run": false`，并换一个
`Idempotency-Key`；Live 任务不传该请求头会被拒绝。同一个 Key 再次提交相同参数会返回
原任务，提交不同参数会返回 `409 Conflict`。查询单个任务或最近任务：

```bash
curl -H "Authorization: Bearer ${DATA_PLATFORM_BACKFILL_JOBS_TOKEN}" \
  'https://<data-dev-host>/internal/admin/data/backfill-jobs/<job_id>'

curl -H "Authorization: Bearer ${DATA_PLATFORM_BACKFILL_JOBS_TOKEN}" \
  'https://<data-dev-host>/internal/admin/data/backfill-jobs?limit=20'
```

`type` 支持 `s3-history`、`s3-reconcile` 和 `mongo-context-search`。日志统一包含
`job_id`，也可直接从 API 响应查看 `queued/running/succeeded/failed`、累计处理数、三个
安全游标及最近 20 个失败条目。接口只应暴露在内网。

## S3 历史扫描和定期对账

历史文件和实时消息使用同一个 File Pipeline。建议先按来源 dry-run，再低并发执行：

```bash
go run ./cmd/data-platform-backfill \
  -f etc/data-platform-file-consumer-mock.yaml \
  -job s3-history \
  -source task_artifact \
  -batch-size 100 \
  -concurrency 2 \
  -rate 2 \
  -dry-run

go run ./cmd/data-platform-backfill \
  -f etc/data-platform-file-consumer-mock.yaml \
  -job s3-history \
  -source task_artifact \
  -batch-size 100 \
  -concurrency 2 \
  -rate 2
```

`-source` 支持 `task_artifact`、`requirement_asset` 和 `all`。摘要中的 `task_after`、`requirement_asset_after` 是两个互相独立的 PostgreSQL 安全断点；使用 `-source all` 续跑时分别传 `-task-after-id` 和 `-requirement-asset-after-id`。旧 `-after-id` 只允许配合单一来源。某批文件失败时，断点停在该失败批之前，命令打印具体来源/ID 并返回失败；重跑可能重复处理同批成功文件，但 Pipeline 幂等。`-max-items` 可用于小批试运行，`-dry-run` 只扫描绑定，不下载和写入文件派生数据。

Reconcile 会先遍历 `ctx_file_parses`，发现已经删除、替换或版本过期的文件；再遍历 PostgreSQL 当前有效绑定，补齐从未处理过的文件。一次性执行：

```bash
go run ./cmd/data-platform-backfill \
  -f etc/data-platform-file-consumer-mock.yaml \
  -job s3-reconcile \
  -source all \
  -batch-size 100 \
  -concurrency 2 \
  -rate 2
```

作为独立常驻 Job 每 6 小时执行一次：

```bash
/app/data-platform-backfill \
  -f /app/etc/data-platform-api.yaml \
  -job s3-reconcile \
  -source all \
  -batch-size 100 \
  -concurrency 2 \
  -rate 2 \
  -interval 6h
```

定期全量对账不要传断点参数；`-state-after-id` 只用于中断后手工续跑 MongoDB 状态扫描。状态扫描断点同样只会越过完整成功的批次。

## OCR

生产配置模板已启用图片和扫描 PDF 的本地 OCR；本地和 Mock 配置仍默认关闭。相关配置如下：

```yaml
platform:
  parser:
    legacyOffice:
      libreOfficePath: soffice
    ocr:
      enabled: true
      tesseractPath: tesseract
      pdfToPpmPath: pdftoppm
      rsvgConvertPath: rsvg-convert
      avifDecPath: avifdec
      languages: chi_sim+eng
      pageSegMode: 6
      maxPages: 100
      dpi: 200
      maxOutputBytes: 20971520
```

运行环境需要 LibreOffice、Tesseract、中文/英文语言数据、`pdftoppm`、`rsvg-convert` 和 `avifdec`。Docker 镜像已经安装这些依赖；本机直接运行时需要自行安装。旧版 DOC/XLS/PPT 使用独立 LibreOffice profile 转换为 OOXML 后复用现有解析器。GIF 取首帧，SVG 保持自然尺寸并限制最大边界，AVIF 限制像素和尺寸后转为 PNG，再进入 OCR；即使业务标题和 S3 临时文件没有扩展名，也会按 MIME 正确转换。XMind 提取主题层级、备注和标签，并限制节点深度、数量及生成文本大小。PDF 只渲染和 OCR 没有内嵌文字的页；混合 PDF 的可选 OCR 失败时仍保留已有正文。OCR 关闭时，普通文本 PDF、Office 和 XMind 仍可解析，图片和完全没有可提取文字的扫描 PDF 会进入 `UNSUPPORTED`，不会无限重试。

通用 Data Platform 的原始完整设计见：

```text
docs/data-platform/Codrive-通用数据处理平台开发设计.md
```
