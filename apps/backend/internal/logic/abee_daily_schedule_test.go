package logic

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDailyVerifyScheduleUsesExactTypedFields(t *testing.T) {
	rows := []AbeeDailyVerification{{SourceMessageID: "om_a", Reference: "REQ-123", ObjectType: "requirement", ObjectID: "req-uuid", Status: "verified"}}
	snapshot := []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "get", "name": "mcp__codriver_agent_mcp__codrive_requirement_context", "args": map[string]any{"requirement_id": "req-uuid"}}}},
		{"type": "tool", "tool_call_id": "get", "content": `{"ok":true,"status":"succeeded","error":null,"result":{"requirement":{"id":"req-uuid","status":"ACTIVE","expected_go_live":"2026-10-30","current_node":{"node_id":"node-qc","title":"测试验收","planned_start":null,"planned_end":"2026-10-29"}}}}`},
	}
	got := reconcileAbeeDailyToolEvidence(rows, snapshot)
	b, _ := json.Marshal(got[0].Schedule)
	for _, want := range []string{"expected_go_live", "2026-10-30", "current_node.planned_start", "null", "current_node.planned_end", "2026-10-29", "node-qc", "测试验收"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q in %s", want, b)
		}
	}
	if strings.Contains(string(b), "planned_start_at") {
		t.Fatal("requirement plan replaced by work-item plan")
	}
	snapshot[1]["content"] = `{"ok":false,"status":"failed","error":{},"result":{"requirement":{"id":"req-uuid","status":"ACTIVE","expected_go_live":"2026-10-30"}}}`
	got = reconcileAbeeDailyToolEvidence(rows, snapshot)
	b, _ = json.Marshal(got[0].Schedule)
	if strings.Contains(string(b), "2026-10-30") {
		t.Fatal("failed tool supplied schedule")
	}
}
func TestDailyScheduleDistinguishesMissingNullAndInvalid(t *testing.T) {
	for _, scenario := range []struct{ raw, state string }{{`{}`, "missing"}, {`{"planned_start_at":null}`, "null"}, {`{"planned_start_at":"2026-10-30T08:00:00+08:00"}`, "value"}, {`{"planned_start_at":"next Friday"}`, "invalid"}} {
		var obj map[string]any
		_ = json.Unmarshal([]byte(scenario.raw), &obj)
		got := abeeDailyPlanField(obj, "planned_start_at")
		if got.State != scenario.state {
			t.Fatalf("%s: %+v", scenario.raw, got)
		}
	}
}
