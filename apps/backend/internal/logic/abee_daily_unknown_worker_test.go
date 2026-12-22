package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
)

const unknownBatchFrozen = `{"config":{"wide_screen_mode":true},"header":{"title":{"tag":"plain_text","content":"讨论总结"},"template":"blue"},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"最终结论 [来源](https://example.test/source)"}}]}`
const unknownBatchRemote = `{"title":"讨论总结","elements":[[{"tag":"text","text":"最终结论 "},{"tag":"a","href":"https://example.test/source","text":"来源"}]]}`

type unknownBatchFixture struct {
	mu           sync.Mutex
	rows         map[string]repo.AbeeDailyUnknownReceipt
	confirmed    map[string]string
	faults       map[string]string
	active, peak int
	scanErr      error
}

func newUnknownBatchFixture(n int) *unknownBatchFixture {
	f := &unknownBatchFixture{rows: map[string]repo.AbeeDailyUnknownReceipt{}, confirmed: map[string]string{}, faults: map[string]string{}}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("job-%03d", i)
		f.rows[id] = repo.AbeeDailyUnknownReceipt{JobID: id, Environment: "test", AppID: "app", ChatID: id, Content: unknownBatchFrozen, AttemptedAt: time.Now().Add(-3 * time.Minute).Truncate(time.Second)}
	}
	return f
}
func (f *unknownBatchFixture) ListUnknownCandidates(_ context.Context, _ repo.AbeeDailyUnknownScanScope, after string, limit int) ([]repo.AbeeDailyUnknownCandidate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.scanErr != nil {
		return nil, f.scanErr
	}
	var keys []string
	for id := range f.rows {
		if id > after && f.confirmed[id] == "" {
			keys = append(keys, id)
		}
	}
	sort.Strings(keys)
	var out []repo.AbeeDailyUnknownCandidate
	for _, id := range keys {
		if len(out) == limit {
			break
		}
		out = append(out, repo.AbeeDailyUnknownCandidate{JobID: id, ChatID: id})
	}
	return out, nil
}
func (f *unknownBatchFixture) LoadUnknown(_ context.Context, id, env, app, chat string) (repo.AbeeDailyUnknownReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[id]
	if !ok || r.Environment != env || r.AppID != app || r.ChatID != chat || f.confirmed[id] != "" {
		return r, errors.New("scope or state changed")
	}
	return r, nil
}
func (f *unknownBatchFixture) ConfirmUnknown(_ context.Context, r repo.AbeeDailyUnknownReceipt, mid string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.confirmed[r.JobID] != "" {
		return errors.New("already confirmed")
	}
	f.confirmed[r.JobID] = mid
	return nil
}
func (f *unknownBatchFixture) ListChatMessages(ctx context.Context, chat string, _, _ time.Time) ([]larkopenapi.ChatMessage, error) {
	f.mu.Lock()
	fault := f.faults[chat]
	r := f.rows[chat]
	f.active++
	if f.active > f.peak {
		f.peak = f.active
	}
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.active--; f.mu.Unlock() }()
	if fault == "hang" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if fault == "panic" {
		panic("reader panic")
	}
	if fault == "429" {
		return nil, errors.New("HTTP 429")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(time.Millisecond):
	}
	m := larkopenapi.ChatMessage{MessageID: "om_" + chat, ChatID: chat, MsgType: "interactive", CreateTime: strconv.FormatInt(r.AttemptedAt.Add(time.Second).UnixMilli(), 10)}
	m.Sender.ID = "app"
	m.Sender.SenderType = "app"
	m.Body.Content = unknownBatchRemote
	if fault == "malformed" {
		m.Body.Content = `{"title":"讨论总结","elements":`
	}
	if fault == "ambiguous" {
		other := m
		other.MessageID += "_dup"
		return []larkopenapi.ChatMessage{m, other}, nil
	}
	return []larkopenapi.ChatMessage{m}, nil
}
func unknownBatchScope() repo.AbeeDailyUnknownScanScope {
	now := time.Now()
	return repo.AbeeDailyUnknownScanScope{Environment: "test", AppID: "app", Campaign: "qc-daily", Start: now.Add(-time.Hour), End: now.Add(time.Hour)}
}

