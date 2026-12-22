// Package bugprogressv1 is the independent Bug wire contract. It intentionally
// does not extend the strict work-item event decoder or introduce a task kind.
package bugprogressv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion      = 1
	EventTypeTriggered = "BUG_PROGRESS_TRIGGERED"
	CauseCreated       = "CREATED"
	CauseFieldChanged  = "FIELD_CHANGED"
	CauseDeleted       = "DELETED"
	CauseDeadline      = "DEADLINE"
	CauseSuspendedDay  = "SUSPENDED_DAY"
	CauseScan          = "SCAN"
	CauseInitialize    = "INITIALIZE"
	CauseReplay        = "MANUAL_REPLAY"
	StateValid         = "VALID"
	StateDataError     = "DATA_ERROR"
	StateUpdating      = "UPDATING"
	StateRemoved       = "REMOVED"
)

var ErrInvalidEvent = errors.New("invalid bug progress event")

type Event struct {
	EventID            string    `json:"eventId"`
	EventType          string    `json:"eventType"`
	SchemaVersion      int       `json:"schemaVersion"`
	WorkspaceID        string    `json:"workspaceId"`
	BugID              string    `json:"bugId"`
	WorkItemType       string    `json:"workItemType"`
	ProgressRevision   int64     `json:"progressRevision"`
	ChangedFields      []string  `json:"changedFields"`
	OldAssigneeUserIDs []string  `json:"oldAssigneeUserIds"`
	NewAssigneeUserIDs []string  `json:"newAssigneeUserIds"`
	OccurredAt         time.Time `json:"occurredAt"`
	TriggerCause       string    `json:"triggerCause"`
}

func DecodeEvent(data []byte) (Event, error) {
	var event Event
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return event, fmt.Errorf("%w: %v", ErrInvalidEvent, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return event, fmt.Errorf("%w: trailing JSON", ErrInvalidEvent)
	}
	return event, event.Validate()
}

func (e Event) Validate() error {
	if strings.TrimSpace(e.EventID) == "" || strings.TrimSpace(e.BugID) == "" || strings.TrimSpace(e.WorkspaceID) == "" || e.EventType != EventTypeTriggered || e.SchemaVersion != SchemaVersion || e.WorkItemType != "bug" || e.ProgressRevision < 1 || e.OccurredAt.IsZero() {
		return fmt.Errorf("%w: invalid envelope", ErrInvalidEvent)
	}
	switch e.TriggerCause {
	case CauseCreated, CauseFieldChanged, CauseDeleted:
		if len(e.ChangedFields) == 0 {
			return fmt.Errorf("%w: missing changed fields", ErrInvalidEvent)
		}
	case CauseReplay:
	default:
		return fmt.Errorf("%w: invalid trigger cause", ErrInvalidEvent)
	}
	for _, field := range e.ChangedFields {
		switch field {
		case "status", "severity", "discoveryPhase", "assigneeUserIds", "workspaceId", "requirementId", "projectId", "primaryBusinessId", "createdAt", "deletedAt", "lastSuspendedAt":
		default:
			return fmt.Errorf("%w: invalid changed field %q", ErrInvalidEvent, field)
		}
	}
	if e.OldAssigneeUserIDs == nil || e.NewAssigneeUserIDs == nil {
		return fmt.Errorf("%w: assignees must be arrays", ErrInvalidEvent)
	}
	return nil
}

type Context struct {
	BugID            string     `json:"bugId"`
	BugNo            string     `json:"bugNo"`
	WorkItemType     string     `json:"workItemType"`
	WorkspaceID      string     `json:"workspaceId"`
	Status           string     `json:"status"`
	Severity         string     `json:"severity"`
	Priority         string     `json:"priority"`
	DiscoveryPhase   string     `json:"discoveryPhase"`
	IsOnline         bool       `json:"isOnline"`
	CreatedAt        time.Time  `json:"createdAt"`
	LastSuspendedAt  *time.Time `json:"lastSuspendedAt,omitempty"`
	AssigneeUserIDs  []string   `json:"assigneeUserIds"`
	ProgressRevision int64      `json:"progressRevision"`
	Timezone         string     `json:"timezone"`
	FetchedAt        time.Time  `json:"fetchedAt"`
	RequirementID    string     `json:"requirementId,omitempty"`
	ProjectID        string     `json:"projectId,omitempty"`
	DeletedAt        *time.Time `json:"deletedAt,omitempty"`
}

