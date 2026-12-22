-- 快速建单二期 F7 + F13：Bug 的空间归属列，以及枚举默认值标记。
--
-- ⚠️ 执行方式（预发库=生产库，务必按此执行）
--   psql "<连接串>" -v ON_ERROR_STOP=1 -f 本文件
--   **不要加 --single-transaction / -1**：CREATE INDEX CONCURRENTLY 不能在事务块内执行。
--   三条语句都是幂等的（IF NOT EXISTS），中途失败可直接重跑，不需要手工清理。
--
-- 锁与耗时（PostgreSQL 16.8 实测口径）
--   1) bugs 加可空列：纯元数据操作，不重写表，毫秒级。
--   2) enum_configs 加 NOT NULL DEFAULT false：PG 11 起常量默认值同样只改元数据、
--      不重写表（attmissingval 机制）；本库 PG 16.8，且该表仅数十行。
--   3) 建索引用 CONCURRENTLY：只持 SHARE UPDATE EXCLUSIVE 锁，**不阻塞读写**。
--      普通 CREATE INDEX 会持 SHARE 锁、阻塞全表 INSERT/UPDATE/DELETE 直到建完——
--      这是活着的生产库，不接受任何写阻塞，所以这里固定用 CONCURRENTLY。
--
-- lock_timeout 是本次最重要的防护，不是可选项：
--   ALTER TABLE 需要 ACCESS EXCLUSIVE 锁。若此刻有长事务正在读 bugs，DDL 会排队等待；
--   而 DDL 一旦进入锁队列，**后续所有新查询（包括普通 SELECT）都会排在它后面**，
--   整张表瞬间对全站不可用。设了超时就退化成"这次没抢到锁，稍后重跑"，
--   而不是把线上拖垮。拿不到锁属正常现象，重跑即可。
SET lock_timeout = '3s';

-- F7 · bugs.space_id
--   Bug 此前没有空间字段，可见性只能靠"业务线属于哪些空间"间接推断
--   （bugs_model.go 的 primary_business_id / bug_business 过滤）。业务线是多对多挂到空间的，
--   一条业务线挂在 N 个空间上，这条 Bug 就在 N 个空间里都可见——一期 P0 跨空间泄漏即源于此。
--   加上直接的空间归属后，可见性可以像需求那样锚在真实的空间 ID 上。
--
--   列可空：存量 Bug 推不出空间的保持 NULL，由读路径回退到旧逻辑，避免"回填不全就查不到"。
ALTER TABLE public.bugs
    ADD COLUMN IF NOT EXISTS space_id uuid;

COMMENT ON COLUMN public.bugs.space_id IS
    'Owning space of the bug; nullable so legacy rows fall back to business-line based visibility';

-- 部分索引：只覆盖未删除的行。bugs 表已有 12 个索引，每加一个都会增加写入开销，
-- 加 WHERE 条件可以把索引体积压到只含活跃数据。
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_bugs_space_id
ON public.bugs(space_id)
WHERE deleted_at IS NULL;

-- F13 · enum_configs.is_default
--   建单时四个枚举字段（bug 类型/所属端/发现手段/发现阶段）在描述里推不出来时需要兜底值。
--   兜底值此前硬编码在提示词里，改配置要改代码；放到数据里，运营可自行调整。
--   NOT NULL DEFAULT false：已有行全部视为"非默认"，不改变现有行为。
ALTER TABLE public.enum_configs
    ADD COLUMN IF NOT EXISTS is_default boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN public.enum_configs.is_default IS
    'Marks the fallback option used when the value cannot be inferred from the description';

-- ─────────────────────────────────────────────────────────────
-- F13 · 兜底值写入（DML，幂等）
--
-- 只加列不写值 = F13 在该环境不生效：模型按 system_prompt 的
-- 「推不出就取 is_default=true 的那项」去找，找不到就**整个字段不填**，
-- 触发 VALIDATION_FAILED 后多跑一轮往返（2026-08-30 test 真机实测，severity 即此症状）。
-- 发布清单原本只校验"期望 N 条"，却没有任何步骤写入这些值——本段补上。
--
-- 每个 field_key 恰好一条默认：先清零再置位，重复执行结果一致。
-- item_key 与 test 环境实测一致（2026-08-31 核对）。
-- ─────────────────────────────────────────────────────────────
WITH wanted(field_key, item_key) AS (
    VALUES ('bugType',         'functional'),   -- 功能逻辑问题
           ('clientType',      'fe'),           -- FE
           ('discoveryMethod', 'qc_test'),      -- QC测试
           ('discoveryPhase',  'test'),         -- 测试
           ('severity',        'major')         -- 主要 P2；与单条建 Bug 后端回落值一致
)
UPDATE public.enum_configs e SET is_default = false
 FROM wanted w
WHERE e.entity_type = 'bug' AND e.field_key = w.field_key AND e.is_default = true;

WITH wanted(field_key, item_key) AS (
    VALUES ('bugType',         'functional'),
           ('clientType',      'fe'),
           ('discoveryMethod', 'qc_test'),
           ('discoveryPhase',  'test'),
           ('severity',        'major')
)
UPDATE public.enum_configs e SET is_default = true
 FROM wanted w
WHERE e.entity_type = 'bug' AND e.field_key = w.field_key
  AND e.item_key = w.item_key AND e.active = true;

-- 自检：下面这句必须返回 5 行、每行 1 条默认；不足说明该环境缺对应 item_key，停止发布。
-- SELECT field_key, count(*) FILTER (WHERE is_default) FROM public.enum_configs
--  WHERE entity_type='bug' AND active=true
--    AND field_key IN ('bugType','clientType','discoveryMethod','discoveryPhase','severity')
--  GROUP BY 1 ORDER BY 1;
