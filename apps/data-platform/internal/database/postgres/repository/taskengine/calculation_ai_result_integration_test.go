package taskengine

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCalculationAIResultReadAndDeadFallbackPostgresIntegration(t *testing.T) {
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

	workspaceID, workItemID, requirementID := NewID(), NewID(), NewID()
	aiJobID, calculationID, aiResultID, attemptID := NewID(), NewID(), NewID(), NewID()
	if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_subjects
		(workspace_id, work_item_id, latest_generation, active_job_id)
		VALUES ($1::uuid, $2::uuid, 5, $3::uuid)`, workspaceID, workItemID, calculationID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_ai_jobs
		(id, workspace_id, work_item_id, requirement_id, analysis_scope, subject_id, ai_job_type,
		 comment_id, comment_revision, engine_generation, state, due_at, last_attempt_id, finished_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, 'WORK_ITEM', $3::uuid, 'WORK_ITEM_COMMENT_AI',
		 'comment-1', 1, 5, 'SUCCEEDED', NOW(), $5::uuid, NOW())`, aiJobID, workspaceID, workItemID, requirementID, attemptID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_ai_results
		(id, ai_job_id, analysis_scope, workspace_id, work_item_id, requirement_id, target_comment_id,
		 target_comment_revision, prompt_version, schema_version, model, indicators_json, evaluated_at)
		VALUES ($1::uuid, $2::uuid, 'WORK_ITEM', $3::uuid, $4::uuid, $5::uuid, 'comment-1',
		 1, 'prompt-v1', 'ai-context.v1', 'test-model', $6::jsonb, NOW())`, aiResultID, aiJobID, workspaceID, workItemID, requirementID,
		`{"schemaVersion":"ai-context.v1","targetComment":{"commentId":"comment-1","commentRevision":1},"affectedWorkItemIds":["`+workItemID+`"],"signals":[],"progress":null,"scheduleRequest":null}`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO task_progress_jobs
		(id, workspace_id, work_item_id, requirement_id, job_type, trigger_type, trigger_operation,
		 comment_id, comment_revision, ai_job_id, engine_generation, state, context_completeness,
		 attempt_count, last_error_code, finished_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, 'COMMENT_CALCULATION', 'WORK_ITEM_COMMENT_CHANGED',
		 'CREATED', 'comment-1', 1, $5::uuid, 5, 'DEAD', 'COMPLETE', 8, 'AI_RESULT_READ_FAILED', NOW())`,
		calculationID, workspaceID, workItemID, requirementID, aiJobID); err != nil {
		t.Fatal(err)
	}

	results, err := store.CalculationAIResults(ctx, CalculationJob{AIJobID: aiJobID, WorkItemID: workItemID, EngineGeneration: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != aiResultID {
		t.Fatalf("AI results = %+v", results)
	}
	recovered, err := store.ClaimCalculation(ctx, "integration-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if recovered == nil || recovered.ID != calculationID || recovered.ContextCompleteness != "PARTIAL_AI_FAILED" {
		t.Fatalf("recovered calculation = %+v", recovered)
	}
	if err := store.CompleteCalculation(ctx, *recovered, "fallback-semantic-hash", "backend-result-id"); err != nil {
		t.Fatal(err)
	}
	var state, completeness, lastError string
	if err := db.QueryRowContext(ctx, `SELECT state, context_completeness, last_error_code
		FROM task_progress_jobs WHERE id=$1::uuid`, calculationID).Scan(&state, &completeness, &lastError); err != nil {
		t.Fatal(err)
	}
	if state != StateSucceeded || completeness != "PARTIAL_AI_FAILED" || lastError != "AI_RESULT_READ_FAILED" {
		t.Fatalf("completed fallback markers = state %q, completeness %q, last error %q", state, completeness, lastError)
	}
}
