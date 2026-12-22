package worker_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/platform/worker"
)

func TestLimiterBoundsConcurrency(t *testing.T) {
	limiter, err := worker.NewLimiter("context-object", 1)
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	var running atomic.Int32
	done := make(chan struct{})
	go func() {
		_ = limiter.Do(context.Background(), func(context.Context) error {
			running.Add(1)
			close(entered)
			<-release
			running.Add(-1)
			return nil
		})
		close(done)
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := limiter.Do(ctx, func(context.Context) error { return nil }); err == nil {
		t.Fatal("second task entered a full limiter")
	}
	if running.Load() != 1 {
		t.Fatalf("running = %d", running.Load())
	}
	close(release)
	<-done
}
