-- REQ-3732 Codrive Webhook 能力完善 · 个人订阅的数据层改动
--
-- 幂等：整份可重复执行。
-- pre 与 prod 同库，本脚本**只跑一次**（在 pre 阶段跑，prod 清单标"不要执行"）。
-- 本脚本不含 CREATE INDEX CONCURRENTLY，可整体放进一个事务块。

-- ---------------------------------------------------------------------------
-- 0. 预检：确认待建对象会落在既有 webhook 表所在的 schema
-- DBA 平台跑脚本时的 search_path 未必是 public。若 current_schema() 指向别处，
-- 下面的 CREATE TABLE 会把表建到那个 schema 里，应用按自己的 search_path 根本看不到，
-- 表现为运行时 "relation does not exist"。先炸在这里，比建完再发现便宜。
-- ---------------------------------------------------------------------------
DO $$
DECLARE v_schema name;
BEGIN
  SELECT schemaname INTO v_schema FROM pg_tables WHERE tablename = 'webhook_subscriptions';
  IF v_schema IS NULL THEN
    RAISE EXCEPTION 'webhook_subscriptions 不存在，请先执行 scripts/sql/V018__webhooks.sql';
  END IF;
  IF v_schema <> current_schema() THEN
    RAISE EXCEPTION 'current_schema()=% 与 webhook_subscriptions 所在 schema=% 不一致：请先 SET search_path TO %I 再执行本脚本',
      current_schema(), v_schema, v_schema;
  END IF;
END $$;

-- ---------------------------------------------------------------------------
-- 1. 个人订阅的检索索引
-- 部分索引：只覆盖 scope_type='user' 的行，不影响既有 space/global 订阅的规模。
-- 服务于两类查询：列"我的推送"、建之前数"我已经有几条"。
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS ix_webhook_subscriptions_user
  ON webhook_subscriptions (scope_id)
  WHERE scope_type = 'user';

