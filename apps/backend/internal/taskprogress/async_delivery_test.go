package taskprogress

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func receiveJob[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case job := <-channel:
		return job
	case <-time.After(2 * time.Second):
		t.Fatal("delivery did not progress")
		var zero T
		return zero
	}
}

func stopDelivery[T any](t *testing.T, delivery *asyncDelivery[T]) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := delivery.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestAsyncDeliverySendsImmediatelyWithoutSuccessPersistence(t *testing.T) {
	started, release := make(chan int, 2), make(chan struct{})
	finished := make(chan int, 2)
	var stored atomic.Int32
	delivery := newAsyncDelivery(time.Second, []DeliveryOptions{{QueueSize: 2}}, func(ctx context.Context, job int) error {
		started <- job
		select {
		case <-release:
			finished <- job
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, func(context.Context, int, error) error { stored.Add(1); return nil }, nil)
	delivery.Start()
	if err := delivery.Dispatch(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if got := receiveJob(t, started); got != 1 {
		t.Fatalf("job=%d", got)
	}
	// Dispatch returns while Kafka acknowledgement is still blocked.
	if err := delivery.Dispatch(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	close(release)
	if got := receiveJob(t, started); got != 2 {
		t.Fatalf("job=%d", got)
	}
	receiveJob(t, finished)
	receiveJob(t, finished)
	stopDelivery(t, delivery)
	if stored.Load() != 0 {
		t.Fatal("successful delivery wrote compensation")
	}
}

func TestAsyncDeliveryFailureAndSaturationPersist(t *testing.T) {
	for _, saturated := range []bool{false, true} {
		t.Run(map[bool]string{false: "send failure", true: "queue full"}[saturated], func(t *testing.T) {
			stored := make(chan int, 3)
			delivery := newAsyncDelivery(time.Second, []DeliveryOptions{{QueueSize: 1}}, func(context.Context, int) error { return errors.New("downstream unavailable") },
				func(_ context.Context, job int, cause error) error {
					if cause == nil {
						t.Error("missing cause")
					}
					stored <- job
					return nil
				}, nil)
			if !saturated {
				delivery.Start()
			}
			if err := delivery.Dispatch(context.Background(), 1); err != nil {
				t.Fatal(err)
			}
			want := 1
			if saturated {
				want = 2
				if err := delivery.Dispatch(context.Background(), 2); err != nil {
					t.Fatal(err)
				}
			}
			if got := receiveJob(t, stored); got != want {
				t.Fatalf("stored=%d want=%d", got, want)
			}
			stopDelivery(t, delivery)
			if saturated && receiveJob(t, stored) != 1 {
				t.Fatal("shutdown did not persist pending job")
			}
		})
	}
}

func TestAsyncDeliveryFallbackErrorAndShutdown(t *testing.T) {
	stored := make(chan int, 3)
	started := make(chan int, 1)
	delivery := newAsyncDelivery(time.Second, []DeliveryOptions{{QueueSize: 1}}, func(ctx context.Context, job int) error {
		started <- job
		<-ctx.Done()
		return ctx.Err()
	}, func(ctx context.Context, job int, _ error) error {
		if ctx.Err() != nil {
			t.Error("persistence inherited canceled context")
		}
		stored <- job
		return nil
	}, nil)
	delivery.Start()
	_ = delivery.Dispatch(context.Background(), 1)
	receiveJob(t, started)
	_ = delivery.Dispatch(context.Background(), 2)
	stopDelivery(t, delivery)
	if receiveJob(t, stored) != 1 || receiveJob(t, stored) != 2 {
		t.Fatal("shutdown lost pending delivery")
	}
	if err := delivery.Dispatch(context.Background(), 3); err == nil {
		t.Fatal("closed dispatcher accepted delivery")
	}

	delivery = newAsyncDelivery(time.Second, []DeliveryOptions{{QueueSize: 1}}, nil,
		func(context.Context, int, error) error { return errors.New("database unavailable") }, nil)
	_ = delivery.Dispatch(context.Background(), 1)
	if err := delivery.Dispatch(context.Background(), 2); err == nil {
		t.Fatal("fallback persistence failure hidden")
	}
	if err := delivery.Stop(context.Background()); err == nil {
		t.Fatal("shutdown persistence failure hidden")
	}
}

func TestAsyncDeliveryRecoveryDoesNotPollAtHealthyFrequency(t *testing.T) {
	calls := make(chan struct{}, 4)
	delivery := newAsyncDelivery(time.Second, nil, func(context.Context, int) error { return nil },
		func(context.Context, int, error) error { return nil }, func(context.Context) error { calls <- struct{}{}; return nil })
	if delivery.interval != 30*time.Second || cap(delivery.queue) != 1024 {
		t.Fatal("unexpected defaults")
	}
	delivery.Start()
	receiveJob(t, calls)
	select {
	case <-calls:
		t.Fatal("idle dispatcher repeated recovery immediately")
	case <-time.After(20 * time.Millisecond):
	}
	stopDelivery(t, delivery)
}
