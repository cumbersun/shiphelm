package larkopenapi

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CanonicalMessageReactions validates a successfully read complete set. The
// caller must not use a failed API result as an empty set. No emoji is treated
// as acknowledgement/completion here; unknown emoji identifiers stay intact.
func CanonicalMessageReactions(items []MessageReaction) ([]byte, error) {
	out := append(make([]MessageReaction, 0, len(items)), items...)
	seen := map[string]bool{}
	for i := range out {
		r := &out[i]
		ms, err := strconv.ParseInt(r.ActionTime, 10, 64)
		if r.ReactionID == "" || seen[r.ReactionID] || r.Operator.OperatorID == "" || (r.Operator.OperatorType != "user" && r.Operator.OperatorType != "app") || strings.TrimSpace(r.ReactionType.EmojiType) == "" || err != nil || ms <= 0 {
			return nil, fmt.Errorf("reaction snapshot has missing or conflicting actor, emoji or time evidence")
		}
		seen[r.ReactionID] = true
		r.ActionTime = strconv.FormatInt(ms, 10)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReactionID < out[j].ReactionID })
	return json.Marshal(out)
}
