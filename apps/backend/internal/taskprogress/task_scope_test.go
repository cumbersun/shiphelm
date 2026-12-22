package taskprogress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestTaskScopeTriggerAndReplayExcludeUnsupportedTypes(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "hook", true: "manual"}[manual], func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			worker := NewTriggerWorker(db, &triggerPublisherFake{}, time.Second)
			service := NewService(db, nil)
			service.EnableTriggers()
			service.SetWorkers(worker, nil)
			scope := `wi\.work_item_type = 'requirement' AND p\.space_id IS NOT NULL`
			if manual {
				scope = `wi\.work_item_type = 'requirement'.*wi\.work_item_type = 'review'.*REQUIREMENT_INFO_REVIEW.*REQUIREMENT_QUALITY_REVIEW`
			}
			mock.ExpectQuery(`(?s)FROM work_items wi.*JOIN requirements r ON r\.id::text=wi\.requirement_id AND r\.deleted_at IS NULL AND r\.status = 'ACTIVE'.*` + scope).WithArgs("bug-1").
				WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}))
			var err error
			if manual {
				err = service.EnqueueManualReplay(context.Background(), "bug-1")
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("manual error=%v", err)
				}
			} else {
				err = service.EnqueueTrigger(context.Background(), TriggerInput{WorkItemID: "bug-1", TriggerType: TriggerWorkItemFieldChanged})
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(worker.delivery.queue) != 0 {
				t.Fatal("out-of-scope item was queued")
			}
		})
	}
}

func TestTaskScopeContextAndResultRejectUnsupportedTypes(t *testing.T) {
	for _, putResult := range []bool{false, true} {
		t.Run(map[bool]string{false: "context", true: "result"}[putResult], func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			service := NewService(db, nil)
			mock.ExpectQuery(`(?s)FROM work_items wi.*JOIN requirements r ON r\.id::text = wi\.requirement_id AND r\.deleted_at IS NULL AND r\.status = 'ACTIVE'.*wi\.work_item_type = 'requirement'.*wi\.work_item_type = 'review'.*REQUIREMENT_INFO_REVIEW.*REQUIREMENT_QUALITY_REVIEW.*NULLIF\(wi.requirement_id, ''\) IS NOT NULL`).WithArgs("work-1").
				WillReturnRows(sqlmock.NewRows([]string{"work_item_id"}))
			var err error
			if putResult {
				request := validResultRequest()
				request.AbeeComment.ShouldWrite = false
				_, err = service.PutResult(context.Background(), "work-1", request)
			} else {
				_, err = service.GetWorkItemContext(context.Background(), "work-1", "user-1")
			}
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}
