-- REQ-12387：保留现有独立历史表，不合并或迁移旧数据。
BEGIN;
ALTER TABLE public.mission_acceptance_records
    ADD COLUMN IF NOT EXISTS explanation text NOT NULL DEFAULT '',
    DROP CONSTRAINT IF EXISTS mission_acceptance_records_result_check,
    DROP CONSTRAINT IF EXISTS chk_acceptance_explanation,
    ADD CONSTRAINT mission_acceptance_records_result_check
        CHECK (result IN ('passed','conditional_passed','failed','not_required')),
    ADD CONSTRAINT chk_acceptance_explanation
        CHECK (result <> 'not_required' OR btrim(explanation) <> '');

ALTER TABLE public.mission_acceptance_result_history
    ADD COLUMN IF NOT EXISTS explanation text NOT NULL DEFAULT '',
    DROP CONSTRAINT IF EXISTS mission_acceptance_result_history_old_result_check,
    DROP CONSTRAINT IF EXISTS mission_acceptance_result_history_new_result_check,
    DROP CONSTRAINT IF EXISTS mission_acceptance_result_history_check,
    DROP CONSTRAINT IF EXISTS chk_acceptance_history_explanation,
    ADD CONSTRAINT mission_acceptance_result_history_old_result_check
        CHECK (old_result IN ('passed','conditional_passed','failed','not_required')),
    ADD CONSTRAINT mission_acceptance_result_history_new_result_check
        CHECK (new_result IN ('passed','conditional_passed','failed','not_required')),
    ADD CONSTRAINT mission_acceptance_result_history_check
        CHECK (old_result IS DISTINCT FROM new_result OR new_result = 'not_required'),
    ADD CONSTRAINT chk_acceptance_history_explanation
        CHECK (new_result <> 'not_required' OR btrim(explanation) <> '');
COMMIT;
