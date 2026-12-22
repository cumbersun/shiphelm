package repo

import (
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"sort"
	"strconv"
)

// AbeeTodoOwnerDone returns one current declaration per owner, ordered by time
// then identity. A partial, duplicate or malformed set is never completion.
func AbeeTodoOwnerDone(item AbeeTodoItem, reactions []larkopenapi.MessageReaction) ([]larkopenapi.MessageReaction, bool) {
	owners := item.OwnerIDs()
	if len(owners) == 0 {
		return nil, false
	}
	found := map[string]bool{}
	ids := map[string]bool{}
	out := make([]larkopenapi.MessageReaction, 0, len(owners))
	for _, r := range reactions {
		if r.Operator.OperatorType != "user" || r.ReactionType.EmojiType != "DONE" || !item.HasOwner(r.Operator.OperatorID) {
			continue
		}
		ms, e := strconv.ParseInt(r.ActionTime, 10, 64)
		if e != nil || ms <= 0 || r.ReactionID == "" || found[r.Operator.OperatorID] || ids[r.ReactionID] {
			return nil, false
		}
		found[r.Operator.OperatorID] = true
		ids[r.ReactionID] = true
		out = append(out, r)
	}
	if len(out) != len(owners) {
		return nil, false
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := strconv.ParseInt(out[i].ActionTime, 10, 64)
		b, _ := strconv.ParseInt(out[j].ActionTime, 10, 64)
		if a == b {
			return out[i].Operator.OperatorID < out[j].Operator.OperatorID
		}
		return a < b
	})
	return out, true
}
