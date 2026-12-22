package types

// Caller identity and management authorization are server-owned fields.
type SaveMissionAcceptanceResultRequest struct {
	Result          string `json:"result"`
	Explanation     string `json:"explanation,optional"`
	ExpectedVersion *int64 `json:"expectedVersion"`
	IdempotencyKey  string `json:"idempotencyKey"`
}
type MissionAcceptanceData struct {
	RequirementID       string  `json:"requirementId"`
	Role                string  `json:"role"`
	ReviewerID          string  `json:"reviewerId"`
	AssignmentState     string  `json:"assignmentState"`
	Result              *string `json:"result"`
	Explanation         string  `json:"explanation"`
	ResultVersion       int64   `json:"resultVersion"`
	CanSubmitAcceptance bool    `json:"canSubmitAcceptance"`
	CanComplete         bool    `json:"canComplete"`
	CanManage           bool    `json:"canManage"`
	CanEditMetadata     bool    `json:"canEditMetadata"`
	CanManageDocuments  bool    `json:"canManageDocuments"`
}

type AcceptanceCapabilities struct {
	CanTest        bool `json:"canTest,omitempty"`
	CanManage      bool `json:"canManage"`
	CanRecoverRuns bool `json:"canRecoverRuns,omitempty"`
}
type CreateManualAcceptanceReviewRequest struct {
	RequirementID  string `json:"requirementId"`
	Role           string `json:"role"`
	ReviewerID     string `json:"reviewerId"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotencyKey"`
}
type OverrideAcceptanceAssigneeRequest struct {
	ReviewerID      string `json:"reviewerId"`
	Reason          string `json:"reason"`
	IdempotencyKey  string `json:"idempotencyKey"`
	ExpectedVersion *int64 `json:"expectedVersion"`
}

type ResolveMissedAcceptanceScheduleRequest struct {
	Reason          string `json:"reason"`
	IdempotencyKey  string `json:"idempotencyKey"`
	ExpectedVersion *int64 `json:"expectedVersion"`
}
