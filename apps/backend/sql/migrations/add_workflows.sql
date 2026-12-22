CREATE TABLE IF NOT EXISTS public.workflows (
    id              UUID PRIMARY KEY,
    name            VARCHAR(30) NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    scope_type      VARCHAR(32) NOT NULL DEFAULT 'PERSONAL',
    scope_business_id UUID REFERENCES public.business (id),
    scene           VARCHAR(32) NOT NULL,
    status          VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    owner_user_id   UUID NOT NULL REFERENCES public.users (id),
    graph           JSONB NOT NULL DEFAULT '{"nodes":[],"edges":[]}'::jsonb,
    call_count      BIGINT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    CONSTRAINT workflows_scope_type_check CHECK (scope_type IN ('PERSONAL', 'BUSINESS_LINE', 'ORGANIZATION')),
    CONSTRAINT workflows_status_check CHECK (status IN ('DRAFT', 'PUBLISHED', 'ARCHIVED'))
);

ALTER TABLE public.workflows
    DROP CONSTRAINT IF EXISTS workflows_scope_type_check;

ALTER TABLE public.workflows
    ADD CONSTRAINT workflows_scope_type_check CHECK (scope_type IN ('PERSONAL', 'BUSINESS_LINE', 'ORGANIZATION'));

ALTER TABLE public.workflows
    ADD COLUMN IF NOT EXISTS call_count BIGINT NOT NULL DEFAULT 0;

ALTER TABLE public.workflows
    ADD COLUMN IF NOT EXISTS scope_business_id UUID REFERENCES public.business (id);

CREATE TABLE IF NOT EXISTS public.workflow_favorites (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id UUID NOT NULL REFERENCES public.workflows (id) ON DELETE CASCADE,
    user_id     UUID NOT NULL REFERENCES public.users (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, workflow_id)
);

CREATE INDEX IF NOT EXISTS idx_workflow_favorites_workflow_id
    ON public.workflow_favorites (workflow_id);

CREATE INDEX IF NOT EXISTS idx_workflow_favorites_user_id
    ON public.workflow_favorites (user_id);

CREATE TABLE IF NOT EXISTS public.workflow_publications (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id UUID NOT NULL REFERENCES public.workflows (id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    graph       JSONB NOT NULL,
    created_by  UUID NOT NULL REFERENCES public.users (id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workflow_id, version)
);

CREATE TABLE IF NOT EXISTS public.workflow_node_bindings (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id   UUID NOT NULL REFERENCES public.workflows (id) ON DELETE CASCADE,
    template_id   UUID NOT NULL REFERENCES public.requirement_templates (id),
    template_name TEXT NOT NULL,
    node_id       UUID NOT NULL REFERENCES public.requirement_template_nodes (id),
    node_name     TEXT NOT NULL,
    is_default    BOOLEAN NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workflow_id, template_id, node_id)
);

CREATE INDEX IF NOT EXISTS idx_workflow_node_bindings_target
    ON public.workflow_node_bindings (template_id, node_id);

-- Historical drafts may already contain more than one default for the same target.
-- Keep the newest binding as default before installing the database invariant.
WITH ranked_defaults AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY template_id, node_id
               ORDER BY created_at DESC, id DESC
           ) AS row_number
    FROM public.workflow_node_bindings
    WHERE is_default = true
)
UPDATE public.workflow_node_bindings AS binding
SET is_default = false
FROM ranked_defaults AS ranked
WHERE binding.id = ranked.id AND ranked.row_number > 1;

CREATE UNIQUE INDEX IF NOT EXISTS ux_workflow_node_bindings_default_target
    ON public.workflow_node_bindings (template_id, node_id)
    WHERE is_default = true;

CREATE INDEX IF NOT EXISTS idx_workflow_publications_workflow
    ON public.workflow_publications (workflow_id, version DESC);

CREATE INDEX IF NOT EXISTS idx_workflows_owner_updated
    ON public.workflows (owner_user_id, updated_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_workflows_scope_business
    ON public.workflows (scope_business_id, updated_at DESC)
    WHERE deleted_at IS NULL AND scope_type = 'BUSINESS_LINE';
