BEGIN;

-- Marks that qcinfra inspection was already triggered for this 发布单 association.
-- Once any row for a ticket_no is stamped, later PUBLISHED messages for the same
-- ticket skip the outbound call (see claimNimbusInspectionTriggerOnOrders).
ALTER TABLE public.nimbus_release_orders
    ADD COLUMN IF NOT EXISTS inspection_triggered_at timestamptz;

COMMIT;
