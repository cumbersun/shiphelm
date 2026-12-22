-- REQ-4364 PRD V3.2 B3. Apply after add_feedback_center.sql.
BEGIN;
ALTER TABLE feedback_tickets ADD COLUMN IF NOT EXISTS processing_generation BIGINT NOT NULL DEFAULT 0;
ALTER TABLE feedback_tickets ADD COLUMN IF NOT EXISTS processing_submitted BOOLEAN NOT NULL DEFAULT FALSE;
-- Existing drafts are not implicitly submitted. Their next explicit submission arms the worker.
CREATE TABLE IF NOT EXISTS feedback_progression_jobs (
 id UUID PRIMARY KEY,
 feedback_id UUID NOT NULL REFERENCES feedback_tickets(id),
 processing_generation BIGINT NOT NULL,
 status TEXT NOT NULL CHECK (status IN ('pending','waiting','retry','blocked','done','obsolete')),
 retry_count INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',
 request_id TEXT NOT NULL DEFAULT '',
 last_revision TEXT NOT NULL DEFAULT '',
 next_retry_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE (feedback_id, processing_generation)
);
ALTER TABLE feedback_progression_jobs ADD COLUMN IF NOT EXISTS submitted_by UUID NULL REFERENCES users(id),
 ADD COLUMN IF NOT EXISTS last_state TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_feedback_progression_due ON feedback_progression_jobs(next_retry_at, id) WHERE status IN ('pending','waiting','retry');
COMMIT;
