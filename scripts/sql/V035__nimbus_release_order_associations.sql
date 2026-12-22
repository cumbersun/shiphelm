BEGIN;

ALTER TABLE public.nimbus_release_orders
    DROP CONSTRAINT nimbus_release_orders_pkey;

ALTER TABLE public.nimbus_release_orders
    ADD COLUMN id uuid PRIMARY KEY DEFAULT gen_random_uuid();

CREATE UNIQUE INDEX uq_nimbus_release_orders_association
    ON public.nimbus_release_orders (
        ticket_no,
        object_type,
        object_id,
        COALESCE(work_item_id, '00000000-0000-0000-0000-000000000000'::uuid)
    );

COMMIT;