type ActionParams struct {
	VerifyRelease         bool `json:"verifyRelease,omitempty"`
	RecordVerifiedVersion bool `json:"recordVerifiedVersion,omitempty"`
	ReopenOnFailure       bool `json:"reopenOnFailure,omitempty"`
}

type Result struct {
	RuleID             string            `json:"ruleId"`
	RuleVersion        string            `json:"ruleVersion"`
	ResultType         string            `json:"resultType"`
	Urgency            string            `json:"urgency"`
	ActionRequired     bool              `json:"actionRequired"`
	NextHandlerUserIDs []string          `json:"nextHandlerUserIds"`
	ActionCode         string            `json:"actionCode"`
	ActionText         string            `json:"actionText"`
	ActionParams       ActionParams      `json:"actionParams"`
	ReasonText         string            `json:"reasonText"`
	Sources            map[string]string `json:"sources"`
	EvaluatedAt        time.Time         `json:"evaluatedAt"`
	DeadlineAt         *time.Time        `json:"deadlineAt,omitempty"`
	NextEvaluationAt   *time.Time        `json:"nextEvaluationAt,omitempty"`
	SourceRevision     int64             `json:"sourceRevision"`
	CalculationState   string            `json:"calculationState"`
	ErrorCode          string            `json:"errorCode,omitempty"`
}

type ResultRequest struct {
	BugID            string    `json:"bugId"`
	WorkspaceID      string    `json:"workspaceId"`
	SourceRevision   int64     `json:"sourceRevision"`
	EngineGeneration int64     `json:"engineGeneration"`
	CalculationID    string    `json:"calculationId"`
	ContextFetchedAt time.Time `json:"contextFetchedAt"`
	TriggerCause     string    `json:"triggerCause"`
	Result           Result    `json:"result"`
}

type ResultResponse struct {
	ResultID             string `json:"resultId"`
	EngineGeneration     int64  `json:"engineGeneration"`
	Replayed             bool   `json:"replayed"`
	AbeeProjectionStatus string `json:"abeeProjectionStatus"`
	AbeeCommentID        string `json:"abeeCommentId,omitempty"`
}

type ScanRequest struct {
	WorkspaceID string    `json:"workspaceId,omitempty"`
	ScanAt      time.Time `json:"scanAt"`
	UpperBound  string    `json:"upperBound,omitempty"`
	Cursor      string    `json:"cursor,omitempty"`
	Limit       int       `json:"limit"`
}

type ScanCandidate struct {
	BugID            string     `json:"bugId"`
	WorkspaceID      string     `json:"workspaceId"`
	ProgressRevision int64      `json:"progressRevision"`
	NextEvaluationAt *time.Time `json:"nextEvaluationAt,omitempty"`
}

type ScanResponse struct {
	ScanAt     time.Time       `json:"scanAt"`
	UpperBound string          `json:"upperBound"`
	NextCursor string          `json:"nextCursor,omitempty"`
	Items      []ScanCandidate `json:"items"`
}

func Priority(severity string) string {
	return map[string]string{"blocker": "P0", "critical": "P1", "major": "P2", "minor": "P3", "trivial": "P4"}[severity]
}

func IsOnline(phase string) bool { return phase == "prod" || phase == "canary" }

func CanonicalIDs(ids []string) []string {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			set[id] = struct{}{}
		}
	}
	result := make([]string, 0, len(set))
	for id := range set {
		result = append(result, id)
	}
	sort.Strings(result)
	return result
}
