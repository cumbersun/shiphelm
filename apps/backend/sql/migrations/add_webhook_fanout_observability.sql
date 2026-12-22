-- REQ-3732：给扇出游标行加"上一轮跑成什么样"，让循环无法静默失败。
--
-- 为什么要加：2026-09-15 在 test 上，扇出循环停了两次，
-- 第一次是被老路径开关连坐，第二次原因至今未明——**两次都毫无痕迹**：
-- 配置对、接口通、页面不报错、进程不重启、数据库没有慢查询，
-- 唯一的症状是游标不动。没有日志权限时，这种故障基本无法定位。
--
-- 一个后台循环允许失败，但不允许**不留痕迹地**失败。
-- 这三列让任何人用一条 SQL 就能回答"它还在跑吗、上一轮做了什么、为什么停了"。
ALTER TABLE webhook_fanout_offsets ADD COLUMN IF NOT EXISTS last_run_at    TIMESTAMPTZ;
ALTER TABLE webhook_fanout_offsets ADD COLUMN IF NOT EXISTS last_outcome   TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_fanout_offsets ADD COLUMN IF NOT EXISTS last_error     TEXT NOT NULL DEFAULT '';
