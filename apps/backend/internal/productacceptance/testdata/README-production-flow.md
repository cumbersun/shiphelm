# 生产七表结构回归

测试仅使用数据库名以 `product_acceptance_production_` 开头的独立本地 PostgreSQL，拒绝共享业务库。每个用例在事务中创建平台前置表和真实七表 Schema，结束回滚；无需在测试库或生产库初始化数据。

```sh
createdb product_acceptance_production_ci
export PRODUCT_ACCEPTANCE_PRODUCTION_SCHEMA_TEST_DSN="host=$PGHOST port=$PGPORT user=$PGUSER dbname=product_acceptance_production_ci sslmode=disable"
go -C apps/backend test ./internal/productacceptance -run 'TestProduction|TestSameOwnerLeaderReviewPostgres|TestTemplateKeyPoolPostgres' -count=1 -v
go -C apps/backend test ./internal/logic -run TestProductionAcceptanceHistoryAndActivityPostgres -count=1 -v
```

升级测试分别从七表新安装 Schema 和 14→9→8→7 历史迁移建立基线，再执行两次 REQ-12387 迁移。验证旧历史完整、旧命令幂等重放、新结果保存与说明更正，以及通知和指派约束仍拒绝无效数据。

完整流程覆盖资格采集、批次冻结、Owner/Leader 抽选与指派、管理覆盖及幂等、建单与事件失败回滚、通知退避与租约、保存并完成、更正留痕、转派与旧经办人拒绝、重开再保存、告警摘要/投递/恢复、测试台清理及无关手工任务保留。外部发送使用 Fake，不调用真实通知服务。

生产只执行 `sql/migrations/20261118_acceptance_review_exemption.sql`，不要执行测试夹具或用旧独立表补建脚本。
