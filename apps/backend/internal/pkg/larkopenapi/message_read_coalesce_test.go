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

func TestMessageReadsCoalesceOnlyInFlightAndStillReadAgain(t *testing.T) {
	var calls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	releaseNow := func() { once.Do(func() { close(release) }) }
	defer releaseNow()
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
		fmt.Fprint(w, `{"code":0,"data":{"items":[{"message_id":"om_same","chat_id":"oc_group","body":{"content":"original"},"mentions":[{"key":"@_user_1","id":"ou_owner"}]}]}}`)
	})
	type result struct {
		m   []ChatMessage
		err error
	}
	owner := make(chan result, 1)
	go func() { m, e := c.GetMessageContents(context.Background(), "om_same"); owner <- result{m, e} }()
	<-entered
	follower := make(chan result, 1)
	go func() { m, e := c.GetMessageContents(context.Background(), "om_same"); follower <- result{m, e} }()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.GetMessageContents(ctx, "om_same"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled waiter=%v", err)
	}
	releaseNow()
	first := <-owner
	joined := <-follower
	if first.err != nil || joined.err != nil || len(first.m) != 1 || len(joined.m) != 1 || calls.Load() != 1 {
		t.Fatalf("overlapping read calls=%d err=%v", calls.Load(), first.err)
	}
	first.m[0].Mentions[0][0] = 'X'
	first.m[0].Body.Content = "changed by another caller"
	if joined.m[0].Mentions[0][0] != '{' || joined.m[0].Body.Content != "original" {
		t.Fatal("overlapping callers share mutable evidence")
	}
	// A completed read is never cached: a later edit/recall must be observable.
	second, err := c.GetMessageContents(context.Background(), "om_same")
	if err != nil || len(second) != 1 || calls.Load() != 2 {
		t.Fatalf("later freshness read was cached: calls=%d err=%v", calls.Load(), err)
	}
}

func TestMessageReadKeepsOriginalMentionBytesAndNilShape(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"items":[{"message_id":"om_no_mentions"},{"message_id":"om_empty","mentions":[]},{"message_id":"om_mention","mentions":[{"id": "ou_owner", "key":"@_user_1"}]}]}}`)
	})
	items, err := c.GetMessageContents(context.Background(), "om_received")
	if err != nil || len(items) != 3 {
		t.Fatal(items, err)
	}
	if items[0].Mentions != nil || items[1].Mentions == nil || string(items[2].Mentions[0]) != `{"id": "ou_owner", "key":"@_user_1"}` {
		t.Fatal("read sharing changed original evidence representation")
	}
}
