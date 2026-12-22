-- REQ-3732 · C′/A：把对方回的话存下来
--
-- 为什么要这一列：
--   平台原来只存响应体的 sha256，原文丢掉。于是当对方回 `HTTP 200` 却在响应体里说
--   "我没收下"（Lark 群机器人就是这样）时，用户在投递记录里只看到绿色的「已送达」，
--   完全无从判断。实测有 21 条这样的假成功。
--   存下原文（截断）之后，"送到了但对方不认"这件事才在页面上可见。
--
-- 为什么截断到 2KB：
--   sendWebhook 最多读对方响应体 64KB。一整页 HTML 铺进投递记录会把页面撑爆，
--   而真正有用的线索基本都在开头。应用层按 rune 截断后写入，这里只是给个上限。
--
-- 幂等：IF NOT EXISTS，可重复执行。
-- owner：ADD COLUMN 不新建数据库对象，列的属主跟随表，无需 ALTER ... OWNER TO。
-- 锁：PostgreSQL 11+ 加带默认值的列不重写表，是瞬时的 ACCESS EXCLUSIVE，安全。

ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS response_body_excerpt text NOT NULL DEFAULT '';

COMMENT ON COLUMN webhook_deliveries.response_body_excerpt IS
    '对方响应体原文（截断）。用于判断「回了 2xx 但其实没收下」，由应用层限长后写入。';
