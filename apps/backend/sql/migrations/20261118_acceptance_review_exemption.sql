-- REQ-12387: production seven-table storage; preserve the scoped receipt journal.
-- Pause acceptance writes/workers, apply this migration, then deploy matching code.
-- No independent history table is created and no historical rows are moved.
BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';

ALTER TABLE public.mission_acceptance_records
    ADD COLUMN IF NOT EXISTS explanation text NOT NULL DEFAULT '',
    DROP CONSTRAINT IF EXISTS mission_acceptance_records_result_check,
    DROP CONSTRAINT IF EXISTS chk_acceptance_explanation,
    ADD CONSTRAINT mission_acceptance_records_result_check
        CHECK (result IN ('passed','conditional_passed','failed','not_required')),
    ADD CONSTRAINT chk_acceptance_explanation
        CHECK (result <> 'not_required' OR btrim(explanation) <> '');

ALTER TABLE public.product_acceptance_action_receipts
    ADD COLUMN IF NOT EXISTS explanation text NOT NULL DEFAULT '',
    DROP CONSTRAINT IF EXISTS product_acceptance_action_receipts_old_result_check,
    DROP CONSTRAINT IF EXISTS product_acceptance_action_receipts_new_result_check;

-- Upgrade and fresh-install schemas name the result-history guard differently.
-- Replace only CHECKs coupling old/new results to receipt_scope; retain the
-- notification, scope identity, assignment and uniqueness guards.
DO $$
DECLARE guard record;
BEGIN
    FOR guard IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'public.product_acceptance_action_receipts'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%receipt_scope%'
          AND pg_get_constraintdef(oid) LIKE '%old_result%'
          AND pg_get_constraintdef(oid) LIKE '%new_result%'
    LOOP
        EXECUTE format('ALTER TABLE public.product_acceptance_action_receipts DROP CONSTRAINT %I', guard.conname);
    END LOOP;
END $$;

ALTER TABLE public.product_acceptance_action_receipts
    ADD CONSTRAINT product_acceptance_action_receipts_old_result_check
        CHECK (old_result IN ('passed','conditional_passed','failed','not_required')),
    ADD CONSTRAINT product_acceptance_action_receipts_new_result_check
        CHECK (new_result IN ('passed','conditional_passed','failed','not_required')),
    ADD CONSTRAINT chk_acceptance_receipt_scope
        CHECK (
            receipt_scope IN ('mission','management','assignment','result_history','notification')
            AND (receipt_scope NOT IN ('mission','result_history') OR (mission_id IS NOT NULL AND scope_id=mission_id))
            AND (receipt_scope<>'management' OR scope_id=actor_id)
            AND (receipt_scope<>'assignment' OR (selection_id IS NOT NULL AND scope_id=selection_id AND assignment_version IS NOT NULL AND assignment_version>0 AND reviewer_id IS NOT NULL))
            AND (receipt_scope<>'result_history' OR (
                new_result IS NOT NULL AND result_version IS NOT NULL AND result_version>0
                AND event_id IS NOT NULL
                AND (old_result IS DISTINCT FROM new_result OR new_result='not_required')
                AND (new_result<>'not_required' OR btrim(explanation)<>'')
            ))
        );
COMMIT;
