package types

// WorkbenchTransitionRequest is the guarded card transition contract.
// ExpectedUpdatedAt is the opaque version returned by the board query.
type WorkbenchTransitionRequest struct {
	TargetStatus      string `json:"targetStatus"`
	ExpectedUpdatedAt string `json:"expectedUpdatedAt"`
}

// WorkbenchTransitionResponse reports the persisted transition version.
type WorkbenchTransitionResponse struct {
	ID        string `json:"id"`
	From      string `json:"from"`
	To        string `json:"to"`
	UpdatedAt string `json:"updatedAt"`
}
