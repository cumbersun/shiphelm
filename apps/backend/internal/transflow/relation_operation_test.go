package transflow

import (
	"testing"
	"time"
)

func TestConfirmPendingRelationOperation(t *testing.T) {
	now := time.Date(2026, 8, 28, 9, 0, 0, 0, time.UTC)
	link := OperationLink
	requestID := "request-1"
	startedAt := now.Add(-time.Second)
	relation := Relation{
		AssociationStatus: AssociationUnknown,
		PendingOperation:  &link,
		PendingRequestID:  &requestID,
		PendingStartedAt:  &startedAt,
	}

	if err := confirmPendingRelationOperation(&relation, OperationLink, requestID, now); err != nil {
		t.Fatal(err)
	}
	if relation.AssociationStatus != AssociationActive || relation.LinkedAt == nil || !relation.LinkedAt.Equal(now) || relation.UnlinkedAt != nil {
		t.Fatalf("relation = %+v", relation)
	}
	if relation.PendingOperation != nil || relation.PendingRequestID != nil || relation.PendingStartedAt != nil {
		t.Fatalf("pending fields were not cleared: %+v", relation)
	}
}

func TestConfirmPendingUnlinkOperation(t *testing.T) {
	now := time.Date(2026, 8, 28, 9, 0, 0, 0, time.UTC)
	unlink := OperationUnlink
	requestID := "request-2"
	startedAt := now.Add(-time.Second)
	linkedAt := now.Add(-time.Hour)
	relation := Relation{
		AssociationStatus: AssociationActive,
		PendingOperation:  &unlink,
		PendingRequestID:  &requestID,
		PendingStartedAt:  &startedAt,
		LinkedAt:          &linkedAt,
	}

	if err := confirmPendingRelationOperation(&relation, OperationUnlink, requestID, now); err != nil {
		t.Fatal(err)
	}
	if relation.AssociationStatus != AssociationUnlinked || relation.UnlinkedAt == nil || !relation.UnlinkedAt.Equal(now) {
		t.Fatalf("relation = %+v", relation)
	}
}

func TestConfirmPendingRelationOperationRejectsDifferentRequest(t *testing.T) {
	link := OperationLink
	requestID := "request-1"
	relation := Relation{PendingOperation: &link, PendingRequestID: &requestID}

	if err := confirmPendingRelationOperation(&relation, OperationLink, "request-2", time.Now()); err == nil {
		t.Fatal("expected mismatched request to be rejected")
	}
}

func TestConfirmPendingRelationOperationPreservesTimestampOnIdempotentRetry(t *testing.T) {
	now := time.Date(2026, 8, 28, 9, 0, 0, 0, time.UTC)
	previous := now.Add(-time.Hour)
	for _, test := range []struct {
		name       string
		operation  string
		status     AssociationStatus
		linkedAt   *time.Time
		unlinkedAt *time.Time
	}{
		{name: "link", operation: OperationLink, status: AssociationActive, linkedAt: &previous},
		{name: "unlink", operation: OperationUnlink, status: AssociationUnlinked, unlinkedAt: &previous},
	} {
		t.Run(test.name, func(t *testing.T) {
			requestID := "request-1"
			relation := Relation{
				AssociationStatus: test.status,
				PendingOperation:  &test.operation,
				PendingRequestID:  &requestID,
				LinkedAt:          test.linkedAt,
				UnlinkedAt:        test.unlinkedAt,
			}
			if err := confirmPendingRelationOperation(&relation, test.operation, requestID, now); err != nil {
				t.Fatal(err)
			}
			if test.operation == OperationLink && (relation.LinkedAt == nil || !relation.LinkedAt.Equal(previous)) {
				t.Fatalf("linkedAt = %v", relation.LinkedAt)
			}
			if test.operation == OperationUnlink && (relation.UnlinkedAt == nil || !relation.UnlinkedAt.Equal(previous)) {
				t.Fatalf("unlinkedAt = %v", relation.UnlinkedAt)
			}
		})
	}
}

func TestApplyTranslationStatusUpdatesOnlyStatusProjection(t *testing.T) {
	now := time.Date(2026, 8, 28, 10, 0, 0, 0, time.UTC)
	linkedAt := now.Add(-time.Hour)
	relation := Relation{
		AssociationStatus: AssociationActive,
		TaskTitle:         "existing title",
		TaskTypeCode:      "1",
		StatusCode:        "3",
		StatusLabel:       "翻译中",
		LinkedAt:          &linkedAt,
	}

	if err := applyTranslationStatus(&relation, "5", "已完成", now); err != nil {
		t.Fatal(err)
	}
	if relation.StatusCode != "5" || relation.StatusLabel != "已完成" || !relation.IsFinal {
		t.Fatalf("status projection = %+v", relation)
	}
	if relation.TaskTitle != "existing title" || relation.TaskTypeCode != "1" || relation.LinkedAt == nil || !relation.LinkedAt.Equal(linkedAt) {
		t.Fatalf("non-status fields changed: %+v", relation)
	}
}