-- ---------------------------------------------------------------------------
-- 2. 扇出游标表
-- backend webhook worker 的新循环按 id 单调扫 nexus_outbox，进度记在这里。
-- 一条 lane 一行，多实例靠 SELECT ... FOR UPDATE SKIP LOCKED 抢这一行。
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS webhook_fanout_offsets (
  lane       TEXT PRIMARY KEY,
  offset_id  BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ---------------------------------------------------------------------------
-- 3. 新对象的 owner 移交
-- 2026-09-14 生产事故的教训：DBA 代跑时建对象的账号 != 用对象的账号，
-- 脚本全绿、第一次 INSERT 才炸 42501。
-- 但**不能写死角色名**：test 库的应用角色是 gateai_aicp_rw（gateai_codriver_rw
-- 在 test 根本不存在），生产是 gateai_codriver_rw。写死任一个都会在另一边失败。
-- 从既有 webhook_subscriptions 继承 owner，天然与本库一致。
-- ---------------------------------------------------------------------------
-- 只有 webhook_fanout_offsets 这一个新对象需要移交：
--   · 索引的属主永远跟随表，PostgreSQL 不支持也不需要单独 ALTER INDEX ... OWNER TO；
--   · 约束、列都属于表本身；
--   · **本次没有新建任何 SEQUENCE**（游标表主键是 lane TEXT，其余表主键是 gen_random_uuid()），
--     所以 2026-09-14 那次 "nextval 42501" 的成因在本批不存在。
DO $$
DECLARE
  v_owner name;
  v_grant record;
BEGIN
  SELECT tableowner INTO v_owner
    FROM pg_tables
   WHERE schemaname = current_schema() AND tablename = 'webhook_subscriptions';
  IF v_owner IS NULL THEN
    RAISE EXCEPTION 'webhook_subscriptions 不存在，请先执行 scripts/sql/V018__webhooks.sql';
  END IF;
  EXECUTE format('ALTER TABLE webhook_fanout_offsets OWNER TO %I', v_owner);

  -- owner 独占全部权限、不会自动传给别人；若本库里应用角色是靠 GRANT（而不是 owner）
  -- 访问 webhook_subscriptions 的，光移交 owner 仍然会让它读不到新表。把授权一并复制过来。
  FOR v_grant IN
    SELECT DISTINCT grantee, privilege_type
      FROM information_schema.role_table_grants
     WHERE table_schema = current_schema()
       AND table_name = 'webhook_subscriptions'
       AND grantee <> v_owner
  LOOP
    EXECUTE format('GRANT %s ON webhook_fanout_offsets TO %I', v_grant.privilege_type, v_grant.grantee);
  END LOOP;
END $$;

-- ---------------------------------------------------------------------------
-- 3b. 事后断言：凡是能写 webhook_subscriptions 的角色，必须也能写新表
-- 这一条是给"脚本全绿、第一次写入才炸 42501"准备的：把那次运行时事故提前到这里。
-- ---------------------------------------------------------------------------
-- 参照表取 webhook_subscriptions ∪ webhook_deliveries：前者是本脚本 owner 的锚点，
-- 后者是**正在运行的投递 worker 每次投递都要写**的表——凡是能写它的角色，就是应用角色。
DO $$
DECLARE
  v_role    name;
  v_checked int := 0;
BEGIN
  FOR v_role IN
    SELECT DISTINCT grantee
      FROM information_schema.role_table_grants
     WHERE table_schema = current_schema()
       AND table_name IN ('webhook_subscriptions', 'webhook_deliveries')
       AND privilege_type = 'INSERT'
       AND grantee <> 'PUBLIC'
  LOOP
    v_checked := v_checked + 1;
    IF NOT (has_table_privilege(v_role, 'webhook_fanout_offsets', 'INSERT')
        AND has_table_privilege(v_role, 'webhook_fanout_offsets', 'UPDATE')
        AND has_table_privilege(v_role, 'webhook_fanout_offsets', 'SELECT')) THEN
      RAISE EXCEPTION '角色 % 能写既有 webhook 表却写不了 webhook_fanout_offsets：owner/授权没到位，扇出上线后会 42501', v_role;
    END IF;
  END LOOP;
  IF v_checked = 0 THEN
    RAISE EXCEPTION '没找到任何能写 webhook 表的角色——本断言等于没做，请人工确认应用角色对 webhook_fanout_offsets 的读写权限';
  END IF;
  RAISE NOTICE '[REQ-3732] webhook_fanout_offsets 读写权限已核对通过的角色数：%', v_checked;
END $$;

-- ---------------------------------------------------------------------------
-- 4. webhook_events.status 放开 'stale'
-- A8 / Q4 已拍板：老路径"无匹配事件每分钟回收"加 24h 上限，超时置 stale 不再回收。
-- 现有约束 chk_webhook_events_status 只允许 ('pending','dispatched')——
-- 不先改这里，那条 UPDATE 一执行就是 23514 check_violation。
-- 沿用原约束的 NOT VALID：不回扫存量 4 万行，只约束新写入。
-- ---------------------------------------------------------------------------
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_events_status') THEN
    ALTER TABLE webhook_events DROP CONSTRAINT chk_webhook_events_status;
  END IF;
  ALTER TABLE webhook_events
    ADD CONSTRAINT chk_webhook_events_status
    CHECK (status IN ('pending', 'dispatched', 'stale')) NOT VALID;
END $$;

-- ---------------------------------------------------------------------------
-- 5. user lane 的游标初始化
-- **必须初始化为当前最大 id，不能是 0**：置 0 会让新循环第一次运行就把
-- nexus_outbox 里的全部历史事件（test 上 4.6 万条）当成新事件扇出去，
-- 所有订阅者会被历史消息刷屏。从"此刻"开始只推新发生的事。
-- 这一步跑在代码上线之前，其间产生的事件也无人订阅，跳过无损。
-- ---------------------------------------------------------------------------
INSERT INTO webhook_fanout_offsets (lane, offset_id)
SELECT 'user', COALESCE(MAX(id), 0) FROM nexus_outbox
ON CONFLICT (lane) DO NOTHING;
