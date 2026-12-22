-- Apply before deploying the regional lifecycle code. Existing statuses remain valid.
BEGIN;
ALTER TABLE public.requirements DROP CONSTRAINT IF EXISTS requirements_status_check;
ALTER TABLE public.requirements ADD CONSTRAINT requirements_status_check
    CHECK (status IN ('PENDING', 'ACTIVE', 'DONE', 'TERMINATED', 'SUSPENDED'));
COMMIT;
