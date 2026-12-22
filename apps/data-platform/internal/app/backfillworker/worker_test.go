package backfillworker

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"

	"go.mongodb.org/mongo-driver/mongo"
)

type recordingStore struct {
	completed    bool
	failed       bool
	released     bool
	progress     backfilljob.Progress
	heartbeatErr error
}

func (s *recordingStore) Claim(context.Context, string, time.Time, time.Duration) (backfilljob.Job, error) {
	return backfilljob.Job{}, nil
}

func (s *recordingStore) Heartbeat(context.Context, string, string, time.Time, time.Duration, backfilljob.Progress) error {
	return s.heartbeatErr
}

func (s *recordingStore) Complete(_ context.Context, _, _ string, _ time.Time, progress backfilljob.Progress) error {
	s.completed = true
	s.progress = progress
	return nil
}

func (s *recordingStore) Fail(_ context.Context, _, _ string, _ time.Time, progress backfilljob.Progress, _ string) error {
	s.failed = true
	s.progress = progress
	return nil
}

func (s *recordingStore) Release(_ context.Context, _, _ string, _ time.Time, progress backfilljob.Progress) error {
	s.released = true
	s.progress = progress
	return nil
}

func TestRunJobPersistsProgressAndCompletes(t *testing.T) {
	store := &recordingStore{}
	worker := testWorker(t, store)
	worker.executeJob = func(_ context.Context, _ backfilljob.Job, update func(backfilljob.Progress)) error {
		update(backfilljob.Progress{Discovered: 10, Processed: 10, Updated: 4, TaskAfterID: "task-10"})
		return nil
	}
	err := worker.runJob(context.Background(), backfilljob.Job{ID: "job-1", Type: backfilljob.TypeS3History})
	if err != nil {
		t.Fatal(err)
	}
	if !store.completed || store.failed || store.released || store.progress.TaskAfterID != "task-10" {
		t.Fatalf("store = %+v", store)
	}
}

func TestRunJobReturnsInterruptedJobToQueue(t *testing.T) {
	store := &recordingStore{}
	worker := testWorker(t, store)
	parent, cancel := context.WithCancel(context.Background())
	worker.executeJob = func(_ context.Context, _ backfilljob.Job, update func(backfilljob.Progress)) error {
		update(backfilljob.Progress{TaskAfterID: "safe-task"})
		cancel()
		return context.Canceled
	}
	err := worker.runJob(parent, backfilljob.Job{ID: "job-2", Type: backfilljob.TypeS3History})
	if err != nil {
		t.Fatal(err)
	}
	if !store.released || store.completed || store.failed || store.progress.TaskAfterID != "safe-task" {
		t.Fatalf("store = %+v", store)
	}
}

func TestRunJobStopsAndFailsWhenHeartbeatIsLost(t *testing.T) {
	store := &recordingStore{heartbeatErr: errors.New("lease unavailable")}
	worker := testWorker(t, store)
	worker.heartbeatInterval = time.Millisecond
	worker.executeJob = func(ctx context.Context, _ backfilljob.Job, _ func(backfilljob.Progress)) error {
		<-ctx.Done()
		return ctx.Err()
	}
	err := worker.runJob(context.Background(), backfilljob.Job{ID: "job-3", Type: backfilljob.TypeS3History})
	if err != nil {
		t.Fatal(err)
	}
	if !store.failed || store.completed || store.released {
		t.Fatalf("store = %+v", store)
	}
}

func testWorker(t *testing.T, store Store) *Worker {
	t.Helper()
	cfg := config.DefaultConfig()
	worker, err := New(cfg, store, &mongo.Database{}, "worker-test")
	if err != nil {
		t.Fatal(err)
	}
	return worker
}
