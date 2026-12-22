-- REQ-6493: reserve a distinct daily job identity for each ordinary-group join generation.
-- Legacy jobs remain auto_requirement/generation 0. Ordinary jobs stay unclaimable
-- until the separate worker, topic coverage, and send qualification are wired.
ALTER TABLE lark_abee_daily_summary_jobs
  ADD COLUMN IF NOT EXISTS group_scope varchar(32) NOT NULL DEFAULT 'auto_requirement',
  ADD COLUMN IF NOT EXISTS membership_generation integer NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS membership_joined_at timestamptz;

DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_lark_abee_daily_summary_group_membership') THEN
    ALTER TABLE lark_abee_daily_summary_jobs ADD CONSTRAINT ck_lark_abee_daily_summary_group_membership CHECK (
      (group_scope = 'auto_requirement' AND membership_generation = 0 AND membership_joined_at IS NULL)
      OR (group_scope = 'unbound' AND run_kind = 'daily' AND membership_generation > 0 AND membership_joined_at IS NOT NULL)
    );
  END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_daily_summary_job_generation
  ON lark_abee_daily_summary_jobs (environment, app_id, chat_id, local_date, run_kind, debug_run_id, membership_generation);
DROP INDEX IF EXISTS uk_lark_abee_daily_summary_job_key;

COMMENT ON COLUMN lark_abee_daily_summary_jobs.group_scope IS 'auto_requirement legacy or unbound ordinary-group run; frozen at enqueue';
COMMENT ON COLUMN lark_abee_daily_summary_jobs.membership_generation IS 'ordinary-group join generation; 0 only for legacy auto requirement jobs';
COMMENT ON COLUMN lark_abee_daily_summary_jobs.membership_joined_at IS 'ordinary-group current generation join time; not a Codrive authorization';
