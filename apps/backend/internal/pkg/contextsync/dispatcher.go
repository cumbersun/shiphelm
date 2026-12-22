package contextsync

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// FailureStore persists only asynchronous delivery failures. A healthy Kafka
// path never writes a row.
type FailureStore interface {
	StoreFailed(
		ctx context.Context,
		objectType, objectID, eventID string,
		occurredAt time.Time,
		availableAt time.Time,
		errorCode string,
	) error
}

// FileChangeDispatcher accepts a committed file change for asynchronous Kafka
// delivery. The bool result is true when the change entered the in-memory
// queue and false when it had to be persisted directly for retry.
type FileChangeDispatcher interface {
	Dispatch(context.Context, string, string) (bool, error)
}

// DispatcherRunner owns the asynchronous delivery loop. It is started before
// the HTTP servers begin accepting requests.
type DispatcherRunner interface {
	Run(context.Context)
	Shutdown(context.Context) error
}

type queuedFileChange struct {
	change  FileChange
	message Message
}

// AsyncDispatcher keeps healthy Kafka delivery off the business request path.
// The queue is deliberately bounded: saturation is treated as a delivery
// failure and persisted in FailureStore instead of creating unbounded
// goroutines or memory growth.
type AsyncDispatcher struct {
	namespaceID    string
	publisher      Publisher
	failures       FailureStore
	publishTimeout time.Duration
	retryDelay     time.Duration
	queue          chan queuedFileChange
	stateMu        sync.RWMutex
	stopping       bool
	closed         bool
	lifecycleMu    sync.Mutex
	started        bool
	finished       bool
	cancelRun      context.CancelFunc
	stopOnce       sync.Once
	stopCh         chan struct{}
	doneCh         chan struct{}
}

func NewAsyncDispatcher(
	namespaceID string,
	publisher Publisher,
	failures FailureStore,
	publishTimeout, retryDelay time.Duration,
	queueSize int,
) (*AsyncDispatcher, error) {
	namespaceID = strings.TrimSpace(namespaceID)
	if namespaceID == "" || publisher == nil || failures == nil {
		return nil, fmt.Errorf("Context sync async dispatcher dependencies are required")
	}
	if publishTimeout <= 0 || retryDelay <= 0 || queueSize <= 0 {
		return nil, fmt.Errorf("Context sync async dispatcher timeouts and queue size are required")
	}
	return &AsyncDispatcher{
		namespaceID:    namespaceID,
		publisher:      publisher,
		failures:       failures,
		publishTimeout: publishTimeout,
		retryDelay:     retryDelay,
		queue:          make(chan queuedFileChange, queueSize),
		stopCh:         make(chan struct{}),
		doneCh:         make(chan struct{}),
	}, nil
}

func (d *AsyncDispatcher) Dispatch(ctx context.Context, objectType, objectID string) (bool, error) {
	if d == nil || d.publisher == nil || d.failures == nil {
		return false, fmt.Errorf("Context sync async dispatcher is not configured")
	}
	change := FileChange{
		ObjectType: strings.TrimSpace(objectType),
		ObjectID:   strings.TrimSpace(objectID),
		EventID:    uuid.NewString(),
		OccurredAt: time.Now().UTC(),
	}
	message, err := BuildFileChangeMessage(d.namespaceID, change)
	if err != nil {
		return false, err
	}
	job := queuedFileChange{change: change, message: message}

	d.stateMu.RLock()
	if d.closed {
		d.stateMu.RUnlock()
		return false, fmt.Errorf("Context sync async dispatcher is closed")
	}
	if !d.stopping {
		select {
		case d.queue <- job:
			d.stateMu.RUnlock()
			return true, nil
		default:
		}
	}
	errorCode := "ASYNC_QUEUE_FULL"
	if d.stopping {
		errorCode = "ASYNC_DISPATCHER_STOPPING"
	}
	if err := d.persistFailure(ctx, job, errorCode); err != nil {
		d.stateMu.RUnlock()
		return false, err
	}
	d.stateMu.RUnlock()
	return false, nil
}

// Run sends queued changes and waits for Kafka acknowledgements outside the
// originating HTTP request. Kafka failures are the only normal path that writes
// FailureStore. A second Run call is ignored.
func (d *AsyncDispatcher) Run(ctx context.Context) {
	if d == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancelRun := context.WithCancel(ctx)

	d.lifecycleMu.Lock()
	if d.started {
		d.lifecycleMu.Unlock()
		cancelRun()
		return
	}
	d.started = true
	d.cancelRun = cancelRun
	d.lifecycleMu.Unlock()

	defer func() {
		cancelRun()
		d.lifecycleMu.Lock()
		d.finished = true
		d.cancelRun = nil
		close(d.doneCh)
		d.lifecycleMu.Unlock()
	}()
	for {
		if runCtx.Err() != nil {
			d.persistQueuedOnShutdown()
			return
		}
		select {
		case <-runCtx.Done():
			d.persistQueuedOnShutdown()
			return
		case <-d.stopCh:
			d.persistQueuedOnShutdown()
			return
		case job := <-d.queue:
			d.deliver(runCtx, job)
		}
	}
}

