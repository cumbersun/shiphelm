package handler

import (
	"encoding/json"
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSkillCoveragePostgresDoesNotRescanTasksPerWorkItem(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("METRICS_TEST_DSN required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, q := range []string{
		`set local jit=off`,
		`set local statement_timeout='15s'`,
		`create temp table requirements(id text,status text,completed_at timestamptz,deleted_at timestamptz)`,
		`create temp table requirement_nodes(id text,requirement_id text,node_code text,title text,deleted_at timestamptz)`,
		`create temp table work_items(id text,requirement_id text,requirement_node_id text,deleted_at timestamptz)`,
		`create temp table requirement_tasks(id text,work_item_id text,requirement_id text,requirement_node_id text,task_type text,status text,started_at timestamptz,deleted_at timestamptz)`,
		`create temp table task_artifacts(id text,task_id text,artifact_type text,status text,deleted_at timestamptz)`,
		`insert into requirements values ('r','DONE','2026-10-20',null)`,
		`insert into requirement_nodes values ('n','r','P3','需求设计',null)`,
		`insert into work_items select g::text,'r','n',null from generate_series(1,20000) g`,
		`insert into requirement_tasks select g::text,g::text,'r','n','EXECUTE_SKILL','success',now(),null from generate_series(1,20000) g`,
		`insert into task_artifacts select g::text,g::text,'FINAL','ACTIVE',null from generate_series(1,20000) g`,
		`analyze requirements`, `analyze requirement_nodes`, `analyze work_items`, `analyze requirement_tasks`, `analyze task_artifacts`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	var planJSON string
	if err := tx.Raw(`explain (analyze, format json) `+skillCoverageQuery("r.deleted_at is null", 1), "2026-10-12", "2026-10-24", "2026-10-01", "2026-11-01", "2026-09-01").Row().Scan(&planJSON); err != nil {
		t.Fatal(err)
	}
	var plans []struct {
		Plan          map[string]any
		ExecutionTime float64 `json:"Execution Time"`
	}
	if err := json.Unmarshal([]byte(planJSON), &plans); err != nil {
		t.Fatal(err)
	}
	t.Logf("20000 work items/tasks/artifacts: %.2f ms", plans[0].ExecutionTime)
	var visit func(map[string]any)
	visit = func(p map[string]any) {
		relation, _ := p["Relation Name"].(string)
		loops, _ := p["Actual Loops"].(float64)
		if (relation == "requirement_tasks" || relation == "task_artifacts") && loops > 1 {
			t.Errorf("%s rescanned %.0f times instead of batch aggregation", relation, loops)
		}
		if children, ok := p["Plans"].([]any); ok {
			for _, child := range children {
				visit(child.(map[string]any))
			}
		}
	}
	visit(plans[0].Plan)
	var rows []skillCoverageAggregateRow
	if err := tx.Raw(skillCoverageQuery("r.deleted_at is null", 1), "2026-10-12", "2026-10-24", "2026-10-01", "2026-11-01", "2026-09-01").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	foundSummary := false
	for _, row := range rows {
		if row.Scope == "summary" {
			foundSummary = true
		}
		if row.Scope == "summary" && (row.TotalTasks != 20000 || row.CoveredTasks != 20000 || row.Runs != 20000 || row.SuccessfulRuns != 20000) {
			t.Fatalf("summary: %+v", row)
		}
	}
	if !foundSummary {
		t.Fatal("missing summary")
	}
}

func TestSkillCoveragePostgresDistributedUUIDs(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("METRICS_TEST_DSN required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, q := range []string{
		`set local jit=on`,
		`set local statement_timeout='15s'`,
		`create temp table requirements(id uuid primary key,status text,completed_at timestamptz,deleted_at timestamptz)`,
		`create temp table requirement_nodes(id uuid primary key,requirement_id uuid,node_code text,title text,deleted_at timestamptz)`,
		`create temp table work_items(id uuid primary key,requirement_id text,requirement_node_id text,deleted_at timestamptz)`,
		`create temp table requirement_tasks(id uuid primary key,work_item_id uuid,requirement_id uuid,requirement_node_id uuid,task_type text,status text,started_at timestamptz,deleted_at timestamptz)`,
		`create temp table task_artifacts(id uuid primary key,task_id uuid,artifact_type text,status text,deleted_at timestamptz)`,
		`insert into requirements select md5(g::text)::uuid,'DONE',case when g=20000 then '2026-10-20'::timestamptz else '2020-01-01'::timestamptz end,null from generate_series(1,20000) g`,
		`insert into requirement_nodes select md5(g::text)::uuid,md5(g::text)::uuid,'P3','需求设计',null from generate_series(1,20000) g`,
		`insert into work_items select md5(g::text)::uuid,md5(g::text)::uuid::text,md5(g::text)::uuid::text,null from generate_series(1,20000) g`,
		`insert into requirement_tasks select md5(g::text)::uuid,md5(g::text)::uuid,md5(g::text)::uuid,md5(g::text)::uuid,'EXECUTE_SKILL','success',now(),null from generate_series(1,20000) g`,
		`insert into task_artifacts select md5(g::text)::uuid,md5(g::text)::uuid,'FINAL','ACTIVE',null from generate_series(1,20000) g`,
		`analyze requirements`, `analyze requirement_nodes`, `analyze work_items`, `analyze requirement_tasks`, `analyze task_artifacts`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	var planJSON string
	if err := tx.Raw(`explain (analyze, format json) `+skillCoverageQuery("r.deleted_at is null", 1), "2026-10-12", "2026-10-24", "2026-10-01", "2026-11-01", "2026-09-01").Row().Scan(&planJSON); err != nil {
		t.Fatal(err)
	}
	var plans []struct {
		Plan          map[string]any
		ExecutionTime float64 `json:"Execution Time"`
	}
	if err := json.Unmarshal([]byte(planJSON), &plans); err != nil {
		t.Fatal(err)
	}
	t.Logf("20000 work items/tasks/artifacts: %.2f ms", plans[0].ExecutionTime)
	var visit func(map[string]any)
	visit = func(p map[string]any) {
		if p["Subplan Name"] == "CTE eligible" && p["Actual Rows"].(float64) != 1 {
			t.Errorf("eligible work items=%v, want 1; irrelevant history must be filtered before joining tasks", p["Actual Rows"])
		}
		relation, _ := p["Relation Name"].(string)
		loops, _ := p["Actual Loops"].(float64)
		if (relation == "requirement_tasks" || relation == "task_artifacts") && loops > 1 {
			t.Errorf("%s rescanned %.0f times instead of batch aggregation", relation, loops)
		}
		if children, ok := p["Plans"].([]any); ok {
			for _, child := range children {
				visit(child.(map[string]any))
			}
		}
	}
	visit(plans[0].Plan)
	var rows []skillCoverageAggregateRow
	if err := tx.Raw(skillCoverageQuery("r.deleted_at is null", 1), "2026-10-12", "2026-10-24", "2026-10-01", "2026-11-01", "2026-09-01").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	foundSummary := false
	for _, row := range rows {
		if row.Scope == "summary" {
			foundSummary = true
		}
		if row.Scope == "summary" && (row.TotalTasks != 1 || row.CoveredTasks != 1 || row.Runs != 1 || row.SuccessfulRuns != 1) {
			t.Fatalf("summary: %+v", row)
		}
	}
	if !foundSummary {
		t.Fatal("missing summary")
	}
}
