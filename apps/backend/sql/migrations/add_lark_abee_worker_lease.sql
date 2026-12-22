-- REQ-3730 Lark @Abee：长连接单实例选主用的租约表。
--
-- 为什么需要它：Abee 机器人走的是**飞书长连接**（larkws），每个启动了 worker 的进程都会
-- 自己连一条，飞书把每条消息投给其中任意一条。而会话状态（limen threadID、写前确认票）
-- 在进程内存里，于是同一段对话的相邻两轮落到不同 Pod 时，上一轮的上下文和确认票就都不见了。
-- 2026-09-22 test 实测：出卡那一轮把票存进了 A 进程，用户回「确认」被 B 进程接走，
-- B 的 store 里什么都没有，于是回「当前没有待确认的操作」，这笔写入无声丢失。
-- test 有 5 个泳道共用同一份 Nacos（LarkAbee.Enabled=true），生产 api 是 2 副本，
-- 都会犯，只是概率不同（1/5 与 1/2）。
--
-- 这张表让同一时刻只有一个进程持有长连接：抢到租约的跑，其余待命；持有者定期续租，
-- 挂掉后租约过期由别人接管。
--
-- 纯新增表，不动任何存量表。**pre 与 prod 同库**，所以这份脚本在 pre 跑就等于在 prod 跑了——
-- 对还没有 larkabee 的生产代码完全无害（没人读写它），可以放心先 pre 后 prod。
-- 回滚直接 DROP TABLE。

CREATE TABLE IF NOT EXISTS lark_abee_worker_leases (
    -- 租约名。每个 Lark AppID 一行（'lark-abee-worker-' + AppID 哈希）；旧版的固定键会自然过期。
    name       varchar(64)  PRIMARY KEY,
    -- 持有者标识：Pod 名 + 进程内随机后缀。同一个 Pod 重启后不会误认为还是自己。
    holder     varchar(191) NOT NULL,
    -- 过期时刻。续租就是往后推；抢占的判据是 expires_at <= now()。
    expires_at timestamptz  NOT NULL,
    updated_at timestamptz  NOT NULL DEFAULT now()
);

COMMENT ON TABLE lark_abee_worker_leases IS 'Lark Abee 长连接的单实例租约：同一时刻只允许一个进程持有飞书长连接';
COMMENT ON COLUMN lark_abee_worker_leases.holder IS '持有者标识（Pod 名+随机后缀）；抢占与续租都按它比对';
COMMENT ON COLUMN lark_abee_worker_leases.expires_at IS '租约到期时刻；过期后任何实例都可抢占，故障接管时间上界即为租约时长';
