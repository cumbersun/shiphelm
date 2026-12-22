-- REQ-6493: isolated ordinary-group short-window verification uses debug only
-- in test; natural-day and membership generation identity remain unchanged.
ALTER TABLE lark_abee_daily_summary_jobs DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_summary_group_membership;
ALTER TABLE lark_abee_daily_summary_jobs ADD CONSTRAINT ck_lark_abee_daily_summary_group_membership CHECK (
 (group_scope = 'auto_requirement' AND membership_generation = 0 AND membership_joined_at IS NULL)
 OR (group_scope = 'unbound' AND membership_generation > 0 AND membership_joined_at IS NOT NULL
     AND (run_kind = 'daily' OR (run_kind = 'debug' AND environment = 'test' AND debug_run_id <> '')))
);
