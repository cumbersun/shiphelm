package taskengine

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDailyWorkItemCommentDeltaQueuePostgresIntegration(t *testing.T) {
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
	base, err := os.ReadFile("../../../../../sql/migrations/add_task_progress_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, strings.ReplaceAll(string(base), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(db, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	workspaceID, workItemID, requirementID := NewID(), NewID(), NewID()
	created, err := store.CreateDailyJob(ctx, workspaceID, workItemID, requirementID, "2026-09-17")
	if err != nil || created.Duplicate {
		t.Fatalf("create daily job: %+v %v", created, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE task_progress_jobs SET state='RUNNING' WHERE id=$1::uuid`, created.JobID); err != nil {
		t.Fatal(err)
	}
	job := CalculationJob{ID: created.JobID, WorkspaceID: workspaceID, WorkItemID: workItemID,
		RequirementID: requirementID, JobType: "DAILY_CALCULATION", EngineGeneration: created.EngineGeneration}
	queued, err := store.QueueCommentAnalysis(ctx, job, "work-item-comment", 1)
	if err != nil || !queued {
		t.Fatalf("queue comment analysis: queued=%t error=%v", queued, err)
	}
	var aiJobID, state string
	if err := db.QueryRowContext(ctx, `SELECT ai_job_id::text, state FROM task_progress_jobs WHERE id=$1::uuid`, job.ID).Scan(&aiJobID, &state); err != nil {
		t.Fatal(err)
	}
	if state != StateWaitingAIResult {
		t.Fatalf("calculation state=%q", state)
	}
	claimed, err := store.ClaimAIJob(ctx, "integration-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != aiJobID || claimed.AttemptNo != 1 {
		t.Fatalf("claimed AI job=%+v error=%v", claimed, err)
	}
}
