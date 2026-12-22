package taskprogress

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"
)

// DeliveryOptions controls in-memory capacity and durable failure recovery.
type DeliveryOptions struct {
	QueueSize     int
	RetryInterval time.Duration
}

// asyncDelivery sends healthy traffic without a database queue. Only failures,
// saturation and graceful shutdown persist jobs. Abrupt process loss can lose
// in-memory jobs; downstream idempotency cannot recover an unsent event.
type asyncDelivery[T any] struct {
	queue    chan T
	timeout  time.Duration
	interval time.Duration
	deliver  func(context.Context, T) error
	persist  func(context.Context, T, error) error
	recover  func(context.Context) error
	mu       sync.RWMutex
	started  bool
	stopping bool
	closed   bool
	cancel   context.CancelFunc
	done     chan struct{}
	stopErr  error
}

func newAsyncDelivery[T any](timeout time.Duration, options []DeliveryOptions, deliver func(context.Context, T) error, persist func(context.Context, T, error) error, recover func(context.Context) error) *asyncDelivery[T] {
	config := DeliveryOptions{QueueSize: 1024, RetryInterval: 30 * time.Second}
	if len(options) > 0 {
		if options[0].QueueSize > 0 {
			config.QueueSize = options[0].QueueSize
		}
		if options[0].RetryInterval > 0 {
			config.RetryInterval = options[0].RetryInterval
		}
	}
	return &asyncDelivery[T]{queue: make(chan T, config.QueueSize), timeout: timeout, interval: config.RetryInterval,
		deliver: deliver, persist: persist, recover: recover, done: make(chan struct{})}
}

func (delivery *asyncDelivery[T]) Dispatch(ctx context.Context, job T) error {
	delivery.mu.RLock()
	defer delivery.mu.RUnlock()
	if delivery.closed {
		return ErrNotConfigured
	}
	if !delivery.stopping {
		select {
		case delivery.queue <- job:
			return nil
		default:
		}
	}
	return delivery.store(ctx, job, errors.New("async queue full or stopping"))
}

func (delivery *asyncDelivery[T]) store(ctx context.Context, job T, cause error) error {
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), delivery.timeout)
	defer cancel()
	return delivery.persist(storeCtx, job, cause)
}

func (delivery *asyncDelivery[T]) Start() {
	delivery.mu.Lock()
	defer delivery.mu.Unlock()
	if delivery.started || delivery.stopping {
		return
	}
	delivery.started = true
	ctx, cancel := context.WithCancel(context.Background())
	delivery.cancel = cancel
	go delivery.run(ctx)
}

func (delivery *asyncDelivery[T]) run(ctx context.Context) {
	var retries sync.WaitGroup
	if delivery.recover != nil {
		retries.Add(1)
		go func() {
			defer retries.Done()
			ticker := time.NewTicker(delivery.interval)
			defer ticker.Stop()
			for ctx.Err() == nil {
				// Includes startup recovery of failures left by an earlier process.
				if err := delivery.recover(ctx); err != nil && ctx.Err() == nil {
					log.Printf("TaskProgress compensation: %v", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	defer func() {
		retries.Wait()
		delivery.drain()
	}()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case job := <-delivery.queue:
			publishCtx, cancel := context.WithTimeout(ctx, delivery.timeout)
			err := delivery.deliver(publishCtx, job)
			cancel()
			if err != nil {
				if storeErr := delivery.store(ctx, job, err); storeErr != nil {
					log.Printf("TaskProgress failure persistence: %v", storeErr)
					if ctx.Err() != nil {
						delivery.stopErr = errors.Join(delivery.stopErr, storeErr)
					}
				}
			}
		}
	}
}

func (delivery *asyncDelivery[T]) drain() {
	// Dispatch holds a read lock through fallback persistence, so this barrier
	// also waits for admitted fallback writes before the SQL pool can close.
	delivery.mu.Lock()
	defer delivery.mu.Unlock()
	delivery.stopping = true
	for {
		select {
		case job := <-delivery.queue:
			delivery.stopErr = errors.Join(delivery.stopErr, delivery.store(context.Background(), job, errors.New("async dispatcher shutdown")))
		default:
			delivery.closed = true
			close(delivery.done)
			return
		}
	}
}

func (delivery *asyncDelivery[T]) Stop(ctx context.Context) error {
	delivery.mu.Lock()
	if !delivery.stopping {
		delivery.stopping = true
		if delivery.started {
			delivery.cancel()
		} else {
			go delivery.drain()
		}
	}
	delivery.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-delivery.done:
		return delivery.stopErr
	}
}
