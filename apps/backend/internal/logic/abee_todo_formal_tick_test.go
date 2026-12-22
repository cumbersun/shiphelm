package logic

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type abeeTodoJoinedSnapshotFake struct {
	ids   []string
	fresh bool
	err   error
}

func (f abeeTodoJoinedSnapshotFake) JoinedChats(context.Context, string, string, time.Time, time.Duration) ([]string, bool, error) {
	return f.ids, f.fresh, f.err
}

func TestRunAbeeTodoFormalTickRejectsStaleOrInvalidSnapshot(t *testing.T) {
	called := false
	process := func(context.Context, string) (bool, error) { called = true; return true, nil }
	for _, snapshot := range []abeeTodoJoinedSnapshotFake{
		{ids: []string{"oc_one"}, fresh: false},
		{ids: []string{"oc_one", "oc_one"}, fresh: true},
		{ids: []string{"wrong"}, fresh: true},
		{err: errors.New("database unavailable")},
	} {
		if _, err := RunAbeeTodoFormalTick(context.Background(), snapshot, "test", "abee-dev", time.Now(),
			5*time.Minute, 2, process); err == nil || called {
			t.Fatalf("bad snapshot reached processing: %+v called=%v err=%v", snapshot, called, err)
		}
	}
}

func TestRunAbeeTodoFormalTickBoundsConcurrencyAndIsolatesGroupFailure(t *testing.T) {
	var active, peak int32
	var mu sync.Mutex
	seen := map[string]bool{}
	process := func(_ context.Context, chatID string) (bool, error) {
		current := atomic.AddInt32(&active, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if current <= old || atomic.CompareAndSwapInt32(&peak, old, current) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		mu.Lock()
		seen[chatID] = true
		mu.Unlock()
		if chatID == "oc_two" {
			return false, errors.New("source page failed")
		}
		return true, nil
	}
	result, err := RunAbeeTodoFormalTick(context.Background(), abeeTodoJoinedSnapshotFake{
		ids: []string{"oc_one", "oc_two", "oc_three"}, fresh: true},
		"test", "abee-dev", time.Now(), 5*time.Minute, 2, process)
	if err == nil || result.EligibleGroups != 3 || result.ProcessedGroups != 2 || result.FailedGroups != 1 ||
		len(seen) != 3 || peak > 2 || peak < 1 {
		t.Fatalf("multi-group tick=%+v seen=%v peak=%d err=%v", result, seen, peak, err)
	}
}

func TestAbeeTodoThousandGroupsUseThirtyBoundedWorkers(t *testing.T) {
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = fmt.Sprintf("oc_%d", i)
	}
	var active, peak, calls atomic.Int32
	entered := make(chan struct{}, 1000)
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		r, e := RunAbeeTodoFormalTick(context.Background(), abeeTodoJoinedSnapshotFake{ids: ids, fresh: true}, "test", "app", time.Now(), time.Minute, 30, func(_ context.Context, id string) (bool, error) {
			n := active.Add(1)
			for old := peak.Load(); n > old; old = peak.Load() {
				if peak.CompareAndSwap(old, n) {
					break
				}
			}
			entered <- struct{}{}
			<-release
			active.Add(-1)
			calls.Add(1)
			if id == "oc_0" {
				return false, errors.New("one group unavailable")
			}
			return true, nil
		})
		if e == nil || r.ProcessedGroups != 999 || r.FailedGroups != 1 {
			done <- fmt.Errorf("result=%+v err=%v", r, e)
		} else {
			done <- nil
		}
	}()
	for i := 0; i < 30; i++ {
		select {
		case <-entered:
		case e := <-done:
			t.Fatalf("did not schedule 30 workers: %v", e)
		case <-time.After(3 * time.Second):
			t.Fatal("workers stalled")
		}
	}
	select {
	case <-entered:
		t.Fatal("exceeded configured 30 in-flight groups")
	default:
	}
	close(release)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 1000 || peak.Load() != 30 {
		t.Fatalf("calls=%d peak=%d", calls.Load(), peak.Load())
	}
}
