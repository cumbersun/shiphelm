package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestRequirementStatisticsRejectInvalidContracts(t *testing.T) {
	for _, raw := range []string{
		`{"summary_only":true,"all_visible_spaces":true,"space_id":"space-a"}`,
		`{"summary_only":true,"complexities":["P2"]}`,
		`{"summary_only":true,"group_by":["description"]}`,
		`{"summary_only":false,"group_by":["lead_business"]}`,
		`{"summary_only":true,"group_by":[]}`,
		`{"summary_only":true,"workflow_statuses":[]}`,
		`{"summary_only":true,"group_by":["entered_workflow_status"]}`,
		`{"summary_only":true,"group_by":["r.id; DROP TABLE requirements"]}`,
		`{"summary_only":true,"space_ids":[],"all_visible_spaces":true}`,
		`{"summary_only":true,"filter":{"field":"priority"}}`,
		`{"summary_only":true,"filter":{"logic":"OR","children":[]}}`,
		`{"summary_only":true,"entered_stages":{"from":"2026-11-05","to":"2026-10-23","statuses":["发布中"]}}`,
		`{"summary_only":true,"entered_stages":{"from":"2026-11-05","to":"2026-11-05","statuses":[]}}`,
	} {
		t.Run(raw, func(t *testing.T) {
			var req types.AgentRequirementListRequest
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				t.Fatal(err)
			}
			if _, err := normalizeAgentRequirementListRequest(&req); err == nil {
				t.Fatal("invalid statistics request was silently accepted")
			}
		})
	}
}

func TestRequirementStatisticsSchemaIsCapabilityOnly(t *testing.T) {
	fields := agentRequirementStatisticsFields()
	seen := map[string]types.AgentStatisticsField{}
	for _, field := range fields {
		seen[field.Key] = field
	}
	for _, key := range []string{"created_at", "updated_at", "completed_at", "released_date", "info_review_complexity", "current_visible_node"} {
		if !seen[key].Filterable {
			t.Fatalf("missing filter %s", key)
		}
	}
	for _, key := range []string{"lead_business", "initiator_business", "priority", "info_review_complexity", "workflow_status", "entered_workflow_status"} {
		if !seen[key].Groupable {
			t.Fatalf("missing group %s", key)
		}
	}
	raw, _ := json.Marshal(fields)
	if strings.Contains(string(raw), "SELECT ") {
		t.Fatal("SQL expression exposed")
	}
}
