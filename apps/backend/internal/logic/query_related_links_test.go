package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestQueryRelatedLinksContract(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, target := range [][2]string{{"feedback", "linked_requirements"}, {"feedback", "linked_bugs"}, {"requirement", "related_requirements"}, {"project", "related_projects"}} {
		resource, _ := getQueryResource(target[0])
		name := "title"
		if target[0] == "project" {
			name = "name"
		}
		for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
			var value any = map[string]any{"field": name, "operator": "contains", "value": "目标"}
			if op == "is_empty" || op == "is_not_empty" {
				value = nil
			}
			if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: target[1], Operator: op, Value: value}, newQueryBuildState(resource)); err != nil {
				t.Errorf("%s/%s/%s: %v", target[0], target[1], op, err)
			}
		}
		for _, field := range []string{"relation_type", "related_requirements", "related_projects", "linked_bugs", "source", "parent_requirement_id"} {
			if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: target[1], Operator: "any", Value: map[string]any{"field": field, "operator": "equals", "value": "x"}}, newQueryBuildState(resource)); err == nil {
				t.Errorf("accepted %s/%s child %s", target[0], target[1], field)
			}
		}
	}
}
