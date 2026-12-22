package repo

import (
	"context"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	platformtypes "gateai_aicp/apps/backend/internal/types"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestWorkbenchRequirementVisibilityIntegration(t *testing.T) {
	dsn := os.Getenv("WORKBENCH_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKBENCH_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	// Temporary tables isolate fixtures from any persistent application data.
	schema := `
CREATE TEMP TABLE requirements (id text, title text, requirement_no text, priority text, summary text, status text, deleted_at timestamptz);
CREATE TEMP TABLE users (id text, username text, avatar_url text, deleted_at timestamptz);
CREATE TEMP TABLE bugs (id text, requirement_id text, status text, closed_at timestamptz, deleted_at timestamptz, bug_no text, title text, severity text, bug_type text, client_type text, discovery_method text, discovery_phase text, primary_business_id text);
CREATE TEMP TABLE bug_work_items (work_item_id text, bug_id text);
CREATE TEMP TABLE task_artifacts (work_item_id text, deleted_at timestamptz, status text, artifact_type text);
CREATE TEMP TABLE task_progress_current (work_item_id text, next_handler_user_id text, result_id text, result_type text, urgency text, action_required boolean, calculation_state text, action_code text, action_text text, reason_text text, evaluated_at timestamptz, abee_projection_status text, abee_comment_id text, abee_locatable boolean);
CREATE TEMP TABLE work_items (id text, work_item_no text, title text, work_item_type text, task_kind text, task_sub_type text, created_at timestamptz DEFAULT now(), status text, assignee_user_id text, requirement_id text, planned_start_at timestamptz, planned_end_at timestamptz, extra jsonb, completed_at timestamptz, updated_at timestamptz, deleted_at timestamptz);
INSERT INTO requirements (id, title, status, deleted_at) VALUES
('active', '有效需求', 'IN_PROGRESS', NULL),
('completed', '已完成需求', 'COMPLETED', NULL),
('terminated', '终止需求', 'TERMINATED', NULL),
('deleted', '删除需求', 'IN_PROGRESS', '2026-09-01Z'),
('deleted-terminated', '删除且终止需求', 'TERMINATED', '2026-09-01Z');`
	if err := tx.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	since := time.Date(2026, 9, 7, 16, 0, 0, 0, time.UTC)
	day := time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC)
	r := &workbenchBoardRepository{db: tx}
	ctx := context.Background()
	cases := []struct {
		id          string
		requirement any
	}{
		{"active-task", "active"}, {"completed-parent-task", "completed"},
		{"terminated-task", "terminated"}, {"deleted-task", "deleted"},
		{"deleted-terminated-task", "deleted-terminated"}, {"missing-parent-task", "missing"},
		{"unlinked-null-task", nil}, {"unlinked-empty-task", ""},
	}
	want := []string{"active-task", "completed-parent-task", "unlinked-empty-task", "unlinked-null-task"}
	ids := func(rows []WorkbenchBoardRow) []string {
		result := make([]string, 0, len(rows))
		for _, row := range rows {
			if row.WorkItemNo == nil || *row.WorkItemNo != "TASK-"+row.ID {
				t.Errorf("missing work item number for %s", row.ID)
			}
			result = append(result, row.ID)
		}
		sort.Strings(result)
		return result
	}
	for _, quick := range []platformtypes.WorkbenchQuickFilter{
		platformtypes.WorkbenchQuickFilterAll, platformtypes.WorkbenchQuickFilterUnscheduled,
		platformtypes.WorkbenchQuickFilterOverdue, platformtypes.WorkbenchQuickFilterDueToday,
		platformtypes.WorkbenchQuickFilterStartsToday,
	} {
		t.Run(string(quick), func(t *testing.T) {
			if err := tx.Exec("DELETE FROM work_items").Error; err != nil {
				t.Fatal(err)
			}
			var schedule any
			switch quick {
			case platformtypes.WorkbenchQuickFilterOverdue:
				schedule = day.AddDate(0, 0, -1)
			case platformtypes.WorkbenchQuickFilterDueToday, platformtypes.WorkbenchQuickFilterStartsToday:
				schedule = day
			}
			for _, item := range cases {
				if err := tx.Exec(`INSERT INTO work_items (id, title, work_item_no, work_item_type, status, assignee_user_id, requirement_id, planned_start_at, planned_end_at, updated_at) VALUES (?, ?, ?, 'task', 'pending', 'user', ?, ?, ?, ?)`, item.id, item.id, "TASK-"+item.id, item.requirement, schedule, schedule, now).Error; err != nil {
					t.Fatal(err)
				}
			}
			filter := platformtypes.WorkbenchBoardFilter{QuickFilter: quick, FilterReferenceDay: day, SortReferenceDay: day}
			rows, err := r.FindBoardItems(ctx, "user", since, filter)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ids(rows), want) {
				t.Errorf("unpaginated ids=%v, want %v", ids(rows), want)
			}
			rows, total, err := r.FindBoardColumnItems(ctx, "user", since, "pending", nil, 100, filter)
			if err != nil {
				t.Fatal(err)
			}
			if total != len(want) || !reflect.DeepEqual(ids(rows), want) {
				t.Errorf("column total=%d ids=%v, want %v", total, ids(rows), want)
			}
			first, total, err := r.FindBoardColumnItems(ctx, "user", since, "pending", nil, 2, filter)
			if err != nil {
				t.Fatal(err)
			}
			if total != len(want) || len(first) != 2 {
				t.Fatalf("first page total=%d rows=%d", total, len(first))
			}
			last := first[len(first)-1]
			cursor := &WorkbenchBoardCursor{ID: last.ID, ReferenceDay: day, ActionRank: last.SortActionRank, UrgencyRank: last.SortUrgencyRank, TaskPriorityRank: last.SortPriorityRank, TargetDate: last.SortTargetDate, CreatedAt: last.SortCreatedAt, OverdueRank: last.SortOverdueRank, UnscheduledRank: last.SortUnscheduledRank, DistanceDays: last.SortDistanceDays, SortDate: last.SortDate}
			next, total, err := r.FindBoardColumnItems(ctx, "user", since, "pending", cursor, 100, filter)
			if err != nil {
				t.Fatal(err)
			}
			if total != len(want) || !reflect.DeepEqual(ids(append(first, next...)), want) {
				t.Errorf("paginated total=%d ids=%v", total, ids(append(first, next...)))
			}
			rows, err = r.FindBoardRequirementItems(ctx, "user", since, "pending", []string{"active", "completed", "terminated", "deleted", "deleted-terminated", "missing"}, filter)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ids(rows), want[:2]) {
				t.Errorf("hydration ids=%v", ids(rows))
			}
			pastEnd := *cursor
			pastEnd.ID = "zz"
			rows, total, err = r.FindBoardColumnItems(ctx, "user", since, "pending", &pastEnd, 2, filter)
			if err != nil {
				t.Fatal(err)
			}
			if total != len(want) || len(rows) != 0 {
				t.Errorf("past-end count=%d rows=%d, want count=%d and no rows", total, len(rows), len(want))
			}
		})
	}
	t.Run("configured space exclusion preserves visibility and counts", func(t *testing.T) {
		if err := tx.Exec(`
ALTER TABLE requirements ADD COLUMN project_id text;
ALTER TABLE bugs ADD COLUMN project_id text, ADD COLUMN space_id text;
CREATE TEMP TABLE projects (id text, space_id text, deleted_at timestamptz);
INSERT INTO projects VALUES ('test-project', ?, NULL);
UPDATE requirements SET project_id = 'test-project' WHERE id = 'active';
`, "configured-space").Error; err != nil {
			t.Fatal(err)
		}
		scoped := NewWorkbenchBoardRepository(tx, "configured-space")
		rows, total, err := scoped.FindBoardColumnItems(ctx, "user", since, "pending", nil, 100)
		if err != nil {
			t.Fatal(err)
		}
		expected := []string{"completed-parent-task", "unlinked-empty-task", "unlinked-null-task"}
		if total != len(expected) || !reflect.DeepEqual(ids(rows), expected) {
			t.Fatalf("scoped count=%d ids=%v", total, ids(rows))
		}
		_, originalTotal, err := r.FindBoardColumnItems(ctx, "user", since, "pending", nil, 100)
		if err != nil || originalTotal != len(want) {
			t.Fatalf("default scope changed: count=%d err=%v", originalTotal, err)
		}
	})
}
