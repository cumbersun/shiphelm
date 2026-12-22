package taskengine

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"
)

// Exercise the real selection SQL; mocks cannot prove that a business change
// prevents a later daily/manual recalculation from reviving older analysis.
func TestAIAnalysisValidityPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, "SET search_path TO pg_temp"); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../../../../sql/migrations/add_task_progress_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, strings.ReplaceAll(string(migration), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(db, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		kind, state, completeness string
		analysis                  bool
	}
	comment := event{"COMMENT_CALCULATION", "SUCCEEDED", "COMPLETE", true}
	daily := event{"DAILY_CALCULATION", "SUCCEEDED", "COMPLETE", false}
	dailyWithAI := event{"DAILY_CALCULATION", "SUCCEEDED", "COMPLETE", true}
	manual := event{"MANUAL_REPLAY_CALCULATION", "SUCCEEDED", "COMPLETE", false}
	field := event{"FIELD_CALCULATION", "SUCCEEDED", "COMPLETE", false}
	for _, tc := range []struct {
		name    string
		history []event
		current string
		wantAI  bool
	}{
		{"repeated daily and manual reuse", []event{comment, daily, manual, daily}, "MANUAL_REPLAY_CALCULATION", true},
		{"first daily analysis is reused when fields are unchanged", []event{dailyWithAI, daily, manual}, "DAILY_CALCULATION", true},
		{"field after daily analysis invalidates it", []event{dailyWithAI, field}, "DAILY_CALCULATION", false},
		{"field change clears AI immediately", []event{comment}, "FIELD_CALCULATION", false},
		{"delete clears AI immediately", []event{comment}, "DELETE_CLEANUP_CALCULATION", false},
		{"field is permanent boundary", []event{comment, field, daily, manual}, "DAILY_CALCULATION", false},
		{"pending field also invalidates", []event{comment, {"FIELD_CALCULATION", "READY", "COMPLETE", false}, daily}, "MANUAL_REPLAY_CALCULATION", false},
		{"deleted comment cannot revive", []event{comment, {"DELETE_CLEANUP_CALCULATION", "SUCCEEDED", "COMPLETE", false}, daily}, "DAILY_CALCULATION", false},
		{"failed new comment cannot revive", []event{comment, {"COMMENT_CALCULATION", "SUCCEEDED", "PARTIAL_AI_FAILED", true}, daily}, "DAILY_CALCULATION", false},
		{"pending new comment cannot revive", []event{comment, {"COMMENT_CALCULATION", "WAITING_AI_RESULT", "COMPLETE", false}, manual}, "DAILY_CALCULATION", false},
		{"unaffected new comment cannot revive", []event{comment, {"COMMENT_CALCULATION", "SKIPPED_NOT_AFFECTED", "COMPLETE", false}, daily}, "DAILY_CALCULATION", false},
		{"new comment after field enables new analysis", []event{comment, field, comment, daily, manual}, "DAILY_CALCULATION", true},
		{"no previous comment", []event{field, daily}, "MANUAL_REPLAY_CALCULATION", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workspaceID, workItemID := NewID(), NewID()
			latestAI := ""
			for i, item := range tc.history {
				aiID := ""
				if item.analysis {
					aiID = NewID()
					if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_ai_jobs
						(id,workspace_id,work_item_id,analysis_scope,subject_id,ai_job_type,comment_id,comment_revision,state,due_at)
						VALUES ($1,$2,$3,'WORK_ITEM',$3,'WORK_ITEM_COMMENT_AI',$4,1,'SUCCEEDED',NOW())`, aiID, workspaceID, workItemID, aiID); err != nil {
						t.Fatal(err)
					}
					if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_ai_results
						(id,ai_job_id,analysis_scope,workspace_id,work_item_id,target_comment_id,target_comment_revision,prompt_version,schema_version,model,indicators_json,evaluated_at)
						VALUES ($1,$2::uuid,'WORK_ITEM',$3,$4,$2::text,1,'test','ai-context.v1','test','{}',NOW())`, NewID(), aiID, workspaceID, workItemID); err != nil {
						t.Fatal(err)
					}
					latestAI = aiID
				}
				if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_jobs
					(id,workspace_id,work_item_id,job_type,trigger_type,engine_generation,state,context_completeness,ai_job_id)
					VALUES ($1,$2,$3,$4,'TEST',$5,$6,$7,NULLIF($8,'')::uuid)`, NewID(), workspaceID, workItemID, item.kind, i+1, item.state, item.completeness, aiID); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := store.CalculationAIResults(ctx, CalculationJob{WorkspaceID: workspaceID, WorkItemID: workItemID, JobType: tc.current, EngineGeneration: int64(len(tc.history) + 1)})
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantAI {
				if len(rows) != 1 || rows[0].AIJobID != latestAI {
					t.Fatalf("wanted latest valid AI %s, got %+v", latestAI, rows)
				}
			} else if len(rows) != 0 {
				t.Fatalf("revived invalidated AI: %+v", rows)
			}
		})
	}
}
