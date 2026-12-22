package contextsync

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type dispatcherPublisherFake struct {
	mu       sync.Mutex
	messages []Message
	err      error
	started  chan struct{}
	release  <-chan struct{}
	once     sync.Once
}

func (p *dispatcherPublisherFake) Publish(ctx context.Context, message Message) error {
	p.mu.Lock()
	p.messages = append(p.messages, message)
	p.mu.Unlock()
	if p.started != nil {
		p.once.Do(func() { close(p.started) })
	}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return p.err
}

func (p *dispatcherPublisherFake) messageCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.messages)
}

func (*dispatcherPublisherFake) Close() error { return nil }

type dispatcherFailureStoreFake struct {
	mu          sync.Mutex
	calls       int
	objectType  string
	objectID    string
	eventID     string
	occurredAt  time.Time
	availableAt time.Time
	errorCode   string
	err         error
}

type dispatcherFailureSnapshot struct {
	calls       int
	objectType  string
	objectID    string
	eventID     string
	occurredAt  time.Time
	availableAt time.Time
	errorCode   string
	err         error
}

func (s *dispatcherFailureStoreFake) StoreFailed(
	_ context.Context,
	objectType, objectID, eventID string,
	occurredAt time.Time,
	availableAt time.Time,
	errorCode string,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.objectType = objectType
	s.objectID = objectID
	s.eventID = eventID
	s.occurredAt = occurredAt
	s.availableAt = availableAt
	s.errorCode = errorCode
	return s.err
}

func (s *dispatcherFailureStoreFake) snapshot() dispatcherFailureSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return dispatcherFailureSnapshot{
		calls: s.calls, objectType: s.objectType, objectID: s.objectID,
		eventID: s.eventID, occurredAt: s.occurredAt, availableAt: s.availableAt,
		errorCode: s.errorCode, err: s.err,
	}
}

func TestAsyncDispatcherReturnsBeforeKafkaAcknowledgement(t *testing.T) {
	release := make(chan struct{})
	publisher := &dispatcherPublisherFake{started: make(chan struct{}), release: release}
	store := &dispatcherFailureStoreFake{}
	dispatcher, err := NewAsyncDispatcher("default", publisher, store, time.Second, 5*time.Second, 8)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go dispatcher.Run(runCtx)

	startedAt := time.Now()
	queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-1")
	if err != nil {
		t.Fatal(err)
	}
	if !queued || time.Since(startedAt) > 100*time.Millisecond {
		t.Fatalf("queued=%v elapsed=%s; business request waited for Kafka", queued, time.Since(startedAt))
	}
	select {
	case <-publisher.started:
	case <-time.After(time.Second):
		t.Fatal("asynchronous publisher did not start")
	}
	if got := store.snapshot().calls; got != 0 {
		t.Fatalf("healthy pending Kafka write unexpectedly persisted %d failures", got)
	}
	close(release)
	waitForDispatcherTest(t, func() bool { return publisher.messageCount() == 1 })
}

func TestAsyncDispatcherKafkaFailureWritesRetryOnly(t *testing.T) {
	publisher := &dispatcherPublisherFake{err: errors.New("Kafka unavailable")}
	store := &dispatcherFailureStoreFake{}
	dispatcher, err := NewAsyncDispatcher("default", publisher, store, time.Second, 5*time.Second, 8)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go dispatcher.Run(runCtx)

	started := time.Now().UTC()
	queued, err := dispatcher.Dispatch(context.Background(), "requirement_asset", "asset-1")
	if err != nil {
		t.Fatal(err)
	}
	if !queued {
		t.Fatal("Kafka change was not queued")
	}
	waitForDispatcherTest(t, func() bool { return store.snapshot().calls == 1 })
	failure := store.snapshot()
	if publisher.messageCount() != 1 || failure.objectType != "requirement_asset" || failure.objectID != "asset-1" || failure.eventID == "" || failure.errorCode == "" {
		t.Fatalf("messages=%d stored failure=%+v", publisher.messageCount(), failure)
	}
	if failure.occurredAt.IsZero() || !failure.availableAt.Equal(failure.occurredAt.Add(5*time.Second)) {
		t.Fatalf("occurred_at=%s available_at=%s", failure.occurredAt, failure.availableAt)
	}
	if failure.availableAt.Before(started.Add(4 * time.Second)) {
		t.Fatalf("available_at=%s want retry delay", failure.availableAt)
	}
}

