BEGIN;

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

COMMIT;
