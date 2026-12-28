package transflow

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTranslationOrderCallbackMapsTaskBodyToActiveSnapshot(t *testing.T) {
	const raw = `{
		"task": {
			"requirementId":"req-1",
			"id":"order-1",
			"name":"Codrive 对接翻译平台",
			"taskType":2,
			"status":3,
			"statusLabel":"英译多翻译中",
			"taskTypeLabel":"英译多",
			"deadline":1787882400000,
			"mcmOwner":"sample-owner",
			"creator":"sample-creator",
			"detailUrl":"https://translation.example.com/translation-tasks/order-1"
		}
	}`

	var callback TranslationOrderCallback
	if err := json.Unmarshal([]byte(raw), &callback); err != nil {
		t.Fatalf("decode callback: %v", err)
	}
	receivedAt := time.Date(2026, 8, 28, 8, 0, 0, 123000000, time.UTC)
	snapshot, err := callback.ToSnapshot(AssociationActive, "", receivedAt)
	if err != nil {
		t.Fatalf("convert callback: %v", err)
	}
	if snapshot.RequirementID != "req-1" || snapshot.OrderID != "order-1" || snapshot.AssociationStatus != AssociationActive {
		t.Fatalf("snapshot identity = %+v", snapshot)
	}
	if snapshot.Order.TaskTitle != "Codrive 对接翻译平台" || snapshot.Order.TaskTypeCode != "2" || snapshot.TaskTypeLabel != "英译多" {
		t.Fatalf("task = %+v", snapshot)
	}
	if snapshot.Order.StatusCode != "3" || snapshot.StatusLabel != "英译多翻译中" {
		t.Fatalf("status = %q/%q", snapshot.Order.StatusCode, snapshot.StatusLabel)
	}
	if snapshot.Order.MCMOwner == nil || snapshot.Order.MCMOwner.UserKey != "sample-owner" {
		t.Fatalf("mcmOwner = %+v", snapshot.Order.MCMOwner)
	}
	if snapshot.LinkedAt == nil || !snapshot.LinkedAt.Equal(receivedAt) || !snapshot.UpdatedAt.Equal(receivedAt) {
		t.Fatalf("timestamps = linked:%v updated:%v", snapshot.LinkedAt, snapshot.UpdatedAt)
	}
}

func TestTranslationOrderCallbackUsesFallbackRequirementForUnlinkResponse(t *testing.T) {
	callback := TranslationOrderCallback{Task: CallbackTask{
		ID: "order-1", Name: "title", TaskType: "1", TaskTypeLabel: "中译英",
		Status: "6", StatusLabel: "已终止", Creator: "sample-creator",
		DetailURL: "https://translation.example.com/translation-tasks/order-1",
	}}
	receivedAt := time.Date(2026, 8, 28, 8, 0, 0, 0, time.UTC)
	snapshot, err := callback.ToSnapshot(AssociationUnlinked, "req-1", receivedAt)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RequirementID != "req-1" || snapshot.UnlinkedAt == nil || snapshot.LinkedAt != nil {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestTranslationOrderStatusCallbackValidatesPartialTask(t *testing.T) {
	const raw = `{"task":{"requirementId":"req-1","id":"order-1","status":5,"statusLabel":"已完成"}}`
	var callback TranslationOrderStatusCallback
	if err := json.Unmarshal([]byte(raw), &callback); err != nil {
		t.Fatal(err)
	}
	requirementID, orderID, status, label, err := callback.Values()
	if err != nil {
		t.Fatal(err)
	}
	if requirementID != "req-1" || orderID != "order-1" || status != "5" || label != "已完成" {
		t.Fatalf("values = %q/%q/%q/%q", requirementID, orderID, status, label)
	}
}

func TestTranslationOrderCallbackRequiresDisplayLabels(t *testing.T) {
	callback := TranslationOrderCallback{Task: CallbackTask{
		RequirementID: "req-1", ID: "order-1", Name: "title", TaskType: "1",
		Status: "1", Creator: "sample-creator", DetailURL: "https://translation.example.com/translation-tasks/order-1",
	}}
	if _, err := callback.ToSnapshot(AssociationActive, "", time.Now()); err == nil {
		t.Fatal("callback without taskTypeLabel/statusLabel was accepted")
	}
}

func TestTranslationOrderStatusCallbackRequiresStatusLabel(t *testing.T) {
	callback := TranslationOrderStatusCallback{Task: CallbackStatusTask{
		RequirementID: "req-1", ID: "order-1", Status: "5",
	}}
	if _, _, _, _, err := callback.Values(); err == nil {
		t.Fatal("status callback without statusLabel was accepted")
	}
}
