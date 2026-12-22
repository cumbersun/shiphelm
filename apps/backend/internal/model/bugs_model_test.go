package model

import (
	"strings"
	"testing"
)

func TestBugsKeywordFilterCastsUUIDBeforeFuzzyMatching(t *testing.T) {
	where, args, _ := (&customBugsModel{}).buildWhere(BugsFilter{Keyword: "BUG-2"})

	if !strings.Contains(where, "b.id::text ILIKE") || !strings.Contains(where, "b.title ILIKE") || !strings.Contains(where, "b.bug_no ILIKE") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 1 || args[0] != "%BUG-2%" {
		t.Fatalf("args=%v", args)
	}
}

func TestBugsResolveQueryUsesTheSameBoundedDatabaseFilter(t *testing.T) {
	where, args, _ := (&customBugsModel{}).buildWhere(BugsFilter{
		Keyword: "ignored", ResolveQuery: "BUG-101",
	})

	if !strings.Contains(where, "b.id::text ILIKE $1") || !strings.Contains(where, "b.title ILIKE $1") || !strings.Contains(where, "b.bug_no ILIKE $1") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 1 || args[0] != "%BUG-101%" {
		t.Fatalf("args=%v", args)
	}
}

func TestBugsResolveQueryTreatsWildcardsLiterally(t *testing.T) {
	where, args, _ := (&customBugsModel{}).buildWhere(BugsFilter{ResolveQuery: `50%_done`})

	if !strings.Contains(where, "ESCAPE '~'") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 1 || args[0] != `%50~%~_done%` {
		t.Fatalf("args=%v", args)
	}
}

func TestBugsPermissionScopeKeepsUserVisibilityWhenBusinessScopeIsEmpty(t *testing.T) {
	where, args, needBusinessJoin := (&customBugsModel{}).buildWhere(BugsFilter{
		BusinessIDs:       []string{},
		CurrentUserID:     "user-1",
		RequirementId:     "req-1",
		PrimaryBusinessId: "business-1",
	})

	if strings.Contains(where, "1 = 0") {
		t.Fatalf("where must keep user-based visibility fallback, got=%s", where)
	}
	for _, fragment := range []string{"b.assignee_user_id =", "bug_work_items bw JOIN work_items wi", "b.discoverer_id =", "b.created_by =", "b.watchers @> to_jsonb"} {
		if !strings.Contains(where, fragment) {
			t.Fatalf("where=%s missing %q", where, fragment)
		}
	}
	if needBusinessJoin {
		t.Fatalf("needBusinessJoin=%v, want false when only user fallback is active", needBusinessJoin)
	}
	if len(args) != 7 {
		t.Fatalf("args=%v", args)
	}
}

func TestBugsPermissionScopeReturnsEmptyWithoutBusinessOrUserFallback(t *testing.T) {
	where, _, _ := (&customBugsModel{}).buildWhere(BugsFilter{BusinessIDs: []string{}})

	if !strings.Contains(where, "1 = 0") {
		t.Fatalf("where=%s", where)
	}
}

// T94：CreatedById 是显式等值过滤（AND 语义），必须单独出现在 WHERE 里，
// 不能只依赖权限 OR 块里那个隐式的 b.created_by（那个只影响可见性，不是用户主动指定的过滤条件）。
func TestBugsCreatedByFilterAddsExplicitEqualityCondition(t *testing.T) {
	where, args, _ := (&customBugsModel{}).buildWhere(BugsFilter{CreatedById: "user-1"})

	if !strings.Contains(where, "b.created_by = $1") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 1 || args[0] != "user-1" {
		t.Fatalf("args=%v", args)
	}
}

func TestBugsCreatedAtRangeFiltersUseEpochBounds(t *testing.T) {
	where, args, _ := (&customBugsModel{}).buildWhere(BugsFilter{CreatedAtFrom: 100, CreatedAtTo: 200})

	if !strings.Contains(where, "extract(epoch from b.created_at) >= $1") ||
		!strings.Contains(where, "extract(epoch from b.created_at) <= $2") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 2 || args[0] != int64(100) || args[1] != int64(200) {
		t.Fatalf("args=%v", args)
	}
}

func TestBugsOrderByAllowsCreatedAtAscending(t *testing.T) {
	orderBy := (&customBugsModel{}).buildOrderBy(BugsFilter{SortBy: "created_at", SortOrder: "asc"})

	if orderBy != "order by b.created_at asc" {
		t.Fatalf("orderBy=%s", orderBy)
	}
}
