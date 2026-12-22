package helpers

import (
	"encoding/json"
)

// ExtraFields holds parsed fields from the `extra` JSONB column.
type ExtraFields struct {
	EnabledRoleKeys []string `json:"enabledRoleKeys"`
	ActualProposer  string   `json:"actualProposer"`
}

// ParseExtra parses a JSONB extra column. Returns zero-value struct on empty/error.
func ParseExtra(raw string) ExtraFields {
	if raw == "" {
		return ExtraFields{}
	}
	var ef ExtraFields
	_ = json.Unmarshal([]byte(raw), &ef)
	return ef
}

// MergeMeta ensures basePayload["_meta"] exists and merges additional keys.
func MergeMeta(base map[string]any, extra map[string]any) {
	if len(extra) == 0 {
		return
	}
	meta, ok := base["_meta"].(map[string]any)
	if !ok {
		meta = make(map[string]any)
		base["_meta"] = meta
	}
	for k, v := range extra {
		if v != nil {
			meta[k] = v
		}
	}
}
