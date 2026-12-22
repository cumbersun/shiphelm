ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS requires_translation boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS public.requirement_translation_orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    requirement_id uuid NOT NULL REFERENCES public.requirements(id),
    translation_order_id varchar(128) NOT NULL,
    association_status varchar(16) NOT NULL DEFAULT 'UNKNOWN'
        CHECK (association_status IN ('UNKNOWN', 'ACTIVE', 'UNLINKED')),
    pending_operation varchar(16)
        CHECK (pending_operation IN ('LINK', 'UNLINK') OR pending_operation IS NULL),
    pending_request_id varchar(64),
    pending_started_at timestamptz,
    task_title varchar(512),
    task_type_code varchar(64),
    task_type_label varchar(128),
    status_code varchar(64),
    status_label varchar(128),
    is_final boolean NOT NULL DEFAULT false,
    expected_deadline timestamptz,
    completed_at timestamptz,
    mcm_owner_user_key varchar(128),
    translation_creator_key varchar(128),
    detail_url text,
    transflow_created_at timestamptz,
    transflow_updated_at timestamptz,
    linked_at timestamptz,
    unlinked_at timestamptz,
    extra jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uk_requirement_translation_order UNIQUE (requirement_id, translation_order_id),
    CONSTRAINT ck_translation_pending_fields CHECK (
        (pending_operation IS NULL AND pending_request_id IS NULL AND pending_started_at IS NULL)
        OR
        (pending_operation IS NOT NULL AND pending_request_id IS NOT NULL AND pending_started_at IS NOT NULL)
    ),
    CONSTRAINT ck_translation_unknown_pending
        CHECK (association_status <> 'UNKNOWN' OR pending_operation IS NOT NULL)
);

ALTER TABLE public.requirement_translation_orders
    ADD COLUMN IF NOT EXISTS task_type_label varchar(128),
    ADD COLUMN IF NOT EXISTS status_label varchar(128);

CREATE INDEX IF NOT EXISTS idx_translation_orders_requirement
    ON public.requirement_translation_orders
    (requirement_id, association_status, linked_at DESC);

CREATE INDEX IF NOT EXISTS idx_translation_orders_sync
    ON public.requirement_translation_orders (translation_order_id)
    WHERE association_status = 'ACTIVE'
      AND pending_operation IS NULL
      AND is_final = false;

CREATE INDEX IF NOT EXISTS idx_translation_orders_pending
    ON public.requirement_translation_orders (pending_started_at, translation_order_id)
    WHERE pending_operation IS NOT NULL;
