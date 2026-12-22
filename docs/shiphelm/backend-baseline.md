# Backend PostgreSQL 与迁移基线

WBS 2.1 和 2.3 的历史基线为 `24bf773dc`。当前公共数据库改造见末节。

## 2.1 数据库适配

| 行为 | 当前入口 | 替换验收 |
| --- | --- | --- |
| 装配与连接池 | `apps/backend/internal/svc/service_context.go` 的 `NewServiceContext` 使用 `pg.Connect`。GORM 的 `db.DB()` 供 `sqladapter.ModelConnFromDB` 使用。MCP 统计另用首个 source 的惰性池，最多 4 个连接、1 个空闲连接、空闲限时 1 分钟，关闭进程时释放。 | 验证主池配置、生存周期、失败启动及统计池独立性。 |
| 主从配置 | `apps/backend/internal/config/pgconf.go` 解析 Sources、Replicas、Policy 和健康检查设置。时长接受字符串或纳秒整数。私有适配器决定实际路由。 | 分别用 GORM、生成 model、事务路径测写入主库、读取路径、单主配置和副本故障。当前静态证据仅能确认配置接口。 |
| 事务与错误 | `apps/backend/internal/sqladapter/adapter.go` 以同一个 `*sql.Tx` 包装 model session，内层回调返回错误，由外层提交或回滚。现有 `TestRepositoryTransactionParticipatesInOuterTransaction` 用 sqlmock 覆盖 commit 和 rollback。生成 model 使用自己的未找到错误契约。 | 复用现有测试，并用真实 PG 验证跨仓储原子性、未找到、唯一键冲突、上下文取消和提交失败的调用方行为。 |

`apps/backend/go.mod` 直接依赖私有 `dbresolver`、`gorm-zero`、`gateio-lib-base-go`，且将 Nacos SDK 替换到私有 fork。私有 Go 间接依赖也需在公开构建清理中覆盖。现有公开依赖含 pgx、GORM postgres 和 go-zero sqlx。Backend 的四个本地 replace 分别指向 `packages/data-platform-contract`、`packages/context-search`、`packages/local-conversation-contract`、`packages/safego`，候选构建上下文需包含实际依赖文件。

## 2.3 迁移入口和顺序

- 根 `docker-compose.yml` 的 PostgreSQL 16 初始化目录只挂载 `scripts/sql/V001__init_schema.sql`。脚本创建 pgcrypto、pg_trgm 和基线表，常规建表语句依赖空库。
- `scripts/setup-local-dev.sh` 用 public schema 表数量大于 10 作为跳过首次迁移的判据。首次迁移硬编码顺序为 V001、V002、V003、V004 两项（模板、用户键）、V005 两项（角色、模板种子）、V006 两项（节点描述、角色唯一索引）、V007、V014、V015、V016、V023 activity outbox、V024–V028、V034 需求级产物、V035 缺陷文档。其后执行脚本内嵌权限 DDL 和独立 schema 补丁。
- `scripts/sql/README.md` 记录手工执行方式，以版本号提示顺序。实际顶层版本重号为 V004、V005、V006、V018、V019、V020、V023、V029、V030、V031、V034、V035，其中 V029 三项。这些编号只能用于定位，完整文件路径和依赖才能确定顺序。
- `apps/backend/sql/` 还含 migrations、bootstrap、seeds、manual、releases、maintenance、archived。Backend README 明确要求 `20261021_workflow_reprocess.sql` 在手动执行、取消和文档产物迁移后应用。对话相关候选至少需检查 `add_local_cli_conversation_v1.sql`、`add_local_conversation_artifacts.sql` 及队列和后续 schema 变更依赖。

2.3.1 应从首发能力的表、约束和触发器追溯到完整文件，给最终选集分配唯一执行 ID 并记录依赖及校验值。首次执行、重复执行、失败恢复与升级各自验证。2.3.2 将合成数据种子独立于 schema 迁移复核。2.3.3 在身份、设备、会话变更齐备后验收最终全集。

以上静态盘点记录基线状态。2.3.1 的执行骨架和容器测试见 `scripts/sql/shiphelm/`。完整首发迁移集和公共空缓存构建仍待验证。

