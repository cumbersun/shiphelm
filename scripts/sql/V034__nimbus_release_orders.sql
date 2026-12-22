-- Codrive × Nimbus release-order snapshot and status projection.
BEGIN;

DROP TABLE IF EXISTS public.nimbus_release_orders;

CREATE TABLE public.nimbus_release_orders (
    ticket_no text PRIMARY KEY,
    object_type varchar(16) NOT NULL CHECK (object_type IN ('feat', 'bug')),
    object_id uuid NOT NULL,
    work_item_id uuid REFERENCES public.work_items(id),
    status varchar(32) NOT NULL CHECK (status IN ('SUBMITTED', 'APPROVED', 'PUBLISHED', 'FAILED', 'CANCELLED')),
    creator_userkey varchar(255),
    event_time timestamptz NOT NULL,
    request_id varchar(128),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT nimbus_release_orders_feat_task_check
        CHECK (object_type <> 'feat' OR work_item_id IS NOT NULL)
);

CREATE INDEX idx_nimbus_release_orders_reconcile
    ON public.nimbus_release_orders (updated_at DESC)
    WHERE status IN ('SUBMITTED', 'APPROVED');

CREATE INDEX idx_nimbus_release_orders_work_item
    ON public.nimbus_release_orders (work_item_id, updated_at DESC);

CREATE INDEX idx_nimbus_release_orders_object
    ON public.nimbus_release_orders (object_type, object_id, updated_at DESC);

COMMIT;
