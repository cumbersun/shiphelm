package handler

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestQueryRichTextSchema(t *testing.T) {
	for _, entity := range []string{"requirement", "bug"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		var schema querySchemaResponse
		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Key != "description" {
					continue
				}
				found = true
				var ops []string
				for _, op := range field.Capability.Operators {
					ops = append(ops, string(op.Operator))
				}
				if !reflect.DeepEqual(ops, []string{"contains", "not_contains", "is_empty", "is_not_empty"}) {
					t.Errorf("%s rich text operations: %v", entity, ops)
				}
			}
		}
		if !found {
			t.Fatal("missing description")
		}
	}
}
