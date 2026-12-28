package transflow

import (
	"testing"
	"time"
)

func TestCompareSnapshotVersionAndConflict(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	row := Relation{RequirementID: "req-1", TranslationOrderID: "order-1", AssociationStatus: AssociationActive,
		TaskTitle: "old", StatusCode: "TRANSLATING", DetailURL: "https://translation.example.com/o/1",
		TransflowCreatedAt: now.Add(-time.Hour), TransflowUpdatedAt: now}

	older := snapshotFromRelation(row)
	older.UpdatedAt = now.Add(-time.Second)
	if got := compareSnapshot(row, older, SourceProxy); got != snapshotOlder {
		t.Fatalf("older comparison = %v", got)
	}
	newer := snapshotFromRelation(row)
	newer.UpdatedAt = now.Add(time.Second)
	if got := compareSnapshot(row, newer, SourceProxy); got != snapshotNewer {
		t.Fatalf("newer comparison = %v", got)
	}
	equal := snapshotFromRelation(row)
	if got := compareSnapshot(row, equal, SourceProxy); got != snapshotEqual {
		t.Fatalf("equal comparison = %v", got)
	}
	conflict := equal
	conflict.Order.TaskTitle = "different"
	if got := compareSnapshot(row, conflict, SourceProxy); got != snapshotConflict {
		t.Fatalf("conflict comparison = %v", got)
	}
}

func TestPendingConfirmation(t *testing.T) {
	if !pendingConfirmed(OperationLink, AssociationActive) {
		t.Fatal("LINK should be confirmed by ACTIVE")
	}
	if !pendingConfirmed(OperationUnlink, AssociationUnlinked) {
		t.Fatal("UNLINK should be confirmed by UNLINKED")
	}
	if pendingConfirmed(OperationLink, AssociationUnlinked) || pendingConfirmed(OperationUnlink, AssociationActive) {
		t.Fatal("opposite relationship must not clear pending")
	}
}

func TestCallbackStoresLabelsAndOtherSourcesPreserveThem(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	row := Relation{RequirementID: "req-1", TranslationOrderID: "order-1"}
	callback := Snapshot{
		RequirementID: "req-1", OrderID: "order-1", AssociationStatus: AssociationActive, UpdatedAt: now,
		Order: OrderSnapshot{
			TaskTitle: "title", TaskTypeCode: "2", StatusCode: "3",
			MCMOwner:  &OrderUser{UserKey: "sample-owner"},
			DetailURL: "https://translation.example.com/o/1", CreatedAt: now,
		},
		LinkedAt: &now, TaskTypeLabel: "英译多", StatusLabel: "英译多翻译中",
	}
	applySnapshotToRelation(&row, callback, SourceCallback)
	if row.MCMOwnerUserKey != "sample-owner" || row.TaskTypeLabel != "英译多" || row.StatusLabel != "英译多翻译中" || row.IsFinal {
		t.Fatalf("callback labels = %q/%q", row.TaskTypeLabel, row.StatusLabel)
	}

	proxy := callback
	proxy.UpdatedAt = now.Add(time.Second)
	proxy.TaskTypeLabel = ""
	proxy.StatusLabel = ""
	applySnapshotToRelation(&row, proxy, SourceProxy)
	if row.MCMOwnerUserKey != "sample-owner" || row.TaskTypeLabel != "英译多" || row.StatusLabel != "英译多翻译中" || row.IsFinal {
		t.Fatalf("proxy cleared callback labels = %q/%q", row.TaskTypeLabel, row.StatusLabel)
	}

	laterCallback := callback
	laterCallback.UpdatedAt = now.Add(2 * time.Second)
	// CallbackData does not require createdAt, so conversion uses updatedAt as
	// the initial fallback. Existing rows must keep their original value.
	laterCallback.Order.CreatedAt = laterCallback.UpdatedAt
	applySnapshotToRelation(&row, laterCallback, SourceCallback)
	if !row.TransflowCreatedAt.Equal(now) {
		t.Fatalf("callback replaced original createdAt with fallback: %v", row.TransflowCreatedAt)
	}
	if got := compareSnapshot(row, laterCallback, SourceCallback); got != snapshotEqual {
		t.Fatalf("callback retry with inferred createdAt = %v, want equal", got)
	}
}