func TestDailyUnknownBatchFaultIsolation(t *testing.T) {
	for _, n := range []int{10, 20, 30} {
		for _, bad := range []int{1, 5, 100} {
			t.Run(fmt.Sprintf("concurrency%d_bad%d", n, bad), func(t *testing.T) {
				f := newUnknownBatchFixture(100)
				for i := 0; i < bad; i++ {
					f.faults[fmt.Sprintf("job-%03d", i)] = "hang"
				}
				start := time.Now()
				r, e := runDailyUnknownBatch(context.Background(), f, f, unknownBatchScope(), "", 100, n, 15*time.Millisecond)
				if e != nil || r.Scanned != 100 || r.Confirmed != 100-bad || r.Unresolved != bad || r.Next != "job-099" {
					t.Fatalf("bad outcome %+v %v", r, e)
				}
				if time.Since(start) > time.Second || f.active != 0 || f.peak > n || f.peak < 2 {
					t.Fatalf("slots not bounded/released active=%d peak=%d elapsed=%v", f.active, f.peak, time.Since(start))
				}
				// End-of-page wraps; unresolved durable rows remain retryable, successful rows do not reappear.
				end, e := runDailyUnknownBatch(context.Background(), f, f, unknownBatchScope(), r.Next, 100, n, 15*time.Millisecond)
				if e != nil || end.Scanned != 0 || end.Next != "" {
					t.Fatalf("cursor did not wrap %+v %v", end, e)
				}
				f.faults = map[string]string{}
				again, e := runDailyUnknownBatch(context.Background(), f, f, unknownBatchScope(), end.Next, 100, n, 15*time.Millisecond)
				if e != nil || again.Confirmed != bad || len(f.confirmed) != 100 || f.active != 0 {
					t.Fatalf("later retry blocked %+v %v", again, e)
				}
			})
		}
	}
}
func TestDailyUnknownBatchErrorsDoNotStarveNextPage(t *testing.T) {
	f := newUnknownBatchFixture(40)
	faults := []string{"hang", "429", "panic", "malformed", "ambiguous"}
	for i := 0; i < 20; i++ {
		f.faults[fmt.Sprintf("job-%03d", i)] = faults[i%len(faults)]
	}
	r, e := runDailyUnknownBatch(context.Background(), f, f, unknownBatchScope(), "", 20, 10, 10*time.Millisecond)
	if e != nil || r.Unresolved != 20 || r.Confirmed != 0 {
		t.Fatalf("unsafe fault outcome %+v %v", r, e)
	}
	r, e = runDailyUnknownBatch(context.Background(), f, f, unknownBatchScope(), r.Next, 20, 10, 10*time.Millisecond)
	if e != nil || r.Confirmed != 20 || r.Unresolved != 0 || len(f.confirmed) != 20 {
		t.Fatalf("bad first page starved later healthy page %+v %v", r, e)
	}
}
func TestDailyUnknownBatchCancelAndScanFailure(t *testing.T) {
	f := newUnknownBatchFixture(5)
	for id := range f.rows {
		f.faults[id] = "hang"
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(time.Millisecond); cancel() }()
	r, e := runDailyUnknownBatch(ctx, f, f, unknownBatchScope(), "before", 5, 2, time.Second)
	if !errors.Is(e, context.Canceled) || r.Next != "before" || f.active != 0 || len(f.confirmed) != 0 {
		t.Fatalf("cancel lost cursor or leaked work %+v %v", r, e)
	}
	f.scanErr = errors.New("db unavailable")
	r, e = runDailyUnknownBatch(context.Background(), f, f, unknownBatchScope(), "before", 5, 2, time.Second)
	if e == nil || r.Next != "before" {
		t.Fatalf("scan failure lost cursor %+v %v", r, e)
	}
}

func TestDailyUnknownWorkerRequiresBoundedTestOptIn(t *testing.T) {
	c := recurringDailyQCConfig()
	c.AppID = "app"
	c.DailySummaryUnknownReconcileEnabled = true
	c.DailySummaryConcurrency = 30
	s, stop, concurrency, err := dailyUnknownWorkerSettings("test", c)
	if err != nil || s.Environment != "test" || s.AppID != "app" || s.Campaign != c.DailySummaryDebugRunID || s.Start.IsZero() || s.End.IsZero() || stop.IsZero() || concurrency != 30 {
		t.Fatalf("valid campaign not enabled: %+v %v %d %v", s, stop, concurrency, err)
	}
	for _, mode := range []string{"off", "prod", "pre", "no_expiry", "foreign_campaign", "invalid_concurrency", "formal", "empty_app"} {
		t.Run(mode, func(t *testing.T) {
			bad, env := c, "test"
			switch mode {
			case "off":
				bad.DailySummaryUnknownReconcileEnabled = false
			case "prod", "pre":
				env = mode
			case "no_expiry":
				bad.TodoTaskDebugDispatchEnd = ""
			case "foreign_campaign":
				bad.DailySummaryDebugRunID = "foreign"
			case "invalid_concurrency":
				bad.DailySummaryConcurrency = 33
			case "formal":
				bad.DailySummaryEnabled = true
			case "empty_app":
				bad.AppID = ""
			}
			if _, _, _, err := dailyUnknownWorkerSettings(env, bad); err == nil {
				t.Fatal("unsafe automatic receipt worker enabled")
			}
		})
	}
	// The config default remains off without affecting any pre-existing worker.
	if (config.LarkAbeeConf{}).DailySummaryUnknownReconcileEnabled {
		t.Fatal("reconcile unexpectedly defaults on")
	}
}

func TestDailyUnknownLoopRetriesWithoutStarvingLaterPage(t *testing.T) {
	f := newUnknownBatchFixture(103)
	for i := 0; i < 100; i++ {
		f.faults[fmt.Sprintf("job-%03d", i)] = "hang"
	}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	var outcomes []dailyUnknownBatchResult
	err := runDailyUnknownLoop(ctx, f, f, unknownBatchScope(), 10, time.Millisecond, 10*time.Millisecond, func(r dailyUnknownBatchResult, err error) {
		if err != nil {
			return
		}
		outcomes = append(outcomes, r)
		if len(outcomes) == 3 {
			f.faults = map[string]string{}
		}
		if len(f.confirmed) == 103 {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || len(outcomes) != 4 || outcomes[0].Unresolved != 100 || outcomes[1].Confirmed != 3 || outcomes[2].Next != "" || outcomes[3].Confirmed != 100 || len(f.confirmed) != 103 || f.active != 0 {
		t.Fatalf("durable loop failed recovery/fairness: outcomes=%+v confirmations=%d active=%d err=%v", outcomes, len(f.confirmed), f.active, err)
	}
}
