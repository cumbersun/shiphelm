package model

import (
	"strings"
	"testing"
	"time"
)

func TestWorkItemsPlannedEndAndIncompleteFilters(t *testing.T) {
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	to := time.Date(2026, 7, 16, 23, 59, 59, 0, time.FixedZone("UTC+8", 8*60*60))
	where, args := (&customWorkItemsModel{}).buildWhere(WorkItemsFilter{
		RequirementID:  "req-1",
		PlannedEndFrom: &from,
		PlannedEndTo:   &to,
		IncompleteOnly: true,
	})

	for _, clause := range []string{
		"wi.requirement_id = $1",
		"wi.planned_end_at >= $2",
		"wi.planned_end_at <= $3",
		"wi.status not in ('completed', 'skipped')",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("where=%s missing %q", where, clause)
		}
	}
	if len(args) != 3 || args[0] != "req-1" || args[1] != from.UTC() || args[2] != to.UTC() {
		t.Fatalf("args=%v", args)
	}
}

func TestWorkItemsBatchAndResolveFilters(t *testing.T) {
	where, args := (&customWorkItemsModel{}).buildWhere(WorkItemsFilter{
		RequirementIDs: []string{"req-1", "req-2"},
		ResolveQuery:   "Build",
	})

	for _, clause := range []string{
		"wi.requirement_id = ANY($1)",
		"wi.id::text ILIKE $2",
		"wi.title ILIKE $2",
		"wi.status ILIKE $2",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("where=%s missing %q", where, clause)
		}
	}
	if len(args) != 2 {
		t.Fatalf("args=%v", args)
	}
	requirementIDs, ok := args[0].([]string)
	if !ok || len(requirementIDs) != 2 || requirementIDs[0] != "req-1" || requirementIDs[1] != "req-2" || args[1] != "%Build%" {
		t.Fatalf("args=%v", args)
	}
}

func TestWorkItemsExcludeTypeFilter(t *testing.T) {
	where, args := (&customWorkItemsModel{}).buildWhere(WorkItemsFilter{
		RequirementNodeID:   "node-1",
		ExcludeWorkItemType: "review",
		Status:              "in_progress",
	})
	for _, clause := range []string{
		"wi.requirement_node_id = $1",
		"wi.work_item_type <> $2",
		"wi.status = $3",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("where=%s missing %q", where, clause)
		}
	}
	if len(args) != 3 || args[0] != "node-1" || args[1] != "review" || args[2] != "in_progress" {
		t.Fatalf("args=%v", args)
	}
}

func TestWorkItemsOrderBySupportsAgentSearchFields(t *testing.T) {
	model := &customWorkItemsModel{}
	if got := model.buildOrderBy(WorkItemsFilter{SortBy: "priority", SortOrder: "asc", AgentPrioritySort: true}); got != "order by coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority) asc, wi.id asc" {
		t.Fatalf("priority order=%q", got)
	}
	if got := model.buildOrderBy(WorkItemsFilter{SortBy: "priority", SortOrder: "asc"}); got != "order by r.priority asc, wi.id asc" {
		t.Fatalf("canonical priority order=%q", got)
	}
	if got := model.buildOrderBy(WorkItemsFilter{SortBy: "planned_end_at", SortOrder: "desc"}); got != "order by wi.planned_end_at desc nulls last, wi.id desc" {
		t.Fatalf("planned end order=%q", got)
	}
}

func TestWorkItemsAgentSearchFiltersUseWorkItemFields(t *testing.T) {
	where, args := (&customWorkItemsModel{}).buildWhere(WorkItemsFilter{
		AgentPriority: "P1",
		AgentKeyword:  "release note",
	})
	for _, clause := range []string{
		"coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority) = $1",
		"wi.title ILIKE $2",
		"coalesce(nullif(wi.description, ''), wi.extra::jsonb #>> '{agent_fields,description}', '') ILIKE $2",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("where=%s missing %q", where, clause)
		}
	}
	if len(args) != 2 || args[0] != "P1" || args[1] != "%release note%" {
		t.Fatalf("args=%v", args)
	}
}

func TestWorkItemsResolveQueryTreatsWildcardsLiterally(t *testing.T) {
	where, args := (&customWorkItemsModel{}).buildWhere(WorkItemsFilter{ResolveQuery: `50%_done`})

	if !strings.Contains(where, "ESCAPE '~'") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 1 || args[0] != `%50~%~_done%` {
		t.Fatalf("args=%v", args)
	}
}

// TestWorkItemsResolveQueryMatchesWorkItemNo 钉死 ResolveQuery 的 SQL 形状。
//
// 为什么非要断言 SQL 本身（宪法：改 SQL 必须有断言 SQL 形状的测试）：
// 这条 WHERE 是 entity.resolve 认 WI- 编号的**预筛闸门**。
// Go 侧的 agentWorkItemMatchTier 判得再准，行没被这条 WHERE 捞回来就什么都没有，
// 而现象是 not_found——和"根本没实现"一模一样，纯函数单测全绿也照样发生。
func TestWorkItemsResolveQueryMatchesWorkItemNo(t *testing.T) {
	where, args := (&customWorkItemsModel{}).buildWhere(WorkItemsFilter{
		ResolveQuery: "WI-38838",
	})
	for _, clause := range []string{
		"wi.id::text ILIKE",
		"wi.title ILIKE",
		"wi.status ILIKE",
		"coalesce(wi.work_item_no, '') ILIKE",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("ResolveQuery 的 WHERE 缺少 %q，用编号解析会捞不到行：where=%s", clause, where)
		}
	}
	if len(args) != 1 {
		t.Fatalf("四个条件应共用同一个参数，实际 args=%v", args)
	}
	if got, ok := args[0].(string); !ok || !strings.Contains(got, "WI-38838") {
		t.Fatalf("参数没带上查询词：%v", args[0])
	}
	// coalesce 不能少：work_item_no 允许为空，直接 ILIKE 对 NULL 不命中，
	// 虽然不报错，但存量空编号行的行为会跟着 NULL 语义走，不如显式兜底。
	if !strings.Contains(where, "coalesce(wi.work_item_no") {
		t.Fatalf("work_item_no 必须用 coalesce 兜空值：%s", where)
	}
}
