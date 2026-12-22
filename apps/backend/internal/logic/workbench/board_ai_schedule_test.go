package workbench

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestBoardCardPreservesWorkItemTypeForAISchedule(t *testing.T) {
	for _, itemType := range []string{"review", "task", "bug"} {
		t.Run(itemType, func(t *testing.T) {
			card := boardCard(repo.WorkbenchBoardRow{ID: "item", WorkItemType: itemType}, BoardPending)
			encoded, err := json.Marshal(card)
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal(encoded, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["workItemType"] != itemType {
				t.Fatalf("workItemType = %v, want %s", payload["workItemType"], itemType)
			}
		})
	}
}
