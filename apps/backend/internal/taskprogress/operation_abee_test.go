package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPutResultOperationSuppressesAbeeWithoutDroppingCalculation(t *testing.T) {
	for _, tc := range []struct {
		name          string
		kind          string
		trigger       string
		urgency       string
		requestedAbee bool
		wantAbee      bool
		withoutWorker bool
		wantError     bool
	}{
		{name: "operation daily red", kind: "operation", trigger: TriggerDailyScan, urgency: "RED"},
		{name: "operation daily yellow", kind: "operation", trigger: TriggerDailyScan, urgency: "YELLOW"},
		{name: "operation daily green", kind: "operation", trigger: TriggerDailyScan, urgency: "GREEN"},
		{name: "old producer daily true is suppressed", kind: "operation", trigger: TriggerDailyScan, urgency: "RED", requestedAbee: true},
		{name: "operation needs no comment worker", kind: "operation", trigger: TriggerDailyScan, urgency: "RED", requestedAbee: true, withoutWorker: true},
		{name: "old producer comment true is suppressed", kind: "operation", trigger: TriggerWorkItemCommentChanged, urgency: "RED", requestedAbee: true},
		{name: "operation field", kind: "operation", trigger: TriggerWorkItemFieldChanged, urgency: "RED"},
		{name: "operation replay", kind: "operation", trigger: TriggerManualReplay, urgency: "RED"},
		{name: "delivery daily still writes", kind: "delivery", trigger: TriggerDailyScan, urgency: "RED", requestedAbee: true, wantAbee: true},
		{name: "legacy kind daily still writes", trigger: TriggerDailyScan, urgency: "YELLOW", requestedAbee: true, wantAbee: true},
		{name: "delivery green does not write", kind: "delivery", trigger: TriggerDailyScan, urgency: "GREEN"},
		{name: "delivery red cannot omit comment", kind: "delivery", trigger: TriggerDailyScan, urgency: "RED", wantError: true},
		{name: "legacy red cannot omit comment", trigger: TriggerDailyScan, urgency: "RED", wantError: true},
		{name: "delivery green cannot request comment", kind: "delivery", trigger: TriggerDailyScan, urgency: "GREEN", requestedAbee: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			worker := NewAbeeWorker(db, nil)
			service := NewService(db, nil)
			if !tc.withoutWorker {
				service.SetWorkers(nil, worker)
			}
			request := validResultRequest()
			request.TriggerType = tc.trigger
			if tc.trigger == TriggerDailyScan {
				request.TriggerLocalDate = "2026-10-20"
			}
			request.Result.Urgency = tc.urgency
			request.Result.ActionRequired = tc.urgency != "GREEN"
			request.AbeeComment = AbeeCommentIntent{ShouldWrite: tc.requestedAbee, Reason: "DAILY_SCAN_ACTION_REQUIRED"}
			mock.ExpectQuery(`(?s)SELECT wi.id::text AS work_item_id.*FROM work_items wi`).WithArgs("work-1").
				WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "workspace_id", "assignee_user_id", "status", "task_kind"}).
					AddRow("work-1", "space-1", "user-1", "in_progress", tc.kind))
			if !tc.wantError {
				expected := request
				projectionStatus := "NOT_REQUIRED"
				if tc.wantAbee {
					projectionStatus = "PENDING"
				}
				if tc.kind == "operation" {
					expected.AbeeComment = AbeeCommentIntent{ShouldWrite: false, Reason: "OPERATION_TASK_NOT_REQUIRED"}
				}
				resultJSON, err := json.Marshal(expected.Result)
				if err != nil {
					t.Fatal(err)
				}
				requestHash, err := resultRequestHash(request)
				if err != nil {
					t.Fatal(err)
				}
				mock.ExpectBegin()
				mock.ExpectQuery(`(?s)SELECT result_id::text AS result_id.*FROM task_progress_current`).WithArgs("work-1").
					WillReturnRows(sqlmock.NewRows([]string{"result_id"}))
				mock.ExpectExec(`INSERT INTO task_progress_result_history`).WithArgs(
					sqlmock.AnyArg(), expected.WorkspaceID, expected.WorkItemID, expected.RequirementID,
					expected.CalculationID, requestHash, expected.EngineGeneration, expected.ContextFetchedAt,
					expected.TriggerType, expected.TriggerOperation, expected.TriggerLocalDate, expected.Result.RuleVersion,
					string(resultJSON), string(expected.AIIndicators), expected.AIResultID, expected.AIJobID, expected.AIAttemptID,
					expected.AIPluginStatus, expected.ContextCompleteness, tc.wantAbee, expected.AbeeComment.Reason,
					expected.Result.SemanticHash, expected.EvaluatedAt).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec(`INSERT INTO task_progress_current`).WithArgs(
					expected.WorkItemID, expected.WorkspaceID, expected.RequirementID, expected.EngineGeneration,
					sqlmock.AnyArg(), expected.CalculationID, requestHash, expected.Result.RuleID, expected.Result.ResultType,
					expected.Result.Urgency, expected.Result.NextHandlerUserID, expected.Result.ActionRequired,
					expected.Result.ActionCode, expected.Result.ActionText, expected.Result.ReasonText, expected.Result.SemanticHash,
					expected.ContextCompleteness, expected.AIResultID, expected.AIJobID, expected.AIAttemptID, expected.AIPluginStatus,
					expected.TriggerType, expected.TriggerLocalDate, expected.EvaluatedAt, tc.wantAbee, expected.AbeeComment.Reason,
					projectionStatus).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			response, err := service.PutResult(context.Background(), "work-1", request)
			if tc.wantError {
				if !errors.Is(err, ErrInvalidResult) {
					t.Fatalf("invalid intent error = %v", err)
				}
			} else if err != nil || response.ResultID == "" || response.EngineGeneration != request.EngineGeneration {
				t.Fatalf("result=%+v error=%v", response, err)
			} else if !tc.wantAbee && (response.AbeeProjectionStatus != "NOT_REQUIRED" || response.AbeeLocatable || response.AbeeCommentID != "") {
				t.Fatalf("suppressed comment response = %+v", response)
			}
			if got := len(worker.delivery.queue); got != 0 && !tc.wantAbee || got != 1 && tc.wantAbee {
				t.Fatalf("queued comments=%d wantAbee=%t", got, tc.wantAbee)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOperationResultReplayPreservesOriginalRequestIdentity(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	worker := NewAbeeWorker(db, nil)
	service := NewService(db, nil)
	service.SetWorkers(nil, worker)
	request := validResultRequest()
	request.TriggerType, request.TriggerLocalDate = TriggerDailyScan, "2026-10-20"
	hash, err := resultRequestHash(request)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)SELECT wi.id::text AS work_item_id.*FROM work_items wi`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "workspace_id", "assignee_user_id", "status", "task_kind"}).
			AddRow("work-1", "space-1", "user-1", "in_progress", "operation"))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT result_id::text AS result_id.*FROM task_progress_current`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"result_id", "calculation_id", "request_hash", "engine_generation", "abee_projection_status"}).
			AddRow("old-result", request.CalculationID, hash, request.EngineGeneration, "PENDING"))
	mock.ExpectCommit()
	response, err := service.PutResult(context.Background(), "work-1", request)
	if err != nil || !response.Replayed || response.ResultID != "old-result" {
		t.Fatalf("retry must retain original request identity: result=%+v error=%v", response, err)
	}
	if len(worker.delivery.queue) != 0 {
		t.Fatal("operation replay enqueued a new comment")
	}
}
