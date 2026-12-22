/** @file query_view_grouping_schema_test.go @module query-views @description 视图关联 Schema 不改普通生产字段契约。 @owner hankin */
package handler

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQueryViewGroupingSchemaOptIn(t *testing.T) {
	handler := GetQuerySchemaHandler(nil)
	for _, enabled := range []bool{false, true} {
		url := "/api/query/schema?entity=requirement"
		if enabled {
			url += "&viewGrouping=true"
		}
		response := httptest.NewRecorder()
		handler(response, httptest.NewRequest("GET", url, nil))
		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}
		var result querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, group := range result.FieldGroups {
			for _, field := range group.Fields {
				if strings.HasPrefix(field.Key, "view_") {
					count++
					if !field.Capability.Groupable || field.Capability.Filterable || field.Capability.Columnable {
						t.Fatalf("related field widened non-group capabilities: %+v", field)
					}
				}
			}
		}
		if enabled && count == 0 || !enabled && count != 0 {
			t.Fatalf("opt-in=%v fields=%d", enabled, count)
		}
	}
}
