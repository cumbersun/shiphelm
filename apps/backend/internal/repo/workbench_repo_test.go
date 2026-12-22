package repo

import (
	"context"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestShouldDedupBugRows(t *testing.T) {
	tests := []struct {
		name string
		f    WorkbenchFilter
		want bool
	}{
		{
			name: "bug discoverer filter dedups by bug",
			f: WorkbenchFilter{Conditions: []WorkbenchFilterCondition{
				{WorkItemType: "bug", Field: "discoverer", Op: "in", Values: []string{"user-1"}},
			}},
			want: true,
		},
		{
			name: "assignee filter keeps work item granularity",
			f: WorkbenchFilter{Conditions: []WorkbenchFilterCondition{
				{WorkItemType: "bug", Field: "assignee", Op: "in", Values: []string{"user-1"}},
			}},
			want: false,
		},
		{
			name: "bug dimension with assignee keeps work item granularity",
			f: WorkbenchFilter{Conditions: []WorkbenchFilterCondition{
				{WorkItemType: "bug", Field: "discoverer", Op: "in", Values: []string{"user-1"}},
				{WorkItemType: "bug", Field: "assignee", Op: "in", Values: []string{"user-2"}},
			}},
			want: false,
		},
		{
			name: "filter condition assignee also keeps work item granularity",
			f: WorkbenchFilter{FilterConditions: []WorkbenchFilterCondition{
				{WorkItemType: "bug", Field: "assignee", Op: "in", Values: []string{"user-1"}},
			}},
			want: false,
		},
		{
			name: "requirement only filter skips bug dedup wrapper",
			f: WorkbenchFilter{Conditions: []WorkbenchFilterCondition{
				{WorkItemType: "requirement", Field: "status", Op: "in", Values: []string{"pending"}},
			}},
			want: false,
		},
		{
			name: "broad query may include bugs and dedups them",
			f:    WorkbenchFilter{},
			want: true,
		},
		{
			name: "bug dimension without explicit type dedups",
			f: WorkbenchFilter{Conditions: []WorkbenchFilterCondition{
				{Field: "severity", Op: "in", Values: []string{"blocker"}},
			}},
			want: true,
		},
		{
			name: "relatedRequirement filter dedups by bug",
			f: WorkbenchFilter{FilterConditions: []WorkbenchFilterCondition{
				{WorkItemType: "bug", Field: "relatedRequirement", Op: "eq", Values: []string{"req-1"}},
			}},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldDedupBugRows(tt.f); got != tt.want {
				t.Fatalf("shouldDedupBugRows() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConditionSQLRelatedRequirement(t *testing.T) {
	clause, ok := conditionSQL(WorkbenchFilterCondition{
		SpaceId:      "space-1",
		WorkItemType: "bug",
		Field:        "relatedRequirement",
		Op:           "eq",
		Values:       []string{"req-1"},
	})
	if !ok {
		t.Fatal("expected relatedRequirement condition")
	}
	if !strings.Contains(clause.sql, "b.requirement_id::text = ?") {
		t.Fatalf("sql = %s, want b.requirement_id::text = ?", clause.sql)
	}
	if !strings.Contains(clause.sql, "wi.work_item_type = ?") {
		t.Fatalf("sql = %s, want work_item_type constraint", clause.sql)
	}
	foundReq := false
	for _, arg := range clause.args {
		if arg == "req-1" {
			foundReq = true
			break
		}
	}
	if !foundReq {
		t.Fatalf("args = %#v, want req-1", clause.args)
	}
}

func TestWorkbenchBusinessContextDoesNotFallbackToRequirement(t *testing.T) {
	if strings.Contains(workbenchBusinessSQL, "r.business_id") {
		t.Fatalf("workbench business SQL still inherits requirement business_id: %s", workbenchBusinessSQL)
	}
	if !strings.Contains(workbenchBusinessSQL, "b.primary_business_id") {
		t.Fatalf("workbench business SQL lost bug-owned business_id: %s", workbenchBusinessSQL)
	}

	clause, ok := conditionSQL(WorkbenchFilterCondition{SpaceId: "space-1"})
	if !ok || !strings.Contains(clause.sql, workbenchSpaceIDSQL+" = ?") {
		t.Fatalf("space condition = %#v, want shared workbench space lookup", clause)
	}
}

func TestWorkbenchBaseQueryExcludesTerminatedRequirements(t *testing.T) {
	sqlDB, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	repository := &workbenchRepository{db: db}
	var total int64
	tx := repository.baseQuery(context.Background(), WorkbenchFilter{}).Count(&total)
	sql := tx.Statement.SQL.String()
	for _, clause := range []string{"wi.deleted_at IS NULL", "r.deleted_at IS NULL", "r.id IS NOT NULL"} {
		if !strings.Contains(sql, clause) {
			t.Fatalf("missing deleted requirement/task exclusion %s: %s", clause, sql)
		}
	}

	if !strings.Contains(sql, "UPPER(COALESCE(r.status, br.status, '')) <>") {
		t.Fatalf("baseQuery SQL missing terminated requirement filter: %s", sql)
	}
	hasTerminatedArg := false
	for _, arg := range tx.Statement.Vars {
		if arg == "TERMINATED" {
			hasTerminatedArg = true
			break
		}
	}
	if !hasTerminatedArg {
		t.Fatalf("baseQuery terminated filter args = %#v, want TERMINATED", tx.Statement.Vars)
	}
}

func TestWorkbenchBaseQueryUsesRequirementSpaceWithoutBugFallback(t *testing.T) {
	sqlDB, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	repository := &workbenchRepository{db: db}
	var total int64
	tx := repository.baseQuery(context.Background(), WorkbenchFilter{}).Count(&total)
	sql := tx.Statement.SQL.String()

	if !strings.Contains(sql, "rp.id::text = r.project_id::text") || !strings.Contains(sql, "rs.id = rp.space_id") {
		t.Fatalf("baseQuery lost requirement project space context: %s", sql)
	}
	if !strings.Contains(sql, "wp.id::text = b.project_id::text") || !strings.Contains(sql, "s.id = wp.space_id") {
		t.Fatalf("baseQuery lost bug-owned project space context: %s", sql)
	}
	if strings.Contains(sql, "b.project_id") && strings.Contains(sql, "br.project_id") && strings.Contains(sql, "COALESCE") {
		t.Fatalf("baseQuery appears to fallback bug project to requirement project: %s", sql)
	}
}
