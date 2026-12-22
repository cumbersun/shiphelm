package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
)

func TestDailyHistoricalTodoTransitionsKeepCancellationAndFulfillmentDistinct(t *testing.T) {
	now := time.Now()
	previous := []repo.AbeeDailyTodoStatusItem{}
	current := []AbeeTodoStatusFact{}
	for _, pair := range [][2]string{{"todo", "cancelled"}, {"done", "todo"}, {"queued", "fulfilled"}, {"fulfilled", "fulfilled"}, {"cancelled", "cancelled"}} {
		id := uuid.NewString()
		previous = append(previous, repo.AbeeDailyTodoStatusItem{ItemID: id, Status: pair[0]})
		current = append(current, AbeeTodoStatusFact{ItemID: id, Summary: pair[1], Status: pair[1], CheckedAt: now})
	}
	changes, snapshot, err := DiffAbeeTodoStatusFacts(current, previous)
	if err != nil || len(changes) != 2 {
		t.Fatalf("historical changes: %+v %v", changes, err)
	}
	// queued->fulfilled is inventory settlement, not a business publication.
	// Its truthful current label must still be distinct when used as supporting
	// data in a discussion. Test rendering separately from publication rights.
	card, err := appendAbeeDailyTodoStatusCard(nil, now, "oc_group", append(changes, current[2]))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"已取消（本地记录）", "未完成（Lark 已核实）", "创建前已完成（未创建 Lark 任务）"} {
		if !strings.Contains(string(card), expected) {
			t.Fatalf("missing %s: %s", expected, card)
		}
	}
	if strings.Contains(string(card), "：已完成（Lark 已核实）") {
		t.Fatal("cancelled or fulfilled became remote done")
	}
	var confirmed []repo.AbeeDailyTodoStatusItem
	if err := json.Unmarshal(snapshot, &confirmed); err != nil {
		t.Fatal(err)
	}
	unchanged, _, err := DiffAbeeTodoStatusFacts(current, confirmed)
	if err != nil || len(unchanged) != 0 {
		t.Fatal("unchanged historical states republished", err)
	}
}
