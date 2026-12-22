package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type triggerPublisherFake struct {
	key         string
	payload     []byte
	traceparent string
	err         error
}

func (publisher *triggerPublisherFake) Publish(_ context.Context, key, payload []byte, traceparent string) error {
	publisher.key, publisher.payload, publisher.traceparent = string(key), append([]byte(nil), payload...), traceparent
	return publisher.err
}
func (*triggerPublisherFake) Close() error { return nil }

func taskProgressTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: database, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		database.Close()
	})
	return db, mock
}

func TestTriggerChannelSubmissionFollowsTransactionOutcome(t *testing.T) {
	for _, commit := range []bool{true, false} {
		t.Run(map[bool]string{true: "commit", false: "rollback"}[commit], func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			worker := NewTriggerWorker(db, &triggerPublisherFake{}, time.Second)
			service := NewService(db, nil)
			service.EnableTriggers()
			service.SetWorkers(worker, nil)
			var callbacks []func()
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT p.space_id::text.*FROM work_items wi`).WithArgs("work-1").
				WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).AddRow("space-1", "work-1", "req-1"))
			if commit {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			err := db.Transaction(func(tx *gorm.DB) error {
				bound := service.WithTransaction(tx, func(run func()) { callbacks = append(callbacks, run) })
				if err := bound.EnqueueTrigger(context.Background(), TriggerInput{WorkItemID: "work-1", TriggerType: TriggerWorkItemFieldChanged, ChangedFields: []string{"STATUS"}}); err != nil {
					return err
				}
				if len(worker.delivery.queue) != 0 {
					t.Error("sent before commit")
				}
				if !commit {
					return errors.New("business rollback")
				}
				return nil
			})
			if commit {
				if err != nil {
					t.Fatal(err)
				}
				for _, run := range callbacks {
					run()
				}
				row := receiveJob(t, worker.delivery.queue)
				var event triggerEvent
				if err := json.Unmarshal(row.Payload, &event); err != nil {
					t.Fatal(err)
				}
				if event.WorkItemID != "work-1" || event.TriggerType != TriggerWorkItemFieldChanged || event.Operation != "NONE" || event.ChangedFields[0] != "STATUS" {
					t.Fatalf("event=%+v", event)
				}
			} else if len(worker.delivery.queue) != 0 {
				t.Fatal("rollback emitted event")
			}
		})
	}
}

func TestTriggerFailureCompensationPreservesPayloadAndDeletesAfterSuccess(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	publisher := &triggerPublisherFake{}
	worker := NewTriggerWorker(db, publisher, time.Second)
	row := triggerOutboxRow{ID: "event-1", WorkspaceID: "space-1", WorkItemID: "work-1", Payload: []byte(`{"event_id":"event-1"}`), Traceparent: "trace-1"}
	mock.ExpectExec(`INSERT INTO task_progress_trigger_outbox`).WithArgs(row.ID, row.WorkspaceID, row.WorkItemID, string(row.Payload), row.Traceparent, "kafka down").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := worker.storeFailure(context.Background(), row, errors.New("kafka down")); err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT.*FROM task_progress_trigger_outbox`).WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "event_payload", "traceparent", "attempts"}).AddRow(row.ID, row.WorkspaceID, row.WorkItemID, []byte(row.Payload), row.Traceparent, 0))
	mock.ExpectExec(`UPDATE task_progress_trigger_outbox SET state='RUNNING'`).WithArgs(sqlmock.AnyArg(), 31, row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec(`DELETE FROM task_progress_trigger_outbox WHERE id=\$1::uuid AND locked_by=\$2`).WithArgs(row.ID, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := worker.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if publisher.key != "space-1:work-1" || string(publisher.payload) != string(row.Payload) || publisher.traceparent != row.Traceparent {
		t.Fatal("retry changed event identity or trace")
	}
}

func TestTriggerFailedRetryRemainsCompensatable(t *testing.T) {
	db, mock := taskProgressTestDB(t)
	worker := NewTriggerWorker(db, &triggerPublisherFake{err: errors.New("kafka down")}, time.Second)
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT.*FROM task_progress_trigger_outbox`).WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "event_payload", "attempts"}).AddRow("event-1", "space-1", "work-1", []byte("{}"), 2))
	mock.ExpectExec(`UPDATE task_progress_trigger_outbox SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec(`(?s)UPDATE task_progress_trigger_outbox SET state='FAILED_RETRYABLE'.*AND locked_by=`).WithArgs(4, "kafka down", "event-1", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := worker.ProcessOnce(context.Background()); err == nil {
		t.Fatal("publish failure hidden")
	}
}
