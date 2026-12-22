-- Query Platform schema compatibility repair.
-- Safe to execute repeatedly on environments that may already have either change.

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS iteration_id uuid NULL;

CREATE INDEX IF NOT EXISTS idx_requirements_iteration_id
    ON public.requirements (iteration_id)
    WHERE iteration_id IS NOT NULL;

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS summary varchar(300);

ALTER TABLE public.requirements
    ALTER COLUMN summary TYPE varchar(300);

UPDATE public.requirements
SET summary = ''
WHERE summary IS NULL;

ALTER TABLE public.requirements
    ALTER COLUMN summary SET DEFAULT '',
    ALTER COLUMN summary SET NOT NULL;

COMMENT ON COLUMN public.requirements.summary IS
    'Requirement summary, limited to 100 Chinese characters';

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS lead_business_id uuid REFERENCES public.business (id);

COMMENT ON COLUMN public.requirements.lead_business_id IS
    'Lead business unit';

CREATE INDEX IF NOT EXISTS idx_requirements_lead_business_id
    ON public.requirements (lead_business_id)
    WHERE deleted_at IS NULL AND lead_business_id IS NOT NULL;

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS released_at timestamptz NULL;

COMMENT ON COLUMN public.requirements.released_at IS
    'Actual release time: written when all active work items under the release node are completed';

CREATE INDEX IF NOT EXISTS idx_requirements_released_at
    ON public.requirements (released_at)
    WHERE deleted_at IS NULL AND released_at IS NOT NULL;

ALTER TABLE public.bugs
    ADD COLUMN IF NOT EXISTS iteration_id uuid NULL;

CREATE INDEX IF NOT EXISTS idx_bugs_iteration_id
    ON public.bugs (iteration_id)
    WHERE iteration_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.user_view_pins (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL,
    view_id     uuid NOT NULL REFERENCES public.query_views (id) ON DELETE CASCADE,
    pinned_at   timestamptz NOT NULL DEFAULT now(),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, view_id)
);

CREATE INDEX IF NOT EXISTS idx_user_view_pins_user_id
    ON public.user_view_pins (user_id);

CREATE INDEX IF NOT EXISTS idx_user_view_pins_view_id
    ON public.user_view_pins (view_id);

COMMENT ON TABLE public.user_view_pins IS 'User pinned query views';
COMMENT ON COLUMN public.user_view_pins.pinned_at IS 'Pin time used for descending display order';
