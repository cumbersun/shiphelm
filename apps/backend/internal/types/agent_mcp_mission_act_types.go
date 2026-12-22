package types

type AgentMissionActArguments struct {
	MissionID   string  `json:"mission_id"`
	Action      string  `json:"action"`
	Result      *string `json:"result,omitempty"`
	Explanation string  `json:"explanation,omitempty"`
	// Deprecated: optional compatibility input; task version is no longer checked.
	ExpectedMissionVersion *int64 `json:"expected_mission_version,omitempty"`
	ExpectedResultVersion  *int64 `json:"expected_result_version"`
	Reason                 string `json:"reason,omitempty"`
	NewReviewerID          string `json:"new_reviewer_id,omitempty"`
	ConfirmMissingResult   bool   `json:"confirm_missing_result,omitempty"`
}

// This is an operation receipt. Read mission.get again for current capabilities.
type AgentMissionActResult struct {
	MissionID     string  `json:"mission_id"`
	Action        string  `json:"action"`
	Status        string  `json:"status"`
	Result        *string `json:"result,omitempty"`
	ResultVersion int64   `json:"result_version"`
	Changed       bool    `json:"changed"`
}
