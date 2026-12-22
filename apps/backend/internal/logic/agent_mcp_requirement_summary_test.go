package logic

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestAgentRequirementSummaryPatchContract(t *testing.T) {
	for _, value := range []string{"日报进展摘要", ""} {
		raw, _ := json.Marshal(map[string]any{"summary": value})
		var patch types.AgentRequirementPatch
		if err := json.Unmarshal(raw, &patch); err != nil {
			t.Fatal(err)
		}
		if err := validateAgentRequirementPatch(patch); err != nil {
			t.Fatal(err)
		}
		mapped := agentPatchToLifecycle(patch)
		if mapped.Summary == nil || *mapped.Summary != value {
			t.Fatalf("summary lost: %+v", mapped)
		}
		store := iterationPatchRequirementStore()
		sc := &svc.ServiceContext{}
		sc.RequirementsModel = store
		l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
		out, err := l.PatchRequirement("req", mapped)
		if err != nil {
			t.Fatal(err)
		}
		if store.row.Summary.String != value || out.Summary != value {
			t.Fatalf("summary not persisted: %+v", out)
		}
		changes := buildAgentChangeRecords(patch, map[string]any{"summary": "old"}, map[string]any{"summary": value})
		if len(changes) != 1 || changes[0].Field != "summary" {
			t.Fatalf("missing audit: %+v", changes)
		}
	}
	var mixed types.AgentRequirementPatch
	_ = json.Unmarshal([]byte(`{"summary":"progress","status":"terminated"}`), &mixed)
	if validateAgentRequirementPatch(mixed) == nil {
		t.Fatal("status mixed with summary accepted")
	}
}

func TestAgentRequirementSummaryContextContract(t *testing.T) {
	input := &types.LifecycleRequirement{ID: "req", Summary: "日报进展"}
	raw, err := json.Marshal(mapAgentRequirementContext(input).Requirement)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	if got["summary"] != input.Summary {
		t.Fatalf("summary missing: %s", raw)
	}
}
