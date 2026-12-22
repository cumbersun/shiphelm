package types

// Explicit public projection: sampling facts, diagnostics and unpublished roles
// cannot enter the Agent response through future Web-detail extensions.
type AgentMissionDetail struct {
	ID               string                 `json:"id"`
	MissionNo        string                 `json:"missionNo"`
	Title            string                 `json:"title"`
	Description      string                 `json:"description"`
	SpaceID          string                 `json:"spaceId"`
	Status           string                 `json:"status"`
	Priority         string                 `json:"priority"`
	TaskType         string                 `json:"taskType"`
	AssigneeUserID   string                 `json:"assigneeUserId"`
	PlannedStartAt   *string                `json:"plannedStartAt"`
	PlannedEndAt     *string                `json:"plannedEndAt"`
	AcceptanceResult *string                `json:"acceptanceResult"`
	Acceptance       *MissionAcceptanceData `json:"acceptance,omitempty"`
}
