package logic

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/repo"
)

// DiffAbeeTodoStatusFacts compares stable item IDs, not titles, assignees or
// model-generated labels. A missing previously published item means candidate
// coverage changed and must not be presented as an ordinary removal.
func DiffAbeeTodoStatusFacts(current []AbeeTodoStatusFact,
	previous []repo.AbeeDailyTodoStatusItem,
) ([]AbeeTodoStatusFact, []byte, error) {
	if _, err := repo.EncodeAbeeDailyTodoStatusSnapshot(previous); err != nil {
		return nil, nil, fmt.Errorf("invalid prior Abee TODO status state: %w", err)
	}
	prior := make(map[string]string, len(previous))
	for _, item := range previous {
		prior[item.ItemID] = item.Status
	}
	rows := make([]repo.AbeeDailyTodoStatusItem, 0, len(current))
	changed := make([]AbeeTodoStatusFact, 0)
	seen := make(map[string]bool, len(current))
	for _, fact := range current {
		if seen[fact.ItemID] {
			return nil, nil, fmt.Errorf("duplicate current Abee TODO status item")
		}
		seen[fact.ItemID] = true
		old, exists := prior[fact.ItemID]
		comparison := fact.Status
		// Display uses the complete fresh fact. This comparison baseline
		// retains the last business state across lookup/queue bookkeeping;
		// recovering a GET or settling task creation is not new discussion.
		if exists && (fact.Status == "unverified" || abeeTodoBusinessStatus(old) && !abeeTodoBusinessStatus(fact.Status)) {
			comparison = old
		}
		rows = append(rows, repo.AbeeDailyTodoStatusItem{ItemID: fact.ItemID, Status: comparison})
		// First observation establishes inventory, not publication rights.
		// Both sides must be known business states before claiming a change.
		if exists && abeeTodoBusinessStatus(old) && abeeTodoBusinessStatus(fact.Status) && old != fact.Status {
			changed = append(changed, fact)
		}
	}
	for id := range prior {
		if !seen[id] {
			return nil, nil, fmt.Errorf("previously published Abee TODO item vanished from candidate scan")
		}
	}
	raw, err := repo.EncodeAbeeDailyTodoStatusSnapshot(rows)
	if err != nil {
		return nil, nil, err
	}
	return changed, raw, nil
}

func abeeTodoBusinessStatus(status string) bool {
	switch status {
	case "todo", "done", "fulfilled", "cancelled":
		return true
	default:
		return false
	}
}
