package contextconsumer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
)

const ConsumerName = "context"

type Processor interface {
	Ready(ctx context.Context) error
	Process(ctx context.Context, req domain.ProcessRequest) (domain.ProcessResult, error)
}

type Observer interface {
	ObserveContextMessage(stream, outcome string, duration time.Duration)
	ObserveContextFailure(stream, destination, stage, errorCode string)
}

type Streams struct {
	Files    []messagequeue.Stream
	Retries  []messagequeue.Stream
	Producer messagequeue.Producer
	Observer Observer
}

type Module struct {
	config          config.ContextModuleConfig
	processor       Processor
	streams         Streams
	observer        Observer
	retryBackoff    time.Duration
	retryBackoffMax time.Duration
	running         atomic.Bool
	cancel          context.CancelFunc
	wait            sync.WaitGroup
	errMu           sync.RWMutex
	workerErr       error
	failures        chan error
}

// New keeps the mock/in-memory construction path small. Real Kafka callers use
// NewWithStreams so each worker owns a separate reader in the same group.
func New(cfg config.ContextModuleConfig, processor Processor, stream messagequeue.Stream, observers ...Observer) (*Module, error) {
	files := make([]messagequeue.Stream, 0, cfg.Workers.FileConcurrency)
	if stream != nil {
		for worker := 0; worker < cfg.Workers.FileConcurrency; worker++ {
			files = append(files, stream)
		}
	}
	var observer Observer
	if len(observers) > 0 {
		observer = observers[0]
	}
	return NewWithStreams(cfg, processor, Streams{Files: files, Observer: observer})
}

func NewWithStreams(cfg config.ContextModuleConfig, processor Processor, streams Streams) (*Module, error) {
	if processor == nil {
		return nil, fmt.Errorf("Context processor is required")
	}
	if cfg.Consumer.Enabled && len(streams.Files) == 0 {
		return nil, fmt.Errorf("Context file message streams are required when the consumer is enabled")
	}
	if cfg.Consumer.Enabled && strings.EqualFold(strings.TrimSpace(cfg.Consumer.Driver), "kafka") {
		if len(streams.Retries) == 0 {
			return nil, fmt.Errorf("Context retry message streams are required for Kafka")
		}
		if streams.Producer == nil {
			return nil, fmt.Errorf("Context retry/DLQ producer is required for Kafka")
		}
	}
	retryBackoff, err := time.ParseDuration(cfg.Consumer.RetryBackoff)
	if err != nil || retryBackoff <= 0 {
		return nil, fmt.Errorf("Context retry backoff must be a positive duration")
	}
	retryBackoffMax, err := time.ParseDuration(cfg.Consumer.RetryBackoffMax)
	if err != nil || retryBackoffMax < retryBackoff {
		return nil, fmt.Errorf("Context maximum retry backoff must be at least the retry backoff")
	}
	return &Module{
		config: cfg, processor: processor, streams: streams,
		observer: streams.Observer, retryBackoff: retryBackoff, retryBackoffMax: retryBackoffMax,
		failures: make(chan error, 1),
	}, nil
}

func (m *Module) Name() string { return ConsumerName }

// Errors reports the first fatal worker error. App.Run consumes this channel so
// the process exits after an uncommitted Kafka failure and the deployment can
// restart it instead of leaving a healthy-looking process with no workers.
func (m *Module) Errors() <-chan error {
	if m == nil {
		return nil
	}
	return m.failures
}

func (m *Module) Start(ctx context.Context) error {
	if err := m.processor.Ready(ctx); err != nil {
		return err
	}
	if !m.config.Consumer.Enabled {
		m.running.Store(true)
		log.Printf("Context consumer disabled; service module is ready without message workers")
		return nil
	}
	if err := m.readyMessaging(ctx); err != nil {
		_ = m.closeMessaging()
		return err
	}
	workerCtx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	m.running.Store(true)
	for _, stream := range m.streams.Files {
		m.wait.Add(1)
		go m.runWorker(workerCtx, FileStreamName, stream)
	}
	for _, stream := range m.streams.Retries {
		m.wait.Add(1)
		go m.runWorker(workerCtx, RetryStreamName, stream)
	}
	log.Printf("Context consumer started: driver=%q file_workers=%d retry_workers=%d",
		m.config.Consumer.Driver, len(m.streams.Files), len(m.streams.Retries))
	return nil
}

func (m *Module) runWorker(ctx context.Context, streamName string, stream messagequeue.Stream) {
	defer m.wait.Done()
	for {
		delivery, err := stream.Receive(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, messagequeue.ErrStreamClosed) || ctx.Err() != nil {
				return
			}
			m.failWorker(fmt.Errorf("receive %s message: %w", streamName, err))
			return
		}
		_, err = m.ConsumeDelivery(ctx, delivery, streamName)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.failWorker(fmt.Errorf("handle %s message: %w", streamName, err))
			return
		}
	}
}

