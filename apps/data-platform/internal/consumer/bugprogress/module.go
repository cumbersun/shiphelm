package bugprogressconsumer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	taskstore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

type Engine interface {
	Ready(context.Context) error
	IngestEvent(context.Context, bugv1.Event, string) error
	RunOne(context.Context) (bool, error)
	Scan(context.Context, string, int) error
}
type Observer interface {
	ObserveBugDelivery(outcome string)
}
type Module struct {
	config   config.BugProgressModuleConfig
	service  Engine
	streams  []messagequeue.Stream
	producer messagequeue.Producer
	locker   scanlock.Provider
	cancel   context.CancelFunc
	wait     sync.WaitGroup
	failures chan error
	observer Observer
}

func New(cfg config.BugProgressModuleConfig, service Engine, streams []messagequeue.Stream, producer messagequeue.Producer, locker scanlock.Provider, observer Observer) (*Module, error) {
	if service == nil || locker == nil || cfg.Workers.Concurrency < 1 {
		return nil, errors.New("Bug progress service, scan lock and workers are required")
	}
	if cfg.Consumer.Enabled && (len(streams) == 0 || producer == nil) {
		return nil, errors.New("Bug progress Kafka streams and DLQ producer are required")
	}
	return &Module{config: cfg, service: service, streams: streams, producer: producer, locker: locker, observer: observer, failures: make(chan error, 1)}, nil
}
func (m *Module) Name() string         { return "bug-progress" }
func (m *Module) Errors() <-chan error { return m.failures }
func (m *Module) Ready(ctx context.Context) error {
	if err := m.service.Ready(ctx); err != nil {
		return err
	}
	for _, stream := range m.streams {
		if err := stream.Ready(ctx); err != nil {
			return err
		}
	}
	if m.producer != nil {
		return m.producer.Ready(ctx)
	}
	return nil
}
func (m *Module) Start(ctx context.Context) error {
	if err := m.Ready(ctx); err != nil {
		return err
	}
	ctx, m.cancel = context.WithCancel(ctx)
	for _, stream := range m.streams {
		m.wait.Add(1)
		go m.consume(ctx, stream)
	}
	for i := 0; i < m.config.Workers.Concurrency; i++ {
		m.wait.Add(1)
		go m.work(ctx)
	}
	m.wait.Add(1)
	go m.scan(ctx)
	return nil
}
func (m *Module) consume(ctx context.Context, stream messagequeue.Stream) {
	defer m.wait.Done()
	for ctx.Err() == nil {
		d, err := stream.Receive(ctx)
		if err == nil {
			err = m.consumeDelivery(ctx, d)
		}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, messagequeue.ErrStreamClosed) {
				return
			}
			select {
			case m.failures <- fmt.Errorf("Bug progress consumer: %w", err):
			default:
			}
			m.cancel()
			return
		}
	}
}
func (m *Module) consumeDelivery(ctx context.Context, d messagequeue.Delivery) error {
	outcome := "persist_failed"
	defer func() {
		if m.observer != nil {
			m.observer.ObserveBugDelivery(outcome)
		}
	}()
	ack := func(success string) error {
		outcome = "ack_failed"
		if err := d.Ack(); err != nil {
			return err
		}
		outcome = success
		return nil
	}
	event, err := bugv1.DecodeEvent(d.Value)
	if err != nil {
		outcome = "invalid"
		if m.producer == nil {
			return d.Reject(err)
		}
		headers := append(append([]messagequeue.Header{}, d.Headers...), messagequeue.Header{Key: "x-error-code", Value: []byte("INVALID_BUG_EVENT")})
		if err = m.producer.Send(ctx, messagequeue.Message{Topic: m.config.Consumer.DLQTopic, Key: d.Key, Value: d.Value, Headers: headers}); err != nil {
			outcome = "dlq_failed"
			return d.Reject(err)
		}
		return ack("dlq")
	}
	trace := ""
	for _, h := range d.Headers {
		if strings.EqualFold(h.Key, "traceparent") {
			trace = string(h.Value)
		}
	}
	if err = m.service.IngestEvent(ctx, event, trace); err != nil {
		return d.Reject(err)
	}
	return ack("accepted")
}
func (m *Module) work(ctx context.Context) {
	defer m.wait.Done()
	for ctx.Err() == nil {
		worked, err := m.service.RunOne(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("Bug progress calculation failed: %v", err)
		}
		if worked && err == nil {
			continue
		}
		if !waitContext(ctx, 500*time.Millisecond) {
			return
		}
	}
}
func (m *Module) scan(ctx context.Context) {
	defer m.wait.Done()
	for ctx.Err() == nil {
		err := scanWithLease(ctx, m.locker, 30*time.Second, func(scanCtx context.Context) error {
			return m.service.Scan(scanCtx, taskstore.NewID(), m.config.PageSize)
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("Bug progress five-minute scan failed: %v", err)
		}
		if !waitContext(ctx, nextScanDelay(time.Now())) {
			return
		}
	}
}
func nextScanDelay(now time.Time) time.Duration {
	return now.Truncate(5 * time.Minute).Add(5 * time.Minute).Sub(now)
}
func waitContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
func (m *Module) Stop(ctx context.Context) error {
	if m.cancel != nil {
		m.cancel()
	}
	var err error
	for _, stream := range m.streams {
		err = errors.Join(err, stream.Close())
	}
	if m.producer != nil {
		err = errors.Join(err, m.producer.Close())
	}
	done := make(chan struct{})
	go func() { m.wait.Wait(); close(done) }()
	select {
	case <-ctx.Done():
		return errors.Join(err, ctx.Err())
	case <-done:
		return err
	}
}

// Renewal failure cancels both HTTP and PostgreSQL work before another owner
// can advance the checkpoint. The old requirement daily scanner is unchanged.
func scanWithLease(parent context.Context, locker scanlock.Provider, renewEvery time.Duration, scan func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	lockCtx, stopLock := context.WithTimeout(ctx, 3*time.Second)
	lease, acquired, err := locker.TryAcquire(lockCtx, 2*time.Minute)
	stopLock()
	if err != nil || !acquired {
		return err
	}
	defer func() {
		releaseCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if err := lease.Release(releaseCtx); err != nil {
			log.Printf("Bug scan lock release failed: %v", err)
		}
	}()
	renewed := make(chan error, 1)
	go func() {
		t := time.NewTicker(renewEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				renewed <- nil
				return
			case <-t.C:
				renewCtx, stop := context.WithTimeout(ctx, 3*time.Second)
				err := lease.Renew(renewCtx, 2*time.Minute)
				stop()
				if err != nil {
					cancel()
					renewed <- err
					return
				}
			}
		}
	}()
	err = scan(ctx)
	cancel()
	return errors.Join(err, <-renewed)
}
