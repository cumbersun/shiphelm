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

func TestWorkbenchCurrentStageIntegration(t *testing.T) {
	dsn := os.Getenv("WORKBENCH_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKBENCH_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	schema := `
CREATE TEMP TABLE requirements (id text, title text, requirement_no text, priority text, summary text, status text, deleted_at timestamptz);
CREATE TEMP TABLE users (id text, username text, avatar_url text, deleted_at timestamptz);
CREATE TEMP TABLE bugs (id text, requirement_id text, status text, closed_at timestamptz, deleted_at timestamptz, bug_no text, title text, severity text, bug_type text, client_type text, discovery_method text, discovery_phase text, primary_business_id text);
CREATE TEMP TABLE bug_work_items (work_item_id text, bug_id text);
CREATE TEMP TABLE task_artifacts (work_item_id text, deleted_at timestamptz, status text, artifact_type text);
CREATE TEMP TABLE task_progress_current (work_item_id text, next_handler_user_id text, result_id text, result_type text, urgency text, action_required boolean, calculation_state text, action_code text, action_text text, reason_text text, evaluated_at timestamptz, abee_projection_status text, abee_comment_id text, abee_locatable boolean);
CREATE TEMP TABLE work_items (id text, work_item_no text, title text, work_item_type text, task_kind text, task_sub_type text, created_at timestamptz DEFAULT now(), status text, assignee_user_id text, requirement_id text, requirement_node_id text, planned_start_at timestamptz, planned_end_at timestamptz, extra jsonb, completed_at timestamptz, updated_at timestamptz, deleted_at timestamptz);

 CREATE TEMP TABLE requirement_nodes (id text, requirement_id text, requirement_phase_id text, deleted_at timestamptz);
 CREATE TEMP TABLE requirement_phases (id text, requirement_id text, phase_order bigint, deleted_at timestamptz);
 INSERT INTO requirements(id,title,status) VALUES ('r','需求','IN_PROGRESS'),('r2','其他需求','IN_PROGRESS'),('deleted','已删','IN_PROGRESS'),('terminated','终止','TERMINATED');
 UPDATE requirements SET deleted_at=now() WHERE id='deleted';
 INSERT INTO requirement_phases VALUES ('dev','r',1,NULL),('release','r',2,NULL),('other','r2',1,NULL);
 INSERT INTO requirement_nodes VALUES ('n1','r','dev',NULL),('n2','r','dev',NULL),('n3','r','release',NULL),('n4','r2','other',NULL);
 INSERT INTO work_items(id,title,work_item_type,status,assignee_user_id,requirement_id,requirement_node_id,updated_at) VALUES
 ('dev','开发','task','pending','me','r','n1',now()),
 ('parallel','并行开发','task','pending','me','r','n2',now()),
 ('release','发布','task','pending','me','r','n3',now()),
 ('started','已开始发布','task','in_progress','me','r','n3',now()),
 ('review','待验收发布','task','pending','me','r','n3',now()),
 ('unknown','顺序未知','task','pending','me','r',NULL,now()),
 ('independent','独立','task','pending','me',NULL,NULL,now()),
 ('other','其他需求','task','pending','me','r2','n4',now()),
 ('not-mine','其他人的任务','task','pending','someone','r','n1',now()),
 ('skipped','跳过','task','skipped','me','r','n1',now()),
 ('old','已完成','task','completed','me','r','n1',now()),
 ('deleted','删除需求','task','pending','me','deleted',NULL,now()),
 ('terminated','终止需求','task','pending','me','terminated',NULL,now());
 UPDATE work_items SET completed_at=now() WHERE id='old';
 INSERT INTO task_artifacts VALUES ('review',NULL,'ACTIVE','FINAL');
 INSERT INTO task_progress_current(work_item_id,next_handler_user_id,result_type,action_required,calculation_state,result_id)
 SELECT id,assignee_user_id,'ACTION_REQUIRED',true,'VALID',id FROM work_items;
 `
	if err := tx.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	r := &workbenchBoardRepository{db: tx}
	ctx := context.Background()
	since := time.Now().Add(-7 * 24 * time.Hour)
	filter := platformtypes.WorkbenchBoardFilter{CurrentStageOnly: true, QuickFilter: platformtypes.WorkbenchQuickFilterAll, FilterReferenceDay: time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60)), SortReferenceDay: time.Now()}
	ids := func(rows []WorkbenchBoardRow) []string {
		v := []string{}
		for _, row := range rows {
			v = append(v, row.ID)
		}
		sort.Strings(v)
		return v
	}
	check := func(t *testing.T, want []string) {
		t.Helper()
		rows, err := r.FindBoardItems(ctx, "me", since, filter)
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(want)
		if !reflect.DeepEqual(ids(rows), want) {
			t.Fatalf("ids=%v want=%v", ids(rows), want)
		}
	}
	check(t, []string{"dev", "parallel", "started", "review", "unknown", "independent", "other", "old"})
	// Default scope is unchanged and still includes the future task.
	rows, err := r.FindBoardItems(ctx, "me", since)
	if err != nil || len(rows) != 9 {
		t.Fatalf("default rows=%v err=%v", ids(rows), err)
	}
	page, total, err := r.FindBoardColumnItems(ctx, "me", since, "pending", nil, 2, filter)
	if err != nil || total != 5 || len(page) != 2 {
		t.Fatalf("page=%v total=%d err=%v", ids(page), total, err)
	}
	last := page[len(page)-1]
	cursor := &WorkbenchBoardCursor{ID: last.ID, ReferenceDay: filter.SortReferenceDay, ActionRank: last.SortActionRank, UrgencyRank: last.SortUrgencyRank, TaskPriorityRank: last.SortPriorityRank, TargetDate: last.SortTargetDate, CreatedAt: last.SortCreatedAt, OverdueRank: last.SortOverdueRank, UnscheduledRank: last.SortUnscheduledRank, DistanceDays: last.SortDistanceDays, SortDate: last.SortDate}
	next, total, err := r.FindBoardColumnItems(ctx, "me", since, "pending", cursor, 100, filter)
	if err != nil || total != 5 || !reflect.DeepEqual(ids(append(page, next...)), []string{"dev", "independent", "other", "parallel", "unknown"}) {
		t.Fatalf("pagination ids=%v total=%d err=%v", ids(append(page, next...)), total, err)
	}
	siblings, err := r.FindBoardRequirementItems(ctx, "me", since, "pending", []string{"r"}, filter)
	if err != nil || !reflect.DeepEqual(ids(siblings), []string{"dev", "parallel", "unknown"}) {
		t.Fatalf("siblings=%v err=%v", ids(siblings), err)
	}
	// Only the visible "needs action" category is subject to phase filtering.
	// An incomplete schedule also has action_required=true, but must stay visible.
	for _, tc := range []struct {
		name, resultType, state, handler string
		action, visible                  bool
	}{
		{"incomplete schedule", "SCHEDULE_MISSING", "VALID", "me", true, true},
		{"no action", "NO_ACTION", "VALID", "me", false, true},
		{"on track", "ON_TRACK", "VALID", "me", false, true},
		{"completed assessment", "COMPLETED", "VALID", "me", true, true},
		{"waiting analysis", "ACTION_REQUIRED", "WAITING_AI_RESULT", "me", true, true},
		{"other handler", "ACTION_REQUIRED", "VALID", "someone", true, true},
		{"blocked", "BLOCKED", "VALID", "me", true, false},
		{"possible blocker", "POSSIBLE_BLOCKER", "VALID", "me", true, false},
		{"artifact return", "ARTIFACT_PENDING_RETURN", "VALID", "me", true, false},
		{"confirm complete", "CONFIRM_COMPLETE", "VALID", "me", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tx.Exec("UPDATE task_progress_current SET result_type=?, calculation_state=?, next_handler_user_id=?, action_required=? WHERE work_item_id='release'", tc.resultType, tc.state, tc.handler, tc.action).Error; err != nil {
				t.Fatal(err)
			}
			want := []string{"dev", "parallel", "started", "review", "unknown", "independent", "other", "old"}
			pending := 5
			if tc.visible {
				want = append(want, "release")
				pending++
			}
			check(t, want)
			page, total, err := r.FindBoardColumnItems(ctx, "me", since, "pending", nil, 100, filter)
			if err != nil || total != pending || len(page) != pending {
				t.Fatalf("page=%v total=%d want=%d err=%v", ids(page), total, pending, err)
			}
		})
	}
	if err := tx.Exec("UPDATE task_progress_current SET result_id=NULL WHERE work_item_id='release'").Error; err != nil {
		t.Fatal(err)
	}
	check(t, []string{"dev", "parallel", "release", "started", "review", "unknown", "independent", "other", "old"})
	if err := tx.Exec("DELETE FROM task_progress_current WHERE work_item_id='release'").Error; err != nil {
		t.Fatal(err)
	}
	check(t, []string{"dev", "parallel", "release", "started", "review", "unknown", "independent", "other", "old"})
	if err := tx.Exec("INSERT INTO task_progress_current(work_item_id,next_handler_user_id,result_type,action_required,calculation_state,result_id) VALUES ('release','me','ACTION_REQUIRED',true,'VALID','release')").Error; err != nil {
		t.Fatal(err)
	}
	// A quick filter must not make a hidden future phase become the current phase.
	if err := tx.Exec("UPDATE work_items SET planned_end_at=now() WHERE id='release'").Error; err != nil {
		t.Fatal(err)
	}
	due := filter
	due.QuickFilter = platformtypes.WorkbenchQuickFilterDueToday
	rows, err = r.FindBoardItems(ctx, "me", since, due)
	if err != nil || len(rows) != 0 {
		t.Fatalf("due rows=%v err=%v", ids(rows), err)
	}
	// Submission does not complete a phase or unblock the pending release task.
	if err := tx.Exec("INSERT INTO task_artifacts VALUES ('dev',NULL,'ACTIVE','FINAL')").Error; err != nil {
		t.Fatal(err)
	}
	check(t, []string{"dev", "parallel", "started", "review", "unknown", "independent", "other", "old"})
	reviews, total, err := r.FindBoardColumnItems(ctx, "me", since, "pending_review", nil, 100, filter)
	if err != nil || total != 2 || !reflect.DeepEqual(ids(reviews), []string{"dev", "review"}) {
		t.Fatalf("reviews=%v total=%d err=%v", ids(reviews), total, err)
	}
	// One parallel completion is insufficient; both must finish before advancing.
	if err := tx.Exec("UPDATE work_items SET status='completed', completed_at=now() WHERE id='dev'").Error; err != nil {
		t.Fatal(err)
	}
	check(t, []string{"dev", "parallel", "started", "review", "unknown", "independent", "other", "old"})
	if err := tx.Exec("UPDATE work_items SET status='completed', completed_at=now() WHERE id='parallel'").Error; err != nil {
		t.Fatal(err)
	}
	check(t, []string{"dev", "parallel", "release", "started", "review", "unknown", "independent", "other", "old"})
	// Reopening an earlier task hides only the still-pending future task.
	if err := tx.Exec("UPDATE work_items SET status='pending', completed_at=NULL WHERE id='dev'").Error; err != nil {
		t.Fatal(err)
	}
	check(t, []string{"dev", "parallel", "started", "review", "unknown", "independent", "other", "old"})
}
