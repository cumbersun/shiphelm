package larkopenapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentHistoryPageReadsPreserveFreshPaginationAndEvidence(t *testing.T) {
	for _, kind := range []string{"chat", "thread"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 1 {
					close(entered)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				fmt.Fprintf(w, `{"code":0,"data":{"items":[{"message_id":"om_one","body":{"content":"version%d"},"mentions":[{"id": "ou_owner", "key":"@_user_1"}]},{"message_id":"om_nil"},{"message_id":"om_empty","mentions":[]}],"has_more":true,"page_token":"next"}}`, n)
			})
			start := time.Date(2026, 11, 5, 10, 10, 0, 0, time.UTC)
			read := func(ctx context.Context) (ChatMessagesPage, error) {
				if kind == "chat" {
					return c.ListChatMessagesPage(ctx, "oc_group", start, start.Add(10*time.Minute), "first")
				}
				return c.ListThreadMessagesPage(ctx, "omt_thread", "first")
			}
			type result struct {
				page ChatMessagesPage
				err  error
			}
			owner, follower := make(chan result, 1), make(chan result, 1)
			go func() { p, e := read(context.Background()); owner <- result{p, e} }()
			<-entered
			go func() { p, e := read(context.Background()); follower <- result{p, e} }()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if _, e := read(ctx); !errors.Is(e, context.DeadlineExceeded) {
				t.Fatalf("cancelled history waiter=%v", e)
			}
			unblock()
			a, b := <-owner, <-follower
			if a.err != nil || b.err != nil || calls.Load() != 1 || len(a.page.Items) != 3 || !a.page.HasMore || a.page.PageToken != "next" {
				t.Fatalf("concurrent page read amplified or lost pagination: calls=%d errors=%v/%v", calls.Load(), a.err, b.err)
			}
			if a.page.Items[1].Mentions != nil || a.page.Items[2].Mentions == nil || string(a.page.Items[0].Mentions[0]) != `{"id": "ou_owner", "key":"@_user_1"}` {
				t.Fatal("history changed original evidence shape")
			}
			a.page.Items[0].Mentions[0][0] = 'X'
			a.page.Items[0].Body.Content = "caller edit"
			if b.page.Items[0].Mentions[0][0] != '{' || b.page.Items[0].Body.Content != "version1" {
				t.Fatal("callers share mutable history evidence")
			}
			later, e := read(context.Background())
			if e != nil || calls.Load() != 2 || later.Items[0].Body.Content != "version2" {
				t.Fatal("completed history was cached; later edits could disappear", e)
			}
		})
	}
}

func TestHistorySharingSeparatesScopeCursorAndDoesNotCacheErrors(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"code":99991400,"msg":"rate limited"}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":false}}`)
	})
	if _, e := c.ListThreadMessagesPage(context.Background(), "omt_a", ""); e == nil {
		t.Fatal("rate limit lost")
	}
	p, e := c.ListThreadMessagesPage(context.Background(), "omt_a", "")
	if e != nil || calls.Load() != 2 || p.Items == nil {
		t.Fatal("error was cached or empty shape lost", e)
	}
	for _, q := range []struct{ id, cursor string }{{"omt_b", ""}, {"omt_a", "next"}} {
		if _, e = c.ListThreadMessagesPage(context.Background(), q.id, q.cursor); e != nil {
			t.Fatal(e)
		}
	}
	start := time.Date(2026, 11, 5, 10, 10, 0, 0, time.UTC)
	for _, q := range []struct {
		id, cursor string
		offset     time.Duration
	}{{"oc_a", "", 0}, {"oc_a", "next", 0}, {"oc_a", "", time.Minute}, {"oc_b", "", 0}} {
		if _, e = c.ListChatMessagesPage(context.Background(), q.id, start.Add(q.offset), start.Add(q.offset+10*time.Minute), q.cursor); e != nil {
			t.Fatal(e)
		}
	}
	if calls.Load() != 8 {
		t.Fatal("history scope/cursor reads were reused", calls.Load())
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = c.ListThreadMessagesPage(cancelled, "omt_a", ""); !errors.Is(e, context.Canceled) || calls.Load() != 8 {
		t.Fatal("cancelled caller started a request", e)
	}
}
