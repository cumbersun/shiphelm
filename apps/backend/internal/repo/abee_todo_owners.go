package repo

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// AbeeTodoOwners is the complete frozen owner set. Empty arrays on historical
// rows retain the original single owner; they never imply an unknown co-owner.
type AbeeTodoOwners []string

func (o AbeeTodoOwners) Value() (driver.Value, error) {
	if o == nil {
		return "[]", nil
	}
	b, e := json.Marshal(o)
	return string(b), e
}
func (o *AbeeTodoOwners) Scan(v any) error {
	var raw []byte
	switch value := v.(type) {
	case nil:
		*o = nil
		return nil
	case string:
		raw = []byte(value)
	case []byte:
		raw = value
	default:
		return fmt.Errorf("invalid persisted TODO owner set")
	}
	var result []string
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("invalid persisted TODO owner set: %w", err)
	}
	*o = result
	return nil
}
func (i AbeeTodoItem) OwnerIDs() []string {
	if len(i.AssigneeOpenIDs) == 0 {
		if strings.TrimSpace(i.AssigneeOpenID) == "" {
			return nil
		}
		return []string{i.AssigneeOpenID}
	}
	ids := append([]string(nil), i.AssigneeOpenIDs...)
	for _, id := range ids {
		if !strings.HasPrefix(id, "ou_") || len(id) <= 3 || strings.TrimSpace(id) != id {
			return nil
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if i.AssigneeOpenID == "" || !slices.Contains(ids, i.AssigneeOpenID) {
		return nil
	}
	return ids
}
func (i AbeeTodoItem) HasOwner(id string) bool { return id != "" && slices.Contains(i.OwnerIDs(), id) }
func SameAbeeTodoOwners(a, b AbeeTodoItem) bool {
	x, y := a.OwnerIDs(), b.OwnerIDs()
	return len(x) > 0 && len(y) > 0 && slices.Equal(x, y)
}
