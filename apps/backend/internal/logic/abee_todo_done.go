package logic

import (
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// selectAbeeTodoDone only interprets a complete, current reaction set. Its
// result is evidence, never authorization for a remote write: the caller must
// independently verify source freshness, membership and current Task ownership.
// Siblings must contain every current item of the same source/work episode.
func selectAbeeTodoDone(item repo.AbeeTodoItem, siblings []repo.AbeeTodoItem, reactions []larkopenapi.MessageReaction) (larkopenapi.MessageReaction, bool) {
	var zero larkopenapi.MessageReaction
	if item.ID == "" || item.AssigneeOpenID == "" || item.SourceVersion == "" {
		return zero, false
	}
	if item.Status != "PENDING" && item.Status != "PRECHECKING" && item.Status != "PRECHECK_BLOCKED" && item.Status != "CREATED" && item.Status != "COMPLETED" {
		return zero, false
	}
	for _, owner := range item.OwnerIDs() {
		count, found := 0, false
		for _, sibling := range siblings {
			if sibling.Environment != item.Environment || sibling.AppID != item.AppID || sibling.ChatID != item.ChatID || sibling.SourceMessageID != item.SourceMessageID || sibling.SourceVersion != item.SourceVersion || sibling.RunKind != item.RunKind || sibling.DebugRunID != item.DebugRunID {
				return zero, false
			}
			if sibling.HasOwner(owner) {
				count++
				found = found || sibling.ID == item.ID
			}
		}
		if count != 1 || !found {
			return zero, false
		}
	}
	proofs, ok := repo.AbeeTodoOwnerDone(item, reactions)
	if !ok {
		return zero, false
	}
	return proofs[len(proofs)-1], true
}
