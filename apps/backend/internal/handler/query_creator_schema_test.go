package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"net/http/httptest"
	"testing"
)

func TestQueryCreatorSchema(t *testing.T) {
	for _, entity := range []string{"requirement", "project", "mission", "bug", "feedback"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		var schema querySchemaResponse
		if response.Code != 200 {
			t.Fatal(response.Code)
		}
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		key := "created_by"
		if entity == "requirement" {
			key = "requirement_creator"
		}
		found := false
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Key == key {
					found = true
					if field.Label != "创建人" || field.DataType != fieldtype.FieldUser || !field.Capability.Filterable {
						t.Fatalf("%s invalid creator schema: %+v", entity, field)
					}
				}
			}
		}
		if !found {
			t.Fatal(entity + " missing creator")
		}
	}
}
