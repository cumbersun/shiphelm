package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestQueryRelatedLinksSchema(t *testing.T) {
	for _, target := range [][3]string{{"feedback", "linked_requirements", "requirement"}, {"feedback", "linked_bugs", "bug"}, {"requirement", "related_requirements", "requirement"}, {"project", "related_projects", "project"}} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+target[0], nil))
		if response.Code != 200 {
			t.Fatalf("schema %s", response.Body)
		}
		var schema querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Key != target[1] {
					continue
				}
				found = true
				if field.Related == nil || field.Related.Entity != target[2] || len(field.Related.Fields) < 5 {
					t.Fatalf("missing child schema %s", target[1])
				}
				wantColumn := target[0] == "requirement"
				if field.Capability.Columnable != wantColumn || field.Capability.Sortable || field.Capability.Groupable || !field.Capability.Filterable {
					t.Fatalf("unexpected capabilities for %s/%s: %+v", target[0], target[1], field.Capability)
				}
				if wantColumn && (field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != "$.relatedRequirementIds" || field.ColumnDisplay.DictKey != "related_requirements") {
					t.Fatalf("missing related requirement column display: %+v", field.ColumnDisplay)
				}
				for _, child := range field.Related.Fields {
					if child.Related != nil || child.Key == "relation_type" {
						t.Fatal("recursive/undefined link metadata exposed")
					}
				}
			}
		}
		if !found {
			t.Errorf("missing %s/%s", target[0], target[1])
		}
	}
}
