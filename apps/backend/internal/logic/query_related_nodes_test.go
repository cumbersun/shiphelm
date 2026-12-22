package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestQueryRelatedNodesContract(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	resource, _ := getQueryResource("requirement")
	for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
		var value any = map[string]any{"logic": "and", "children": []any{
			map[string]any{"field": "title", "operator": "contains", "value": "开发"},
			map[string]any{"field": "status", "operator": "equals", "value": "active"},
			map[string]any{"field": "schedule_users", "operator": "contains_all", "value": []any{"u1", "u2"}},
			map[string]any{"field": "schedule_end_at", "operator": "lte", "value": "2026-10-23"},
		}}
		if op == "is_empty" || op == "is_not_empty" {
			value = nil
		}
		if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "related_nodes", Operator: op, Value: value}, newQueryBuildState(resource)); err != nil {
			t.Errorf("%s: %v", op, err)
		}
	}
	for _, field := range []string{"related_nodes", "planned_start_at", "planned_end_at", "extra", "work_item_type"} {
		if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "related_nodes", Operator: "any", Value: map[string]any{"field": field, "operator": "equals", "value": "x"}}, newQueryBuildState(resource)); err == nil {
			t.Errorf("unexpected node field %s", field)
		}
	}
}
