package main

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
)

type componentFunc func(context.Context) error

func (f componentFunc) Run(ctx context.Context) error { return f(ctx) }

type nilAwareComponent struct {
	err error
}

func (c *nilAwareComponent) Run(context.Context) error {
	if c == nil {
		return errTypedNilComponentRan
	}
	return c.err
}

var errTypedNilComponentRan = errors.New("typed nil component ran")

func TestRunComponentsRequiresAPI(t *testing.T) {
	if err := runComponents(context.Background(), nil, nil); err == nil {
		t.Fatal("expected missing API error")
	}
}

func TestRunComponentsRunsAPIWithoutWorker(t *testing.T) {
	want := errors.New("api failed")
	err := runComponents(context.Background(), componentFunc(func(context.Context) error { return want }), nil)
	if !errors.Is(err, want) {
		t.Fatalf("error = %v", err)
	}
}

func TestRunComponentsTreatsTypedNilWorkerAsDisabled(t *testing.T) {
	want := errors.New("api failed")
	var worker *nilAwareComponent
	err := runComponents(context.Background(), componentFunc(func(context.Context) error { return want }), worker)
	if !errors.Is(err, want) {
		t.Fatalf("error = %v", err)
	}
	if errors.Is(err, errTypedNilComponentRan) {
		t.Fatalf("typed nil worker must not run: %v", err)
	}
}

func TestRunComponentsCancelsWorkerWhenAPIFails(t *testing.T) {
	want := errors.New("api failed")
	workerStopped := make(chan struct{})
	err := runComponents(context.Background(),
		componentFunc(func(context.Context) error { return want }),
		componentFunc(func(ctx context.Context) error {
			<-ctx.Done()
			close(workerStopped)
			return ctx.Err()
		}),
	)
	if !errors.Is(err, want) || !strings.Contains(err.Error(), "api stopped") {
		t.Fatalf("error = %v", err)
	}
	select {
	case <-workerStopped:
	default:
		t.Fatal("worker was not stopped")
	}
}

func TestRunComponentsStopsBothOnParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 2)
	var stopped atomic.Int32
	runner := componentFunc(func(ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		stopped.Add(1)
		return ctx.Err()
	})
	done := make(chan error, 1)
	go func() { done <- runComponents(ctx, runner, runner) }()
	<-started
	<-started
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("components did not stop")
	}
	if got := stopped.Load(); got != 2 {
		t.Fatalf("stopped = %d", got)
	}
}

func TestEmbeddedWorkerIDUsesPodHostname(t *testing.T) {
	t.Setenv("HOSTNAME", "gate-aicp-data-abc")
	if got := embeddedWorkerID(); got != "api-gate-aicp-data-abc" {
		t.Fatalf("worker ID = %q", got)
	}
}

func TestEmbeddedBackfillWorkerStaysOffWhenJobsAreDisabled(t *testing.T) {
	worker, client, err := newEmbeddedBackfillWorker(context.Background(), config.DefaultConfig())
	if err != nil || worker != nil || client != nil {
		t.Fatalf("worker = %v, client = %v, error = %v", worker, client, err)
	}
}
