CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Worker claims collaboration_assessment_jobs with FOR UPDATE SKIP LOCKED.
-- Notification delivery source is collaboration_notification_tasks, not the generic webhook outbox.

BEGIN;

CREATE TABLE IF NOT EXISTS public.collaboration_completion_events (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  requirement_id UUID NOT NULL,
  source_work_item_id UUID NOT NULL,
  source_completion_version TEXT NOT NULL,
  source_artifact_id UUID,
  source_artifact_checksum TEXT NOT NULL DEFAULT '',
  source_content_hash TEXT NOT NULL DEFAULT '',
  collaboration_unit_id TEXT NOT NULL DEFAULT '',
  collaboration_cycle_id TEXT NOT NULL DEFAULT '',
  collaboration_round_id TEXT NOT NULL DEFAULT '',
  collaboration_snapshot JSONB NOT NULL DEFAULT '{}',
  old_status TEXT NOT NULL,
  new_status TEXT NOT NULL,
  event_id UUID NOT NULL UNIQUE,
  actor_user_id TEXT NOT NULL DEFAULT '',
  occurred_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (old_status <> new_status),
  CHECK (new_status = 'completed')
);

CREATE INDEX IF NOT EXISTS idx_collaboration_completion_events_requirement
  ON public.collaboration_completion_events(requirement_id, occurred_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_collaboration_completion_events_source_version
  ON public.collaboration_completion_events(source_work_item_id, source_completion_version);

CREATE TABLE IF NOT EXISTS public.collaboration_notification_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  completion_event_id UUID NOT NULL
    REFERENCES public.collaboration_completion_events(id),
  requirement_id UUID NOT NULL,
  rule_code TEXT NOT NULL,
  target_config_key TEXT NOT NULL,
  message_payload JSONB NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  attempt_count INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  locked_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  trace_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(completion_event_id, rule_code),
  CHECK (status IN ('pending', 'sending', 'succeeded', 'retry_wait', 'failed_final'))
);

CREATE INDEX IF NOT EXISTS idx_collaboration_notification_tasks_dispatch
  ON public.collaboration_notification_tasks(status, next_attempt_at, id);

CREATE INDEX IF NOT EXISTS idx_collaboration_notification_tasks_requirement
  ON public.collaboration_notification_tasks(requirement_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.collaboration_notification_attempts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  notification_task_id UUID NOT NULL
    REFERENCES public.collaboration_notification_tasks(id),
  attempt_no INT NOT NULL,
  request_hash TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  response_body_hash TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  trace_id TEXT NOT NULL DEFAULT '',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  finished_at TIMESTAMPTZ,
  UNIQUE(notification_task_id, attempt_no)
);

CREATE TABLE IF NOT EXISTS public.collaboration_assessment_jobs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  requirement_id UUID NOT NULL,
  source_work_item_id UUID NOT NULL,
  review_work_item_id UUID NOT NULL,
  source_completion_version TEXT NOT NULL,
  source_artifact_id UUID,
  source_artifact_checksum TEXT NOT NULL DEFAULT '',
  source_content_hash TEXT NOT NULL DEFAULT '',
  unit_id TEXT NOT NULL DEFAULT '',
  cycle_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  attempt_count INT NOT NULL DEFAULT 0,
  available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  locked_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  payload JSONB NOT NULL DEFAULT '{}',
  trace_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (status IN ('pending', 'processing', 'succeeded', 'failed'))
);
CREATE TABLE IF NOT EXISTS public.collaboration_assessment_notification_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  unit_id TEXT NOT NULL,
  cycle_id TEXT NOT NULL,
  round_id TEXT NOT NULL,
  recipient_user_id TEXT NOT NULL,
  recipient_receive_id TEXT NOT NULL,
  recipient_receive_id_type TEXT NOT NULL,
  message_payload JSONB NOT NULL,
  status TEXT NOT NULL DEFAULT 'claimed',
  sent_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(unit_id, cycle_id, round_id, recipient_user_id),
  CHECK (status IN ('claimed', 'sent', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_collaboration_assessment_notification_tasks_unit
  ON public.collaboration_assessment_notification_tasks(unit_id, cycle_id, round_id);

CREATE INDEX IF NOT EXISTS idx_collaboration_assessment_jobs_dispatch
  ON public.collaboration_assessment_jobs(status, available_at, id);

COMMIT;
