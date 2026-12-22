# 历史视图迁移入口

当前使用 **[Archery 保守兼容版](archery/README.md)**，预检、备份、迁移、验收与回滚分开，每个文件一条纯 SQL，不依赖跨语句事务或会话状态。线上尚未执行。

父目录 `plan.sql`、`precheck.sql`、`migrate.sql`、`verify.sql`、`rollback.sql` 及 `test_migration.py` 为之前的 psql 参考实现，不得提交到 Archery。旧说明保存在 `README.psql-reference.md`，仅作为历史记录；它的“整批失败自动回滚”等承诺不适用于当前 Archery 分步方案。
