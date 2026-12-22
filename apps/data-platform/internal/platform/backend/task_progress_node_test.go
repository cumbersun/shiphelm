package backend_test

import (
	"context"
	"encoding/json"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Test raw wire JSON, including older Backend responses without the new field.
func TestTaskProgressNodeContextContract(t *testing.T) {
	for _, name := range []string{"需求测试", ""} {
		for _, scope := range []string{"WORK_ITEM", "REQUIREMENT"} {
			t.Run(scope+"/"+name, func(t *testing.T) {
				item := map[string]any{"workItemId": "work-1", "requirementNodeId": "node-1"}
				if name != "" {
					item["requirementNodeName"] = name
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var payload any = item
					if scope == "REQUIREMENT" {
						payload = map[string]any{"candidateWorkItems": []any{item}}
					}
					_ = json.NewEncoder(w).Encode(payload)
				}))
				defer server.Close()
				client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
				if err != nil {
					t.Fatal(err)
				}
				var id, got string
				if scope == "WORK_ITEM" {
					value, err := client.GetWorkItemContext(context.Background(), "work-1", "", nil)
					if err != nil {
						t.Fatal(err)
					}
					id, got = value.RequirementNodeID, value.RequirementNodeName
				} else {
					value, err := client.GetRequirementContext(context.Background(), "req-1", nil)
					if err != nil {
						t.Fatal(err)
					}
					if len(value.CandidateWorkItems) != 1 {
						t.Fatal("candidate lost")
					}
					id, got = value.CandidateWorkItems[0].RequirementNodeID, value.CandidateWorkItems[0].RequirementNodeName
				}
				if id != "node-1" || got != name {
					t.Fatalf("node=(%q,%q), want=(node-1,%q)", id, got, name)
				}
			})
		}
	}
}
