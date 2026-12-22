package taskenginev1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

const SchemaVersion = 1

var ErrInvalidEvent = errors.New("invalid task engine event")

type EventType string

const EventTypeWorkItemProgressTriggered EventType = "WORK_ITEM_PROGRESS_TRIGGERED"

type TriggerType string

const (
	TriggerWorkItemFieldChanged      TriggerType = "WORK_ITEM_FIELD_CHANGED"
	TriggerWorkItemCommentChanged    TriggerType = "WORK_ITEM_COMMENT_CHANGED"
	TriggerRequirementCommentChanged TriggerType = "REQUIREMENT_COMMENT_CHANGED"
	TriggerRequirementFieldChanged   TriggerType = "REQUIREMENT_FIELD_CHANGED"
	TriggerAbeeCommentReplied        TriggerType = "ABEE_COMMENT_REPLIED"
	TriggerManualReplay              TriggerType = "MANUAL_REPLAY"
)

type Operation string

const (
	OperationCreated Operation = "CREATED"
	OperationUpdated Operation = "UPDATED"
	OperationDeleted Operation = "DELETED"
	OperationNone    Operation = "NONE"
)

type CommentSource string

const (
	CommentSourceWorkItem    CommentSource = "WORK_ITEM"
	CommentSourceRequirement CommentSource = "REQUIREMENT"
	CommentSourceAbeeReply   CommentSource = "ABEE_REPLY"
)

type ChangedField string

const (
	ChangedFieldAssigneeUserID    ChangedField = "ASSIGNEE_USER_ID"
	ChangedFieldStatus            ChangedField = "STATUS"
	ChangedFieldAgentPriority     ChangedField = "AGENT_PRIORITY"
	ChangedFieldPlannedStartAt    ChangedField = "PLANNED_START_AT"
	ChangedFieldPlannedEndAt      ChangedField = "PLANNED_END_AT"
	ChangedFieldRequirementID     ChangedField = "REQUIREMENT_ID"
	ChangedFieldRequirementNodeID ChangedField = "REQUIREMENT_NODE_ID"
	ChangedFieldFinalArtifact     ChangedField = "FINAL_ARTIFACT"
)

type CommentRef struct {
	CommentID       string        `json:"comment_id"`
	CommentRevision int64         `json:"comment_revision"`
	SourceType      CommentSource `json:"source_type"`
}

type Event struct {
	EventID       string         `json:"event_id"`
	EventType     EventType      `json:"event_type"`
	SchemaVersion int            `json:"schema_version"`
	OccurredAt    time.Time      `json:"occurred_at"`
	WorkspaceID   string         `json:"workspace_id"`
	WorkItemID    string         `json:"work_item_id"`
	RequirementID string         `json:"requirement_id,omitempty"`
	TriggerType   TriggerType    `json:"trigger_type"`
	Operation     Operation      `json:"operation"`
	Comment       *CommentRef    `json:"comment,omitempty"`
	ChangedFields []ChangedField `json:"changed_fields"`
}

func DecodeEvent(data []byte) (Event, error) {
	var event Event
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return Event{}, fmt.Errorf("%w: decode: %v", ErrInvalidEvent, err)
	}
	if err := ensureEOF(decoder); err != nil {
		return Event{}, err
	}
	if err := event.Validate(); err != nil {
		return Event{}, err
	}
	return event, nil
}

func (event Event) Validate() error {
	if event.EventID == "" || event.EventType != EventTypeWorkItemProgressTriggered || event.SchemaVersion != SchemaVersion || event.OccurredAt.IsZero() || event.WorkspaceID == "" || event.WorkItemID == "" {
		return fmt.Errorf("%w: missing or unsupported envelope field", ErrInvalidEvent)
	}
	if !knownTrigger(event.TriggerType) || !knownOperation(event.Operation) {
		return fmt.Errorf("%w: unsupported trigger or operation", ErrInvalidEvent)
	}

	switch event.TriggerType {
	case TriggerWorkItemCommentChanged, TriggerRequirementCommentChanged, TriggerAbeeCommentReplied:
		if event.Operation == OperationNone || event.Comment == nil || event.Comment.CommentID == "" || event.Comment.CommentRevision < 1 || !knownCommentSource(event.Comment.SourceType) {
			return fmt.Errorf("%w: invalid comment trigger", ErrInvalidEvent)
		}
		if event.TriggerType == TriggerRequirementCommentChanged && (event.RequirementID == "" || event.Comment.SourceType != CommentSourceRequirement) {
			return fmt.Errorf("%w: requirement comment lacks requirement locator", ErrInvalidEvent)
		}
		if event.TriggerType == TriggerWorkItemCommentChanged && event.Comment.SourceType != CommentSourceWorkItem {
			return fmt.Errorf("%w: work item comment source mismatch", ErrInvalidEvent)
		}
		if event.TriggerType == TriggerAbeeCommentReplied && event.Comment.SourceType != CommentSourceAbeeReply {
			return fmt.Errorf("%w: abee reply source mismatch", ErrInvalidEvent)
		}
		if len(event.ChangedFields) != 0 {
			return fmt.Errorf("%w: comment event cannot carry changed fields", ErrInvalidEvent)
		}
	case TriggerWorkItemFieldChanged, TriggerRequirementFieldChanged:
		if event.Operation != OperationNone || event.Comment != nil || len(event.ChangedFields) == 0 {
			return fmt.Errorf("%w: invalid field trigger", ErrInvalidEvent)
		}
		if event.TriggerType == TriggerRequirementFieldChanged && event.RequirementID == "" {
			return fmt.Errorf("%w: requirement field event lacks requirement locator", ErrInvalidEvent)
		}
		for _, field := range event.ChangedFields {
			if !knownChangedField(field) {
				return fmt.Errorf("%w: unsupported changed field %q", ErrInvalidEvent, field)
			}
		}
	case TriggerManualReplay:
		if event.Operation != OperationNone || event.Comment != nil || len(event.ChangedFields) != 0 {
			return fmt.Errorf("%w: invalid manual replay trigger", ErrInvalidEvent)
		}
	}
	return nil
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("%w: multiple JSON values", ErrInvalidEvent)
		}
		return fmt.Errorf("%w: trailing JSON: %v", ErrInvalidEvent, err)
	}
	return nil
}

func knownTrigger(value TriggerType) bool {
	switch value {
	case TriggerWorkItemFieldChanged, TriggerWorkItemCommentChanged, TriggerRequirementCommentChanged, TriggerRequirementFieldChanged, TriggerAbeeCommentReplied, TriggerManualReplay:
		return true
	default:
		return false
	}
}

func knownOperation(value Operation) bool {
	switch value {
	case OperationCreated, OperationUpdated, OperationDeleted, OperationNone:
		return true
	default:
		return false
	}
}

func knownCommentSource(value CommentSource) bool {
	switch value {
	case CommentSourceWorkItem, CommentSourceRequirement, CommentSourceAbeeReply:
		return true
	default:
		return false
	}
}

func knownChangedField(value ChangedField) bool {
	switch value {
	case ChangedFieldAssigneeUserID, ChangedFieldStatus, ChangedFieldAgentPriority, ChangedFieldPlannedStartAt, ChangedFieldPlannedEndAt, ChangedFieldRequirementID, ChangedFieldRequirementNodeID, ChangedFieldFinalArtifact:
		return true
	default:
		return false
	}
}
