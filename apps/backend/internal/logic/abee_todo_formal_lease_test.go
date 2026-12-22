package logic

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestAbeeTodoFormalLeaseIdentityIsScopedToEnvironmentAndApp(t *testing.T) {
	one := abeeTodoFormalLeaseName("test", "abee-dev")
	if one == abeeTodoFormalLeaseName("prod", "abee-dev") ||
		one == abeeTodoFormalLeaseName("test", "abee-prod") || len(one) > 64 {
		t.Fatalf("unsafe TODO lease scope: %q", one)
	}
}

func TestRunAbeeTodoFormalLeasedLoopNeverTicksWithoutLease(t *testing.T) {
	store := &fakeLeaseStore{grant: []bool{false}}
	ctx, cancel := context.WithCancel(context.Background())
	var calls int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunAbeeTodoFormalLeasedLoop(ctx, store, "holder", 10*time.Millisecond,
			func(context.Context) (AbeeTodoFormalTickResult, error) {
				atomic.AddInt32(&calls, 1)
				return AbeeTodoFormalTickResult{}, nil
			}, nil)
	}()
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatal("TODO inference ran without DB lease")
	}
}

func TestRunAbeeTodoFormalLeasedLoopStopsOnCancellation(t *testing.T) {
	store := &fakeLeaseStore{grant: []bool{true}}
	ctx, cancel := context.WithCancel(context.Background())
	var calls int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunAbeeTodoFormalLeasedLoop(ctx, store, "holder", time.Hour,
			func(context.Context) (AbeeTodoFormalTickResult, error) {
				atomic.AddInt32(&calls, 1)
				cancel()
				return AbeeTodoFormalTickResult{}, nil
			}, nil)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("TODO lease runner did not stop")
	}
	if atomic.LoadInt32(&calls) != 1 || atomic.LoadInt32(&store.releases) != 1 {
		t.Fatalf("tick calls=%d lease releases=%d", calls, store.releases)
	}
}
