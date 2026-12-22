package bug

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestAssigneeUserResolver_UsesWorkItemsNotBugsColumn(t *testing.T) {
	resolved, err := (AssigneeUserResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Expression != "wi_assignee.assignee_user_id" {
		t.Fatalf("Expression=%q, want wi_assignee.assignee_user_id", resolved.Expression)
	}
	if strings.Contains(resolved.Expression, "b.assignee_user_id") {
		t.Fatalf("Expression still uses bugs.assignee_user_id: %s", resolved.Expression)
	}
	if len(resolved.Joins) != 2 {
		t.Fatalf("Joins len=%d, want 2 (bug_work_items + work_items)", len(resolved.Joins))
	}
	if resolved.Joins[0].Table != "bug_work_items" || resolved.Joins[1].Table != "work_items" {
		t.Fatalf("unexpected joins: %+v", resolved.Joins)
	}
	sortExpr := strings.TrimSpace(resolved.SortExpression)
	if sortExpr == "" {
		t.Fatal("SortExpression must be set for multi-assignee sort")
	}
	if !strings.Contains(sortExpr, "bug_work_items") || !strings.Contains(sortExpr, "work_items") {
		t.Fatalf("SortExpression missing association tables: %s", sortExpr)
	}
	if strings.Contains(sortExpr, "b.assignee_user_id") {
		t.Fatalf("SortExpression still uses bugs.assignee_user_id: %s", sortExpr)
	}
}

func TestAssigneeUserFieldUsesAssigneeUserResolver(t *testing.T) {
	var field *queryengine.Field
	for _, candidate := range BugFields {
		if candidate.Key == "assignee_user" {
			field = candidate
			break
		}
	}
	if field == nil {
		t.Fatal("assignee_user field not found")
	}
	if _, ok := field.Resolver.(AssigneeUserResolver); !ok {
		t.Fatalf("assignee_user resolver type = %T, want AssigneeUserResolver", field.Resolver)
	}
}

func TestMineParticipatedBugResolver_UsesWorkItemAssignee(t *testing.T) {
	resolved, err := (MineParticipatedBugResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if strings.Contains(resolved.Expression, "assignee_user_id = ?") && strings.Contains(resolved.Expression, "b.assignee_user_id") {
		t.Fatalf("mine participated still filters bugs.assignee_user_id: %s", resolved.Expression)
	}
	if !strings.Contains(resolved.Expression, "wi_mine.assignee_user_id") {
		t.Fatalf("mine participated missing work_items assignee: %s", resolved.Expression)
	}
}

func TestBugNoField_FilterSortColumnable(t *testing.T) {
	var field *queryengine.Field
	for _, candidate := range BugFields {
		if candidate.Key == "bug_no" {
			field = candidate
			break
		}
	}
	if field == nil {
		t.Fatal("bug_no field not found")
	}
	if field.Label != "BUG 编号" {
		t.Fatalf("Label=%q, want BUG 编号", field.Label)
	}
	cap := field.Capability
	if !cap.Filterable || !cap.Sortable || !cap.Columnable {
		t.Fatalf("bug_no must be filterable/sortable/columnable, got %+v", cap)
	}
	if field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != "$.bugNo" {
		t.Fatalf("ColumnDisplay=%+v, want JsonPath $.bugNo", field.ColumnDisplay)
	}
	if _, ok := field.Resolver.(BugNoResolver); !ok {
		t.Fatalf("bug_no resolver type = %T, want BugNoResolver", field.Resolver)
	}
}

func TestBugNoResolver_SortsBySeqNotString(t *testing.T) {
	resolved, err := (BugNoResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Expression != "b.bug_no" {
		t.Fatalf("Expression=%q, want b.bug_no", resolved.Expression)
	}
	// 字符串排序会把 BUG-999 排到 BUG-1000 后面，必须按数值序号排。
	if resolved.SortExpression != "b.bug_seq" {
		t.Fatalf("SortExpression=%q, want b.bug_seq", resolved.SortExpression)
	}
}

func TestBugNoResolver_NormalizesEqualsValue(t *testing.T) {
	ctx := queryengine.ResolveContext{ResourceAlias: "b"}
	cases := []struct {
		name  string
		op    operator.OperatorType
		value any
		sql   string
		arg   any
	}{
		{"equals lowercase", operator.OpEquals, " bug-123 ", "b.bug_no = ?", "BUG-123"},
		{"equals bare number", operator.OpEquals, "123", "b.bug_no = ?", "BUG-123"},
		{"not_equals", operator.OpNotEquals, "Bug-7", "b.bug_no <> ?", "BUG-7"},
		{"contains keeps ilike", operator.OpContains, "12", "b.bug_no ILIKE ?", "%12%"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sql, args, err := (BugNoResolver{}).BuildFilterSQL(ctx, tc.op, tc.value)
			if err != nil {
				t.Fatalf("BuildFilterSQL: %v", err)
			}
			if sql != tc.sql {
				t.Fatalf("sql=%q, want %q", sql, tc.sql)
			}
			if len(args) != 1 || args[0] != tc.arg {
				t.Fatalf("args=%v, want [%v]", args, tc.arg)
			}
		})
	}
}

// REQ-4550：列表筛选、排序及列配置与新建和详情使用统一字段名称。
func TestBugFieldLabels_RenamedPerPRD(t *testing.T) {
	want := map[string]string{
		"title":            "标题",
		"description":      "描述",
		"status":           "状态",
		"severity":         "严重程度",
		"client_type":      "所属端",
		"bug_type":         "类型",
		"discovery_method": "发现方式",
		"discovery_phase":  "发现阶段",
	}
	for _, field := range BugFields {
		expected, ok := want[field.Key]
		if !ok {
			continue
		}
		if field.Label != expected {
			t.Errorf("field %s label=%q, want %q", field.Key, field.Label, expected)
		}
		delete(want, field.Key)
	}
	for key := range want {
		t.Errorf("field %s not found in BugFields", key)
	}
}
