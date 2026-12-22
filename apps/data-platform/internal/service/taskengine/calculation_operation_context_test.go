package taskengine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"

	"github.com/DATA-DOG/go-sqlmock"
)

// Pre-release context captured on 2026-10-14. Keep plannedStartAt omitted,
// rather than encoding a client struct that would supply an explicit null.
const preReleaseOperationContextJSON = `{
    "workspaceId": "96db050c-e893-4e76-89d2-41554ed2da69",
    "timezone": "Asia/Shanghai",
    "workItemId": "2dba5fe7-47d8-51dd-9f5b-b22dd43caf1a",
    "title": "线上验收",
    "description": "",
    "createdAt": "2026-10-14T03:24:16.111339Z",
    "assigneeUserId": "6d2a0048-4ebd-4b9f-a4a1-ec35c729b855",
    "status": "pending",
    "taskKind": "operation",
    "priority": "P2",
    "plannedEndAt": "2026-10-15T15:59:59Z",
    "hasFinalArtifact": false,
    "requirementId": "e57fcbf4-471a-4b2c-9f52-1fbbfa12747d",
    "requirementNodeId": "bc470a55-596d-459f-8de2-3e2d7aeb4774",
    "requirementNodeName": "生产发布",
    "requirement": {
        "requirementId": "e57fcbf4-471a-4b2c-9f52-1fbbfa12747d",
        "title": "测试排期",
        "description": "<p><strong>背景</strong></p><ul><li>原始需求：</li><li>要解决的问题：</li></ul><p><strong>初步方案</strong></p><ul><li>计划怎么解决：（1～2 句话）</li></ul>",
        "status": "ACTIVE",
        "priority": "P2",
        "projectId": "fa223026-a3d4-462f-b6fd-f01304afac18",
        "projectName": "31"
    },
    "workItemComments": [],
    "requirementComments": [],
    "evidenceCommentIds": null,
    "isCurrentAssignee": false,
    "workItemUpdatedAt": "2026-10-14T09:27:27.215741Z",
    "fetchedAt": "2026-10-14T09:58:05.524125284Z"
}`

func TestRunOneCalculationPreReleaseOperationContextJSON(t *testing.T) {
	const (
		workspaceID   = "96db050c-e893-4e76-89d2-41554ed2da69"
		workItemID    = "2dba5fe7-47d8-51dd-9f5b-b22dd43caf1a"
		requirementID = "e57fcbf4-471a-4b2c-9f52-1fbbfa12747d"
		jobID         = "a3fea029-2454-4f76-a24a-a323abe1c827"
		resultID      = "99999999-9999-4999-8999-999999999999"
		generation    = int64(13)
	)
	// Evaluate after the captured context's fetchedAt, on the same Shanghai day
	// as the reported 17:27 calculation.
	now := time.Date(2026, 10, 14, 9, 58, 6, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		contextJSON string
		wantRule    string
		wantType    string
		wantAction  string
		wantText    string
		wantReason  string
	}{
		{
			name:        "original JSON with omitted plannedStartAt uses deadline only",
			contextJSON: preReleaseOperationContextJSON,
			wantRule:    "R12", wantType: "ACTION_REQUIRED", wantAction: "FINISH_TOMORROW",
			wantText: "请确保明天前完成任务", wantReason: "任务将于明天截止",
		},
		{
			name:        "missing taskKind reproduces reported R07",
			contextJSON: strings.Replace(preReleaseOperationContextJSON, "    \"taskKind\": \"operation\",\n", "", 1),
			wantRule:    "R07", wantType: "SCHEDULE_MISSING", wantAction: "ADD_SCHEDULE",
			wantText: "请补充任务开始和截止时间", wantReason: "任务尚未完整排期",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			written := make(chan backendclient.ResultRequest, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/context":
					_, _ = w.Write([]byte(tc.contextJSON))
				case r.Method == http.MethodPut && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/result":
					var request backendclient.ResultRequest
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Errorf("decode result request: %v", err)
						http.Error(w, "invalid result", http.StatusBadRequest)
						return
					}
					written <- request
					_ = json.NewEncoder(w).Encode(backendclient.ResultResponse{ResultID: resultID, EngineGeneration: generation})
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
			mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}).
					AddRow(jobID, workspaceID, workItemID, requirementID, "FIELD_CALCULATION", "", "WORK_ITEM_FIELD_CHANGED", "NONE", "", 0, "", generation, nil, "COMPLETE", "", 0))
			mock.ExpectExec(`UPDATE task_progress_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects`).WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(generation))
			mock.ExpectQuery(`SELECT job.created_at FROM task_progress_executions`).WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now.Add(-time.Hour)))
			mock.ExpectQuery(`SELECT semantic_hash FROM task_progress_executions`).WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"semantic_hash"}))
			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE task_progress_jobs SET state='SUCCEEDED'`).WithArgs(jobID).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO task_progress_executions`).
				WithArgs(jobID, workspaceID, workItemID, generation, sqlmock.AnyArg(), resultID).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			worked, err := service.RunOneCalculation(context.Background(), "worker-1")
			if err != nil || !worked {
				t.Fatalf("worked=%t error=%v", worked, err)
			}
			var received backendclient.ResultRequest
			select {
			case received = <-written:
			default:
				t.Fatal("calculation did not write a result to Backend")
			}
			result := received.Result
			if result.RuleID != tc.wantRule || result.ResultType != tc.wantType || result.Urgency != "YELLOW" || !result.ActionRequired || result.ActionCode != tc.wantAction || result.ActionText != tc.wantText || result.ReasonText != tc.wantReason {
				t.Fatalf("result from context JSON = %+v", result)
			}
			if received.WorkspaceID != workspaceID || received.WorkItemID != workItemID || received.RequirementID != requirementID || received.CalculationID != jobID || received.EngineGeneration != generation {
				t.Fatalf("result target/generation = %+v", received)
			}
			if !received.EvaluatedAt.Equal(now) || received.ContextCompleteness != "COMPLETE" || received.AIPluginStatus != "NOT_APPLICABLE" || received.AIJobID != "" || received.AIResultID != "" || received.AbeeComment.ShouldWrite {
				t.Fatalf("field calculation unexpectedly used AI or wrote an Abee comment: %+v", received)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			t.Logf("rule=%s result=%s urgency=%s action=%s recommendation=%s", result.RuleID, result.ResultType, result.Urgency, result.ActionCode, result.ActionText)
		})
	}
}
