package taskengine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestCalculationKindKeepsAIOutOfFieldAndDeleteJobs(t *testing.T) {
	t.Parallel()
	field := taskenginev1.Event{TriggerType: taskenginev1.TriggerWorkItemFieldChanged}
	if kind, state := calculationKind(field); kind != "FIELD_CALCULATION" || state != StateReady || needsAI(field) {
		t.Fatalf("field kind=%q state=%q needsAI=%t", kind, state, needsAI(field))
	}
	deleted := taskenginev1.Event{TriggerType: taskenginev1.TriggerWorkItemCommentChanged, Operation: taskenginev1.OperationDeleted, Comment: &taskenginev1.CommentRef{}}
	if kind, state := calculationKind(deleted); kind != "DELETE_CLEANUP_CALCULATION" || state != StateReady || needsAI(deleted) {
		t.Fatalf("delete kind=%q state=%q needsAI=%t", kind, state, needsAI(deleted))
	}
	updated := deleted
	updated.Operation = taskenginev1.OperationUpdated
	if kind, state := calculationKind(updated); kind != "COMMENT_CALCULATION" || state != StateWaitingAIResult || !needsAI(updated) {
		t.Fatalf("comment kind=%q state=%q needsAI=%t", kind, state, needsAI(updated))
	}
	manual := taskenginev1.Event{TriggerType: taskenginev1.TriggerManualReplay}
	if kind, state := calculationKind(manual); kind != "MANUAL_REPLAY_CALCULATION" || state != StateReady || needsAI(manual) {
		t.Fatalf("manual kind=%q state=%q needsAI=%t", kind, state, needsAI(manual))
	}
}

