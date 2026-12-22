package logic

import (
	"context"
	"testing"
)

func TestHistoricalNodeStatusActivityMapping(t *testing.T) {
	for _, event := range []string{"requirement_node_completed", "requirement_node_reopened", "requirement_status_changed"} {
		original := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "status", OldValue: "需求方案设计", NewValue: "需求开发", OldDisplay: &ActivityDisplaySnapshot{Display: "需求方案设计"}, NewDisplay: &ActivityDisplaySnapshot{Display: "需求开发"}}}}
		got := enrichActivityEventDetail(context.Background(), nil, "requirement", event, original)
		c := got.Changes[0]
		if c.OldValue != "设计中" || c.NewValue != "开发中" || c.OldDisplay.Display != "设计中" || c.NewDisplay.Display != "开发中" {
			t.Fatalf("%s: %+v", event, c)
		}
		if original.Changes[0].OldValue != "需求方案设计" || original.Changes[0].OldDisplay.Display != "需求方案设计" {
			t.Fatal("mutated stored snapshot")
		}
	}
}
func TestHistoricalNodeOperationNameUnchanged(t *testing.T) {
	got := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_node_reopened", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "node", OldValue: "done", NewValue: "需求方案设计"}}})
	if got.Changes[0].NewValue != "需求方案设计" {
		t.Fatal("node operation renamed")
	}
}
