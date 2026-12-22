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

func TestLatestIncrementalComment(t *testing.T) {
	baseline := time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)
	older := backendclient.Comment{CommentID: "old", CommentRevision: 1, CreatedAt: baseline.Add(-time.Hour), UpdatedAt: baseline.Add(-time.Hour)}
	newer := backendclient.Comment{CommentID: "new", CommentRevision: 1, CreatedAt: baseline.Add(time.Minute), UpdatedAt: baseline.Add(time.Minute)}
	edited := backendclient.Comment{CommentID: "edited", CommentRevision: 2, CreatedAt: baseline.Add(-time.Hour), UpdatedAt: baseline.Add(2 * time.Minute)}

	for _, testCase := range []struct {
		name     string
		context  backendclient.WorkItemContext
		boundary *time.Time
		wantID   string
	}{
		{name: "initial calculation treats current comments as delta", context: backendclient.WorkItemContext{WorkItemComments: []backendclient.Comment{older, newer}}, wantID: "new"},
		{name: "initial calculation treats requirement comments as delta", context: backendclient.WorkItemContext{RequirementComments: []backendclient.Comment{newer}}, wantID: "new"},
		{name: "requirement comment alone triggers work-item analysis", context: backendclient.WorkItemContext{WorkItemComments: []backendclient.Comment{older}, RequirementComments: []backendclient.Comment{newer}}, boundary: &baseline, wantID: "new"},
		{name: "latest comment across both sources wins", context: backendclient.WorkItemContext{WorkItemComments: []backendclient.Comment{newer}, RequirementComments: []backendclient.Comment{edited}}, boundary: &baseline, wantID: "edited"},
		{name: "edited comment is a delta", context: backendclient.WorkItemContext{WorkItemComments: []backendclient.Comment{newer, edited}}, boundary: &baseline, wantID: "edited"},
		{name: "edited requirement comment is a delta", context: backendclient.WorkItemContext{WorkItemComments: []backendclient.Comment{newer}, RequirementComments: []backendclient.Comment{edited}}, boundary: &baseline, wantID: "edited"},
		{name: "unchanged requirement comment is not a delta", context: backendclient.WorkItemContext{RequirementComments: []backendclient.Comment{older}}, boundary: &baseline},
		{name: "unchanged comments are not a delta", context: backendclient.WorkItemContext{WorkItemComments: []backendclient.Comment{older}}, boundary: &baseline},
		{name: "no comments", context: backendclient.WorkItemContext{}, wantID: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			got := latestIncrementalComment(testCase.context, testCase.boundary)
			if got.CommentID != testCase.wantID {
				t.Fatalf("latestIncrementalComment() = %q, want %q", got.CommentID, testCase.wantID)
			}
		})
	}
}

