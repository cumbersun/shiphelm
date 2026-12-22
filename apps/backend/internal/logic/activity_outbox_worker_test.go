package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

type activityOutboxWorkerTestRepo struct {
	record        repo.ActivityOutboxRecord
	processing    int
	done          int
	failures      []bool
	failureCauses []error
}

func (r *activityOutboxWorkerTestRepo) Create(context.Context, repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	return repo.ActivityOutboxRecord{}, errors.New("not implemented")
}

func (r *activityOutboxWorkerTestRepo) CreateInTx(context.Context, *gorm.DB, repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	return repo.ActivityOutboxRecord{}, errors.New("not implemented")
}

func (r *activityOutboxWorkerTestRepo) FetchPending(context.Context, int, time.Time) ([]repo.ActivityOutboxRecord, error) {
	if r.record.Status != repo.ActivityOutboxStatusPending {
		return nil, nil
	}
	return []repo.ActivityOutboxRecord{r.record}, nil
}

func (r *activityOutboxWorkerTestRepo) MarkProcessing(_ context.Context, id string) error {
	if id != r.record.ID || r.record.Status != repo.ActivityOutboxStatusPending {
		return repo.ErrActivityOutboxNotFound
	}
	r.processing++
	r.record.Status = repo.ActivityOutboxStatusProcessing
	return nil
}

func (r *activityOutboxWorkerTestRepo) MarkDone(_ context.Context, id string) error {
	if id != r.record.ID || r.record.Status != repo.ActivityOutboxStatusProcessing {
		return repo.ErrActivityOutboxNotFound
	}
	r.done++
	r.record.Status = repo.ActivityOutboxStatusDone
	return nil
}

func (r *activityOutboxWorkerTestRepo) MarkFailed(_ context.Context, id string, cause error, _ time.Time, finalFail bool) error {
	if id != r.record.ID || r.record.Status != repo.ActivityOutboxStatusProcessing {
		return repo.ErrActivityOutboxNotFound
	}
	r.failures = append(r.failures, finalFail)
	r.failureCauses = append(r.failureCauses, cause)
	r.record.RetryCount++
	if finalFail {
		r.record.Status = repo.ActivityOutboxStatusFailed
	} else {
		r.record.Status = repo.ActivityOutboxStatusPending
	}
	return nil
}

func TestActivityOutboxAuditFailureRetriesEventThenMarksDone(t *testing.T) {
	payload, err := json.Marshal(CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_status_changed", ActionType: "status_flow",
		Source: "web", DedupeKey: "operation-1:requirement:req-1:status",
	})
	if err != nil {
		t.Fatalf("marshal event payload: %v", err)
	}
	outbox := &activityOutboxWorkerTestRepo{record: repo.ActivityOutboxRecord{
		ID: "outbox-1", EventPayload: payload, Status: repo.ActivityOutboxStatusPending,
	}}
	svcCtx := &svc.ServiceContext{ActivityOutboxRepo: outbox}
	auditFailure := errors.New("audit unavailable")
	eventWrites := 0
	auditWrites := 0
	writeEvent := func(_ context.Context, _ *svc.ServiceContext, command CreateActivityEventCommand) error {
		eventWrites++
		if command.DedupeKey == "" {
			t.Fatal("worker lost event dedupe key")
		}
		return nil
	}
	writeAudit := func(_ context.Context, _ *svc.ServiceContext, command CreateActivityAuditLogCommand) error {
		auditWrites++
		if command.DedupeKey != "activity-event:operation-1:requirement:req-1:status" {
			t.Fatalf("audit dedupe key = %q", command.DedupeKey)
		}
		if auditWrites == 1 {
			return auditFailure
		}
		return nil
	}

	dispatchActivityOutboxWithWriters(context.Background(), svcCtx, 10, writeEvent, writeAudit)
	if eventWrites != 1 || auditWrites != 1 || outbox.done != 0 || outbox.record.Status != repo.ActivityOutboxStatusPending || outbox.record.RetryCount != 1 {
		t.Fatalf("first audit failure state: event=%d audit=%d done=%d record=%+v", eventWrites, auditWrites, outbox.done, outbox.record)
	}
	if len(outbox.failures) != 1 || outbox.failures[0] || !errors.Is(outbox.failureCauses[0], auditFailure) {
		t.Fatalf("audit failure was not queued for retry: failures=%v causes=%v", outbox.failures, outbox.failureCauses)
	}

	dispatchActivityOutboxWithWriters(context.Background(), svcCtx, 10, writeEvent, writeAudit)
	if eventWrites != 2 || auditWrites != 2 || outbox.done != 1 || outbox.record.Status != repo.ActivityOutboxStatusDone {
		t.Fatalf("successful retry state: event=%d audit=%d done=%d record=%+v", eventWrites, auditWrites, outbox.done, outbox.record)
	}
}

func TestActivityOutboxAuditFailureAtRetryLimitIsFinal(t *testing.T) {
	payload := json.RawMessage(`{"objectType":"bug","objectId":"bug-1","eventType":"bug_status_changed","actionType":"status_flow","source":"web","dedupeKey":"event-1"}`)
	outbox := &activityOutboxWorkerTestRepo{record: repo.ActivityOutboxRecord{
		ID: "outbox-1", EventPayload: payload, Status: repo.ActivityOutboxStatusPending, RetryCount: activityOutboxMaxRetries - 1,
	}}
	svcCtx := &svc.ServiceContext{ActivityOutboxRepo: outbox}

	dispatchActivityOutboxWithWriters(context.Background(), svcCtx, 10,
		func(context.Context, *svc.ServiceContext, CreateActivityEventCommand) error { return nil },
		func(context.Context, *svc.ServiceContext, CreateActivityAuditLogCommand) error {
			return errors.New("audit unavailable")
		},
	)

	if outbox.done != 0 || outbox.record.Status != repo.ActivityOutboxStatusFailed || outbox.record.RetryCount != activityOutboxMaxRetries {
		t.Fatalf("final retry state: done=%d record=%+v", outbox.done, outbox.record)
	}
	if len(outbox.failures) != 1 || !outbox.failures[0] {
		t.Fatalf("final retry was not terminal: %v", outbox.failures)
	}
}
