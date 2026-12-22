package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestQueryRichTextFilterContract(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, entity := range []string{"requirement", "bug"} {
		resource, err := getQueryResource(entity)
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"contains", "not_contains", "is_empty", "is_not_empty"} {
			var value any
			if op == "contains" || op == "not_contains" {
				value = "理财"
			}
			if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "description", Operator: op, Value: value}, newQueryBuildState(resource)); err != nil {
				t.Errorf("%s/%s: %v", entity, op, err)
			}
		}
		for _, bad := range []any{nil, "", " ", []any{"text"}, true, 42} {
			if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "description", Operator: "contains", Value: bad}, newQueryBuildState(resource)); err == nil {
				t.Errorf("%s accepted invalid rich text query %#v", entity, bad)
			}
		}
	}
}
