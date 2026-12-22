-- REQ-23874 MCP 使用统计
-- 只含普通 DDL：没有函数、触发器、匿名块、事务控制和 CONCURRENTLY，可逐条执行，也可重复执行。
-- pre 与 prod 共用数据库，只执行一次。先执行本脚本，再发布后端。
-- 应用角色：prod/pre 为 gateai_codriver_rw，test 为 gateai_aicp_rw；在 test 执行时替换角色名。

CREATE TABLE IF NOT EXISTS public.mcp_stat_calls (
 call_id uuid PRIMARY KEY,
 started_at timestamptz NOT NULL,
 ended_at timestamptz,
 duration_ms bigint CHECK (duration_ms >= 0),
 user_id uuid,
 credential_id uuid,
 client_kind text NOT NULL,
 tool_key text NOT NULL,
 outcome text NOT NULL CHECK (outcome IN ('success','failed','pending','unknown')),
 error_code text NOT NULL DEFAULT '',
 producer_instance uuid NOT NULL,
 ingested_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS mcp_calls_time ON public.mcp_stat_calls (started_at DESC, call_id);
CREATE INDEX IF NOT EXISTS mcp_calls_producer_time ON public.mcp_stat_calls (producer_instance, started_at);
CREATE INDEX IF NOT EXISTS mcp_calls_user ON public.mcp_stat_calls (user_id, started_at DESC);
CREATE INDEX IF NOT EXISTS mcp_calls_tool ON public.mcp_stat_calls (tool_key, started_at DESC);

CREATE TABLE IF NOT EXISTS public.mcp_stat_users (
 user_id uuid PRIMARY KEY,
 first_call_at timestamptz NOT NULL,
 last_call_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS public.mcp_stat_object_changes (
 action_id text NOT NULL,
 scope_key text NOT NULL,
 object_type text NOT NULL,
 object_id text NOT NULL,
 call_id uuid NOT NULL,
 audit_id uuid NOT NULL,
 actor_id uuid,
 changed_at timestamptz NOT NULL,
 operation text NOT NULL,
 object_number text,
 title_at_change text,
 field_changes jsonb NOT NULL DEFAULT '[]',
 PRIMARY KEY (action_id, scope_key, object_type, object_id)
);
CREATE INDEX IF NOT EXISTS mcp_changes_object ON public.mcp_stat_object_changes (scope_key, object_type, object_id, changed_at DESC);
CREATE INDEX IF NOT EXISTS mcp_changes_actor ON public.mcp_stat_object_changes (actor_id, changed_at DESC);
CREATE INDEX IF NOT EXISTS mcp_changes_time ON public.mcp_stat_object_changes (changed_at DESC);
CREATE INDEX IF NOT EXISTS mcp_changes_call ON public.mcp_stat_object_changes (call_id);

CREATE TABLE IF NOT EXISTS public.mcp_stat_tool_titles (
 tool_key text PRIMARY KEY,
 title text NOT NULL
);

CREATE TABLE IF NOT EXISTS public.mcp_stat_tool_periods (
 tool_key text NOT NULL,
 available_from timestamptz NOT NULL,
 available_to timestamptz,
 domain text NOT NULL,
 access_kind text NOT NULL,
 catalog_version text NOT NULL,
 PRIMARY KEY (tool_key, available_from)
);
CREATE UNIQUE INDEX IF NOT EXISTS mcp_tools_open ON public.mcp_stat_tool_periods (tool_key) WHERE available_to IS NULL;

CREATE TABLE IF NOT EXISTS public.mcp_stat_coverage (
 stream text NOT NULL,
 scope text NOT NULL,
 hour_start timestamptz NOT NULL,
 status text NOT NULL,
 expected_count bigint,
 stored_count bigint NOT NULL DEFAULT 0,
 reason text,
 checked_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (stream, scope, hour_start)
);

ALTER TABLE public.audit_logs ADD COLUMN IF NOT EXISTS mcp_stats_state text;
ALTER TABLE public.audit_logs ADD COLUMN IF NOT EXISTS mcp_stats_next_at timestamptz;
ALTER TABLE public.audit_logs ADD COLUMN IF NOT EXISTS mcp_stats_attempts integer;

-- 以下均为部分索引。上线前没有符合条件的行，建索引只需扫描一遍表。
CREATE INDEX IF NOT EXISTS mcp_audit_unclaimed ON public.audit_logs (created_at) WHERE context->>'mcpOrigin' = 'external' AND mcp_stats_state IS NULL;
CREATE INDEX IF NOT EXISTS mcp_audit_pending ON public.audit_logs (mcp_stats_next_at, id) WHERE mcp_stats_state = 'pending';
CREATE INDEX IF NOT EXISTS mcp_audit_call ON public.audit_logs ((context->>'mcpCallId')) WHERE context->>'mcpCallId' IS NOT NULL;
CREATE INDEX IF NOT EXISTS mcp_audit_external_time ON public.audit_logs (created_at) WHERE context->>'mcpOrigin' = 'external';

ALTER TABLE public.mcp_stat_calls OWNER TO gateai_codriver_rw;
ALTER TABLE public.mcp_stat_users OWNER TO gateai_codriver_rw;
ALTER TABLE public.mcp_stat_object_changes OWNER TO gateai_codriver_rw;
ALTER TABLE public.mcp_stat_tool_titles OWNER TO gateai_codriver_rw;
ALTER TABLE public.mcp_stat_tool_periods OWNER TO gateai_codriver_rw;
ALTER TABLE public.mcp_stat_coverage OWNER TO gateai_codriver_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.mcp_stat_calls TO gateai_codriver_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.mcp_stat_users TO gateai_codriver_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.mcp_stat_object_changes TO gateai_codriver_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.mcp_stat_tool_titles TO gateai_codriver_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.mcp_stat_tool_periods TO gateai_codriver_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.mcp_stat_coverage TO gateai_codriver_rw;
