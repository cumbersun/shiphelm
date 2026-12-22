package repo

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestWorkbenchRecommendationPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect to integration database")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	defer pool.Close()
	schema := `SET search_path TO pg_temp;
CREATE TEMP TABLE requirements (id text, title text, requirement_no text, priority text, summary text, status text, project_id text, deleted_at timestamptz);
CREATE TEMP TABLE users (id text, username text, avatar_url text, deleted_at timestamptz);
CREATE TEMP TABLE bugs (id text, requirement_id text, status text, closed_at timestamptz, deleted_at timestamptz, bug_no text, title text, severity text, bug_type text, client_type text, discovery_method text, discovery_phase text, primary_business_id text,space_id text,project_id text,created_by text,watchers jsonb,assignee_user_id text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now(),progress_revision bigint DEFAULT 1);
CREATE TEMP TABLE projects (id text,space_id text,deleted_at timestamptz);
CREATE TEMP TABLE space_business (business_id text,space_id text,created_at timestamptz,deleted_at timestamptz);
CREATE TEMP TABLE parent_business_info (id text,business_id text,space_id text);
CREATE TEMP TABLE bug_work_items (work_item_id text, bug_id text);
CREATE TEMP TABLE task_artifacts (work_item_id text, deleted_at timestamptz, status text, artifact_type text);
CREATE TEMP TABLE task_progress_current (work_item_id text, next_handler_user_id text, result_id text, result_type text, urgency text, action_required boolean, calculation_state text, action_code text, action_text text, reason_text text, evaluated_at timestamptz, abee_projection_status text, abee_comment_id text, abee_locatable boolean);
CREATE TEMP TABLE work_items (id text, work_item_no text, title text, work_item_type text, task_kind text, task_sub_type text, created_at timestamptz DEFAULT now(), status text, assignee_user_id text, requirement_id text, planned_start_at timestamptz, planned_end_at timestamptz, extra jsonb, completed_at timestamptz, updated_at timestamptz, deleted_at timestamptz);
CREATE TEMP TABLE bug_progress_current (bug_id text,source_revision bigint,calculation_state text,action_required boolean,urgency text,deadline_at timestamptz,next_handler_user_ids jsonb,result_id text,result_json jsonb,abee_projection_status text,abee_comment_id text);
INSERT INTO users(id,username) VALUES ('u','当前执行人'),('v','第二执行人'),('former','旧执行人');
INSERT INTO bugs(id,status,severity,discovery_phase,space_id,watchers,assignee_user_id) VALUES
('resolved','resolved','critical','prod','visible','[]','former'),('watch-only','new','blocker','prod','visible','["u"]','v'),('stale','new','blocker','prod','visible','[]','u'),('hidden','new','blocker','prod','excluded','[]','u');
INSERT INTO work_items(id,work_item_type,status,assignee_user_id) VALUES ('bw1','bug','completed','u'),('bw2','bug','completed','v'),('bw3','bug','completed','u'),('bw4','bug','pending','u'),('bw5','bug','pending','u');
INSERT INTO bug_work_items VALUES ('bw1','resolved'),('bw2','resolved'),('bw3','resolved'),('bw4','stale'),('bw5','hidden');
INSERT INTO bug_progress_current SELECT id,1,'VALID',true,'RED',NULL,'["u","v"]',id||'-result','{"calculationState":"VALID","actionRequired":true,"actionText":"立即修复","urgency":"RED"}','PENDING','' FROM bugs;
UPDATE bugs SET progress_revision=2 WHERE id='stale';`
	if err := db.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		id := fmt.Sprintf("task-%02d", i)
		if err := db.Exec(`INSERT INTO work_items(id,title,work_item_type,status,assignee_user_id,extra,planned_end_at) VALUES (?,?,'task','pending','u','{"agent_fields":{"priority":"P2"}}','2026-10-22T07:30:00Z')`, id, id).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO task_progress_current(work_item_id,next_handler_user_id,result_id,calculation_state,action_required,urgency) VALUES (?,'u',?,'VALID',true,'RED')`, id, id).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := NewWorkbenchBoardRepository(db, "excluded").(BoardRecommendationRepository)
	ctx := context.Background()
	if err := r.ReadRecommendationSnapshot(ctx, func(bound WorkbenchBoardRepository) error {
		actual := bound.(*workbenchBoardRepository)
		var isolation, readOnly string
		if err := actual.db.Raw("SHOW transaction_isolation").Scan(&isolation).Error; err != nil {
			return err
		}
		if err := actual.db.Raw("SHOW transaction_read_only").Scan(&readOnly).Error; err != nil {
			return err
		}
		if isolation != "repeatable read" || readOnly != "on" {
			t.Fatalf("snapshot=%s/%s", isolation, readOnly)
		}
		got, err := actual.FindBoardRecommendation(ctx, "u", time.Now().AddDate(0, 0, -7))
		if err != nil {
			return err
		}
		if len(got.Ranks) != 10 || got.Ranks["bug:resolved"] != 1 || got.Ranks["bug:watch-only"] != 0 || got.Ranks["bug:stale"] != 0 || got.Ranks["bug:hidden"] != 0 {
			t.Fatalf("ranks=%v", got.Ranks)
		}
		views, err := actual.FindBoardBugProgress(ctx, []string{"watch-only", "stale"})
		if err != nil {
			return err
		}
		if !views["watch-only"].ActionRequired || views["stale"].CalculationState != "UPDATING" || views["stale"].ActionRequired {
			t.Fatalf("views=%+v", views)
		}
		executors, err := actual.FindBoardExecutors(ctx, []string{"task-00"}, []string{"resolved"})
		if err != nil {
			return err
		}
		if len(executors["task:task-00"]) != 1 {
			t.Fatal("task executor missing")
		}
		for _, person := range executors["bug:resolved"] {
			if person.ID == "former" {
				t.Fatal("stale primary assignee became avatar")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
