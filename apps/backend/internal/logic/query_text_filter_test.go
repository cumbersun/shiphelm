/* @file internal/logic/query_text_filter_test.go @module query-views @description 名称筛选能力到 SQL 构建的集成契约。 @owner hankin */
package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"reflect"
	"strings"
	"testing"
)

func TestQueryTextTitleFiltersUseNameForExactAndEmpty(t *testing.T) {
	for _, entity := range []string{"requirement", "mission"} {
		t.Run(entity, func(t *testing.T) {
			resource, e := getQueryResource(entity)
			if e != nil {
				t.Fatal(e)
			}
			l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
			checks := []struct {
				op    string
				value any
				sql   string
				args  []any
			}{
				{"equals", "理财", "(" + resource.Alias + ".title = ? OR COALESCE(" + resource.Alias + ".title || ' ' || " + resource.Alias + "." + map[string]string{"requirement": "requirement_no", "mission": "mission_no"}[entity] + ", " + resource.Alias + ".title) = ?)", []any{"理财", "理财"}},
				{"not_equals", "理财", "(" + resource.Alias + ".title <> ? AND COALESCE(" + resource.Alias + ".title || ' ' || " + resource.Alias + "." + map[string]string{"requirement": "requirement_no", "mission": "mission_no"}[entity] + ", " + resource.Alias + ".title) <> ?)", []any{"理财", "理财"}},
				{"is_empty", nil, "(" + resource.Alias + ".title IS NULL OR " + resource.Alias + ".title = '')", nil},
				{"is_not_empty", nil, "(" + resource.Alias + ".title IS NOT NULL AND " + resource.Alias + ".title <> '')", nil},
			}
			for _, c := range checks {
				got, args, e := l.buildFilterSQL(&QueryFilterNode{Field: "title", Operator: c.op, Value: c.value}, newQueryBuildState(resource))
				if e != nil {
					t.Fatal(e)
				}
				if got != c.sql || !reflect.DeepEqual(args, c.args) {
					t.Fatalf("%s: %s %v", c.op, got, args)
				}
			}
			for _, op := range []string{"contains", "not_contains"} {
				got, args, e := l.buildFilterSQL(&QueryFilterNode{Field: "title", Operator: op, Value: "REQ-3"}, newQueryBuildState(resource))
				if e != nil {
					t.Fatal(e)
				}
				if !strings.Contains(got, "COALESCE(") || len(args) != 1 || args[0] != "%REQ-3%" {
					t.Fatalf("lost number search: %s %v", got, args)
				}
			}
			if _, _, e = l.buildFilterSQL(&QueryFilterNode{Field: "title", Operator: "in", Value: []string{"x"}}, newQueryBuildState(resource)); e == nil {
				t.Fatal("undeclared operator accepted")
			}
		})
	}
}
