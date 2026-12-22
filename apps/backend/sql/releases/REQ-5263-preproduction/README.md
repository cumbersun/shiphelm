# REQ-5263 复核功能生产 SQL（当前七表版）

随当前代码发布。当前版本已移除原报告表的 last_submitted_version / last_submitted_bug_ids 依赖。适用于已有 Codrive 基础业务表的预发/生产数据库；本仓库尚未执行共享或生产 SQL。目录名保留 `preproduction`，生产首次安装同样使用本目录。

## 按数据库现状选择

| 现状 | 执行顺序 |
|---|---|
| 从未安装复验 | `00_precheck.sql` → `01_schema.sql` → `02_agent_permissions_and_audit.sql` → `03_postcheck.sql` |
| 已安装此前九表版 | 预检查 → `../../migrations/20261105_product_acceptance_eight_tables.sql` → `../../migrations/20261105_product_acceptance_seven_tables.sql` → `02_agent_permissions_and_audit.sql` → 后置检查 |
| 已安装旧十四表版 | 预检查 → `../../migrations/20261105_product_acceptance_nine_tables.sql` → `../../migrations/20261105_product_acceptance_eight_tables.sql` → `../../migrations/20261105_product_acceptance_seven_tables.sql` → `02_agent_permissions_and_audit.sql` → 后置检查 |
| 已安装此前八表版 | 预检查 → `../../migrations/20261105_product_acceptance_seven_tables.sql` → `02_agent_permissions_and_audit.sql` → 后置检查 |
| 已是当前七表版 | `02_agent_permissions_and_audit.sql` → 后置检查；无需重复建表 |

更早版本需先核对资格/调度退役的历史结构，不把首次安装脚本当作通用升级脚本。`internal/productacceptance/testdata/legacy_fourteen_tables.sql` 与 `legacy_nine_tables.sql` 仅为迁移测试夹具，不能用于安装。

## 只需要新表 SQL

`01_new_tables_only.sql` 从完整的 `01_schema.sql` 提取七张新表及其索引、外键和约束；不修改现有 missions/验收报告字段或约束，也不在来源业务表上添加索引。依赖现有 `missions(id uuid)`。

这是按需提供的建表子集，不是完整安装脚本。功能运行要求现有平台表已具备 `01_schema.sql` 中定义的 task_type、任务状态约束；本子集不会补齐这些内容。首次安装仍以本页完整安装顺序为准，不需要同时重复执行两个建表文件。

## 当前七张专用表

| 表 | 用途 |
|---|---|
| product_acceptance_runs | 批次、截止点、配置/名册、随机依据、状态及恢复租约 |
| product_acceptance_run_candidates | 冻结需求池、资格判断、原因及迟提交补漏观察值 |
| product_acceptance_claims | 人工/自动及跨周参与去重，抽选后未抽中需求也保留凭证 |
| product_acceptance_snapshots | 报告版本、内容、附件与完成时间的冻结证据，仅后台留档，不提供前端版本切换或查看入口 |
| product_acceptance_selections | Owner/Leader 抽选身份、分组、指派、负载预留及任务关联 |
| mission_acceptance_records | 复检任务的当前人员、结果、版本与证据关联 |
| product_acceptance_action_receipts | 任务/管理幂等回执、改派及结果历史；notification 作用域保存异常告警状态和旧投递回执 |

实际任务仍复用 missions、mission_members、mission_business，不新增任务主表。**不再创建 product_acceptance_deliveries，不向平台 activity_outbox 存飞书投递。** 原普通动态/事件继续使用自己的现有机制。

## 普通任务通知与异常告警

新复检任务在事务成功提交后调用普通任务的 `notifyMissionMembers` → `SendMissionNotificationAsync`，复用经办人身份解析、卡片、配置和发送链路。失败回滚、幂等重放、已有任务恢复及仅抽选均不重复触发创建通知。普通任务自身的创建/通知逻辑未改。

新任务通知与普通任务相同，为异步尽力发送；不再维护复检专用持久重试。任务成功落库不表示飞书一定送达。这是用户确认取消独立通知表后的行为变化，不能继续宣称新任务通知有持久化投递保证。

抽选/建单等异常飞书告警保留：复用已有操作回执表的 notification 作用域，JSON response 保存 kind=alert/alert_state 的指纹、版本、状态、发送回执、重试和租约；部分唯一索引隔离去重。告警状态行不被发送 Worker 领取。该作用域的 actor_id 表示通知接收人、scope_id 为记录 UUID，业务动作/结果历史接口继续按原作用域隔离，不将它解释成人工操作审计。

旧专用表的 task/alert/alert_state 全部迁入上述作用域，包括已发送及未发送记录；保留原 UUID、消息体、状态、次数、时间、租约与回执。旧 task 意图仅作兼容补发，不再生成新的 task 意图；沿用原 UUID/格式避免发送结果未知时改变内容，已发送不重发。

