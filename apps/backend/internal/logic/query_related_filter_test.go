package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/svc"
	"reflect"
	"strings"
	"testing"
)

func TestQueryRelatedFilterContract(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, target := range [][2]string{{"requirement", "related_bugs"}, {"project", "related_requirements"}} {
		r, _ := getQueryResource(target[0])
		childField, childValue := "status", "open"
		if target[0] == "project" {
			childField, childValue = "priority", "P1"
		}
		for _, op := range []string{"any", "none", "all", "is_empty", "is_not_empty"} {
			t.Run(target[0]+"/"+op, func(t *testing.T) {
				var value any = map[string]any{"logic": "and", "children": []any{map[string]any{"field": childField, "operator": "equals", "value": childValue}}}
				if op == "is_empty" || op == "is_not_empty" {
					value = nil
				}
				if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: target[1], Operator: op, Value: value}, newQueryBuildState(r)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestQueryRelatedRejectsMalformed(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	r, _ := getQueryResource("requirement")
	for _, value := range []any{nil, map[string]any{}, map[string]any{"logic": "and", "children": []any{}}, map[string]any{"field": "title", "operator": "contains"}, map[string]any{"field": "project", "operator": "equals", "value": "id"}, map[string]any{"field": "related_bugs", "operator": "any", "value": map[string]any{}}, map[string]any{"field": "title", "operator": "contains", "value": "A", "table": "users"}} {
		if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "related_bugs", Operator: "any", Value: value}, newQueryBuildState(r)); err == nil {
			t.Fatalf("accepted %#v", value)
		}
	}
	if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "related_bugs", Operator: "every", Value: nil}, newQueryBuildState(r)); err == nil {
		t.Fatal("accepted unknown quantifier")
	}
	if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "related_bugs", Operator: "is_empty", Value: "old"}, newQueryBuildState(r)); err == nil {
		t.Fatal("accepted stale empty value")
	}
}

func TestQueryRelatedParentGroupsAndRoundTrip(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	r, _ := getQueryResource("requirement")
	for _, logic := range []string{"and", "or"} {
		node := QueryFilterNode{Logic: logic, Children: []QueryFilterNode{
			{Field: "priority", Operator: "equals", Value: "P1"},
			{Field: "related_bugs", Operator: "any", Value: map[string]any{"logic": "or", "children": []any{
				map[string]any{"field": "status", "operator": "equals", "value": "open"},
				map[string]any{"field": "severity", "operator": "equals", "value": "P0"},
			}}},
		}}
		state := newQueryBuildState(r)
		if err := l.validateRequestKeys(&QuerySearchRequest{Filter: node}, state); err != nil {
			t.Fatal(err)
		}
		sql, args, err := l.buildFilterSQL(&node, state)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sql, "EXISTS") || !strings.Contains(sql, " "+strings.ToUpper(logic)+" ") {
			t.Fatal(sql)
		}
		raw, err := json.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}
		var restored QueryFilterNode
		if err = json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		restoredSQL, restoredArgs, err := l.buildFilterSQL(&restored, newQueryBuildState(r))
		if err != nil || sql != restoredSQL || !reflect.DeepEqual(args, restoredArgs) {
			t.Fatalf("roundtrip %s: %s %v %v", raw, restoredSQL, restoredArgs, err)
		}
	}
}
