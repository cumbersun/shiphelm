-- ============================================================================
-- webhook outbox + governance schema（Nexus 回传 / Codrive webhook 发版迁移）
-- 用途：建立 webhook 发件箱（outbox）与投递治理所需的全部表/列/约束/索引。
--   - webhook_subscriptions        订阅（含 nexus-platform preset、payload_mode）
--   - webhook_events               事务性 outbox 事件
--   - webhook_deliveries           每订阅一条的投递记录
--   - webhook_delivery_attempts    每次投递尝试明细
-- 幂等：全部 IF NOT EXISTS / ADD COLUMN IF NOT EXISTS / 约束存在性判断，
--   既可在全新库执行，也可在已迁移库重复执行，不会报错。
-- 事务：整体 BEGIN/COMMIT；脚本内均为普通 CREATE INDEX（非 CONCURRENTLY），
--   可安全放在事务里。
-- 对应代码：internal/repo/webhook_sqlx.go、internal/logic/webhook_*、
--   internal/pkg/webhook/payload.go、internal/svc/service_context.go。
-- ============================================================================

BEGIN;

-- gen_random_uuid() 依赖
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- ---------------------------------------------------------------------------
-- 1. 表结构
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS webhook_subscriptions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL,
  scope_id TEXT NOT NULL DEFAULT '',
  preset TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL,
  method TEXT NOT NULL DEFAULT 'POST',
  timeout_seconds INT NOT NULL DEFAULT 10,
  events JSONB NOT NULL DEFAULT '[]',
  filters JSONB NOT NULL DEFAULT '{}',
  headers JSONB NOT NULL DEFAULT '{}',
  secret_ref TEXT NOT NULL DEFAULT '',
  secret_ciphertext TEXT NOT NULL DEFAULT '',
  signature_algo TEXT NOT NULL DEFAULT 'hmac-sha256',
  signature_header TEXT NOT NULL DEFAULT 'X-Codrive-Signature',
  payload_mode TEXT NOT NULL DEFAULT 'standard',
  payload_template JSONB NOT NULL DEFAULT '{}',
  max_concurrency INT NOT NULL DEFAULT 0,
  max_requests_per_minute INT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  paused_by_system BOOLEAN NOT NULL DEFAULT FALSE,
  paused_reason TEXT NOT NULL DEFAULT '',
  consecutive_failures INT NOT NULL DEFAULT 0,
  created_by TEXT NOT NULL DEFAULT '',
  updated_by TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS webhook_events (
  id BIGSERIAL PRIMARY KEY,
  event_id UUID NOT NULL UNIQUE,
  event_type TEXT NOT NULL,
  aggregate_type TEXT NOT NULL,
  aggregate_id TEXT NOT NULL,
  object_type TEXT NOT NULL DEFAULT '',
  object_id TEXT NOT NULL DEFAULT '',
  aggregate_version BIGINT NOT NULL DEFAULT 0,
  scope_type TEXT NOT NULL DEFAULT '',
  scope_id TEXT NOT NULL DEFAULT '',
  payload JSONB NOT NULL,
  payload_hash TEXT NOT NULL DEFAULT '',
  actor_user_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  lane TEXT NOT NULL DEFAULT 'default',
  trace_id TEXT NOT NULL DEFAULT '',
  correlation_id TEXT NOT NULL DEFAULT '',
  causation_id TEXT NOT NULL DEFAULT '',
  occurred_at TIMESTAMPTZ NOT NULL,
  available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  subscription_id UUID NOT NULL REFERENCES webhook_subscriptions(id),
  event_id TEXT NOT NULL,
  event_type TEXT NOT NULL,
  object_type TEXT NOT NULL DEFAULT '',
  object_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  attempt_count INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  request_hash TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  response_body_hash TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  trace_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(subscription_id, event_id)
);