// ConsumeDelivery runs one delivery through the same decoder, processor,
// ACK/Retry/DLQ and metrics path used by Kafka workers. It is also the bounded
// entry point used by the dev-only HTTP consumer ingress.
func (m *Module) ConsumeDelivery(ctx context.Context, delivery messagequeue.Delivery, streamName string) (string, error) {
	if m == nil || !m.running.Load() {
		return "failed", fmt.Errorf("Context consumer module is not running")
	}
	streamName = strings.TrimSpace(streamName)
	if streamName == "" {
		return "failed", fmt.Errorf("Context consumer stream name is required")
	}
	startedAt := time.Now()
	outcome, err := m.handleDelivery(ctx, delivery, streamName)
	if err != nil {
		m.observeMessage(streamName, "failed", time.Since(startedAt))
		return "failed", err
	}
	m.observeMessage(streamName, outcome, time.Since(startedAt))
	return outcome, nil
}

func (m *Module) handleDelivery(ctx context.Context, delivery messagequeue.Delivery, streamName string) (string, error) {
	request, err := DecodeProcessRequest(delivery.Value)
	if err != nil {
		return m.handleFailure(ctx, delivery, streamName, domain.ProcessRequest{}, err)
	}
	if streamName == RetryStreamName && request.RetryCount > 0 {
		if err := waitForRetry(ctx, m.retryDelay(request.RetryCount)); err != nil {
			return "failed", delivery.Reject(err)
		}
	}
	result, err := m.processor.Process(ctx, request)
	if err != nil {
		return m.handleFailure(ctx, delivery, streamName, request, err)
	}
	if err := delivery.Ack(); err != nil {
		return "failed", err
	}
	outcome := strings.ToLower(strings.TrimSpace(string(result.Outcome)))
	if outcome == "" {
		outcome = "completed"
	}
	logContextProcessingResult(streamName, request, result)
	return outcome, nil
}

func logContextProcessingResult(streamName string, request domain.ProcessRequest, result domain.ProcessResult) {
	log.Printf("Context file processed: stream=%q outcome=%q event_id=%q trace_id=%q namespace_id=%q object_type=%q object_id=%q retry_count=%d parse_id=%q chunks_written=%d duration_ms=%d",
		strings.TrimSpace(streamName), strings.ToLower(strings.TrimSpace(string(result.Outcome))),
		strings.TrimSpace(request.EventID), strings.TrimSpace(request.TraceID), strings.TrimSpace(request.Ref.NamespaceID),
		strings.TrimSpace(string(request.Ref.ObjectType)), strings.TrimSpace(request.Ref.ObjectID), request.RetryCount,
		strings.TrimSpace(result.ParseID), result.ChunksWritten, result.Duration.Milliseconds())
}

func logContextProcessingFailure(streamName string, request domain.ProcessRequest, failure failureDescription) {
	log.Printf("Context file processing failed: stream=%q event_id=%q trace_id=%q namespace_id=%q object_type=%q object_id=%q retry_count=%d stage=%q error_code=%q retryable=%t",
		strings.TrimSpace(streamName), strings.TrimSpace(request.EventID), strings.TrimSpace(request.TraceID),
		strings.TrimSpace(request.Ref.NamespaceID), strings.TrimSpace(string(request.Ref.ObjectType)),
		strings.TrimSpace(request.Ref.ObjectID), request.RetryCount, strings.TrimSpace(failure.Stage),
		strings.TrimSpace(failure.Code), failure.Retryable)
}

