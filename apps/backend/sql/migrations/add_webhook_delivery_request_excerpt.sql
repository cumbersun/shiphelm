-- REQ-3732 · 投递记录要能看"我们当时到底发了什么"
--
-- 为什么要这一列：
--   投递记录这一页存在的唯一理由是排查。排查的第一个问题永远是"你们发给我的是什么"。
--   原来只存请求体的 sha256，原文丢掉；读的时候按现在的代码"重算一份"不是当时发的字节——
--   Lark 格式经过变换，变换文案一改，历史记录就跟着变，签名也对不上。
--   与 response_body_excerpt 对称：一列存"我们说了什么"，一列存"对方回了什么"。
--
-- 截断：应用层按 rune 截到 4000 字（通用信封通常 1–3KB，整条能放下；超长的 payload 留头部）。
-- 幂等：IF NOT EXISTS。owner：ADD COLUMN 不新建对象，无需 OWNER TO。
-- 锁：带默认值的加列在 PG11+ 不重写表。

ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS request_body_excerpt text NOT NULL DEFAULT '';

COMMENT ON COLUMN webhook_deliveries.request_body_excerpt IS
    '当时真正发出去的请求体原文（截断）。排查"你们发给我的是什么"用；由应用层限长后写入。';
