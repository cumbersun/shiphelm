package types

type ReviewWorkItemPathRequest struct {
	WorkItemID string `path:"work_item_id"`
}

// ReviewExecutionTime describes one AI attempt. All timestamps are Unix
// seconds. Cycle and round values are null when an attempt does not belong to
// that concept or did not produce a successful review round.
type ReviewExecutionTime struct {
	CycleID         *string `json:"cycle_id"`
	RoundID         *string `json:"round_id"`
	RoundNo         *int    `json:"round_no"`
	AttemptNo       int     `json:"attempt_no"`
	Status          string  `json:"status"`
	StartedAt       *int64  `json:"started_at"`
	CompletedAt     *int64  `json:"completed_at"`
	DurationSeconds *int64  `json:"duration_seconds"`
}

type ReviewExecutionTimes struct {
	WorkItemID string                `json:"work_item_id"`
	ReviewType string                `json:"review_type"`
	Executions []ReviewExecutionTime `json:"executions"`
}

type GetReviewExecutionTimesResp struct {
	Code    int                  `json:"code"`
	Message string               `json:"message"`
	Data    ReviewExecutionTimes `json:"data"`
}