## 入池时一次存档，原报告不增加复验字段

复验读取原报告表已有的 content、version 和现有 Bug 关联表，将入池核对时看到的内容一次性保存到 product_acceptance_snapshots；同一任务及完成周期已有快照时直接复用，后续草稿、重新提交或 Bug 变更不覆盖存档。存档代表入池时数据库中的报告，可能包含提交后的草稿修改；不再还原某次历史提交的版本号和 Bug 列表。created_at 为采集时间，submitted_at/submitted_by 保留原报告已有的最近正式提交信息。

仍要求任务完成、存在有效正式提交、人员/范围/资格符合条件；附件按采集时刻核对归属、状态及校验和，无法证明的附件仍使需求不满足证据要求。报告正式提交、草稿保存不再调用复验附加写入；原报告表无需 last_submitted_version、last_submitted_bug_ids。旧快照保持原样，不重算或回填。没有恢复前端版本查看入口，数据库继续留档。

## 拒绝上传对象清理

不再创建 product_acceptance_rejected_objects，也不再启动对应后台 Worker。仅对明确在数据库写入前被拒绝的独占上传对象做一次即时清理：核对当前客户端 Bucket/BasePath、校验独占尝试键，再查询 storage_objects 的所有状态引用；任何引用或查询失败均保留文件。提交结果不明的错误不触发删除。正常上传、原有文件及通用文件清理流程保持原样。

即时清理失败仅记录日志，不持久化、不自动重试。八→七脚本只删除旧清理队列元数据，不调用对象存储，也不修改 storage_objects；旧 pending/processing 项不会继续清理，可能遗留未发布文件。若需留存排查依据，在执行前导出旧队列。脚本无 CASCADE，存在意外外部依赖时回滚，重复执行安全。

## 已有数据升级和维护顺序

1. 保留恢复点，仅暂停复验写入口、调度/恢复 Worker、通知/告警 Worker，以及旧版拒绝对象清理 Worker；原 PD 正式提交须在删列前全部切换到新代码，其他普通业务可继续。仅关闭 Nacos 自动抽选开关不足以停掉已有批次恢复和通知消费。
2. 执行只读预检查，核对目标库及旧版本，按上表执行对应迁移。不能让旧复验进程在表迁走后继续读写。
3. 部署匹配新代码并确认所有旧实例退出。新代码兼容旧两列存在或不存在；旧代码仍会写两列，不能在旧实例运行时删列。
4. 已执行过旧安装 SQL 的库，再执行 `../../migrations/20261106_product_acceptance_pool_time_archive.sql` 删除这两列；从未建过这两列的全新安装无需执行。该脚本只删两列，不改原报告其他字段或已有快照，重复执行安全，存在外部依赖时回滚。
5. 后置检查确认七表、旧表退出、字段及回执作用域正确，再恢复复验入口和 Worker。

十四→九脚本先合并五张旧表；九→八脚本再把全部专用投递记录迁入统一回执。各脚本均在单一事务内复制成功后删除被迁移表，不使用 CASCADE、不忽略冲突。UUID/唯一键冲突或锁等待超过 5 秒整批回滚，重复执行不重复复制。

八表迁移不更新普通任务、成员、业务线、源需求、参与凭证、池、抽选和报告快照，也不修改共享消息消费者或共享表索引。迁移提交后不能直接回退旧应用；须配套恢复旧结构/数据。执行前按目标环境流程保留备份。

## 首次安装涉及的基础表

01 还向 missions 增加 task_type（旧任务默认 normal），设置任务类型/状态约束；在 work_items、requirement_nodes 建来源查询索引。

基础需求、任务、验收报告、资源池、权限和审计表须已存在。已有任务状态应为 pending/in_progress/completed/canceled，已有 task_type 如存在应为 normal/acceptance；遇其他值先排查，不自动改写。02 可重复执行，须在新后端接流量前完成。它补齐三条 Agent 接口元数据和两条审计规则，并撤销这三条独立授权，使其复用既有 Web 权限。即使测试台和自动抽选关闭，Agent MCP 就绪探针仍依赖这些记录。运行 03 时使用 `-v ON_ERROR_STOP=1`，通过后检查后端 `/api/agent/health/ready` 和 Agent MCP `/agent-mcp/health/ready` 均返回 200，再接流量。

安装及升级均不新增复验自定义触发器/触发器函数，也不删除其他业务触发器；事务、权限、版本、唯一约束、外键和 CHECK 保留。SQL 本身不抽选或发送消息。使用 psql 时完整执行并遇错停止：`-v ON_ERROR_STOP=1 -X -f`。

## 配置和流程不变项

