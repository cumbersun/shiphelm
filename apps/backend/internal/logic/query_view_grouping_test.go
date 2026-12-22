package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestViewGroupingRequirementStatusLabels(t *testing.T) {
	resource, _ := getQueryResource("requirement")
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	_, dicts, err := l.finishViewGroups(resource, []string{"current_visible_node"}, []QueryGroupNode{
		{Key: "current_visible_node", Value: []string{"completed"}, Count: 1},
		{Key: "current_visible_node", Value: []string{"terminated"}, Count: 1},
	})
	if err != nil || dicts["current_visible_node"]["completed"] != "已完成" || dicts["current_visible_node"]["terminated"] != "已终止" {
		t.Fatalf("status labels: %v %v", dicts, err)
	}
}

func TestViewGroupingThreeLevels(t *testing.T) {
	got := buildGroupsTree([]string{"status", "priority", "owner"}, []map[string]interface{}{
		{"status": "open", "priority": "P0", "owner": "a", "__qe_count": int64(2)},
		{"status": "open", "priority": "P0", "owner": "b", "__qe_count": int64(1)},
	})
	if len(got) != 1 || got[0].Count != 3 || len(got[0].Children[0].Children) != 2 {
		t.Fatalf("three-level rollup lost leaves: %+v", got)
	}
}

func TestViewGroupingCombinationSQLAndLeaf(t *testing.T) {
	resource, err := getQueryResource("requirement")
	if err != nil {
		t.Fatal(err)
	}
	l := NewSearchQueryLogic(context.Background(), nil)
	req := &QuerySearchRequest{Entity: "requirement"}
	expr, args, err := l.viewGroupExpression(req, resource, "tags")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"jsonb_agg", "DISTINCT", "requirement_tags", "deleted_at", "r.id"} {
		if !strings.Contains(expr, part) {
			t.Fatalf("missing %s in %s", part, expr)
		}
	}
	if len(args) != 0 {
		t.Fatal(args)
	}
	sql, _, err := l.viewGroupPathSQL(req, resource, []QueryGroupPath{{Key: "tags", Value: []any{"a", "b"}}})
	if err != nil || !strings.Contains(sql, "::jsonb") {
		t.Fatalf("exact combination predicate: %s %v", sql, err)
	}
}

func TestViewGroupingKeepsNestedAliases(t *testing.T) {
	resource, _ := getQueryResource("mission")
	logic := NewSearchQueryLogic(context.Background(), nil)
	expr, _, err := logic.viewGroupExpression(&QuerySearchRequest{Entity: "mission"}, resource, "assignee_user")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(expr, "mm.user_id") || strings.Contains(expr, "mvg_owner") {
		t.Fatal(expr)
	}
}

func TestViewGroupingCombinationKeysAreUnambiguous(t *testing.T) {
	if groupValueMapKey([]string{"a b", "c"}) == groupValueMapKey([]string{"a", "b c"}) {
		t.Fatal("different value sets collide")
	}
	if normalizeGroupValue(`["plain text"]`) != `["plain text"]` {
		t.Fatal("legacy text groups must stay scalar")
	}
}

func TestViewGroupingRelatedBugsReuseReadScope(t *testing.T) {
	resource, _ := getQueryResource("requirement")
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"authorized_business_ids": []string{}})
	logic := NewSearchQueryLogic(ctx, nil)
	expression, _, err := logic.viewGroupExpression(&QuerySearchRequest{Entity: "requirement"}, resource, "view_bug__status")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"b.requirement_id", "b.deleted_at IS NULL", "1 = 0"} {
		if !strings.Contains(expression, part) {
			t.Fatalf("missing child read boundary %s: %s", part, expression)
		}
	}
}

func TestViewGroupingIterationLabelsIncludeDateRange(t *testing.T) {
	db, mock := newGormMock(t)
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery(`FROM "iterations"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "year", "name", "start_date", "end_date"}).
			AddRow("it-1", 2026, "Week41", time.Date(2026, 3, 30, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC)))

	resource, _ := getQueryResource("requirement")
	l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	_, dicts, err := l.finishViewGroups(resource, []string{"iteration"}, []QueryGroupNode{
		{Key: "iteration", Value: []string{"it-1"}, Count: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := dicts["iteration"]["it-1"]; got != "2026Week41（3.30～4.3）" {
		t.Fatalf("iteration group label = %q", got)
	}
}