func TestBuildFileChangeMessageAcceptsActivityAttachment(t *testing.T) {
	t.Parallel()

	message, err := BuildFileChangeMessage("default", FileChange{
		ObjectType: "activity_attachment", ObjectID: "attachment-1", EventID: "event-1", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(message.Key) != "default:activity_attachment:attachment-1" {
		t.Fatalf("key = %q", message.Key)
	}
}

func TestAsyncDispatcherQueueFullFallsBackToFailureStore(t *testing.T) {
	publisher := &dispatcherPublisherFake{}
	store := &dispatcherFailureStoreFake{}
	dispatcher, err := NewAsyncDispatcher("default", publisher, store, time.Second, time.Second, 1)
	if err != nil {
		t.Fatal(err)
	}
	if queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-1"); err != nil || !queued {
		t.Fatalf("first queued=%v err=%v", queued, err)
	}
	queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-2")
	if err != nil {
		t.Fatal(err)
	}
	failure := store.snapshot()
	if queued || failure.calls != 1 || failure.objectID != "artifact-2" || failure.errorCode != "ASYNC_QUEUE_FULL" || publisher.messageCount() != 0 {
		t.Fatalf("queued=%v messages=%d failure=%+v", queued, publisher.messageCount(), failure)
	}
}

func TestAsyncDispatcherReportsQueueFallbackStoreError(t *testing.T) {
	publisher := &dispatcherPublisherFake{}
	store := &dispatcherFailureStoreFake{err: errors.New("database unavailable")}
	dispatcher, err := NewAsyncDispatcher("default", publisher, store, time.Second, time.Second, 1)
	if err != nil {
		t.Fatal(err)
	}
	if queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-1"); err != nil || !queued {
		t.Fatalf("first queued=%v err=%v", queued, err)
	}
	if queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-2"); err == nil || queued {
		t.Fatalf("second queued=%v err=%v", queued, err)
	}
}

func TestAsyncDispatcherShutdownPersistsQueuedChanges(t *testing.T) {
	publisher := &dispatcherPublisherFake{}
	store := &dispatcherFailureStoreFake{}
	dispatcher, err := NewAsyncDispatcher("default", publisher, store, time.Second, time.Second, 4)
	if err != nil {
		t.Fatal(err)
	}
	if queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-1"); err != nil || !queued {
		t.Fatalf("queued=%v err=%v", queued, err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	cancel()
	dispatcher.Run(runCtx)
	waitForDispatcherTest(t, func() bool { return store.snapshot().calls == 1 })
	failure := store.snapshot()
	if failure.objectID != "artifact-1" || failure.errorCode != "ASYNC_DISPATCHER_SHUTDOWN" || publisher.messageCount() != 0 {
		t.Fatalf("messages=%d failure=%+v", publisher.messageCount(), failure)
	}
}

func TestAsyncDispatcherShutdownCancelsInFlightKafkaAndClosesDispatcher(t *testing.T) {
	publisher := &dispatcherPublisherFake{started: make(chan struct{}), release: make(chan struct{})}
	store := &dispatcherFailureStoreFake{}
	dispatcher, err := NewAsyncDispatcher("default", publisher, store, time.Second, time.Second, 4)
	if err != nil {
		t.Fatal(err)
	}
	go dispatcher.Run(context.Background())
	if queued, err := dispatcher.Dispatch(context.Background(), "task_artifact", "artifact-in-flight"); err != nil || !queued {
		t.Fatalf("queued=%v err=%v", queued, err)
	}
	select {
	case <-publisher.started:
	case <-time.After(time.Second):
		t.Fatal("asynchronous publisher did not start")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), time.Second)
	defer cancelShutdown()
	if err := dispatcher.Shutdown(shutdownCtx); err != nil {
		t.Fatal(err)
	}
	failure := store.snapshot()
	if failure.calls != 1 || failure.objectID != "artifact-in-flight" || failure.errorCode != "ASYNC_DISPATCHER_SHUTDOWN" {
		t.Fatalf("failure=%+v", failure)
	}

	queued, err := dispatcher.Dispatch(context.Background(), "requirement_asset", "asset-after-stop")
	failure = store.snapshot()
	if err == nil || queued || failure.calls != 1 {
		t.Fatalf("queued=%v err=%v failure=%+v", queued, err, failure)
	}
}

func waitForDispatcherTest(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition was not satisfied before timeout")
}