REQ-12387 计划触发时间去重：已有库先执行 `../../migrations/20261120_product_acceptance_run_occurrence.sql`，再部署匹配代码。切换期间暂停复验调度／新批次写入口，旧代码使用的周唯一冲突目标在迁移后不再存在。迁移使用 5 秒锁等待和 60 秒语句超时，仅将 runs 的唯一约束从 `(environment,policy_key,week_start)` 改成 `(environment,policy_key,scheduled_at)`，保留全部批次、候选、参与凭证和任务；不新增表、字段、触发器或函数。可重复执行。新装使用当前 `01_schema.sql`，无需再执行该迁移。同周允许多个未来计划时刻，重复触发同一时刻仍只建立一批；已参与需求不重复抽选。旧批次不自动恢复，迁移也不补跑已错过的时间。

正式及测试抽选的需求池仅纳入创建人当前有效角色为 PD 的需求：按 requirements.created_by 关联有效用户及 user_roles 中最新的有效角色绑定。创建人缺失、账号无效或角色不是 PD 时不入池，不以主执行 PD 或验收任务经办人替代。创建人的角色变化不重写已冻结批次。

必须配置非空 ProductAcceptanceReview.SpaceIDs，不会回退全空间；InitialWeekStart、Schedule、LeaderBusinesses、Enabled、LarkNotify 等仍由 Nacos 提供。LeaderBusinesses 支持一级、二级业务线 ID；二级配置优先，无二级配置时回退一级，二级已配但人员失效时保留异常。两级都未配置 Leader 时仅跳过 Leader 任务/通知，Owner 照常；自验等其他兜底不变。

正式批次中断时，系统管理员从「任务管理 → 正式批次恢复」选择原批次继续处理。入口独立于测试台和自动抽选开关。冻结后沿用原池、随机依据和结果恢复，保留已建任务。普通窗口推进同时保存 completionObservation 补漏。该 JSON 元数据不改变资格哈希。仅模拟抽选停在 sampled，会真实保存参与凭证，但不建任务、不触发创建通知。

## 本地验证与边界

`scripts/test-product-acceptance-regression.sh` 仅连接 127.0.0.1（默认 55439），创建十个独立测试库并在退出时删除，不接受生产 DSN；每组必须实际执行且零 Skip。可设置 AICP_TEST_PG_BIN/AICP_TEST_PG_PORT/AICP_TEST_PG_USER。

覆盖无复验附加报告字段的七表新装/重复安装、入池当时报告/Bug/附件一次存档、删列迁移及旧快照保留、十四→九→八→七迁移和冲突回滚、旧消息状态/UUID/租约保留、告警去重和重试、普通通知提交边界、仅抽选、人工幂等、部分失败及跨周/进程恢复。飞书使用测试替代，不真实发送。本机最小基础表验证不替代目标库真实结构、数据规模和查询计划检查。

最新报告字段精简验收见 `docs/product-acceptance-review/入池一次存档与报告字段移除验收记录.md`；七表精简验收及审计见 `docs/product-acceptance-review/七表精简与上传清理验收记录.md` 和 `docs/audit/REFACTOR-5263-seven-tables-upload-cleanup-audit.md`；此前八表、九表记录保留为历史证据。

### 2026-11-06：移除任务版本校验

新装 `01_schema.sql` 不再向 missions 添加 `mission_version`。Web / Agent 操作不再要求任务版本；事务、行锁、结果版本校验及幂等回执继续生效。冻结报告留档与任务版本无关。

旧库可在新版后端、前端与 Agent MCP 配套发布并退出旧写实例后，执行 `../../migrations/20261106_product_acceptance_remove_mission_version.sql`，仅删除该字段及自身检查约束，不修改普通任务数据。首次安装不执行该清理脚本。历史安装脚本保持原样，仅供升级测试与追溯。

### 首次安装脚本整理

`01_schema.sql` 和 `01_new_tables_only.sql` 直接定义七张新表的最终字段与约束，不再包含新表的补列、旧约束替换和重复 scope 校验。原任务类型/状态调整及来源索引仅保留在完整脚本中。两份文件仍支持在已按当前版本安装的库上重复执行，但不用于修复旧版本表结构；旧版本走对应迁移脚本。

验证记录（本机独占 PostgreSQL，未连接共享/生产库）：整理前后均跑通复检回归；整理后 44 项真实数据库回归与 29 项其他顶层检查通过、零 Skip。两份安装脚本的复检 DDL 一致；前后目录对比确认字段、索引及其余约束定义一致，仅移除重复的 chk_acceptance_receipt_scope 复合校验，其组成规则仍全部保留。日志：`/tmp/codrive-first-sql-before-tests.log`、`/tmp/codrive-first-sql-after-tests.log`、`/tmp/codrive-first-sql-equivalence.log`。
