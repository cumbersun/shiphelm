package larkopenapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestTodoTaskReadsPaceAcrossConcurrentCallers(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"task-one","completed_at":"0"}}}`)
	})
	var wg sync.WaitGroup
	for n := 0; n < 10; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.GetTodoTask(context.Background(), "task-one"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	if len(starts) != 10 {
		t.Fatalf("GET count=%d", len(starts))
	}
	// Default is a conservative 5/s client budget, not a claim about vendor quota.
	for n := 1; n < len(starts); n++ {
		if starts[n].Sub(starts[n-1]) < 150*time.Millisecond {
			t.Fatalf("read burst interval=%v", starts[n].Sub(starts[n-1]))
		}
	}
}

func TestTodoTaskReadRateLimitStopsStormWithoutBlockingWrites(t *testing.T) {
	var mu sync.Mutex
	gets, posts := 0, 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet {
			gets++
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"code":99991400}`)
			return
		}
		posts++
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"write-once"}}}`)
	})
	_, err := c.GetTodoTask(context.Background(), "one")
	var limited *TodoTaskRateLimitError
	if !errors.As(err, &limited) || limited.RetryAfterSeconds < 120 {
		t.Fatalf("missing server cooldown: %T", err)
	}
	for n := 0; n < 20; n++ {
		_, err = c.GetTodoTask(context.Background(), "later")
		if !errors.As(err, &limited) {
			t.Fatalf("read %d lost cooldown: %T", n, err)
		}
	}
	if _, err = c.todoTaskRequest(context.Background(), http.MethodPost, "", map[string]string{}, true); err != nil {
		t.Fatal(err)
	}
	if gets != 1 || posts != 1 {
		t.Fatalf("storm or write replay: GET=%d POST=%d", gets, posts)
	}
}

func TestTodoTaskPacingCancellationReleasesReadBranch(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"one"}}}`)
	})
	if _, err := c.GetTodoTask(context.Background(), "one"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := c.GetTodoTask(ctx, "cancelled")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait ignored cancellation: %v", err)
	}
	if _, err := c.GetTodoTask(context.Background(), "healthy-later"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("cancelled branch reached HTTP or gate leaked: calls=%d", calls)
	}
}

func TestTodoTaskReadPacingThirtyCallersUsesConfiguredBudget(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"healthy"}}}`)
	})
	c.cfg.TaskReadIntervalMillis = 20
	var wg sync.WaitGroup
	for n := 0; n < 30; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.GetTodoTask(context.Background(), "healthy"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	if len(starts) != 30 || starts[29].Sub(starts[0]) < 550*time.Millisecond {
		t.Fatal("configured shared pacing lost", len(starts))
	}
}

func TestTodoTaskReadCooldownExpiresAndFailuresAreNotRetried(t *testing.T) {
	count := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"code":99991400}`)
			return
		}
		if count == 2 {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"code":503}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"healthy"}}}`)
	})
	_, _ = c.GetTodoTask(context.Background(), "one")
	c.taskReadMu.Lock()
	c.taskReadCooldown = time.Now().Add(-time.Second)
	c.taskReadMu.Unlock()
	if _, err := c.GetTodoTask(context.Background(), "failed"); err == nil {
		t.Fatal("503 became success")
	}
	if count != 2 {
		t.Fatal("failed read was replayed", count)
	}
	if _, err := c.GetTodoTask(context.Background(), "healthy"); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatal("later branch failed", count)
	}
}

func TestTodoTaskSlowReadDoesNotHoldSchedulingGate(t *testing.T) {
	entered := make(chan struct{})
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/task/v2/tasks/slow" {
			close(entered)
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"healthy"}}}`)
	})
	slowCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() { _, err := c.GetTodoTask(slowCtx, "slow"); ended <- err }()
	<-entered
	healthyCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if _, err := c.GetTodoTask(healthyCtx, "healthy"); err != nil {
		t.Fatalf("one slow HTTP held other read: %v", err)
	}
	cancel()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Fatalf("slow read not cancelled: %v", err)
	}
}

func TestTodoTaskColdTokenRefreshDoesNotReleaseReadBurst(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			time.Sleep(500 * time.Millisecond)
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"fixture","expire":7200}`)
			return
		}
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"healthy"}}}`)
	})
	c.token = ""
	c.tokenExpire = time.Time{}
	var wg sync.WaitGroup
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.GetTodoTask(context.Background(), "healthy"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	if len(starts) != 4 {
		t.Fatal("missing reads", len(starts))
	}
	for n := 1; n < len(starts); n++ {
		if starts[n].Sub(starts[n-1]) < 150*time.Millisecond {
			t.Fatalf("token refresh released burst: %v", starts[n].Sub(starts[n-1]))
		}
	}
}
