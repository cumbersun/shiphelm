package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"net/http/httptest"
	"testing"
)

func TestQueryRequirementMemberSchema(t *testing.T) {
	response := httptest.NewRecorder()
	GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity=requirement", nil))
	var schema querySchemaResponse
	if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
		t.Fatal(err)
	}
	found := map[string]int{}
	for _, group := range schema.FieldGroups {
		for _, field := range group.Fields {
			expected := map[string]string{"user": "参与人", "watcher": "关注人"}[field.Key]
			if expected == "" {
				continue
			}
			found[field.Key]++
			if field.Label != expected || field.DataType != fieldtype.FieldUser || !field.Capability.Filterable {
				t.Fatalf("invalid member field: %+v", field)
			}
			if field.Key == "watcher" && (!field.Capability.Columnable || field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != "$.watchers[*].id") {
				t.Fatalf("invalid watcher column: %+v", field)
			}
		}
	}
	if found["user"] != 1 || found["watcher"] != 1 {
		t.Fatalf("missing personnel fields: %v", found)
	}
}
