-- Persist the user-confirmed information-review classification on requirements.
-- Safe to execute repeatedly. Existing rows remain NULL until information review is confirmed again.

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS info_review_client_types text[] NULL,
    ADD COLUMN IF NOT EXISTS info_review_complexity varchar(8) NULL,
    ADD COLUMN IF NOT EXISTS info_review_requirement_type varchar(128) NULL;

COMMENT ON COLUMN public.requirements.info_review_client_types IS
    'Client platforms confirmed by requirement information review: web/APP/H5';
COMMENT ON COLUMN public.requirements.info_review_complexity IS
    'Complexity confirmed by requirement information review: L1/L2/L3/L4';
COMMENT ON COLUMN public.requirements.info_review_requirement_type IS
    'Requirement category confirmed by requirement information review';

CREATE INDEX IF NOT EXISTS idx_requirements_info_review_client_types
    ON public.requirements USING gin (info_review_client_types)
    WHERE deleted_at IS NULL AND info_review_client_types IS NOT NULL;