func TestQueueCommentAnalysisRollsBackOnDatabaseFailure(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	job := CalculationJob{ID: "44444444-4444-4444-8444-444444444444", WorkspaceID: "11111111-1111-4111-8111-111111111111", WorkItemID: "22222222-2222-4222-8222-222222222222", EngineGeneration: 1}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects.*FOR UPDATE`).WithArgs(job.WorkspaceID, job.WorkItemID).
		WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(int64(1)))
	mock.ExpectQuery(`SELECT state, COALESCE\(ai_job_id::text, ''\) FROM task_progress_jobs`).WithArgs(job.ID).
		WillReturnRows(sqlmock.NewRows([]string{"state", "ai_job_id"}).AddRow(StateRunning, ""))
	mock.ExpectQuery(`SELECT last_called_at FROM task_progress_ai_cooldowns`).WithArgs(job.WorkspaceID, job.WorkItemID).
		WillReturnError(errors.New("cooldown unavailable"))
	mock.ExpectRollback()
	queued, err := store.QueueCommentAnalysis(context.Background(), job, "comment-1", 1)
	if queued || err == nil {
		t.Fatalf("queued=%t error=%v", queued, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSkipAIJobRechecksReattachedDailyTarget(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	job := AIJob{ID: "55555555-5555-4555-8555-555555555555", WorkspaceID: "11111111-1111-4111-8111-111111111111"}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT state FROM task_progress_ai_jobs.*FOR UPDATE`).WithArgs(job.ID).
		WillReturnRows(sqlmock.NewRows([]string{"state"}).AddRow(StateRunning))
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs(job.WorkspaceID, job.ID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='READY'`).WithArgs(job.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.SkipAIJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteSupersededAIJobRetriesReattachedDailyTarget(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	job := AIJob{ID: "55555555-5555-4555-8555-555555555555", WorkspaceID: "11111111-1111-4111-8111-111111111111", WorkItemID: "22222222-2222-4222-8222-222222222222", AnalysisScope: "WORK_ITEM"}
	attempt := Attempt{ID: "66666666-6666-4666-8666-666666666666", AIJobID: job.ID, AttemptNo: 1, Status: StateSkippedSuperseded, StartedAt: time.Now(), FinishedAt: time.Now()}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT state FROM task_progress_ai_jobs.*FOR UPDATE`).WithArgs(job.ID).
		WillReturnRows(sqlmock.NewRows([]string{"state"}).AddRow(StateRunning))
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs(job.WorkspaceID, job.ID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(`INSERT INTO task_progress_ai_attempts`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO task_progress_ai_cooldowns`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='WAITING_AI_COOLDOWN'`).WithArgs(sqlmock.AnyArg(), attempt.ID, job.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.CompleteSupersededAIJob(context.Background(), job, attempt); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCalculationAIResultsUsesOnlyValidCommentAnalysis(t *testing.T) {
	for _, test := range []struct {
		name           string
		job            CalculationJob
		previousAI     string
		lookupPrevious bool
		wantRows       int
	}{
		{name: "current comment AI", job: CalculationJob{AIJobID: "11111111-1111-4111-8111-111111111111", WorkItemID: "work-1", EngineGeneration: 3}, wantRows: 1},
		{name: "first daily scan with no comments uses fields only", job: CalculationJob{JobType: "DAILY_CALCULATION", WorkspaceID: "space-1", WorkItemID: "work-1", EngineGeneration: 1}},
		{name: "first daily scan uses attached comment AI", job: CalculationJob{JobType: "DAILY_CALCULATION", AIJobID: "11111111-1111-4111-8111-111111111111", WorkItemID: "work-1", EngineGeneration: 1}, wantRows: 1},
		{name: "field calculation uses newly discovered comment AI", job: CalculationJob{JobType: "FIELD_CALCULATION", AIJobID: "11111111-1111-4111-8111-111111111111", WorkItemID: "work-1", EngineGeneration: 2}, wantRows: 1},
		{name: "daily reuses valid comment analysis across recalculations", job: CalculationJob{JobType: "DAILY_CALCULATION", WorkspaceID: "space-1", WorkItemID: "work-1", EngineGeneration: 7}, previousAI: "22222222-2222-4222-8222-222222222222", lookupPrevious: true, wantRows: 1},
		{name: "next daily reuses first daily's comment analysis", job: CalculationJob{JobType: "DAILY_CALCULATION", WorkspaceID: "space-1", WorkItemID: "work-1", EngineGeneration: 2}, previousAI: "22222222-2222-4222-8222-222222222222", lookupPrevious: true, wantRows: 1},
		{name: "manual reuses valid comment analysis", job: CalculationJob{JobType: "MANUAL_REPLAY_CALCULATION", WorkspaceID: "space-1", WorkItemID: "work-1", EngineGeneration: 4}, previousAI: "22222222-2222-4222-8222-222222222222", lookupPrevious: true, wantRows: 1},
		{name: "daily after business change has no valid analysis", job: CalculationJob{JobType: "DAILY_CALCULATION", WorkspaceID: "space-1", WorkItemID: "work-1", EngineGeneration: 4}, lookupPrevious: true},
		{name: "field change never reads historical AI", job: CalculationJob{JobType: "FIELD_CALCULATION", EngineGeneration: 4}},
		{name: "comment deletion never reads historical AI", job: CalculationJob{JobType: "DELETE_CLEANUP_CALCULATION", EngineGeneration: 4}},
		{name: "comment without own AI never revives history", job: CalculationJob{JobType: "COMMENT_CALCULATION", EngineGeneration: 4}},
	} {
		t.Run(test.name, func(t *testing.T) {
			database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			store, err := NewStore(database, 30*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			aiJobID := test.job.AIJobID
			if test.lookupPrevious {
				rows := sqlmock.NewRows([]string{"ai_job_id"})
				if test.previousAI != "" {
					rows.AddRow(test.previousAI)
				}
				mock.ExpectQuery(`(?s)SELECT ai_job_id::text FROM \(.*engine_generation < \$3.*job_type NOT IN.*OR ai_job_id IS NOT NULL.*ORDER BY engine_generation DESC LIMIT 1.*job_type IN.*'DAILY_CALCULATION'.*state='SUCCEEDED'`).
					WithArgs(test.job.WorkspaceID, test.job.WorkItemID, test.job.EngineGeneration).WillReturnRows(rows)
				aiJobID = test.previousAI
			}
			if aiJobID != "" {
				mock.ExpectQuery(`(?s)FROM task_progress_ai_results result.*result.work_item_id=\$2::uuid.*affectedWorkItemIds.*\? \$3`).
					WithArgs(aiJobID, test.job.WorkItemID, test.job.WorkItemID).
					WillReturnRows(sqlmock.NewRows([]string{"id", "ai_job_id", "attempt_id", "analysis_scope", "work_item_id", "requirement_id", "target_comment_id", "target_comment_revision", "indicators_json", "evaluated_at"}).
						AddRow("result-1", aiJobID, "attempt-1", "WORK_ITEM", "work-1", "req-1", "comment-1", int64(1), []byte(`{"schemaVersion":"ai-context.v1"}`), time.Now()))
			}
			results, err := store.CalculationAIResults(context.Background(), test.job)
			if err != nil {
				t.Fatalf("CalculationAIResults() error = %v", err)
			}
			if len(results) != test.wantRows {
				t.Fatalf("results = %#v", results)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestClaimCalculationRecoversDeadAIResultReadForFixedRuleFallback(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET state='READY'.*state='DEAD'.*last_error_code='AI_RESULT_READ_FAILED'.*context_completeness.*PARTIAL_AI_FAILED`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}).
			AddRow("44444444-4444-4444-8444-444444444444", "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", "COMMENT_CALCULATION", "", "WORK_ITEM_COMMENT_CHANGED", "CREATED", "comment-1", 1, "55555555-5555-4555-8555-555555555555", 5, nil, "PARTIAL_AI_FAILED", "", 8))
	mock.ExpectExec(`UPDATE task_progress_jobs SET state='RUNNING'`).
		WithArgs("worker-1", int64(time.Minute/time.Millisecond), "44444444-4444-4444-8444-444444444444").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	job, err := store.ClaimCalculation(context.Background(), "worker-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if job == nil || job.ContextCompleteness != "PARTIAL_AI_FAILED" || job.AttemptCount != 8 {
		t.Fatalf("recovered job = %+v", job)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestClaimCalculationRequeuesLegacyNotAffectedJobsWithoutIrrelevantAI(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET state='READY'.*ai_job_id=CASE.*state='SKIPPED_NOT_AFFECTED'.*THEN NULL.*WHERE.*state='SKIPPED_NOT_AFFECTED'.*task_progress_subjects.*latest_generation=task_progress_jobs.engine_generation.*active_job_id=task_progress_jobs.id`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}))
	mock.ExpectCommit()

	job, err := store.ClaimCalculation(context.Background(), "worker-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if job != nil {
		t.Fatalf("claimed job = %+v, want nil after recovery-only scan", job)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCalculationReadinessReflectsExistingAIJobTerminalState(t *testing.T) {
	t.Parallel()

	state, completeness := calculationReadiness(StateWaitingAIResult, StateSucceeded)
	if state != StateReady || completeness != "COMPLETE" {
		t.Fatalf("succeeded AI state=%q completeness=%q", state, completeness)
	}
	state, completeness = calculationReadiness(StateWaitingAIResult, StateFailed)
	if state != StateReady || completeness != "PARTIAL_AI_FAILED" {
		t.Fatalf("failed AI state=%q completeness=%q", state, completeness)
	}
	state, completeness = calculationReadiness(StateWaitingAIResult, StateWaitingAICooldown)
	if state != StateWaitingAIResult || completeness != "COMPLETE" {
		t.Fatalf("pending AI state=%q completeness=%q", state, completeness)
	}
}

func TestNewStoreRequiresDatabaseAndCooldown(t *testing.T) {
	t.Parallel()
	if _, err := NewStore(nil, time.Minute); err == nil {
		t.Fatal("expected nil database error")
	}
	database, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := NewStore(database, 0); err == nil {
		t.Fatal("expected cooldown error")
	}
}

func TestMigrationContainsDurableStateAndClaimIndexes(t *testing.T) {
	t.Parallel()
	path := filepath.Join("..", "..", "..", "..", "..", "sql", "migrations", "add_task_progress_jobs.sql")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateMigration(data); err != nil {
		t.Fatal(err)
	}
}

func TestTraceIDExtractsW3CTraceparent(t *testing.T) {
	t.Parallel()
	got := TraceID("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	if got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("trace ID = %q", got)
	}
}

func TestCompleteRequirementAIJobQueuesEveryCalculationAndOnlyActivatesAffectedTargets(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	job := AIJob{ID: "11111111-1111-4111-8111-111111111111", AnalysisScope: "REQUIREMENT"}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE task_progress_ai_jobs SET state='SUCCEEDED'")).
		WithArgs("", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)UPDATE task_progress_ai_job_targets SET target_state=.*work_item_id::text=ANY\(\$2::text\[\]\)`).
		WithArgs(job.ID, `{"work-1"}`).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET.*state='READY'.*ai_job_id=CASE WHEN work_item_id::text=ANY\(\$2::text\[\]\) THEN \$3::uuid ELSE NULL END`).
		WithArgs(job.ID, `{"work-1"}`, job.ID).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	if err := store.CompleteAIJob(context.Background(), job, StoredAIResult{}, nil, []string{"work-1"}); err != nil {
		t.Fatalf("CompleteAIJob() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteReusableAIJobRelinksCalculationToResultSource(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := NewStore(database, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	job := AIJob{ID: "11111111-1111-4111-8111-111111111111", AnalysisScope: "WORK_ITEM"}
	reusable := StoredAIResult{AIJobID: "22222222-2222-4222-8222-222222222222"}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE task_progress_ai_jobs SET state='SUCCEEDED'")).
		WithArgs("", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET state='READY', ai_job_id=\$2::uuid.*WHERE ai_job_id=\$1::uuid`).
		WithArgs(job.ID, reusable.AIJobID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE task_progress_ai_job_targets SET target_state='ACTIVE'`).
		WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := store.CompleteReusableAIJob(context.Background(), job, reusable, []string{"work-1"}); err != nil {
		t.Fatalf("CompleteReusableAIJob() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStoredAIResultAffectsLateRequirementTarget(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	mock.ExpectBegin()
	tx, err := database.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT COALESCE\(\(indicators_json->'affectedWorkItemIds'\) \? \$2, FALSE\)`).
		WithArgs("ai-1", "work-2").WillReturnRows(sqlmock.NewRows([]string{"affected"}).AddRow(false))
	affected, err := storedAIResultAffectsWorkItem(context.Background(), tx, "ai-1", "work-2")
	if err != nil {
		t.Fatalf("storedAIResultAffectsWorkItem() error = %v", err)
	}
	if affected {
		t.Fatal("late target unexpectedly affected")
	}
	mock.ExpectRollback()
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
