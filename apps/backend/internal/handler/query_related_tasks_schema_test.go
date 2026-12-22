package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestQueryRelatedTasksSchema(t *testing.T) {
	for _, entity := range []string{"requirement", "bug"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		var schema querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		key := "workflow_tasks"
		if entity == "bug" {
			key = "repair_tasks"
		}
		found := false
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Key != key {
					continue
				}
				found = true
				if field.Related == nil || field.Related.Entity != "workflow_task" || len(field.Related.Fields) < 10 {
					t.Fatalf("missing task schema: %#v", field)
				}
				if !field.Capability.Filterable || field.Capability.Sortable || field.Capability.Columnable || field.Capability.Groupable {
					t.Fatal("task capability widened")
				}
			}
		}
		if !found {
			t.Errorf("missing %s", key)
		}
	}
	response := httptest.NewRecorder()
	GetQueryOptionsHandler(nil)(response, httptest.NewRequest("GET", "/api/query/options?entity=workflow_task&fieldKey=status", nil))
	if response.Code != 200 {
		t.Fatalf("task options: %d %s", response.Code, response.Body.String())
	}
	var options queryOptionsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, option := range options.Items {
		got[option.Value] = true
	}
	for _, status := range []string{"pending", "in_progress", "completed", "skipped"} {
		if !got[status] {
			t.Errorf("missing %s", status)
		}
	}
}
