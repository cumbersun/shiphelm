package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestQuerySelectionSchema(t *testing.T) {
	count := 0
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
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Related != nil || !field.Capability.Filterable || (field.DataType != fieldtype.FieldEnum && field.DataType != fieldtype.FieldUser && field.DataType != fieldtype.FieldRelation) || field.Key == "involved_roles" || (entity == "project" && field.Key == "is_closed") {
					continue
				}
				count++
				ops := map[operator.OperatorType]bool{}
				for _, op := range field.Capability.Operators {
					ops[op.Operator] = true
				}
				for _, key := range []operator.OperatorType{operator.OpEquals, operator.OpNotEquals, operator.OpIn, operator.OpAllNotIn, operator.OpIsEmpty, operator.OpIsNotEmpty} {
					if !ops[key] {
						t.Errorf("%s/%s missing %s", entity, field.Key, key)
					}
				}

			}
		}
	}
	if count < 40 {
		t.Fatalf("unexpected selection coverage %d", count)
	}
	for _, entity := range []string{"project", "requirement", "bug", "feedback"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		var schema querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				multi := field.Key == "tags" || field.Key == "involved_roles" || (entity == "bug" && (field.Key == "client_type" || field.Key == "assignee_user")) || (entity == "feedback" && field.Key == "current_assignees") || (entity == "requirement" && (field.Key == "user" || field.Key == "pd" || field.Key == "pmo" || field.Key == "qc" || field.Key == "ui" || field.Key == "dev"))
				count := 0
				for _, op := range field.Capability.Operators {
					if operator.IsCollectionOperator(op.Operator) {
						count++
					}
				}
				if (multi && count != 3) || (!multi && count != 0) {
					t.Errorf("%s/%s collection operators %d", entity, field.Key, count)
				}
			}
		}
	}

}
