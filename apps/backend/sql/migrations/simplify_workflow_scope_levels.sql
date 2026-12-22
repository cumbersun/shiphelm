-- Promote existing business-line workflows to organization-wide visibility.
UPDATE public.workflows
SET scope_type = 'ORGANIZATION', scope_business_id = NULL
WHERE scope_type = 'BUSINESS_LINE';

ALTER TABLE public.workflows
    DROP CONSTRAINT IF EXISTS workflows_scope_type_check;

ALTER TABLE public.workflows
    ADD CONSTRAINT workflows_scope_type_check CHECK (scope_type IN ('PERSONAL', 'ORGANIZATION'));

DROP INDEX IF EXISTS public.idx_workflows_scope_business;
