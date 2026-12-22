package types

import "time"

const (
	NimbusObjectTypeFeat = "feat"
	NimbusObjectTypeBug  = "bug"

	NimbusStatusSubmitted = "SUBMITTED"
	NimbusStatusApproved  = "APPROVED"
	NimbusStatusPublished = "PUBLISHED"
	NimbusStatusFailed    = "FAILED"
	NimbusStatusCancelled = "CANCELLED"
)

type NimbusRequirementItem struct {
	ID            string    `json:"id"`
	RequirementNo string    `json:"requirement_no"`
	Title         string    `json:"title"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type NimbusRequirementListResponse struct {
	Items    []NimbusRequirementItem `json:"items"`
	Page     int                     `json:"page,omitempty"`
	PageSize int                     `json:"page_size,omitempty"`
	HasMore  bool                    `json:"has_more"`
}

type NimbusBugItem struct {
	ID        string    `json:"id"`
	BugNo     string    `json:"bug_no"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
}

type NimbusBugListResponse struct {
	Items    []NimbusBugItem `json:"items"`
	Page     int             `json:"page,omitempty"`
	PageSize int             `json:"page_size,omitempty"`
	HasMore  bool            `json:"has_more"`
}

type NimbusReleaseTaskItem struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

type NimbusReleaseTaskListResponse struct {
	Items []NimbusReleaseTaskItem `json:"items"`
}

// NimbusReleaseStatusCommand is the stable internal contract. Kafka JSON keys
// are mapped onto this struct; domain code must not read wire field names.
type NimbusReleaseStatusCommand struct {
	TicketNo       string
	ObjectType     string
	ObjectID       string
	TaskID         string
	Status         string
	CreatorUserKey string
	EventTime      time.Time
	RequestID      string
	AppName        string
	AppID          int64
}

type NimbusCallbackResult struct {
	TicketNo string `json:"ticket_no"`
	Status   string `json:"status"`
	Result   string `json:"result"`
}
