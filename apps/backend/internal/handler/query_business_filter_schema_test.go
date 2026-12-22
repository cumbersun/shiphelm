package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryengine"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestQueryBusinessFilterSchemaOffersSixOperators(t *testing.T) {
	expected := []string{"in", "all_not_in", "equals", "not_equals", "is_empty", "is_not_empty"}
	for _, entity := range []string{"project", "requirement", "mission", "bug"} {
		for i := 0; i < 2; i++ { // Schema projection must not mutate the shared runtime capability.
			response := httptest.NewRecorder()
			GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
			if response.Code != 200 {
				t.Fatal(response.Body.String())
			}
			var schema querySchemaResponse
			if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, group := range schema.FieldGroups {
				for _, field := range group.Fields {
					if field.Key != "collaborator_business" && field.Key != "lead_business" && field.Key != "primary_business" && field.Key != "initiator_business" {
						continue
					}
					found = true
					actual := []string{}
					for _, op := range field.Capability.Operators {
						actual = append(actual, string(op.Operator))
					}
					if !reflect.DeepEqual(actual, expected) {
						t.Fatalf("%s business operators: %v", entity, actual)
					}
				}
			}
			if !found {
				t.Fatalf("%s missing business field", entity)
			}
		}
	}
	for _, resource := range []queryengine.Resource{queryproject.ProjectResource, queryrequirement.RequirementResource} {
		for _, field := range resource.Fields {
			if field.Key != "collaborator_business" {
				continue
			}
			legacy := 0
			for _, op := range field.Capability.Operators {
				if string(op.Operator) == "contains_all" || string(op.Operator) == "not_contains_all" || string(op.Operator) == "set_equals" {
					legacy++
				}
			}
			if legacy != 3 {
				t.Fatalf("%s lost legacy query support after schema projection", resource.Entity)
			}
		}
	}

}
