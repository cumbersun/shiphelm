package taskprogress

import bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"

type BugProgressView struct {
	bugv1.Result
	ResultID             string `json:"resultId,omitempty"`
	AbeeProjectionStatus string `json:"abeeProjectionStatus"`
	AbeeCommentID        string `json:"abeeCommentId,omitempty"`
	AbeeLocatable        bool   `json:"abeeLocatable"`
}

type ExecutorIdentity struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}
