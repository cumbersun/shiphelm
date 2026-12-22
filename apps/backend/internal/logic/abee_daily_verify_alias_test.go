package logic

import (
	"strings"
	"testing"
)

func TestDailyNaturalReferenceStatusUsesResolvedIDAcrossCodeAlias(t *testing.T) {
	id := "406a5cfb-aef8-4c4a-9dcb-2aa8a894a1ce"
	row := AbeeDailyVerification{SourceMessageID: "om_source", Reference: "日报跨日验收", ObjectType: "requirement", ObjectID: id, Status: "verified"}
	snapshot := []map[string]any{
		{"type": "ai", "tool_calls": []any{
			map[string]any{"id": "resolve", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": row.Reference}},
			map[string]any{"id": "read", "name": "mcp__codriver_agent_mcp__codrive_requirement_context", "args": map[string]any{"requirement_id": "REQ-3981"}},
		}},
		{"type": "tool", "tool_call_id": "resolve", "content": `{"ok":true,"status":"succeeded","result":{"resolution":"resolved","entity":{"entity_type":"requirement","id":"` + id + `"}},"error":null}`},
		{"type": "tool", "tool_call_id": "read", "content": `{"ok":true,"status":"succeeded","result":{"requirement":{"id":"` + id + `","status":"in_progress"}},"error":null}`},
	}
	got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot)
	if got[0].Status != "verified" || got[0].ObjectStatus != "in_progress" {
		t.Fatalf("resolved title -> code GET lost exact object state: %+v", got)
	}
	for _, bad := range []string{
		strings.Replace(snapshot[2]["content"].(string), id, "11111111-1111-4111-8111-111111111111", 1),
		strings.Replace(snapshot[2]["content"].(string), `"ok":true`, `"ok":false`, 1),
	} {
		copySnapshot := append([]map[string]any(nil), snapshot...)
		copySnapshot[2] = map[string]any{"type": "tool", "tool_call_id": "read", "content": bad}
		got = reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, copySnapshot)
		if got[0].ObjectStatus != "" {
			t.Fatalf("unrelated or failed typed read supplied status: %+v", got)
		}
	}
	got = reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, []map[string]any{snapshot[0], snapshot[2]})
	if got[0].Status != "tool_error" || got[0].ObjectStatus != "" {
		t.Fatalf("typed GET substituted for unique natural-name resolution: %+v", got)
	}
}