## 2.1.1 公开依赖测试入口

从 `apps/backend` 使用 `go test -count=1 -v ./internal/sqladapter` 验证现有事务适配器。给 `SHIPHELM_TEST_POSTGRES_DSN` 设置隔离 PostgreSQL 16 实例的 DSN 可启用实库用例。用例使用 GORM 的底层池，在同一连接创建临时表，验证生成 model 使用的 sqlx 连接适配器与外层事务共享写入，回调错误由外层回滚，且缺失行保持 `sqlx.ErrNotFound`。隔离 PostgreSQL 16 下，实库用例和已有 sqlmock 提交／回滚用例均通过。适配器和测试的 Go 依赖列表中未出现公司私有模块。

私有 `gorm-zero` v0.12.2 的公共代理元数据请求返回 404，直连模块域名时 TLS 连接失败。当前可运行范围是 GORM postgres 与 sqlx 共用池的事务边界。私有连接初始化、主从路由、健康切换与完整后端启动需要独立证据，此处记录改造前的受阻范围。

## 2.1.2 与 2.2.1 试点边界

| 私有模块 | 生产入口与实际契约 | 当前验证边界 |
| --- | --- | --- |
| `dbresolver` v0.12.1 | `internal/config/pgconf.go` 用其 DSN 解析 Sources 和 Replicas，兼容 YAML 与大小写不同的 JSON 键。 | 公共代理无模块。仓库可见字段清单，DSN 转义、连接配置合成和副本行为仍需适配器源码或现有实现的用例输出。 |
| `gorm-zero` v0.12.2 | `internal/svc/service_context.go` 及延期的 `cmd/lark-abee-local/main.go` 调用 `pg.Connect`；服务装配用首个 source 的 `Str()` 打开独立统计池。 | 单 PG 源的公共 GORM/sqlx 事务试点通过。单纯将多源配置降为首个 DSN 会丢失现有行为，待核实副本回退、健康切换、事务选池和释放。 |
| `gateio-lib-base-go` v1.2.23 与私有 Nacos SDK fork | `internal/config/config.go` 持有 bootstrap 类型，加载、扫描和读取热配置。主程序 `gateai_aicp.go` 已有 `conf.MustLoad(..., conf.UseEnv())` 的文件分支。热加载校验新快照并更新运行时配置，数据库、Redis、端口继续使用启动时连接。Bug 解析逻辑还单独读取热词表，读取失败时回落基线。 | 将运行时环境设为 `NACOS_ENABLED=false` 可选择现有文件分支，整个 package 编译仍解析私有包。私有模块不可用时，无法运行现有 Nacos 热加载与实机监听基线。 |

若保留原有多源及私有 Nacos 行为，需要可合法访问的固定版本源码，或由原环境提供兼容契约证据。数据库至少覆盖带转义的 DSN、主从选择、主从故障和主池更新配置。Nacos 至少覆盖启动缺配、初次取得无效值、有效热更新、无效更新保留上份配置和热词读取。现成的 `TestProductAcceptanceRealNacosWatch` 与 `nacos_reload_test.go` 用例可作为验证入口。配置迁移还应保留正式首发文件和环境变量路径，公开 profile 的企业默认出站交由 2.2.3 验证。

## 当前公共 PostgreSQL 入口

Backend、延期的 Lark ABee 本地命令和 PostgreSQL 查询测试共用 `PGConf.Connect`。配置提供恰好一个主源，并保留连接池大小、空闲时间和生命周期设置。副本或多个主源配置将返回明确错误。主服务保留同一连接池供 GORM 和生成 model 使用，独立统计池继续惰性打开。密码和数据库等 DSN 字段按 URI 规则转义，缺省 SSL 模式为 require。已有本地配置显式使用 disable。

连接配置与连接池的 PostgreSQL 16 用例，以及共享事务和未找到错误语义用例均可通过 `SHIPHELM_TEST_POSTGRES_DSN` 连接隔离数据库执行。原私有路由和健康切换随单 PostgreSQL 主源设计移除。
