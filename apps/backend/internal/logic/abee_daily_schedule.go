package logic

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"
)

// These bounded fields come from the exact successful typed GET, not model
// output. Missing/null/invalid are different from a failed or absent GET.
type AbeeDailyPlanValue struct {
	State     string `json:"state"`
	Value     string `json:"value,omitempty"`
	NodeID    string `json:"node_id,omitempty"`
	NodeTitle string `json:"node_title,omitempty"`
}

func abeeDailyPlanField(obj map[string]any, key string) AbeeDailyPlanValue {
	v, ok := obj[key]
	if !ok {
		return AbeeDailyPlanValue{State: "missing"}
	}
	if v == nil {
		return AbeeDailyPlanValue{State: "null"}
	}
	s, ok := v.(string)
	if !ok {
		return AbeeDailyPlanValue{State: "invalid"}
	}
	for _, layout := range []string{time.DateOnly, time.RFC3339Nano} {
		if _, err := time.Parse(layout, s); err == nil {
			return AbeeDailyPlanValue{State: "value", Value: s}
		}
	}
	return AbeeDailyPlanValue{State: "invalid"}
}
func abeeDailyVerifiedPlan(tool string, value any, typ, id string) map[string]AbeeDailyPlanValue {
	if raw, ok := value.(string); ok {
		var v any
		if json.Unmarshal([]byte(raw), &v) != nil {
			return nil
		}
		return abeeDailyVerifiedPlan(tool, v, typ, id)
	}
	// Reuse the exact envelope/type/identity gate used for workflow state.
	if abeeDailyVerifiedFormalStatus(tool, value, typ, id) == "" {
		return nil
	}
	result := value.(map[string]any)["result"].(map[string]any)
	out := map[string]AbeeDailyPlanValue{}
	if typ == "work_item" {
		for _, k := range []string{"planned_start_at", "planned_end_at"} {
			out[k] = abeeDailyPlanField(result, k)
		}
		return out
	}
	obj := result["requirement"].(map[string]any)
	out["expected_go_live"] = abeeDailyPlanField(obj, "expected_go_live")
	node, _ := obj["current_node"].(map[string]any)
	for _, k := range []string{"planned_start", "planned_end"} {
		field := abeeDailyPlanField(node, k)
		field.NodeID = abeeDailyPlanScope(node["node_id"])
		field.NodeTitle = abeeDailyPlanScope(node["title"])
		out["current_node."+k] = field
	}
	return out
}
func mergeAbeeDailyPlan(previous, next map[string]AbeeDailyPlanValue) map[string]AbeeDailyPlanValue {
	if previous == nil {
		return next
	}
	for k, v := range next {
		if !reflect.DeepEqual(previous[k], v) {
			previous[k] = AbeeDailyPlanValue{State: "conflict"}
		}
	}
	return previous
}

func abeeDailyPlanScope(v any) string {
	s, ok := v.(string)
	if !ok || s == "" || len([]rune(s)) > 200 || strings.ContainsAny(s, "\r\n<>\x00") || strings.Contains(s, "://") {
		return ""
	}
	return s
}
