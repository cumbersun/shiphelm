package taskprogress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestBugTriggerAcknowledgesOnlyAfterBrokerSuccess(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "retry"}[fail], func(t *testing.T) {
			labels := map[string]string{"stage": "trigger", "outcome": map[bool]string{false: "published", true: "retry"}[fail]}
			before := bugMetricValue(t, "aicp_bug_progress_deliveries_total", labels, "counter")
			db, mock := taskProgressTestDB(t)
			publisher := &triggerPublisherFake{}
			if fail {
				publisher.err = errors.New("broker unavailable")
			}
			worker := NewBugTriggerWorker(db, publisher, time.Second)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT.*FROM bug_progress_trigger_outbox").WillReturnRows(sqlmock.NewRows([]string{"id", "bug_id", "event_payload", "traceparent", "attempts"}).AddRow("event-1", "bug-1", []byte(`{"eventId":"event-1"}`), "trace-1", 1))
			mock.ExpectExec("UPDATE bug_progress_trigger_outbox SET state='RUNNING'").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			if fail {
				mock.ExpectExec("UPDATE bug_progress_trigger_outbox SET state='FAILED_RETRYABLE'").WithArgs(2, "broker unavailable", "event-1", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				mock.ExpectExec("DELETE FROM bug_progress_trigger_outbox").WithArgs("event-1", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			worked, err := worker.ProcessOnce(context.Background())
			if !worked || (err != nil) != fail {
				t.Fatalf("worked=%v err=%v", worked, err)
			}
			if publisher.key != "bug-1" || publisher.traceparent != "trace-1" || string(publisher.payload) != `{"eventId":"event-1"}` {
				t.Fatalf("publish=%+v", publisher)
			}
			if got := bugMetricValue(t, "aicp_bug_progress_deliveries_total", labels, "counter"); got != before+1 {
				t.Fatalf("delivery outcome not observed: got %v, before %v", got, before)
			}
		})
	}
}
