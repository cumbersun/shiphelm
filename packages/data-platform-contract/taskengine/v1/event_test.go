package taskenginev1_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"
)

func TestEventRoundTripAndValidation(t *testing.T) {
	t.Parallel()

	event := taskenginev1.Event{
		EventID:       "event-1",
		EventType:     taskenginev1.EventTypeWorkItemProgressTriggered,
		SchemaVersion: taskenginev1.SchemaVersion,
		OccurredAt:    time.Date(2026, 9, 4, 1, 2, 3, 0, time.UTC),
		WorkspaceID:   "workspace-1",
		WorkItemID:    "work-item-1",
		RequirementID: "requirement-1",
		TriggerType:   taskenginev1.TriggerWorkItemCommentChanged,
		Operation:     taskenginev1.OperationUpdated,
		Comment: &taskenginev1.CommentRef{
			CommentID:       "comment-1",
			CommentRevision: 4,
			SourceType:      taskenginev1.CommentSourceWorkItem,
		},
	}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := taskenginev1.DecodeEvent(data)
	if err != nil {
		t.Fatalf("DecodeEvent() error = %v", err)
	}
	if decoded.WorkspaceID != event.WorkspaceID || decoded.Comment == nil || decoded.Comment.CommentRevision != 4 {
		t.Fatalf("decoded event = %#v", decoded)
	}
}

func TestEventRejectsCommentBodyAndInvalidOperation(t *testing.T) {
	t.Parallel()

	_, err := taskenginev1.DecodeEvent([]byte(`{
		"event_id":"event-1",
		"event_type":"WORK_ITEM_PROGRESS_TRIGGERED",
		"schema_version":1,
		"occurred_at":"2026-09-04T01:02:03Z",
		"workspace_id":"workspace-1",
		"work_item_id":"work-item-1",
		"trigger_type":"WORK_ITEM_COMMENT_CHANGED",
		"operation":"UPDATED",
		"comment":{"comment_id":"comment-1","comment_revision":2,"source_type":"WORK_ITEM","content":"must not cross Kafka"},
		"changed_fields":[]
	}`))
	if !errors.Is(err, taskenginev1.ErrInvalidEvent) {
		t.Fatalf("DecodeEvent() error = %v, want ErrInvalidEvent", err)
	}
}

func TestDeleteEventRequiresCommentAndCarriesNoBody(t *testing.T) {
	t.Parallel()

	event := taskenginev1.Event{
		EventID:       "event-delete",
		EventType:     taskenginev1.EventTypeWorkItemProgressTriggered,
		SchemaVersion: taskenginev1.SchemaVersion,
		OccurredAt:    time.Now().UTC(),
		WorkspaceID:   "workspace-1",
		WorkItemID:    "work-item-1",
		TriggerType:   taskenginev1.TriggerWorkItemCommentChanged,
		Operation:     taskenginev1.OperationDeleted,
	}
	if err := event.Validate(); !errors.Is(err, taskenginev1.ErrInvalidEvent) {
		t.Fatalf("Validate() error = %v, want ErrInvalidEvent", err)
	}
}

func TestFieldEventRequiresKnownChangedFieldAndNoneOperation(t *testing.T) {
	t.Parallel()

	event := taskenginev1.Event{
		EventID:       "event-field",
		EventType:     taskenginev1.EventTypeWorkItemProgressTriggered,
		SchemaVersion: taskenginev1.SchemaVersion,
		OccurredAt:    time.Now().UTC(),
		WorkspaceID:   "workspace-1",
		WorkItemID:    "work-item-1",
		TriggerType:   taskenginev1.TriggerWorkItemFieldChanged,
		Operation:     taskenginev1.OperationNone,
		ChangedFields: []taskenginev1.ChangedField{taskenginev1.ChangedFieldStatus},
	}
	if err := event.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	event.ChangedFields = []taskenginev1.ChangedField{"UNKNOWN"}
	if err := event.Validate(); !errors.Is(err, taskenginev1.ErrInvalidEvent) {
		t.Fatalf("Validate() error = %v, want ErrInvalidEvent", err)
	}
}

func TestManualReplayRequiresOnlyWorkItemIdentity(t *testing.T) {
	t.Parallel()
	event := taskenginev1.Event{
		EventID:       "event-manual",
		EventType:     taskenginev1.EventTypeWorkItemProgressTriggered,
		SchemaVersion: taskenginev1.SchemaVersion,
		OccurredAt:    time.Now().UTC(),
		WorkspaceID:   "workspace-1",
		WorkItemID:    "work-item-1",
		TriggerType:   taskenginev1.TriggerManualReplay,
		Operation:     taskenginev1.OperationNone,
	}
	if err := event.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	event.ChangedFields = []taskenginev1.ChangedField{taskenginev1.ChangedFieldStatus}
	if err := event.Validate(); !errors.Is(err, taskenginev1.ErrInvalidEvent) {
		t.Fatalf("Validate() error = %v, want ErrInvalidEvent", err)
	}
}
