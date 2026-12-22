package logic

import (
	"context"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestRecurringThreadBackfillTargetsClosedShortWindow(t *testing.T) {
	now := time.Date(2026, 10, 29, 22, 56, 0, 0, abeeDailyZone)
	start := time.Date(2026, 10, 29, 0, 0, 0, 0, abeeDailyZone)
	threads := &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{cursor: start}, eligible: []string{"oc_group"}}
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", threads: threads, history: history,
		debugScheduleOnly: true, debugInterval: 10 * time.Minute, debugCampaignEnd: start.Add(48 * time.Hour)}
	p.backfillEligibleChats(context.Background(), now)
	if want := time.Date(2026, 10, 29, 22, 40, 0, 0, abeeDailyZone); !threads.cursor.Equal(want) || history.chatReads != 1 {
		t.Fatalf("recurring coverage did not reach latest closed window start: cursor=%s reads=%d", threads.cursor, history.chatReads)
	}
}

type recurringBackfillIndex struct {
	dailyProcessorThreadsFake
	mu      sync.Mutex
	cursors map[string]time.Time
	healthy chan struct{}
}

func (f *recurringBackfillIndex) BackfillCursor(_ context.Context, _, _, chat string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cursors[chat], nil
}
func (f *recurringBackfillIndex) Remember(context.Context, string, string, string, []string) error {
	return nil
}
func (f *recurringBackfillIndex) CoverageReady(context.Context, string, string, string, time.Time) (bool, error) {
	return false, nil
}
func (f *recurringBackfillIndex) MarkCovered(_ context.Context, _, _, chat string, _, end time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cursors[chat] = end
	if chat == "oc_healthy" {
		select {
		case <-f.healthy:
		default:
			close(f.healthy)
		}
	}
	return nil
}

type recurringBackfillHistory struct {
	abeeDailyHistoryFake
	fault string
}

func (f *recurringBackfillHistory) ListChatMessages(ctx context.Context, chat string, _, _ time.Time) ([]larkopenapi.ChatMessage, error) {
	if chat == "oc_bad" {
		if f.fault == "panic" {
			panic("injected backfill reader failure")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, nil
}
func TestRecurringBackfillStalledGroupDoesNotBlockHealthyGroup(t *testing.T) {
	now := time.Date(2026, 10, 29, 22, 56, 0, 0, abeeDailyZone)
	start := time.Date(2026, 10, 29, 0, 0, 0, 0, abeeDailyZone)
	index := &recurringBackfillIndex{dailyProcessorThreadsFake: dailyProcessorThreadsFake{eligible: []string{"oc_bad", "oc_healthy"}}, cursors: map[string]time.Time{"oc_bad": start, "oc_healthy": start}, healthy: make(chan struct{})}
	history := &recurringBackfillHistory{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bad"}, {ChatID: "oc_healthy"}}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", threads: index, history: history, debugScheduleOnly: true, debugInterval: 10 * time.Minute, formalConcurrency: 2}
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	done := make(chan struct{})
	go func() { p.backfillEligibleChats(ctx, now); close(done) }()
	select {
	case <-index.healthy:
	case <-ctx.Done():
		t.Fatal("stalled backfill blocked independent healthy group")
	}
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("backfill did not release after cancellation")
	}
	index.mu.Lock()
	defer index.mu.Unlock()
	if !index.cursors["oc_bad"].Equal(start) {
		t.Fatal("failed history advanced durable coverage")
	}
}

func TestRecurringBackfillReaderPanicReleasesBranch(t *testing.T) {
	now := time.Date(2026, 10, 29, 22, 56, 0, 0, abeeDailyZone)
	start := time.Date(2026, 10, 29, 0, 0, 0, 0, abeeDailyZone)
	index := &recurringBackfillIndex{dailyProcessorThreadsFake: dailyProcessorThreadsFake{eligible: []string{"oc_bad", "oc_healthy"}}, cursors: map[string]time.Time{"oc_bad": start, "oc_healthy": start}, healthy: make(chan struct{})}
	history := &recurringBackfillHistory{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bad"}, {ChatID: "oc_healthy"}}}, fault: "panic"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", threads: index, history: history, debugScheduleOnly: true, debugInterval: 10 * time.Minute, formalConcurrency: 1}
	p.backfillEligibleChats(context.Background(), now)
	select {
	case <-index.healthy:
	default:
		t.Fatal("reader panic consumed preparation worker")
	}
}
