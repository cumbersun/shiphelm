package logic

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestQueryAllPersonnelCurrentUser(t *testing.T) {
	count := 0
	for _, actor := range []string{"actor-a", "actor-b"} {
		l := NewSearchQueryLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, actor), &svc.ServiceContext{})
		for _, entity := range []string{"requirement", "project", "mission", "bug", "feedback"} {
			resource, _ := getQueryResource(entity)
			for _, field := range resource.Fields {
				if field.DataType != fieldtype.FieldUser || !field.Capability.Filterable {
					continue
				}
				for _, op := range field.Capability.Operators {
					key := string(op.Operator)
					if key == "contains" || key == "not_contains" || strings.HasPrefix(key, "is_") {
						continue
					}
					var value any = "$current_user"
					if key != "equals" && key != "not_equals" {
						value = []any{"$current_user", "fixed-user"}
					}
					_, args, err := l.buildFilterSQL(&QueryFilterNode{Field: field.Key, Operator: key, Value: value}, newQueryBuildState(resource))
					if err != nil {
						t.Fatalf("%s/%s/%s: %v", entity, field.Key, key, err)
					}
					found := false
					for _, arg := range args {
						if arg == actor {
							found = true
						}
						if arg == "$current_user" {
							t.Fatal("unresolved dynamic identity")
						}
					}
					if !found {
						t.Fatalf("%s/%s/%s missing actor in %v", entity, field.Key, key, args)
					}
					count++
				}
			}
		}
	}
	if count < 100 {
		t.Fatalf("unexpected coverage %d", count)
	}
}

func TestQueryRelatedPersonnelCurrentUser(t *testing.T) {
	for _, actor := range []string{"actor-a", "actor-b"} {
		l := NewSearchQueryLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, actor), &svc.ServiceContext{})
		for _, tc := range []struct{ entity, related, field, op string }{{"requirement", "related_requirements", "pd", "equals"}, {"requirement", "workflow_tasks", "assignee_user", "in"}, {"bug", "repair_tasks", "assignee_user", "equals"}, {"requirement", "related_nodes", "schedule_users", "contains_all"}, {"project", "related_projects", "pmo", "equals"}} {
			resource, _ := getQueryResource(tc.entity)
			var value any = "$current_user"
			if tc.op != "equals" {
				value = []any{"$current_user", "fixed-user"}
			}
			node := QueryFilterNode{Field: tc.related, Operator: "any", Value: map[string]any{"field": tc.field, "operator": tc.op, "value": value}}
			_, args, err := l.buildFilterSQL(&node, newQueryBuildState(resource))
			if err != nil {
				t.Fatal(tc, err)
			}
			found := false
			for _, arg := range args {
				if arg == actor {
					found = true
				}
				if arg == "$current_user" {
					t.Fatal("unresolved related identity")
				}
			}
			if !found {
				t.Fatalf("%v missing %s in %v", tc, actor, args)
			}
		}
	}
}

func TestQueryCreatorCurrentUser(t *testing.T) {
	for _, actor := range []string{"actor-a", "actor-b"} {
		l := NewSearchQueryLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, actor), &svc.ServiceContext{})
		for _, tc := range []struct{ entity, field string }{{"requirement", "requirement_creator"}, {"project", "created_by"}, {"mission", "created_by"}, {"bug", "created_by"}, {"feedback", "created_by"}} {
			resource, _ := getQueryResource(tc.entity)
			for _, op := range []string{"equals", "not_equals", "in", "all_not_in"} {
				var value any = "$current_user"
				expected := []any{actor}
				if op == "in" || op == "all_not_in" {
					value = []any{"$current_user", "fixed-user", "$current_user"}
					expected = []any{actor, "fixed-user"}
				}
				_, args, err := l.buildFilterSQL(&QueryFilterNode{Field: tc.field, Operator: op, Value: value}, newQueryBuildState(resource))
				if err != nil || !reflect.DeepEqual(args, expected) {
					t.Errorf("%s/%s got %v %v want %v", tc.entity, op, args, err, expected)
				}
			}
		}
	}
}

func TestQueryCurrentUserRequiresIdentity(t *testing.T) {
	resource, _ := getQueryResource("bug")
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	if _, _, err := l.buildFilterSQL(&QueryFilterNode{Field: "created_by", Operator: "equals", Value: "$current_user"}, newQueryBuildState(resource)); err == nil {
		t.Fatal("dynamic user must not silently become empty without authentication")
	}
}

func TestQueryLegacyMineCreated(t *testing.T) {
	l := NewSearchQueryLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "actor"), &svc.ServiceContext{})
	for _, entity := range []string{"requirement", "project", "mission", "bug"} {
		resource, _ := getQueryResource(entity)
		_, args, err := l.buildFilterSQL(&QueryFilterNode{Field: "mine_created", Operator: "equals", Value: true}, newQueryBuildState(resource))
		if err != nil || !reflect.DeepEqual(args, []any{"actor"}) {
			t.Fatalf("legacy %s %v %v", entity, args, err)
		}
	}
}
