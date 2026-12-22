# 历史视图迁移：Archery 保守兼容版

状态：已准备文件并在本机隔离 PostgreSQL 验证，未连接、查询或修改线上业务数据，未通过 Archery 提交工单，未部署。本文替代之前的 psql 执行方案；父目录旧版 SQL 仅供历史参考，不提交 Archery。

## 1. 兼容边界

提交到 Archery 的文件全部是纯 PostgreSQL SQL，每个文件只有一条 SELECT、CREATE TABLE、INSERT、UPDATE 或 DELETE。没有反斜杠客户端命令、会话变量、显式 BEGIN/COMMIT、WITH/递归 CTE、DO、存储过程、临时表、临时视图、自定义函数、LOCK、SET、RETURNING、ON CONFLICT、CREATE SCHEMA 或授权变更。DDL、备份、更新及查询验收完全分开。

由于未掌握你们全部审核规则，这里保证的是上述语法结构与独立连接执行能力；并未声称已经通过生产 Archery 审核。SQL 仍使用业务库自身依赖的 PostgreSQL UUID、JSONB、JSON 聚合/转换和标量子查询。如审核器连这些语法也限制，需要由 DBA 按实际报错进一步适配，不能删除原值校验来绕过审核。

不假设一次工单的多条语句会在同一事务执行，也不要求不同工单复用数据库连接。每条语句只能保证自身原子性，整批允许出现“只建了目录”“只改了归档、尚未规范可见范围”的中间状态。每个阶段必须单独查询验收，异常立即暂停，不能把工单提交成功或影响 0 行当作迁移完成。

## 2. 迁移规则保持一致

历史空间视图设为公开，个人视图设为指定成员；保留 scope、创建者、成员、协作者、团队授权、业务线读取授权、可见空间、数据源、筛选/分组/排序/列、固定清单、快捷筛选、收藏和置顶。空间视图从非公开改公开仍需单独批准，不由脚本默认勾选。

归档判断改到本地离线脚本中执行，不在数据库运行递归 SQL：仅一条主导业务线 lead_business 正向 equals/in 条件、单个业务线 ID、所有逻辑分组均为 AND 时自动归档。OR、多选、否定、重复条件、快捷筛选或关联对象中的业务线不自动推断。按所属空间和业务线 ID 创建/复用空间级根目录；二级目录名采用“一级 / 二级”路径，不将二级提升为一级。

已有归档、已删除、历史截止时间之后的视图跳过；业务线失效、不属于所属空间、目录名冲突或超过 20 字等情况留未归档。负责人失效的记录交管理员处理，脚本不代换负责人。目录不授予视图读取或维护权限。

未归档权限收口代码沿用已完成的修复：创建者维护信息/数据源/授权及删除；协作者只编辑配置；只读成员只能查看；系统管理员治理空间视图，不自动治理个人视图。必须先发布并验收权限修复，再执行数据迁移；SQL 回滚不回退权限代码。

## 3. 文件和阶段

| 文件/目录 | 提交方式与作用 |
|---|---|
| precheck/views.sql | SQL 查询：导出视图及完整原始快照 |
| precheck/businesses.sql | SQL 查询：导出业务线目录信息 |
| precheck/folders.sql | SQL 查询：导出现有文件夹 |
| precheck/space_business.sql | SQL 查询：导出空间业务线关联 |
| precheck/counts.sql | SQL 查询：核对以上四份导出的条数 |
| backup_table.sql | 单独 DDL 工单：创建一张普通备份表 |
| generate.py | 仅本地读取 CSV/JSON、分析和生成 SQL，不连接数据库 |
| example/ | 合成数据生成的完整 SQL 示例，仅供审阅，禁止提交生产 |
| test_archery.py | 逐文件、逐新连接执行的隔离 PostgreSQL 回归 |

实际变更文件需要真实 ID 和原始快照，故不能凭空生成可直接更新生产的语句。当前已交付纯 SQL 预检、备份表 DDL、离线生成器和完整合成示例；之后由执行人在 Archery 导出并审核清单，再生成与这些生产记录一一对应的变更/回滚文件。本次没有执行线上预检。

## 4. 预检与审核（查询区、本地执行）

将 precheck 下五条 SELECT 分别放入 Archery 查询区运行，四份明细按原列名、UTF-8、带表头 CSV 导出为 views.csv、businesses.csv、folders.csv、space_business.csv；counts 查询导出为 counts.csv。不要用页面默认只显示的前若干行代替完整导出。五份文件放在同一个受控本地目录。

默认预检查询没有业务数据写入，也没有嵌入假定的历史切换时间；导出有效视图后，在本地使用确认过的真实切换时刻筛选。历史截止时间必须带时区。离线生成器会比对 counts.csv 与四份明细条数，发现缺页、截断或条数不一致就拒绝继续。由于查询分开执行，建议在低写入窗口连续导出；实际备份时还会逐条复核完整快照，以发现同条数但内容发生变化的情况。

以下是本地终端命令，不是提交给 Archery 的 SQL：

```bash
cd apps/backend/sql/manual/query_view_legacy_20261030/archery
python3 generate.py plan --cutoff '<确认的历史切换时刻，ISO-8601，带时区>' --exports '<CSV目录>' --out reviewed-plan.json
```

reviewed-plan.json 中 approved 和 approve_public 默认均为 false。只修改这两个布尔字段；其他字段原样保留。先少量审批、按所属空间分批，action=skip 不可批准。不确定的个人孤儿视图、无效负责人或业务线记录保持未批准。

```bash
python3 generate.py generate --cutoff '<同一历史切换时刻>' --exports '<CSV目录>' --plan reviewed-plan.json --batch-id '<新批次 UUID>' --out '<新的输出目录>'
```

