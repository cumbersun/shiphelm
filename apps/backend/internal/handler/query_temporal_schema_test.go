package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestQueryTemporalSchema(t *testing.T) {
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
				if !field.Capability.Filterable || (field.DataType != fieldtype.FieldDate && field.DataType != fieldtype.FieldTimestamptz) {
					continue
				}
				count++
				expectedOrder := []operator.OperatorType{operator.OpEquals, operator.OpNotEquals, operator.OpGt, operator.OpGte, operator.OpLt, operator.OpLte, operator.OpIsEmpty, operator.OpIsNotEmpty, operator.OpBetween}
				if len(field.Capability.Operators) != len(expectedOrder) {
					t.Fatalf("%s/%s expected nine temporal operators", entity, field.Key)
				}
				for index, op := range field.Capability.Operators {
					if op.Operator != expectedOrder[index] {
						t.Errorf("%s/%s operator %d: %s", entity, field.Key, index, op.Operator)
					}
				}
				labels := map[operator.OperatorType]string{}
				for _, op := range field.Capability.Operators {
					labels[op.Operator] = op.DisplayName
				}
				for key, label := range map[operator.OperatorType]string{operator.OpEquals: "等于", operator.OpNotEquals: "不等于", operator.OpGt: "大于", operator.OpGte: "大于等于", operator.OpLt: "小于", operator.OpLte: "小于等于", operator.OpBetween: "在区间", operator.OpIsEmpty: "为空", operator.OpIsNotEmpty: "不为空"} {
					if labels[key] != label {
						t.Errorf("%s/%s %s: %s", entity, field.Key, key, labels[key])
					}
				}
			}
		}
	}
	if count < 20 {
		t.Fatalf("unexpected temporal coverage %d", count)
	}
}