func TestWorkItemAIInputTargetsIncrementalRequirementComment(t *testing.T) {
	const (
		workspaceID   = "11111111-1111-4111-8111-111111111111"
		workItemID    = "22222222-2222-4222-8222-222222222222"
		requirementID = "33333333-3333-4333-8333-333333333333"
	)
	comment := backendclient.Comment{
		CommentID: "requirement-comment", CommentRevision: 2,
		SourceType: "REQUIREMENT_COMMENT", Content: "测试环境不可用，无法介入测试",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/internal/v1/task-progress/work-items/"+workItemID+"/context" {
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(backendclient.WorkItemContext{
			WorkspaceID: workspaceID, WorkItemID: workItemID, RequirementID: requirementID,
			RequirementComments: []backendclient.Comment{comment},
		})
	}))
	defer server.Close()
	backend, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err := taskenginestore.NewStore(database, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT result.id::text`).WithArgs(workspaceID, workItemID, requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "ai_job_id", "attempt_id", "analysis_scope", "work_item_id", "requirement_id", "comment_id", "comment_revision", "indicators_json", "evaluated_at"}))
	service := &Service{store: store, backend: backend}
	input, target, evidence, workItems, err := service.latestAIInput(context.Background(), taskenginestore.AIJob{
		WorkspaceID: workspaceID, WorkItemID: workItemID, RequirementID: requirementID,
		AnalysisScope: "WORK_ITEM", CommentID: comment.CommentID, CommentRevision: comment.CommentRevision,
	})
	if err != nil || input.TargetComment != comment || input.WorkItem == nil ||
		target.CommentID != comment.CommentID || target.CommentRevision != comment.CommentRevision ||
		len(evidence) != 1 || len(workItems) != 1 {
		t.Fatalf("input=%+v target=%+v evidence=%v workItems=%v err=%v", input, target, evidence, workItems, err)
	}
	if _, ok := evidence[comment.CommentID]; !ok {
		t.Fatalf("requirement comment absent from evidence whitelist: %v", evidence)
	}
	if _, ok := workItems[workItemID]; !ok {
		t.Fatalf("work item absent from affected-work-item whitelist: %v", workItems)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunOneCalculationQueuesNewCommentsBeforeApplyingRules(t *testing.T) {
	const (
		workspaceID   = "11111111-1111-4111-8111-111111111111"
		workItemID    = "22222222-2222-4222-8222-222222222222"
		requirementID = "33333333-3333-4333-8333-333333333333"
		jobID         = "44444444-4444-4444-8444-444444444444"
		aiJobID       = "55555555-5555-4555-8555-555555555555"
	)
	baseline := time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)
	for _, testCase := range []struct {
		name                string
		taskKind            string
		generation          int64
		previous            *time.Time
		workItemComments    []backendclient.Comment
		requirementComments []backendclient.Comment
		wantTarget          string
	}{
		{
			name: "operation daily scan still analyzes comments", taskKind: "operation", generation: 1,
			workItemComments: []backendclient.Comment{{CommentID: "task-old", CommentRevision: 1, CreatedAt: baseline.Add(-time.Minute)}},
			wantTarget:       "task-old",
		},
		{
			name: "first daily scan analyzes current comments", generation: 1,
			workItemComments: []backendclient.Comment{{CommentID: "task-old", CommentRevision: 1, CreatedAt: baseline.Add(-time.Minute)}},
			wantTarget:       "task-old",
		},
		{
			name: "first daily scan analyzes current requirement comments", generation: 1,
			requirementComments: []backendclient.Comment{{CommentID: "requirement-old", CommentRevision: 1, CreatedAt: baseline.Add(-time.Minute)}},
			wantTarget:          "requirement-old",
		},
		{
			name: "later daily scan analyzes comments missed by realtime trigger", generation: 3,
			previous:         &baseline,
			workItemComments: []backendclient.Comment{{CommentID: "task-old", CommentRevision: 1, CreatedAt: baseline.Add(-time.Minute)}, {CommentID: "task-new", CommentRevision: 1, CreatedAt: baseline.Add(time.Minute)}},
			wantTarget:       "task-new",
		},
		{
			name: "later daily scan analyzes requirement comments missed by realtime trigger", generation: 3,
			previous:            &baseline,
			requirementComments: []backendclient.Comment{{CommentID: "requirement-old", CommentRevision: 1, CreatedAt: baseline.Add(-time.Minute)}, {CommentID: "requirement-new", CommentRevision: 1, CreatedAt: baseline.Add(time.Minute)}},
			wantTarget:          "requirement-new",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			resultWrites := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/context" {
					_ = json.NewEncoder(w).Encode(backendclient.WorkItemContext{
						WorkspaceID: workspaceID, WorkItemID: workItemID, RequirementID: requirementID,
						Status: "pending", TaskKind: testCase.taskKind, WorkItemComments: testCase.workItemComments, RequirementComments: testCase.requirementComments,
						FetchedAt: baseline.Add(2 * time.Minute),
					})
					return
				}
				resultWrites++
				http.Error(w, "rules ran before comment analysis", http.StatusBadRequest)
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
			store, err := taskenginestore.NewStore(database, 5*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			service := &Service{store: store, backend: backend, rules: NewRuleEngine("task-progress-rules.v1"), leaseDuration: time.Minute, maxAttempts: 8}

			mock.ExpectExec(`UPDATE task_progress_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}).
					AddRow(jobID, workspaceID, workItemID, requirementID, "DAILY_CALCULATION", "", "DAILY_SCAN", "NONE", "", 0, "", testCase.generation, "2026-09-17", "COMPLETE", "", 0))
			mock.ExpectExec(`UPDATE task_progress_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects`).WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(testCase.generation))
			boundaryRows := sqlmock.NewRows([]string{"created_at"})
			if testCase.previous != nil {
				boundaryRows.AddRow(*testCase.previous)
			}
			mock.ExpectQuery(`SELECT job.created_at FROM task_progress_executions`).WithArgs(workspaceID, workItemID).WillReturnRows(boundaryRows)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects.*FOR UPDATE`).WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(testCase.generation))
			mock.ExpectQuery(`SELECT state, COALESCE\(ai_job_id::text, ''\) FROM task_progress_jobs`).WithArgs(jobID).
				WillReturnRows(sqlmock.NewRows([]string{"state", "ai_job_id"}).AddRow("RUNNING", ""))
			mock.ExpectQuery(`SELECT last_called_at FROM task_progress_ai_cooldowns`).WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"last_called_at"}))
			mock.ExpectQuery(`INSERT INTO task_progress_ai_jobs`).WithArgs(sqlmock.AnyArg(), workspaceID, workItemID, requirementID,
				testCase.wantTarget, int64(1), testCase.generation, "READY", sqlmock.AnyArg(), "").
				WillReturnRows(sqlmock.NewRows([]string{"id", "state"}).AddRow(aiJobID, "READY"))
			mock.ExpectExec(`INSERT INTO task_progress_ai_job_targets`).WithArgs(aiJobID, workItemID, requirementID, "WAITING", testCase.generation).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE task_progress_jobs SET state=\$1, ai_job_id=\$2::uuid`).WithArgs("WAITING_AI_RESULT", aiJobID, jobID).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			worked, err := service.RunOneCalculation(context.Background(), "worker-1")
			if !worked || err != nil || resultWrites != 0 {
				t.Fatalf("worked=%t error=%v resultWrites=%d", worked, err, resultWrites)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
