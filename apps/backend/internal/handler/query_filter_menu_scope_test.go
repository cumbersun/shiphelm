package handler

import (
	"encoding/json"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestQueryFilterMenusMatchUsefulInputCapabilities(t *testing.T) {
	for _, entity := range []string{"project", "requirement", "mission", "bug", "feedback"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}
		var schema querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		foundID := false
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Key == "id" {
					foundID = true
					if field.Capability.Filterable {
						t.Errorf("%s exposes internal UUID without a list input", entity)
					}
				}
				ops := []string{}
				for _, op := range field.Capability.Operators {
					ops = append(ops, string(op.Operator))
				}
				if entity == "project" && field.Key == "is_closed" && !reflect.DeepEqual(ops, []string{"equals", "not_equals"}) {
					t.Errorf("derived boolean has redundant choices: %v", ops)
				}
				if entity == "project" && field.Key == "requirement_count" && !reflect.DeepEqual(ops, []string{"equals", "not_equals", "gt", "gte", "lt", "lte", "between"}) {
					t.Errorf("non-null count has meaningless empty checks: %v", ops)
				}
				if entity == "feedback" && field.Key == "current_assignees" {
					for _, op := range ops {
						if op == "contains" || op == "not_contains" {
							t.Error("ID picker exposes legacy name substring matching")
						}
					}
				}
			}
		}
		if !foundID {
			t.Errorf("%s removed internal membership field instead of hiding its editor entry", entity)
		}
	}
}

func TestQueryFilterMenuProjectionPreservesRuntime(t *testing.T) {
	resource := queryproject.ProjectResource
	_ = buildQuerySchemaResponse(resource)
	for _, field := range resource.Fields {
		switch field.Key {
		case "id":
			if !field.Capability.Filterable {
				t.Fatal("fixed membership disabled at runtime")
			}
		case "requirement_count":
			if len(field.Capability.Operators) != 9 {
				t.Fatal("historical count predicate support removed")
			}
		case "is_closed":
			if len(field.Capability.Operators) != 6 {
				t.Fatal("historical boolean predicate support removed")
			}
		}
	}
}
