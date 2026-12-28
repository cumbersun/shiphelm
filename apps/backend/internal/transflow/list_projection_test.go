package transflow

import (
	"testing"
	"time"
)

func TestApplyTranslationListItemUpdatesProjectionWithoutChangingSourceVersion(t *testing.T) {
	transflowUpdatedAt := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	now := time.Date(2026, 8, 28, 10, 0, 0, 0, time.UTC)
	linkedAt := now.Add(-time.Hour)
	link := OperationLink
	requestID := "request-1"
	row := Relation{
		RequirementID:      "req-1",
		TranslationOrderID: "order-1",
		AssociationStatus:  AssociationUnknown,
		PendingOperation:   &link,
		PendingRequestID:   &requestID,
		PendingStartedAt:   &linkedAt,
		TransflowUpdatedAt: transflowUpdatedAt,
	}
	deadline := now.Add(24 * time.Hour)
	item := ListItem{
		OrderID: "order-1", TaskTitle: "Codrive 对接翻译平台",
		TaskType:         NamedCode{Code: "2", Name: "英译多"},
		Status:           NamedCode{Code: "5", Name: "已完成"},
		ExpectedDeadline: &deadline,
		MCMOwner:         &OrderUser{UserKey: "sample-owner"},
		Creator:          "rock",
		DetailURL:        "https://translation.example.com/tasks/order-1",
		CreatedAt:        now.Add(-48 * time.Hour),
	}

	if err := applyTranslationListItem(&row, item, now); err != nil {
		t.Fatalf("apply list item: %v", err)
	}
	if row.AssociationStatus != AssociationActive || row.LinkedAt == nil || row.UnlinkedAt != nil {
		t.Fatalf("association = %+v", row)
	}
	if row.TaskTypeCode != "2" || row.TaskTypeLabel != "英译多" || row.StatusCode != "5" || row.StatusLabel != "已完成" {
		t.Fatalf("codes and labels = %+v", row)
	}
	if !row.IsFinal || row.MCMOwnerUserKey != "sample-owner" || row.TranslationCreatorKey != "rock" {
		t.Fatalf("projection = %+v", row)
	}
	if !row.TransflowUpdatedAt.Equal(transflowUpdatedAt) {
		t.Fatalf("transflowUpdatedAt = %s, want preserved %s", row.TransflowUpdatedAt, transflowUpdatedAt)
	}
	if row.PendingOperation != nil || row.PendingRequestID != nil || row.PendingStartedAt != nil {
		t.Fatalf("confirmed pending fields were not cleared: %+v", row)
	}
}

func TestMarkTranslationListItemMissingConfirmsPendingUnlink(t *testing.T) {
	now := time.Date(2026, 8, 28, 10, 0, 0, 0, time.UTC)
	unlink := OperationUnlink
	requestID := "request-1"
	startedAt := now.Add(-time.Minute)
	row := Relation{
		AssociationStatus: AssociationActive,
		PendingOperation:  &unlink,
		PendingRequestID:  &requestID,
		PendingStartedAt:  &startedAt,
	}

	markTranslationListItemMissing(&row, now)
	if row.AssociationStatus != AssociationUnlinked || row.UnlinkedAt == nil {
		t.Fatalf("association = %+v", row)
	}
	if row.PendingOperation != nil || row.PendingRequestID != nil || row.PendingStartedAt != nil {
		t.Fatalf("confirmed pending fields were not cleared: %+v", row)
	}
}