// Shutdown stops accepting healthy-path queue entries, cancels any in-flight
// Kafka request, persists the remaining queue, and waits for Run to finish.
// It must complete before the Kafka publisher and PostgreSQL pool are closed.
func (d *AsyncDispatcher) Shutdown(ctx context.Context) error {
	if d == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	d.stateMu.Lock()
	d.stopping = true
	d.stateMu.Unlock()
	// Wait for any fallback persistence already admitted by Dispatch before
	// returning to the resource closer. Once closed, no new DB work can start.
	defer func() {
		d.stateMu.Lock()
		d.closed = true
		d.stateMu.Unlock()
	}()
	d.stopOnce.Do(func() { close(d.stopCh) })

	d.lifecycleMu.Lock()
	started := d.started
	finished := d.finished
	cancelRun := d.cancelRun
	if !started {
		// Shutdown owns the lifecycle when the service never started Run.
		d.started = true
	}
	d.lifecycleMu.Unlock()

	if cancelRun != nil {
		cancelRun()
	}
	if !started {
		d.persistQueuedOnShutdown()
		d.lifecycleMu.Lock()
		d.finished = true
		close(d.doneCh)
		d.lifecycleMu.Unlock()
		return nil
	}
	if finished {
		return nil
	}
	select {
	case <-d.doneCh:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for Context sync async dispatcher shutdown: %w", ctx.Err())
	}
}

func (d *AsyncDispatcher) deliver(ctx context.Context, job queuedFileChange) {
	publishCtx, cancelPublish := context.WithTimeout(ctx, d.publishTimeout)
	publishErr := d.publisher.Publish(publishCtx, job.message)
	cancelPublish()
	if publishErr == nil {
		return
	}
	errorCode := fmt.Sprintf("%T", publishErr)
	if ctx.Err() != nil {
		errorCode = "ASYNC_DISPATCHER_SHUTDOWN"
	}
	if err := d.persistFailure(ctx, job, errorCode); err != nil {
		log.Printf("[context-sync] async Kafka failure persistence failed object_type=%s error_type=%T", job.change.ObjectType, err)
	}
}

func (d *AsyncDispatcher) persistFailure(ctx context.Context, job queuedFileChange, errorCode string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Failure persistence must survive cancellation of the originating request
	// and cancellation of the delivery loop during graceful shutdown.
	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(ctx), d.publishTimeout)
	defer cancelStore()
	if err := d.failures.StoreFailed(
		storeCtx,
		job.change.ObjectType,
		job.change.ObjectID,
		job.change.EventID,
		job.change.OccurredAt,
		job.change.OccurredAt.Add(d.retryDelay),
		errorCode,
	); err != nil {
		return fmt.Errorf("store failed Context sync Kafka delivery: %w", err)
	}
	return nil
}

func (d *AsyncDispatcher) persistQueuedOnShutdown() {
	d.stateMu.Lock()
	d.stopping = true
	pending := make([]queuedFileChange, 0, len(d.queue))
	for {
		select {
		case job := <-d.queue:
			pending = append(pending, job)
		default:
			d.stateMu.Unlock()
			for _, job := range pending {
				if err := d.persistFailure(context.Background(), job, "ASYNC_DISPATCHER_SHUTDOWN"); err != nil {
					log.Printf("[context-sync] shutdown queue persistence failed object_type=%s error_type=%T", job.change.ObjectType, err)
				}
			}
			return
		}
	}
}

type FileChange struct {
	ObjectType string
	ObjectID   string
	EventID    string
	OccurredAt time.Time
}

func BuildFileChangeMessage(namespaceID string, change FileChange) (Message, error) {
	namespaceID = strings.TrimSpace(namespaceID)
	objectID := strings.TrimSpace(change.ObjectID)
	eventID := strings.TrimSpace(change.EventID)
	objectType := strings.TrimSpace(change.ObjectType)
	if namespaceID == "" || objectID == "" || eventID == "" || !isSyncFileObjectType(objectType) || change.OccurredAt.IsZero() {
		return Message{}, fmt.Errorf("invalid Context sync file change")
	}
	payload := syncFilePayload{
		SyncMode:   syncFileModeObjectDirty,
		ObjectType: objectType,
		ObjectID:   objectID,
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return Message{}, fmt.Errorf("encode Context sync payload: %w", err)
	}
	envelope := syncFileEnvelope{
		EventID:       eventID,
		Module:        syncFileModule,
		EventType:     syncFileEventType,
		NamespaceID:   namespaceID,
		OccurredAt:    change.OccurredAt.UTC(),
		SchemaVersion: syncFileSchemaVersion,
		Payload:       payloadJSON,
	}
	value, err := json.Marshal(envelope)
	if err != nil {
		return Message{}, fmt.Errorf("encode Context sync envelope: %w", err)
	}
	return Message{
		Key:   []byte(strings.Join([]string{namespaceID, objectType, objectID}, ":")),
		Value: value,
	}, nil
}
