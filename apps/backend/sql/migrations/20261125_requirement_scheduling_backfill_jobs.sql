CREATE TABLE IF NOT EXISTS requirement_scheduling_backfill_jobs (
 id uuid PRIMARY KEY, mode text NOT NULL CHECK (mode IN ('preview','apply')),
 idempotency_key text NOT NULL UNIQUE, requested_by uuid NOT NULL,
 status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','completed','completed_with_errors')),
 cursor_id uuid, scanned integer NOT NULL DEFAULT 0, matched integer NOT NULL DEFAULT 0,
 tasks integer NOT NULL DEFAULT 0, closed integer NOT NULL DEFAULT 0,
 failures jsonb NOT NULL DEFAULT '[]', created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS requirement_scheduling_single_active_apply
 ON requirement_scheduling_backfill_jobs(mode) WHERE mode='apply' AND status IN ('queued','running');
