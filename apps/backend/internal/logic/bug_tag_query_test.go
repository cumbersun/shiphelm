package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

func TestBugTagsFilterUsesExists(t *testing.T) {
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	resource, err := getQueryResource("bug")
	if err != nil {
		t.Fatal(err)
	}
	state := newQueryBuildState(resource)

	inSQL, args, err := l.buildFilterSQL(&QueryFilterNode{
		Field:    "tags",
		Operator: "in",
		Value:    []any{"tag-1", "tag-2"},
	}, state)
	if err != nil {
		t.Fatalf("in: %v", err)
	}
	if !strings.Contains(inSQL, "EXISTS (") || !strings.Contains(inSQL, "t_f.id IN") {
		t.Fatalf("in sql=%s", inSQL)
	}
	if !strings.Contains(inSQL, "bug_tags") || !strings.Contains(inSQL, "b.id") {
		t.Fatalf("expected bug binding sql=%s", inSQL)
	}
	if len(args) != 2 {
		t.Fatalf("args=%v", args)
	}
	if len(state.joinList()) != 0 {
		t.Fatalf("filter must not inject joins: %+v", state.joinList())
	}

	notIn, _, err := l.buildFilterSQL(&QueryFilterNode{
		Field:    "tags",
		Operator: "all_not_in",
		Value:    []any{"tag-1"},
	}, state)
	if err != nil {
		t.Fatalf("all_not_in: %v", err)
	}
	if !strings.Contains(notIn, "NOT EXISTS") {
		t.Fatalf("all_not_in sql=%s", notIn)
	}

	emptySQL, emptyArgs, err := l.buildFilterSQL(&QueryFilterNode{
		Field:    "tags",
		Operator: "is_empty",
	}, state)
	if err != nil {
		t.Fatalf("is_empty: %v", err)
	}
	if len(emptyArgs) != 0 || !strings.Contains(emptySQL, "NOT EXISTS") {
		t.Fatalf("is_empty sql=%s args=%v", emptySQL, emptyArgs)
	}
}
