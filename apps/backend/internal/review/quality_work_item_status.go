package review

// QualityReviewWorkItemStatusUpdateSQL projects a transition or repairs timestamps without rewriting an already current row.
const QualityReviewWorkItemStatusUpdateSQL = `
	UPDATE work_items AS w SET
		status = desired.status,
		started_at = CASE WHEN desired.clear_start THEN NULL ELSE COALESCE(w.started_at, desired.started_at) END,
		completed_at = CASE WHEN desired.mark_completed THEN
			COALESCE(CASE WHEN w.status = 'completed' THEN w.completed_at END, desired.completed_at)
		END,
		updated_at = desired.updated_at
	FROM (SELECT CAST(? AS text) AS status,
		? = 'pending' AS clear_start, CAST(? AS timestamptz) AS started_at,
		? = 'completed' AS mark_completed, CAST(? AS timestamptz) AS completed_at,
		CAST(? AS timestamptz) AS updated_at) AS desired
	WHERE w.id = ? AND w.work_item_type = 'review' AND w.deleted_at IS NULL
		AND (w.status IS DISTINCT FROM desired.status
			OR (w.started_at IS NULL) <> desired.clear_start
			OR (w.completed_at IS NOT NULL) <> desired.mark_completed
			OR w.updated_at IS NULL)
`
