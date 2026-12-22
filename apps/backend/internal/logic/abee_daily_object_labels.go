package logic

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"unicode"
)

// A readable label is derived only from the same exact successful typed GET.
// Search hits, group defaults and the model's claimed title are not evidence.
func abeeDailyVerifiedObjectTitle(tool string, value any, typ, id string) string {
	if raw, ok := value.(string); ok {
		var v any
		if json.Unmarshal([]byte(raw), &v) != nil {
			return ""
		}
		return abeeDailyVerifiedObjectTitle(tool, v, typ, id)
	}
	env, ok := value.(map[string]any)
	if !ok || env["ok"] != true || env["status"] != "succeeded" || env["error"] != nil {
		return ""
	}
	result, ok := env["result"].(map[string]any)
	if !ok {
		return ""
	}
	var obj map[string]any
	key := "id"
	switch {
	case typ == "requirement" && canonicalAbeeToolName(tool) == "mcp_codrive_requirement_context":
		obj, _ = result["requirement"].(map[string]any)
	case typ == "work_item" && canonicalAbeeToolName(tool) == "mcp_codrive_work_item_get":
		obj = result
		key = "work_item_id"
	default:
		return ""
	}
	if obj == nil || id == "" || obj[key] != id {
		return ""
	}
	title, _ := obj["title"].(string)
	if strings.TrimSpace(title) == "" || len(title) > 2048 {
		return ""
	}
	for _, r := range title {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return strings.TrimSpace(title)
}

// This checks the known object's identity bytes, not natural-language meaning.
// The model chooses a readable short name from the exact verified title/source;
// invalid output is returned to its existing bounded correction loop.
func validateDailyFactObjectLabel(f abeeDailyFact, input AbeeDailySummaryInput) error {
	visible := strings.ToLower(f.Title + " " + f.Conclusion)
	for _, check := range input.CodriveChecks {
		if check.Status != "verified" || check.Reference != f.Reference || !containsAbeeDailySource(f.SourceMessageIDs, check.SourceMessageID) {
			continue
		}
		id, err := uuid.Parse(check.ObjectID)
		if err != nil {
			continue
		}
		canonical := id.String()
		if strings.Contains(visible, canonical) || strings.Contains(visible, canonical[:8]) {
			return fmt.Errorf("daily fact uses internal object_id as its name; use the readable verified object_title %q or the explicit source name, retain this object's reference instead of the group default", check.ObjectTitle)
		}
	}
	return nil
}

// A title can itself mention another requirement. Only the exact typed read's
// formal number identifies this requirement; never infer it from the title.
func abeeDailyVerifiedRequirementNo(tool string, value any, typ, id string) string {
	if raw, ok := value.(string); ok {
		var v any
		if json.Unmarshal([]byte(raw), &v) != nil {
			return ""
		}
		return abeeDailyVerifiedRequirementNo(tool, v, typ, id)
	}
	if typ != "requirement" || canonicalAbeeToolName(tool) != "mcp_codrive_requirement_context" || id == "" {
		return ""
	}
	env, ok := value.(map[string]any)
	if !ok || env["ok"] != true || env["status"] != "succeeded" || env["error"] != nil {
		return ""
	}
	result, ok := env["result"].(map[string]any)
	if !ok {
		return ""
	}
	obj, ok := result["requirement"].(map[string]any)
	if !ok || obj["id"] != id {
		return ""
	}
	number, _ := obj["requirement_no"].(string)
	if !strings.EqualFold(abeeDailyObjectCode.FindString(number), number) || !strings.HasPrefix(strings.ToUpper(number), "REQ-") {
		return ""
	}
	return strings.ToUpper(number)
}
