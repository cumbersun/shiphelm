package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

func TestQueryRelatedTasksContract(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, entity := range []string{"requirement", "bug"} {
		key := "workflow_tasks"
		if entity == "bug" {
			key = "repair_tasks"
		}
		resource, _ := getQueryResource(entity)
		for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
			var value any = map[string]any{"logic": "and", "children": []any{
				map[string]any{"field": "status", "operator": "equals", "value": "completed"},
				map[string]any{"field": "assignee_user", "operator": "equals", "value": "u1"},
				map[string]any{"field": "estimate_days", "operator": "between", "value": []any{1, 3}},
				map[string]any{"field": "planned_end_at", "operator": "gte", "value": "2026-10-23"},
			}}
			if strings.HasPrefix(op, "is_") {
				value = nil
			}
			sql, _, err := l.buildFilterSQL(&QueryFilterNode{Field: key, Operator: op, Value: value}, newQueryBuildState(resource))
			if err != nil {
				t.Errorf("%s/%s: %v", entity, op, err)
				continue
			}
			if !strings.Contains(sql, "work_items wi") || strings.Contains(sql, "missions") {
				t.Fatal(sql)
			}
			if value != nil && (!strings.Contains(sql, "wi.status") || !strings.Contains(sql, "wi.assignee_user_id")) {
				t.Fatal("task fields project from parent: " + sql)
			}
		}
		for _, field := range []string{"project", "related_bugs", "work_item_type", "extra", "requirement"} {
			if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: key, Operator: "any", Value: map[string]any{"field": field, "operator": "equals", "value": "x"}}, newQueryBuildState(resource)); err == nil {
				t.Fatalf("accepted child %s", field)
			}
		}
	}
}
