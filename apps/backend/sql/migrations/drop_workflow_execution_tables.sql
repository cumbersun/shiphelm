-- Remove storage left by the retired Agent field binding/proposal execution APIs.
-- Workflow drafts, publications, node bindings, favorites and business values stay intact.
-- Default RESTRICT makes unexpected external dependencies fail the whole transaction.
BEGIN;

DROP TABLE IF EXISTS public.field_proposals;
DROP TABLE IF EXISTS public.agent_field_bindings;

COMMIT;
