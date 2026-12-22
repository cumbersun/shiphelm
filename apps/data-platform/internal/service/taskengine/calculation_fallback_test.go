package taskengine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRecoveredAIResultReadFailureCompletesWithFailureMarkers(t *testing.T) {
	const (
		workspaceID   = "11111111-1111-4111-8111-111111111111"
		workItemID    = "22222222-2222-4222-8222-222222222222"
		requirementID = "33333333-3333-4333-8333-333333333333"
		jobID         = "44444444-4444-4444-8444-444444444444"
		aiJobID       = "55555555-5555-4555-8555-555555555555"
		assigneeID    = "66666666-6666-4666-8666-666666666666"
		resultID      = "77777777-7777-4777-8777-777777777777"
	)
	now := time.Date(2026, 9, 14, 3, 0, 0, 0, time.UTC)
	plannedStart := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	plannedEnd := time.Date(2026, 9, 8, 23, 59, 59, 0, time.UTC)
	var received backendclient.ResultRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/context":
			_ = json.NewEncoder(w).Encode(backendclient.WorkItemContext{
				WorkspaceID: workspaceID, WorkItemID: workItemID, RequirementID: requirementID,
				AssigneeUserID: assigneeID, Status: "pending", PlannedStartAt: &plannedStart,
				PlannedEndAt: &plannedEnd, FetchedAt: now,
			})
		case r.Method == http.MethodPut && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/result":
			if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
				t.Errorf("decode result request: %v", err)
			}
			_ = json.NewEncoder(w).Encode(backendclient.ResultResponse{ResultID: resultID, EngineGeneration: 5})
		default:
			t.Errorf("unexpected downstream call %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	backend, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := taskenginestore.NewStore(database, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{
		store: store, backend: backend, rules: NewRuleEngine("task-progress-rules.v1"),
		leaseDuration: time.Minute, maxAttempts: 8, now: func() time.Time { return now },
	}

	mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET state='READY'.*AI_RESULT_READ_FAILED`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}).
			AddRow(jobID, workspaceID, workItemID, requirementID, "COMMENT_CALCULATION", "", "WORK_ITEM_COMMENT_CHANGED", "CREATED", "comment-1", 1, aiJobID, 5, nil, "PARTIAL_AI_FAILED", "", 8))
	mock.ExpectExec(`UPDATE task_progress_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects`).
		WithArgs(workspaceID, workItemID).
		WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(5))
	mock.ExpectQuery(`SELECT semantic_hash FROM task_progress_executions`).
		WithArgs(workspaceID, workItemID).
		WillReturnRows(sqlmock.NewRows([]string{"semantic_hash"}))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE task_progress_jobs SET state='SUCCEEDED'`).
		WithArgs(jobID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO task_progress_executions`).
		WithArgs(jobID, workspaceID, workItemID, int64(5), sqlmock.AnyArg(), resultID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	worked, err := service.RunOneCalculation(context.Background(), "worker-1")
	if !worked || err != nil {
		t.Fatalf("worked=%t error=%v", worked, err)
	}
	if received.ContextCompleteness != "PARTIAL_AI_FAILED" || received.AIPluginStatus != "FAILED" {
		t.Fatalf("failure markers = completeness %q, AI status %q", received.ContextCompleteness, received.AIPluginStatus)
	}
	if got := received.ContextFetchedAt.Format(time.RFC3339); got != "2026-09-14T11:00:00+08:00" {
		t.Fatalf("context fetched at = %s", got)
	}
	if got := received.EvaluatedAt.Format(time.RFC3339); got != "2026-09-14T11:00:00+08:00" {
		t.Fatalf("evaluated at = %s", got)
	}
	if received.AIResultID != "" || received.AIJobID != "" || received.AIAttemptID != "" {
		t.Fatalf("failed AI references must not be presented as used: result=%q job=%q attempt=%q", received.AIResultID, received.AIJobID, received.AIAttemptID)
	}
	if received.Result.RuleID != "R10" || received.Result.ResultType != "ACTION_REQUIRED" || received.Result.Urgency != "RED" {
		t.Fatalf("fixed-rule result = %+v", received.Result)
	}
	if received.AbeeComment.ShouldWrite || received.AbeeComment.Reason != "NOT_REQUIRED" {
		t.Fatalf("non-daily Abee intent = %+v", received.AbeeComment)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
