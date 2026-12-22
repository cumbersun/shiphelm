package handler

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestQueryRelatedNodesSchema(t *testing.T) {
	response := httptest.NewRecorder()
	GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity=requirement", nil))
	var schema querySchemaResponse
	if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, group := range schema.FieldGroups {
		for _, field := range group.Fields {
			if field.Key == "node_schedules" && field.Capability.Filterable {
				t.Fatal("display field changed")
			}
			if field.Key != "related_nodes" {
				continue
			}
			found = true
			if field.Related == nil || field.Related.Entity != "requirement_node" {
				t.Fatal("missing node scope")
			}
			keys := []string{}
			for _, child := range field.Related.Fields {
				keys = append(keys, child.Key)
				if child.Related != nil || !child.Capability.Filterable {
					t.Fatal("invalid child")
				}
			}
			if !reflect.DeepEqual(keys, []string{"title", "node_code", "status", "assignee_user", "schedule_users", "schedule_start_at", "schedule_end_at"}) {
				t.Fatalf("keys %v", keys)
			}
		}
	}
	if !found {
		t.Fatal("missing related_nodes")
	}
	response = httptest.NewRecorder()
	GetQueryOptionsHandler(nil)(response, httptest.NewRequest("GET", "/api/query/options?entity=requirement_node&fieldKey=status", nil))
	if response.Code != 200 {
		t.Fatalf("node options: %s", response.Body)
	}
	var options queryOptionsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, option := range options.Items {
		got = append(got, option.Value)
	}
	if !reflect.DeepEqual(got, []string{"pending", "active", "done", "skipped", "terminated"}) {
		t.Fatalf("node statuses %v", got)
	}
}
