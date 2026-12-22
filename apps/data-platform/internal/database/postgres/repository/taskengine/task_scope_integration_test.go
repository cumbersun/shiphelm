package taskengine

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"
)

// Creates the actual migration's tables in pg_temp on one connection only.
func TestUnavailableTargetPostgresIntegration(t *testing.T) {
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
	schema := strings.ReplaceAll(string(migration), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(db, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, withAI := range []bool{false, true} {
		event := taskenginev1.Event{
			EventID: NewID(), EventType: taskenginev1.EventTypeWorkItemProgressTriggered,
			SchemaVersion: 1, OccurredAt: time.Now().UTC(), WorkspaceID: NewID(), WorkItemID: NewID(), RequirementID: NewID(),
			TriggerType: taskenginev1.TriggerWorkItemFieldChanged, Operation: taskenginev1.OperationNone,
			ChangedFields: []taskenginev1.ChangedField{"STATUS"},
		}
		if withAI {
			event.TriggerType, event.Operation = taskenginev1.TriggerWorkItemCommentChanged, taskenginev1.OperationCreated
			event.ChangedFields = nil
			event.Comment = &taskenginev1.CommentRef{CommentID: "comment-1", CommentRevision: 1, SourceType: taskenginev1.CommentSourceWorkItem}
		}
		job, err := store.IngestEvent(ctx, event, "")
		if err != nil {
			t.Fatal(err)
		}
		if withAI {
			err = store.SkipUnavailableAIJob(ctx, job.AIJobID)
		} else {
			err = store.SkipUnavailableCalculation(ctx, job.JobID)
		}
		if err != nil {
			t.Fatal(err)
		}
		var jobState, eventState, reason string
		if err := db.QueryRowContext(ctx, `SELECT j.state,e.state,e.skip_reason FROM task_progress_jobs j
			JOIN task_progress_job_events e ON e.job_id=j.id WHERE j.id=$1::uuid`, job.JobID).Scan(&jobState, &eventState, &reason); err != nil {
			t.Fatal(err)
		}
		if jobState != "SKIPPED_TARGET_UNAVAILABLE" || eventState != jobState || reason != "TARGET_UNAVAILABLE" {
			t.Fatalf("job=%s event=%s reason=%s", jobState, eventState, reason)
		}
		if withAI {
			var aiState, targetState string
			if err := db.QueryRowContext(ctx, `SELECT a.state,t.target_state FROM task_progress_ai_jobs a
				JOIN task_progress_ai_job_targets t ON t.ai_job_id=a.id WHERE a.id=$1::uuid`, job.AIJobID).Scan(&aiState, &targetState); err != nil {
				t.Fatal(err)
			}
			if aiState != jobState || targetState != jobState {
				t.Fatalf("ai=%s target=%s", aiState, targetState)
			}
		}
		duplicate, err := store.IngestEvent(ctx, event, "")
		if err != nil || !duplicate.Duplicate || duplicate.JobID != job.JobID {
			t.Fatalf("duplicate=%+v error=%v", duplicate, err)
		}
	}
	if job, err := store.ClaimCalculation(ctx, "test", time.Minute); err != nil || job != nil {
		t.Fatalf("reclaimed calculation=%+v error=%v", job, err)
	}
	if job, err := store.ClaimAIJob(ctx, "test", time.Minute); err != nil || job != nil {
		t.Fatalf("reclaimed AI=%+v error=%v", job, err)
	}
}
