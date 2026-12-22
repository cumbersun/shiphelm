package logic

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
)

func TestDiffAbeeTodoStatusFactsDetectsDoneReopenedAndUnverified(t *testing.T) {
	id1, id2, id3 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	previous := []repo.AbeeDailyTodoStatusItem{{ItemID: id1, Status: "todo"}, {ItemID: id2, Status: "done"}}
	current := []AbeeTodoStatusFact{{ItemID: id1, Status: "done"}, {ItemID: id2, Status: "todo"}, {ItemID: id3, Status: "unverified"}}
	changed, raw, err := DiffAbeeTodoStatusFacts(current, previous)
	if err != nil || len(changed) != 2 || len(raw) == 0 {
		t.Fatalf("changed=%+v snapshot=%s err=%v", changed, raw, err)
	}
	unchanged, _, err := DiffAbeeTodoStatusFacts(current, []repo.AbeeDailyTodoStatusItem{
		{ItemID: id1, Status: "done"}, {ItemID: id2, Status: "todo"}, {ItemID: id3, Status: "unverified"}})
	if err != nil || len(unchanged) != 0 {
		t.Fatalf("unchanged=%+v err=%v", unchanged, err)
	}
	if _, _, err := DiffAbeeTodoStatusFacts(current[:1], previous); err == nil {
		t.Fatal("missing published item was treated as an ordinary state change")
	}
	if _, _, err := DiffAbeeTodoStatusFacts(append(current, current[0]), previous); err == nil {
		t.Fatal("duplicate current item was accepted")
	}
}

func TestDiffAbeeTodoStatusReadabilityIsNotBusinessChange(t *testing.T) {
	id := uuid.NewString()
	previous := []repo.AbeeDailyTodoStatusItem{{ItemID: id, Status: "done"}}
	changed, raw, err := DiffAbeeTodoStatusFacts([]AbeeTodoStatusFact{{ItemID: id, Status: "unverified"}}, previous)
	if err != nil || len(changed) != 0 {
		t.Fatalf("read failure became a business change: %+v %v", changed, err)
	}
	var kept []repo.AbeeDailyTodoStatusItem
	err = json.Unmarshal(raw, &kept)
	if err != nil || len(kept) != 1 || kept[0].Status != "done" {
		t.Fatalf("lost last observed business state: %s %v", raw, err)
	}
	changed, _, err = DiffAbeeTodoStatusFacts([]AbeeTodoStatusFact{{ItemID: id, Status: "todo"}}, kept)
	if err != nil || len(changed) != 1 || changed[0].InitialObservation {
		t.Fatalf("real reopening after outage disappeared: %+v %v", changed, err)
	}
	changed, _, err = DiffAbeeTodoStatusFacts([]AbeeTodoStatusFact{{ItemID: id, Status: "todo"}}, []repo.AbeeDailyTodoStatusItem{{ItemID: id, Status: "unverified"}})
	if err != nil || len(changed) != 0 {
		t.Fatalf("recovering readability invented reopening: %+v %v", changed, err)
	}
}

func TestDiffTodoPublicationUsesBusinessTransitionsNotInventoryOrQueue(t *testing.T) {
	for _, tc := range []struct {
		old, current, baseline string
		changed                bool
	}{
		{"", "todo", "todo", false}, {"", "done", "done", false}, {"", "queued", "queued", false},
		{"queued", "todo", "todo", false}, {"unverified", "todo", "todo", false},
		{"todo", "queued", "todo", false}, {"done", "cancel_pending", "done", false},
		{"todo", "done", "done", true}, {"done", "todo", "todo", true},
	} {
		t.Run(tc.old+"_to_"+tc.current, func(t *testing.T) {
			id := uuid.NewString()
			var previous []repo.AbeeDailyTodoStatusItem
			if tc.old != "" {
				previous = []repo.AbeeDailyTodoStatusItem{{ItemID: id, Status: tc.old}}
			}
			delta, raw, e := DiffAbeeTodoStatusFacts([]AbeeTodoStatusFact{{ItemID: id, Status: tc.current}}, previous)
			if e != nil || (len(delta) > 0) != tc.changed {
				t.Fatalf("technical/initial status became business change: delta=%+v err=%v", delta, e)
			}
			var rows []repo.AbeeDailyTodoStatusItem
			if json.Unmarshal(raw, &rows) != nil || len(rows) != 1 || rows[0].Status != tc.baseline {
				t.Fatalf("business baseline erased: %s", raw)
			}
		})
	}
}
