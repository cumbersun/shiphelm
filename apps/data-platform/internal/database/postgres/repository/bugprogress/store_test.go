package bugprogress

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/DATA-DOG/go-sqlmock"
	_ "github.com/lib/pq"
)

func TestBugStoreRejectsInvalidTriggerBeforeWrite(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, _ := NewStore(db)
	if _, err = s.Enqueue(context.Background(), Trigger{BugID: "bug"}); err == nil {
		t.Fatal("invalid trigger accepted")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugScanLeaseMustStillBeValidAtCheckpoint(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, _ := NewStore(db)
	now := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	clockReads := 0
	s.now = func() time.Time {
		clockReads++
		if clockReads == 1 {
			return now
		}
		return now.Add(2 * time.Minute)
	}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT owner,state,cursor,lease_until FROM bug_progress_scan_runs").WithArgs("run").WillReturnRows(sqlmock.NewRows([]string{"owner", "state", "cursor", "lease_until"}).AddRow("owner", "RUNNING", "", now.Add(time.Minute)))
	mock.ExpectRollback()
	err = s.CommitScanPage(context.Background(), ScanRun{ID: "run", Owner: "owner"}, bugv1.ScanResponse{}, time.Minute)
	if !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("checkpoint after expiry must roll back, got %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugStorePostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("requires TASK_PROGRESS_POSTGRES_TEST_DSN; connection-local temporary tables only")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx := context.Background()
	if _, err = db.ExecContext(ctx, `SET search_path TO pg_temp`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../../sql/migrations/add_bug_progress_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	ddl := strings.ReplaceAll(string(raw), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE")
	if _, err = db.ExecContext(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	s, _ := NewStore(db)
	now := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	tr := Trigger{Key: "event:1", BugID: "00000000-0000-4000-8000-000000000001", WorkspaceID: "00000000-0000-4000-8000-000000000002", Revision: 1, Cause: bugv1.CauseCreated}
	if ok, err := s.Enqueue(ctx, tr); err != nil || !ok {
		t.Fatalf("queue: %v %v", ok, err)
	}
	if ok, err := s.Enqueue(ctx, tr); err != nil || ok {
		t.Fatalf("duplicate: %v %v", ok, err)
	}
	j, err := s.Claim(ctx, time.Minute)
	if err != nil || j == nil {
		t.Fatalf("claim: %+v %v", j, err)
	}
	due := now.Add(time.Hour)
	r := bugv1.ResultRequest{BugID: tr.BugID, WorkspaceID: tr.WorkspaceID, SourceRevision: 1, EngineGeneration: j.Generation, CalculationID: j.ID, TriggerCause: tr.Cause, Result: bugv1.Result{SourceRevision: 1, NextEvaluationAt: &due, RuleID: "B05"}}
	if err = s.SaveRequest(ctx, *j, r); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	retry, err := s.Claim(ctx, time.Minute)
	if err != nil || retry == nil || retry.ID != j.ID || retry.LeaseToken == j.LeaseToken || retry.Request == nil || retry.Request.CalculationID != r.CalculationID {
		t.Fatalf("recover frozen request: %+v %v", retry, err)
	}
	if err = s.Complete(ctx, *j, r, "result"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("old lease: %v", err)
	}
	if err = s.Complete(ctx, *retry, r, "result"); err != nil {
		t.Fatal(err)
	}
	if j, err = s.Claim(ctx, time.Minute); err != nil || j != nil {
		t.Fatalf("early timer: %+v %v", j, err)
	}
	now = due
	j, err = s.Claim(ctx, time.Minute)
	if err != nil || j == nil || j.Cause != bugv1.CauseDeadline || j.Generation != 2 {
		t.Fatalf("deadline recovery: %+v %v", j, err)
	}
	tr.Key = "scan:1"
	tr.OnlyIfIdle = true
	if ok, err := s.Enqueue(ctx, tr); err != nil || ok {
		t.Fatalf("scan must merge pending timer: %v %v", ok, err)
	}
	tr.Key = "event:2"
	tr.Revision = 2
	tr.Cause = bugv1.CauseDeleted
	tr.OnlyIfIdle = false
	if ok, err := s.Enqueue(ctx, tr); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err = s.SaveRequest(ctx, *j, r); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("superseded timer: %v", err)
	}
	tr.Key = "late:1"
	tr.Revision = 1
	if ok, err := s.Enqueue(ctx, tr); err != nil || ok {
		t.Fatalf("old revision: %v %v", ok, err)
	}
	tr.Revision = 2

	run, err := s.BeginScan(ctx, "", now, "owner-1", time.Minute)
	if err != nil || run == nil {
		t.Fatalf("begin scan: %+v %v", run, err)
	}
	page := bugv1.ScanResponse{ScanAt: run.ScanAt, UpperBound: tr.BugID, NextCursor: tr.BugID, Items: []bugv1.ScanCandidate{{BugID: tr.BugID, WorkspaceID: tr.WorkspaceID, ProgressRevision: 2}}}
	if err = s.CommitScanPage(ctx, *run, page, time.Minute); err != nil {
		t.Fatal(err)
	}
	if other, err := s.BeginScan(ctx, "", now, "owner-2", time.Minute); err != nil || other != nil {
		t.Fatalf("two scan owners: %+v %v", other, err)
	}
	now = now.Add(2 * time.Minute)
	resumed, err := s.BeginScan(ctx, "", now, "owner-2", time.Minute)
	if err != nil || resumed == nil || resumed.Cursor != tr.BugID || resumed.ID != run.ID {
		t.Fatalf("checkpoint recovery: %+v %v", resumed, err)
	}
	if err = s.CommitScanPage(ctx, *run, page, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("lost scan lease: %v", err)
	}
	newBug := "00000000-0000-4000-8000-000000000003"
	expiringPage := bugv1.ScanResponse{ScanAt: resumed.ScanAt, UpperBound: newBug, Items: []bugv1.ScanCandidate{{BugID: newBug, WorkspaceID: tr.WorkspaceID, ProgressRevision: 1}}}
	clockReads := 0
	s.now = func() time.Time {
		clockReads++
		if clockReads == 1 {
			return now
		}
		return now.Add(2 * time.Minute)
	}
	if err = s.CommitScanPage(ctx, *resumed, expiringPage, time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("lease expired while enqueuing page: %v", err)
	}
	s.now = func() time.Time { return now }
	var exists bool
	if err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM bug_progress_subjects WHERE bug_id=$1::uuid)`, newBug).Scan(&exists); err != nil || exists {
		t.Fatalf("expired page jobs must roll back: %v %v", exists, err)
	}
	var savedCursor string
	if err = db.QueryRowContext(ctx, `SELECT cursor FROM bug_progress_scan_runs WHERE id=$1::uuid`, resumed.ID).Scan(&savedCursor); err != nil || savedCursor != resumed.Cursor {
		t.Fatalf("expired page must preserve checkpoint: %s %v", savedCursor, err)
	}
	page.NextCursor = ""
	page.Items = nil
	if err = s.CommitScanPage(ctx, *resumed, page, time.Minute); err != nil {
		t.Fatal(err)
	}
}
