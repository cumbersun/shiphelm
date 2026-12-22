package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestQueryNumericSchema(t *testing.T) {
	for _, entity := range []string{"project", "mission"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}
		var schema querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				switch field.Key {
				case "requirement_count", "project_cycle_days", "estimate_days":
					count++
					var operators []operator.OperatorType
					for _, item := range field.Capability.Operators {
						operators = append(operators, item.Operator)
					}
					expected := []operator.OperatorType{operator.OpEquals, operator.OpNotEquals, operator.OpGt, operator.OpGte, operator.OpLt, operator.OpLte, operator.OpBetween, operator.OpIsEmpty, operator.OpIsNotEmpty}
					if field.Key == "requirement_count" {
						expected = expected[:7]
					}
					if !reflect.DeepEqual(operators, expected) {
						t.Fatalf("%s: operators %v", field.Key, operators)
					}
					if !field.Capability.Filterable {
						t.Fatalf("%s is not filterable", field.Key)
					}
					if field.Key == "estimate_days" && string(field.DataType) != "number" || field.Key != "estimate_days" && string(field.DataType) != "other" {
						t.Fatalf("changed numeric type %s", field.Key)
					}
				case "id":
					if len(field.Capability.Operators) != 1 || field.Capability.Operators[0].Operator != operator.OpIn {
						t.Fatal("UUID membership changed")
					}
				}
			}
		}
		expectedCount := 1
		if entity == "project" {
			expectedCount = 2
		}
		if count != expectedCount {
			t.Fatalf("numeric fields %d", count)
		}
	}
}
