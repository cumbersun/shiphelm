package workflowoutput

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// MaterialDetails is result data, not output configuration. Keys carry no business meaning.
type MaterialDetails struct {
	Metadata map[string]any   `json:"metadata,omitempty"`
	Display  *MaterialDisplay `json:"display,omitempty"`
}
type MaterialDisplay struct {
	DetailFields []DetailField `json:"detailFields"`
}
type DetailField struct {
	Field string `json:"field"`
	Label string `json:"label"`
}

func ValidateMaterialDetails(d MaterialDetails) error {
	if len(d.Metadata) > 50 {
		return fmt.Errorf("metadata exceeds 50 fields")
	}
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > 32768 {
		return fmt.Errorf("material metadata/display exceeds 32 KiB or is invalid")
	}
	for k, v := range d.Metadata {
		if strings.TrimSpace(k) == "" || utf8.RuneCountInString(k) > 200 {
			return fmt.Errorf("invalid metadata key")
		}
		switch x := v.(type) {
		case nil, bool:
		case string:
			if utf8.RuneCountInString(x) > 4000 {
				return fmt.Errorf("metadata text exceeds 4000 characters")
			}
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return fmt.Errorf("invalid metadata number")
			}
		case int, int64, json.Number:
		default:
			return fmt.Errorf("metadata values must be scalar")
		}
	}
	if d.Display != nil {
		if d.Display.DetailFields == nil || len(d.Display.DetailFields) > 20 {
			return fmt.Errorf("display.detailFields requires an array of at most 20 fields")
		}
		seen := map[string]bool{}
		for _, f := range d.Display.DetailFields {
			if strings.TrimSpace(f.Field) == "" || strings.TrimSpace(f.Label) == "" || utf8.RuneCountInString(f.Field) > 200 || utf8.RuneCountInString(f.Label) > 200 || seen[f.Field] {
				return fmt.Errorf("invalid or duplicate display field")
			}
			seen[f.Field] = true
		}
	}
	return nil
}