func (m *Module) retryDelay(retryCount int) time.Duration {
	delay := m.retryBackoff
	for attempt := 1; attempt < retryCount && delay < m.retryBackoffMax; attempt++ {
		if delay > m.retryBackoffMax/2 {
			return m.retryBackoffMax
		}
		delay *= 2
	}
	if delay > m.retryBackoffMax {
		return m.retryBackoffMax
	}
	return delay
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (m *Module) handleFailure(ctx context.Context, delivery messagequeue.Delivery, streamName string, request domain.ProcessRequest, cause error) (string, error) {
	failure := describeFailure(cause)
	if request.EventID == "" {
		failure = invalidEventFailure()
	}
	logContextProcessingFailure(streamName, request, failure)
	if m.streams.Producer == nil {
		m.observeFailure(streamName, "reject", failure)
		if err := delivery.Reject(cause); err != nil {
			return "failed", err
		}
		return "rejected", nil
	}
	if failure.Retryable && request.EventID != "" && request.RetryCount < m.config.Consumer.RetryMax {
		value, key, err := rewriteFailure(delivery, request.RetryCount+1, failure)
		if err != nil {
			return "failed", delivery.Reject(fmt.Errorf("prepare Context retry message: %w", err))
		}
		if err := m.streams.Producer.Send(ctx, messagequeue.Message{
			Topic:   m.config.Consumer.FileRetryTopic,
			Key:     key,
			Value:   value,
			Headers: failureHeaders(delivery, request.RetryCount+1, failure),
		}); err != nil {
			m.observeFailure(streamName, "retry_publish_failed", failure)
			return "failed", delivery.Reject(fmt.Errorf("publish Context retry message: %w", err))
		}
		m.observeFailure(streamName, "retry", failure)
		if err := delivery.Ack(); err != nil {
			return "failed", err
		}
		return "retry", nil
	}

	value := delivery.Value
	key := delivery.Key
	if request.EventID != "" {
		rewritten, derivedKey, err := rewriteFailure(delivery, request.RetryCount, failure)
		if err != nil {
			return "failed", delivery.Reject(fmt.Errorf("prepare Context DLQ message: %w", err))
		}
		value = rewritten
		key = derivedKey
	}
	if err := m.streams.Producer.Send(ctx, messagequeue.Message{
		Topic:   m.config.Consumer.DLQTopic,
		Key:     key,
		Value:   value,
		Headers: failureHeaders(delivery, request.RetryCount, failure),
	}); err != nil {
		m.observeFailure(streamName, "dlq_publish_failed", failure)
		return "failed", delivery.Reject(fmt.Errorf("publish Context DLQ message: %w", err))
	}
	m.observeFailure(streamName, "dlq", failure)
	if err := delivery.Ack(); err != nil {
		return "failed", err
	}
	return "dlq", nil
}

func (m *Module) observeMessage(stream, outcome string, duration time.Duration) {
	if m.observer != nil {
		m.observer.ObserveContextMessage(stream, outcome, duration)
	}
}

func (m *Module) observeFailure(stream, destination string, failure failureDescription) {
	if m.observer != nil {
		m.observer.ObserveContextFailure(stream, destination, failure.Stage, failure.Code)
	}
}

func (m *Module) failWorker(err error) {
	m.setWorkerError(err)
	m.running.Store(false)
	select {
	case m.failures <- err:
	default:
	}
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *Module) Stop(ctx context.Context) error {
	m.running.Store(false)
	if m.cancel != nil {
		m.cancel()
	}
	closeErr := m.closeStreams()
	done := make(chan struct{})
	go func() {
		m.wait.Wait()
		close(done)
	}()
	select {
	case <-ctx.Done():
		return errors.Join(closeErr, m.closeProducer(), ctx.Err())
	case <-done:
		return errors.Join(closeErr, m.closeProducer())
	}
}

func (m *Module) Ready(ctx context.Context) error {
	if !m.running.Load() {
		return fmt.Errorf("Context consumer module is not running")
	}
	if err := m.getWorkerError(); err != nil {
		return err
	}
	if err := m.processor.Ready(ctx); err != nil {
		return err
	}
	if m.config.Consumer.Enabled {
		return m.readyMessaging(ctx)
	}
	return nil
}

func (m *Module) readyMessaging(ctx context.Context) error {
	for _, named := range []struct {
		name    string
		streams []messagequeue.Stream
	}{
		{name: FileStreamName, streams: m.streams.Files},
		{name: RetryStreamName, streams: m.streams.Retries},
	} {
		for index, stream := range named.streams {
			if err := stream.Ready(ctx); err != nil {
				return fmt.Errorf("Context %s stream %d is not ready: %w", named.name, index, err)
			}
		}
	}
	if m.streams.Producer != nil {
		if err := m.streams.Producer.Ready(ctx); err != nil {
			return fmt.Errorf("Context retry/DLQ producer is not ready: %w", err)
		}
	}
	return nil
}

func (m *Module) closeMessaging() error {
	return errors.Join(m.closeStreams(), m.closeProducer())
}

func (m *Module) closeStreams() error {
	var closeErr error
	streams := append(append([]messagequeue.Stream(nil), m.streams.Files...), m.streams.Retries...)
	for _, stream := range streams {
		if stream != nil {
			closeErr = errors.Join(closeErr, stream.Close())
		}
	}
	return closeErr
}

func (m *Module) closeProducer() error {
	if m.streams.Producer == nil {
		return nil
	}
	return m.streams.Producer.Close()
}

func (m *Module) setWorkerError(err error) {
	m.errMu.Lock()
	defer m.errMu.Unlock()
	if m.workerErr == nil {
		m.workerErr = err
	}
}

func (m *Module) getWorkerError() error {
	m.errMu.RLock()
	defer m.errMu.RUnlock()
	return m.workerErr
}
