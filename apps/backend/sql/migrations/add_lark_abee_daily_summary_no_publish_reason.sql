-- REQ-5237: distinguish an empty input window from an explicit Agent skip.
-- Historical NO_CHANGE rows remain UNKNOWN (empty reason); do not infer why they were quiet.
ALTER TABLE lark_abee_daily_summary_jobs
    ADD COLUMN IF NOT EXISTS no_publish_reason varchar(32) NOT NULL DEFAULT '';

ALTER TABLE lark_abee_daily_summary_jobs
    DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_summary_no_publish_reason;
ALTER TABLE lark_abee_daily_summary_jobs
    ADD CONSTRAINT ck_lark_abee_daily_summary_no_publish_reason
    CHECK ((status = 'NO_CHANGE' AND no_publish_reason IN ('', 'NO_MESSAGES', 'AGENT_SKIPPED', 'NO_VISIBLE_CHANGE'))
        OR (status <> 'NO_CHANGE' AND no_publish_reason = ''));

COMMENT ON COLUMN lark_abee_daily_summary_jobs.no_publish_reason IS
    'Reason for NO_CHANGE; empty on historical rows and all other statuses';
