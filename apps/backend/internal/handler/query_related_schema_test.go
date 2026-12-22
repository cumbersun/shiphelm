package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestQueryRelatedSchema(t *testing.T) {
	for _, entity := range []string{"requirement", "project", "bug", "mission", "feedback"} {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entity, nil))
		var schema querySchemaResponse
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, group := range schema.FieldGroups {
			for _, field := range group.Fields {
				if field.Related == nil {
					continue
				}
				count++
				wantColumn := entity == "requirement" && field.Key == "related_requirements"
				if !field.Capability.Filterable || field.Capability.Sortable || field.Capability.Groupable || field.Capability.Columnable != wantColumn {
					t.Fatalf("unexpected relationship capabilities for %s/%s", entity, field.Key)
				}
				got := []string{}
				for _, op := range field.Capability.Operators {
					got = append(got, string(op.Operator))
				}
				if len(got) != 5 || got[0] != "any" || got[1] != "none" || got[2] != "all" {
					t.Fatalf("operators %v", got)
				}
				if len(field.Related.Fields) < 4 {
					t.Fatal("missing child schema")
				}
				for _, child := range field.Related.Fields {
					if child.Related != nil || !child.Capability.Filterable {
						t.Fatal("nested or non-filterable child exposed")
					}
				}
			}
		}
		want := 0
		if entity == "requirement" {
			want = 4
		} else if entity == "project" || entity == "feedback" {
			want = 2
		} else if entity == "bug" {
			want = 1
		}
		if count != want {
			t.Fatalf("%s count %d want %d", entity, count, want)
		}
	}
}
