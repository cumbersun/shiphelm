package acceptance

import "encoding/json"

type ReportView struct {
	CanCompleteWithoutReport bool            `json:"canCompleteWithoutReport,omitempty"`
	ID                       string          `json:"id"`
	WorkItemID               string          `json:"workItemId"`
	RequirementID            string          `json:"requirementId"`
	Environment              Stage           `json:"environment"`
	Content                  json.RawMessage `json:"content"`
	ChecklistTemplateVersion int             `json:"checklistTemplateVersion"`
	SourceWorkItemID         *string         `json:"sourceWorkItemId,omitempty"`
	SourceReportVersion      *int            `json:"sourceReportVersion,omitempty"`
	Version                  int             `json:"version"`
	SubmissionCount          int             `json:"submissionCount"`
	LastSubmittedAt          *string         `json:"lastSubmittedAt,omitempty"`
	// HasDraftChanges marks a report that was submitted before and then edited
	// without a subsequent submission. It lets the UI distinguish the latest
	// saved draft from the last submitted snapshot after a page reload.
	HasDraftChanges       bool            `json:"hasDraftChanges"`
	BugIDs                []string        `json:"bugIds"`
	CanEdit               bool            `json:"canEdit"`
	TestContent           json.RawMessage `json:"testContent,omitempty"`
	TestBugIDs            []string        `json:"testBugIds,omitempty"`
	PreReleaseContent     json.RawMessage `json:"preReleaseContent,omitempty"`
	ProductionContent     json.RawMessage `json:"productionContent,omitempty"`
	SubmittedBy           string          `json:"submittedBy,omitempty"`
	PreReleaseSubmittedAt *string         `json:"preReleaseSubmittedAt,omitempty"`
	PreReleaseSubmittedBy string          `json:"preReleaseSubmittedBy,omitempty"`
}

type SaveReportRequest struct {
	Content         json.RawMessage `json:"content"`
	ExpectedVersion int             `json:"expectedVersion"`
	Submit          bool            `json:"submit"`
	BugIDs          []string        `json:"bugIds"`
}

// ReportDocumentListItem is the lightweight document-panel projection of a
// submitted acceptance report. The report content remains in the acceptance
// report API and is opened through its work item.
type ReportDocumentListItem struct {
	ID              string `json:"id"`
	DocumentType    string `json:"documentType"`
	WorkItemID      string `json:"workItemId"`
	RequirementID   string `json:"requirementId"`
	Title           string `json:"title"`
	Environment     Stage  `json:"environment"`
	LastSubmittedAt string `json:"lastSubmittedAt"`
	UpdatedAt       string `json:"updatedAt"`
}

type ReportDocumentListView struct {
	Reports []ReportDocumentListItem `json:"reports"`
}
