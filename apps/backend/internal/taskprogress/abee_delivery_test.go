package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func expectResultContext(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`(?s)SELECT wi.id::text AS work_item_id.*FROM work_items wi`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "workspace_id", "assignee_user_id", "status"}).AddRow("work-1", "space-1", "user-1", "in_progress"))
}

func TestAbeeDeliveryRequiresCommittedCalculationResult(t *testing.T) {
	for _, scenario := range []string{"commit", "rollback", "no comment"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			worker := NewAbeeWorker(db, nil)
			service := NewService(db, nil)
			service.SetWorkers(nil, worker)
			request := validResultRequest()
			if scenario == "no comment" {
				request.AbeeComment.ShouldWrite = false
			}
			expectResultContext(mock)
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT result_id::text AS result_id.*FROM task_progress_current`).WithArgs("work-1").
				WillReturnRows(sqlmock.NewRows([]string{"result_id"}))
			mock.ExpectExec(`INSERT INTO task_progress_result_history`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO task_progress_current`).WillReturnResult(sqlmock.NewResult(0, 1))
			if scenario == "rollback" {
				mock.ExpectCommit().WillReturnError(errors.New("commit failed"))
			} else {
				mock.ExpectCommit()
			}
			response, err := service.PutResult(context.Background(), "work-1", request)
			if scenario == "rollback" {
				if err == nil || len(worker.delivery.queue) != 0 {
					t.Fatalf("rollback projected a comment: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "no comment" {
				if len(worker.delivery.queue) != 0 {
					t.Fatal("shouldWrite=false projected a comment")
				}
				return
			}
			row := receiveJob(t, worker.delivery.queue)
			var received ResultRequest
			if err := json.Unmarshal(row.Payload, &received); err != nil {
				t.Fatal(err)
			}
			if row.ResultID != response.ResultID || row.OriginRefID != response.ResultID || received.CalculationID != request.CalculationID || received.Result.ActionText != request.Result.ActionText {
				t.Fatalf("projection is not bound to accepted result: %+v", row)
			}
		})
	}
}

func TestPendingResultReplayRequeuesSameAbeeOrigin(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	worker := NewAbeeWorker(db, nil)
	service := NewService(db, nil)
	service.SetWorkers(nil, worker)
	request := validResultRequest()
	hash, _ := resultRequestHash(request)
	expectResultContext(mock)
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT result_id::text AS result_id.*FROM task_progress_current`).
		WillReturnRows(sqlmock.NewRows([]string{"result_id", "calculation_id", "request_hash", "engine_generation", "abee_projection_status"}).AddRow("result-original", request.CalculationID, hash, request.EngineGeneration, "PENDING"))
	mock.ExpectCommit()
	response, err := service.PutResult(context.Background(), "work-1", request)
	if err != nil {
		t.Fatal(err)
	}
	row := receiveJob(t, worker.delivery.queue)
	if !response.Replayed || row.ResultID != "result-original" || row.OriginRefID != "result-original" {
		t.Fatal("replay changed comment idempotency key")
	}
}

type abeeStoreFake struct {
	documents map[string]abeeCommentDocument
	err       error
}

func (store *abeeStoreFake) Create(_ context.Context, doc abeeCommentDocument) (string, error) {
	if store.err != nil {
		return "", store.err
	}
	if store.documents == nil {
		store.documents = make(map[string]abeeCommentDocument)
	}
	key := doc.Origin.Type + ":" + doc.Origin.RefID
	if existing, ok := store.documents[key]; ok {
		return existing.ID, nil
	}
	store.documents[key] = doc
	return doc.ID, nil
}

func TestAbeeSuccessOnlyUpdatesResultAndRetryDoesNotDuplicateComment(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	worker := NewAbeeWorker(db, nil)
	store := &abeeStoreFake{}
	worker.comments = store
	request := validResultRequest()
	payload, _ := json.Marshal(request)
	row := newAbeeProjection("old-result", request, payload)
	// Mongo succeeded, but projection-state acknowledgement failed. Retrying
	// must use the same origin and must never update a newer current result.
	mock.ExpectExec(`(?s)UPDATE task_progress_current SET abee_projection_status='CREATED'.*WHERE result_id=\$2::uuid`).WithArgs(sqlmock.AnyArg(), "old-result").WillReturnError(errors.New("database temporarily unavailable"))
	if err := worker.project(context.Background(), *row); err == nil {
		t.Fatal("acknowledgement failure hidden")
	}
	mock.ExpectExec(`(?s)UPDATE task_progress_current SET abee_projection_status='CREATED'.*WHERE result_id=\$2::uuid`).WithArgs(sqlmock.AnyArg(), "old-result").WillReturnResult(sqlmock.NewResult(0, 0))
	if err := worker.project(context.Background(), *row); err != nil {
		t.Fatal(err)
	}
	if len(store.documents) != 1 {
		t.Fatal("retry duplicated Abee comment")
	}
}

func TestAbeeFailureCompensationIsDeletedAfterProjection(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	worker := NewAbeeWorker(db, nil)
	worker.comments = &abeeStoreFake{}
	request := validResultRequest()
	payload, _ := json.Marshal(request)
	row := newAbeeProjection("result-1", request, payload)
	mock.ExpectExec(`INSERT INTO task_progress_abee_outbox`).WithArgs(row.ID, row.ResultID, row.WorkspaceID, row.WorkItemID, row.OriginType, row.OriginRefID, string(row.Payload), "mongo down").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := worker.storeFailure(context.Background(), *row, errors.New("mongo down")); err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT.*FROM task_progress_abee_outbox`).WillReturnRows(sqlmock.NewRows([]string{"id", "result_id", "work_item_id", "origin_type", "origin_ref_id", "payload", "attempts"}).AddRow(row.ID, row.ResultID, row.WorkItemID, row.OriginType, row.OriginRefID, []byte(row.Payload), 0))
	mock.ExpectExec(`UPDATE task_progress_abee_outbox SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec(`(?s)UPDATE task_progress_current.*WHERE result_id=\$2::uuid`).WithArgs(sqlmock.AnyArg(), row.ResultID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM task_progress_abee_outbox WHERE id=\$1::uuid AND locked_by=\$2`).WithArgs(row.ID, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := worker.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}