CREATE TABLE IF NOT EXISTS webhook_delivery_attempts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  delivery_id UUID NOT NULL REFERENCES webhook_deliveries(id),
  attempt_no INT NOT NULL,
  request_hash TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  response_body_hash TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  trace_id TEXT NOT NULL DEFAULT '',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  finished_at TIMESTAMPTZ,
  UNIQUE(delivery_id, attempt_no)
);

-- 注：nexus_integration_connections（space → connection 映射）已废弃。
-- 相关 Go 代码在 commit 33e7e374「fix: nexus」中删除，connection 改由
-- nexus 侧按 api 凭证解析，后端不再维护此表，故发版不再建它。

-- ---------------------------------------------------------------------------
-- 2. 旧库补列（在上述列加入前建库的环境升级用；新库为 no-op）
-- ---------------------------------------------------------------------------

ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS secret_ciphertext TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS signature_header TEXT NOT NULL DEFAULT 'X-Codrive-Signature';
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS paused_by_system BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS paused_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS consecutive_failures INT NOT NULL DEFAULT 0;
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS max_concurrency INT NOT NULL DEFAULT 0;
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS max_requests_per_minute INT NOT NULL DEFAULT 0;
ALTER TABLE webhook_events ADD COLUMN IF NOT EXISTS trace_id TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_delivery_attempts ADD COLUMN IF NOT EXISTS trace_id TEXT NOT NULL DEFAULT '';

-- ---------------------------------------------------------------------------
-- 3. CHECK 约束（存在则跳过；NOT VALID 避免锁存量行校验）
-- ---------------------------------------------------------------------------

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_subscriptions_payload_mode'
  ) THEN
    ALTER TABLE webhook_subscriptions
      ADD CONSTRAINT chk_webhook_subscriptions_payload_mode
      CHECK (payload_mode IN ('standard', 'transformed')) NOT VALID;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_events_status'
  ) THEN
    ALTER TABLE webhook_events
      ADD CONSTRAINT chk_webhook_events_status
      CHECK (status IN ('pending', 'dispatched')) NOT VALID;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_deliveries_status'
  ) THEN
    ALTER TABLE webhook_deliveries
      ADD CONSTRAINT chk_webhook_deliveries_status
      CHECK (status IN ('pending', 'sending', 'succeeded', 'retry_wait', 'failed_final')) NOT VALID;
  END IF;
END $$;

-- ---------------------------------------------------------------------------
-- 4. 索引
-- ---------------------------------------------------------------------------

-- 派发扫描：按 status/lane/available_at 取待派发事件
CREATE INDEX IF NOT EXISTS idx_webhook_events_dispatch
  ON webhook_events(status, lane, available_at, id);

-- 聚合版本查询（同一聚合的乱序/陈旧抑制）
CREATE INDEX IF NOT EXISTS idx_webhook_events_aggregate
  ON webhook_events(aggregate_type, aggregate_id, aggregate_version);

-- 事件自然键去重（含 payload_hash，区分同版本不同内容）
DROP INDEX IF EXISTS idx_webhook_events_natural_key;
CREATE UNIQUE INDEX IF NOT EXISTS idx_webhook_events_natural_key
  ON webhook_events(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash);

-- 投递重试扫描
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_retry
  ON webhook_deliveries(status, next_attempt_at, id);

-- 按对象查投递状态
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_object
  ON webhook_deliveries(object_type, object_id, status);

-- 投递尝试明细
CREATE INDEX IF NOT EXISTS idx_webhook_delivery_attempts_delivery
  ON webhook_delivery_attempts(delivery_id, attempt_no);

COMMIT;

-- ---------------------------------------------------------------------------
-- 验证（执行后手动核对，应为 4 张表 + 6 个自定义索引）
-- ---------------------------------------------------------------------------
-- SELECT tablename FROM pg_tables
--   WHERE tablename IN ('webhook_subscriptions','webhook_events','webhook_deliveries',
--                       'webhook_delivery_attempts')
--   ORDER BY tablename;
-- SELECT indexname FROM pg_indexes WHERE indexname LIKE 'idx_webhook%'
--   ORDER BY indexname;
