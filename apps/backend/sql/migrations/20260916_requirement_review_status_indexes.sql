-- Supports dynamic requirement status reads; no historical business rows change.
-- Run outside a transaction: PostgreSQL CREATE INDEX CONCURRENTLY requires it.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_requirement_nodes_status_projection
ON public.requirement_nodes (requirement_id)
WHERE deleted_at IS NULL;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_work_items_review_status_projection
ON public.work_items (requirement_node_id, requirement_id)
WHERE work_item_type = 'review' AND deleted_at IS NULL;
