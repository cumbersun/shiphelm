package taskengine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"github.com/DATA-DOG/go-sqlmock"
)

func TestRequirementWithoutEligibleCandidatesIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/task-progress/requirements/req-1/context" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"requirement":{"requirementId":"req-1"},"comments":[],"candidateWorkItems":[]}`))
	}))
	defer server.Close()
	client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{backend: client}
	_, _, _, _, err = service.latestAIInput(context.Background(), taskenginestore.AIJob{AnalysisScope: "REQUIREMENT", RequirementID: "req-1", CommentID: "comment-1", CommentRevision: 1})
	if !errors.Is(err, backendclient.ErrTaskProgressTargetUnavailable) {
		t.Fatalf("error=%v", err)
	}
}

func TestUnavailableCalculationIsDiscardedWithoutAIOrResultWrite(t *testing.T) {
	service, mock := unavailableTargetService(t)
	mock.ExpectExec(`UPDATE task_progress_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}).
			AddRow("job-1", "space-1", "bug-1", "req-1", "FIELD_CALCULATION", "event-1", "WORK_ITEM_FIELD_CHANGED", "NONE", "", 0, "", 1, nil, "COMPLETE", "", 0))
	mock.ExpectExec(`UPDATE task_progress_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects`).WithArgs("space-1", "bug-1").WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(1))
	mock.ExpectExec(`(?s)WITH skipped AS.*UPDATE task_progress_jobs SET state='SKIPPED_TARGET_UNAVAILABLE'.*UPDATE task_progress_job_events`).WithArgs("job-1").WillReturnResult(sqlmock.NewResult(0, 1))
	worked, err := service.RunOneCalculation(context.Background(), "worker-1")
	if !worked || err != nil {
		t.Fatalf("worked=%t error=%v", worked, err)
	}
}

func TestUnavailableAIJobIsDiscardedBeforeProviderCall(t *testing.T) {
	service, mock := unavailableTargetService(t)
	mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text.*FROM task_progress_ai_jobs`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "analysis_scope", "ai_job_type", "comment_id", "comment_revision", "engine_generation", "traceparent", "attempt_no"}).
			AddRow("ai-1", "space-1", "bug-1", "req-1", "WORK_ITEM", "WORK_ITEM_COMMENT_AI", "comment-1", 1, 1, "", 1))
	mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs("space-1", "ai-1").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='SKIPPED_TARGET_UNAVAILABLE'`).WithArgs("ai-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE task_progress_ai_job_targets SET target_state='SKIPPED_TARGET_UNAVAILABLE'`).WithArgs("ai-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)WITH skipped AS.*UPDATE task_progress_jobs SET state='SKIPPED_TARGET_UNAVAILABLE'.*UPDATE task_progress_job_events`).WithArgs("ai-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	worked, err := service.RunOneAI(context.Background(), "worker-1")
	if !worked || err != nil {
		t.Fatalf("worked=%t error=%v", worked, err)
	}
	if service.aiPermits.(*fakeAIPermits).released != 1 {
		t.Fatal("terminal AI job did not release permit")
	}
}

func unavailableTargetService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
	})
	store, err := taskenginestore.NewStore(db, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/internal/v1/task-progress/work-items/bug-1/context" {
			t.Errorf("unexpected downstream call %s %s", r.Method, r.URL)
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"message":"task progress work item not found","data":null}`))
	}))
	t.Cleanup(server.Close)
	client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return &Service{aiPermits: &fakeAIPermits{acquired: true}, store: store, backend: client, leaseDuration: time.Minute, maxAttempts: 8}, mock
}
