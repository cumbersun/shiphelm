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

func TestTodoTaskCreatePacesAcrossWorkersAndReschedulesUnsent(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/open-apis/task/v2/tasks" {
			t.Error("unexpected task operation")
		}
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"task-one"}}}`)
	})
	c.cfg.TaskCreateIntervalMillis = 100
	in := TodoTaskInput{Summary: "容量验证", AssigneeOpenID: "ou_owner", DueUnixMillis: 1792454400000,
		SourceURL: "https://example.com/source", ClientToken: "stable-intent", Extra: "item"}
	if _, err := c.CreateTodoTask(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := c.CreateTodoTask(ctx, in)
	var deferred *TodoTaskRateLimitError
	if !errors.As(err, &deferred) {
		t.Fatalf("unsent cancellation must remain retryable, got %T", err)
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.CreateTodoTask(context.Background(), in); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	if len(starts) != 6 {
		t.Fatalf("POST count=%d", len(starts))
	}
	for i := 1; i < len(starts); i++ {
		if gap := starts[i].Sub(starts[i-1]); gap < 75*time.Millisecond {
			t.Fatalf("write burst interval=%v", gap)
		}
	}
}