生成器对照原始导出重新计算计划，禁止篡改目标权限、目录、数据源或原始快照；没有批准记录、重复记录、批准 skip、未明确批准的公开范围扩大均拒绝。输出目录不允许已有 SQL，避免覆盖旧批次。manifest.json 保存批次号、目标视图、新建目录和每条 SQL 的 SHA-256。重复执行同一套 SQL 不覆盖首次备份、不重复创建目录；不要重新生成同一批次后混用不同版本的 SQL。

CSV、审核 JSON、备份和生成的 SQL 都包含内部授权信息，按受控运维材料保管。飞书文档只存方案、生成器和合成示例，不放真实导出的人员授权明细或数据库凭据。

## 5. 备份、迁移与验收（分开工单）

执行前先发布未归档权限修复并验收，安排短暂的视图维护窗口。纯单语句方案没有跨表锁，不能承诺在用户持续编辑、多人同时迁移时整批一致；必须控制写入窗口，不能并发运行多个迁移批次。统一使用同一数据库和相同数据库会话时区，避免 JSON 时间戳表示差异导致原值校验不匹配。

| 顺序 | 输出目录 | 通过标准 |
|---|---|---|
| 1 | 01_backup_ddl | 单独建表，确认字段和主键 |
| 2 | 02_backup | 每条对象备份 INSERT；不修改业务表 |
| 3 | 02_backup_verify | 每条视图 state=backup_ready |
| 4 | 03_folders | 仅创建本批缺少的业务线目录 |
| 5 | 03_folders_verify | 新目录 state=folder_ready |
| 6 | 04_settings | 逐视图更新/新增 settings，先归档，保留其他配置 |
| 7 | 04_settings_verify | state=settings_ready 或 migrated |
| 8 | 05_visibility | 逐视图规范公开/指定成员，最后才扩大可见范围 |
| 9 | 06_verify | 全部目标视图 state=migrated |

每个文件可单独提交，建议一条 SQL 一个小工单；同一阶段的多条语句即使允许放入一个工单，也不能假设其中某条失败会撤销其他语句。未达到该阶段通过标准就停止后续步骤，记录已成功的文件和影响行数。

备份表 public.query_view_legacy_backup_20261030 使用 batch_id + object_kind + object_id 联合主键，记录不可覆盖的 before_json 与预期 after_json。没有有效备份，变更语句不会更新目标。备份行的当前快照与导出不一致时不插入；成员、团队、可见空间、快捷筛选和原 settings 都参与校验。

各 UPDATE/DELETE 直接对目标行原值进行校验，同时核对备份快照；用户修改过的记录不会被盲目覆盖。settings 仅改变 folder_id、JSON 中 folderId 及列 revision；其余 JSON 和来源保留。未归档维持 folder_id=NULL，不创建真实“未归档”目录。Archery 版保留原 query_views.updated_at，使用 settings.revision 递增使旧 settings 草稿失效；不额外改写视图查询配置。

新目录 UUID 在本地按批次和空间/业务线生成，SQL 不调用数据库生成 UUID；created_at 使用生成 SQL 时的固定时间。目录变更或业务线失效会使对应后续语句校验不匹配，验收显示冲突。

影响 0 行可能是重复执行、原值已变化、缺失备份或目标状态已达到；必须看验收 state。backup_missing、conflict、not_migrated、settings_only、conflict_or_not_applied 等都不能作为完成。若导出已过期，重新导出审核并使用新批次；不要删除 WHERE 或强行修改备份。

## 6. 分步回滚与中途失败恢复

| 顺序 | 输出目录 | 作用 |
|---|---|---|
| 1 | 07_rollback_visibility | 先恢复原可见范围，避免继续扩大访问 |
| 2 | 08_rollback_settings | 再恢复原归档、settings 和 revision；原先无 settings 的删除本批新增行 |
| 3 | 09_rollback_folders | 只清理本批新建且未变化、无视图/子目录/收藏引用的目录 |
| 4 | 10_rollback_verify | 每个视图与本批目录的 state 均为 restored |

只执行了目录创建或 settings 的中间状态也可按此顺序回滚。某条回滚影响 0 行时，其余语句不会自动撤销；验收会区分已恢复和冲突。视图在迁移后被修改，恢复语句不满足完整快照条件时保留用户的新状态，需人工处理该条记录；不会为了凑齐批次强制覆盖。

目录出现新增视图、子目录、收藏或名称等变化时不会删除，验收显示 folder_retained_or_conflict。复用的原目录从不删除。备份表保留，不随回滚清空；回滚 SQL 仅恢复数据，已完成的权限代码保持生效。多个批次如涉及同一视图，先核对依赖并按逆序恢复。

恢复后不要用旧批次再次上线，重新导出、审核并生成新批次。生产库自己的全量备份仍应由执行人按既有流程准备。

## 7. 验证结果与限制

本机隔离 PostgreSQL 已验证：每文件单语句、每次执行新建连接、完整迁移与逐步回滚、只执行 settings 后回滚、重复执行不覆盖备份、过期快照不更新、个人/空间可见范围映射、授权和来源保留、同名业务线冲突、CSV 截断拒绝、公开扩大未审批拒绝，以及用户后续修改不会被回滚覆盖。

```bash
# 仅本地隔离 *_test 库运行；测试会重建该测试库 public schema。
QUERY_VIEWS_MIGRATION_TEST_DSN='<隔离 *_test 库 DSN>' python3 test_archery.py
```

沿用上轮已经通过的未归档权限单元/HTTP 回归和后端构建；本轮没有修改后端行为。尚未通过生产 Archery 审核，也未确认生产历史切换时刻、数据规模及执行耗时。线上预检和执行均待后续明确安排。
