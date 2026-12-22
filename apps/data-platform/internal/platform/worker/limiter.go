package worker

import (
	"context"
	"fmt"
)

type Limiter struct {
	name      string
	semaphore chan struct{}
}

func NewLimiter(name string, concurrency int) (*Limiter, error) {
	if name == "" {
		return nil, fmt.Errorf("worker limiter name is required")
	}
	if concurrency <= 0 {
		return nil, fmt.Errorf("worker limiter concurrency must be positive")
	}
	return &Limiter{name: name, semaphore: make(chan struct{}, concurrency)}, nil
}

func (l *Limiter) Do(ctx context.Context, task func(context.Context) error) error {
	if task == nil {
		return fmt.Errorf("worker task is required")
	}
	select {
	case l.semaphore <- struct{}{}:
		defer func() { <-l.semaphore }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return task(ctx)
}

func (l *Limiter) Name() string { return l.name }
