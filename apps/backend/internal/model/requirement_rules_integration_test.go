package model

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"os"
	"testing"
)

// REQ3436_TEST_DSN must point to a disposable database dedicated to this test.
func TestRequirementRulesMigrationIntegration(t *testing.T) {
	dsn := os.Getenv("REQ3436_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ3436_TEST_DSN not configured")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := `CREATE TABLE requirement_template_nodes(id uuid PRIMARY KEY);
 CREATE TABLE requirement_template_phases(id uuid,phase_code text,phase_order int);
 CREATE TABLE requirement_phases(id uuid,phase_code text,phase_order int);
 CREATE TABLE requirements(id uuid,current_phase_code text);
 CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,requirement_id uuid,requirement_phase_id uuid,role_id uuid,assignee_user_id uuid,skill_id uuid,node_code text,title text,description text,node_type text,status text,sort_order int,can_skip bool,skip_task_generation bool,prompt_template text,input_context jsonb,output_summary jsonb,planned_start_at timestamptz,planned_end_at timestamptz,estimate_days numeric,started_at timestamptz,completed_at timestamptz,created_at timestamptz default now(),updated_at timestamptz default now(),created_by uuid,updated_by uuid,deleted_at timestamptz,extra jsonb,rollback_mark_type text);
 CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id uuid,requirement_node_id uuid,source_work_item_id uuid,work_item_type text,title text,description text,assignee_user_id uuid,status text,release_tag text,planned_start_at timestamptz,planned_end_at timestamptz,estimate_days numeric,started_at timestamptz,completed_at timestamptz,extra jsonb,created_at timestamptz default now(),updated_at timestamptz default now(),created_by uuid,updated_by uuid,deleted_at timestamptz);`
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/20260915_requirement_template_task_rules.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	subtypeMigration, err := os.ReadFile("../../sql/migrations/20260921_requirement_task_sub_type_and_review_result.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(subtypeMigration)); err != nil {
			t.Fatal(err)
		}
	}
	for _, code := range []string{"START", "RESEARCH", "DESIGN", "IMPLEMENT", "ACCEPTANCE", "RELEASE", "REVIEW", "SCHEDULING", "TEST", "PRE_RELEASE"} {
		if _, err = db.Exec("INSERT INTO requirements(current_phase_code) VALUES ($1)", code); err != nil {
			t.Fatal(err)
		}
	}
	conn := sqlx.NewSqlConn("postgres", dsn)
	ctx := context.Background()
	nodes := NewRequirementNodesModel(conn)
	id := "11111111-1111-4111-8111-111111111111"
	n := &RequirementNodes{Id: id, RequirementId: id, RequirementPhaseId: id, RoleId: id, InputContext: "{}", OutputSummary: "{}", Extra: "{}", DefaultTaskRules: sql.NullString{String: "[]", Valid: true}}
	if _, err = nodes.Insert(ctx, n); err != nil {
		t.Fatal(err)
	}
	got, err := nodes.FindOne(ctx, id)
	if err != nil || got.DefaultTaskRules.String != "[]" {
		t.Fatal(got, err)
	}
	items := NewWorkItemsModel(conn)
	wi := &WorkItems{Id: id, RequirementId: id, RequirementNodeId: id, WorkItemType: "requirement", Title: "外审", AssigneeUserId: sql.NullString{String: id, Valid: true}, Extra: "{}", TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "review", Valid: true}, ReviewResult: sql.NullString{String: "passed", Valid: true}, SourceTaskRuleKey: sql.NullString{String: "review", Valid: true}}
	if _, err = items.Insert(ctx, wi); err != nil {
		t.Fatal(err)
	}
	if result, err := items.Insert(ctx, wi); err != nil {
		t.Fatal(err)
	} else if count, _ := result.RowsAffected(); count != 0 {
		t.Fatal("retry duplicated", count)
	}
	gotWi, err := items.FindOne(ctx, id)
	if err != nil || gotWi.TaskKind.String != "operation" || gotWi.TaskSubType.String != "review" || gotWi.ReviewResult.String != "passed" || gotWi.SourceTaskRuleKey.String != "review" {
		t.Fatal(gotWi, err)
	}
	if _, err = db.Exec("UPDATE work_items SET review_result = 'other' WHERE id = $1", id); err == nil {
		t.Fatal("invalid review result accepted")
	}
	wi.Id = "22222222-2222-4222-8222-222222222222"
	wi.SourceTaskRuleKey.String = "schedule"
	wi.TaskSubType.String = "default"
	if _, err = items.Insert(ctx, wi); err == nil {
		t.Fatal("non-review work item accepted a review result")
	}
	wi.ReviewResult = sql.NullString{}
	if _, err = items.Insert(ctx, wi); err != nil {
		t.Fatal("same assignee different rule", err)
	}
	var count int
	expr := requirementstatus.SQL("status_text")
	if err = db.QueryRow("SELECT count(*) FROM (VALUES ('需求设计'),('UI设计'),('设计中'),('收益评估'),(NULL)) s(status_text) WHERE " + expr + " = '设计中'").Scan(&count); err != nil || count != 3 {
		t.Fatal(count, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM (VALUES ('需求设计'),('UI设计'),('收益评估'),(NULL)) s(status_text) WHERE " + expr + " IS NULL").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
