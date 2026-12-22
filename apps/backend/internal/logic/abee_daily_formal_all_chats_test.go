package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func formalAllChatsConfig(t *testing.T) config.LarkAbeeConf {
	t.Helper()
	var c config.LarkAbeeConf
	if err := json.Unmarshal([]byte(`{"AppID":"app","DailySummaryEnabled":true,"DailySummaryCollectEnabled":true,"DailySummaryOrdinaryEnabled":true,"DailySummaryTodoStatusEnabled":true,"DailySummarySendTime":"08:30","DailySummaryAllChatsEnabled":true}`), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDailyFormalAllChatsDoesNotRequirePinnedGroups(t *testing.T) {
	c := formalAllChatsConfig(t)
	allowed, err := validateAbeeOrdinaryPublicationConfig("prod", c)
	if err != nil || len(allowed) != 0 {
		t.Fatalf("formal discovery must replace pinned groups: %v %v", allowed, err)
	}
}

func TestDailyFormalAllChatsRejectsMixedModes(t *testing.T) {
	for _, change := range []func(*config.LarkAbeeConf){
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugEnabled = true },
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugAllChatsEnabled = true },
		func(c *config.LarkAbeeConf) { c.DailySummaryOrdinaryTestChatIDs = []string{"oc_pin"} },
		func(c *config.LarkAbeeConf) { c.DailySummaryCollectEnabled = false },
		func(c *config.LarkAbeeConf) { c.DailySummarySendTime = "" },
	} {
		c := formalAllChatsConfig(t)
		change(&c)
		if _, err := validateAbeeOrdinaryPublicationConfig("prod", c); err == nil {
			t.Fatal("ambiguous or incomplete formal all-chat configuration accepted")
		}
	}
}

func TestDailyFormalAllChatsInventoryAndLifecycle(t *testing.T) {
	now := time.Now()
	rows := make([]repo.AbeeDailyChatCandidate, 1200)
	for i := range rows {
		rows[i] = repo.AbeeDailyChatCandidate{ChatID: fmt.Sprintf("oc_%d", i), Scope: "unbound", Generation: 1, JoinedAt: now.Add(-24 * time.Hour)}
	}
	rows[0].Scope = "auto_requirement"
	rows[1].Scope = "other_binding"
	s := &dailyFormalInventory{env: "prod", app: "app"}
	if err := s.replace(rows, true, now); err != nil {
		t.Fatal(err)
	}
	view := dailyFormalGroupInventory{snapshot: s, chat: "oc_1199"}
	got, fresh, err := view.DailyChatCandidates(context.Background(), "prod", "app", now.Add(time.Second), 10*time.Minute, 1)
	if err != nil || !fresh || len(got) != 1 || got[0].ChatID != "oc_1199" {
		t.Fatalf("large inventory lookup: %v %v %v", got, fresh, err)
	}
	for _, q := range []struct {
		env, app string
		at       time.Time
	}{{"test", "app", now}, {"prod", "other", now}, {"prod", "app", now.Add(61 * time.Second)}} {
		if _, fresh, _ := view.DailyChatCandidates(context.Background(), q.env, q.app, q.at, 10*time.Minute, 1); fresh {
			t.Fatal("cross scope or expired cache accepted")
		}
	}
	active := map[string]context.CancelFunc{}
	contexts := map[string]context.Context{}
	starts := 0
	start := func(ctx context.Context, chat string) { contexts[chat] = ctx; starts++ }
	reconcileDailyFormalGroups(context.Background(), rows, active, start)
	if len(active) != 1199 || starts != 1199 || contexts["oc_0"] != nil || contexts["oc_1"] == nil {
		t.Fatal("routing incomplete")
	}
	reconcileDailyFormalGroups(context.Background(), rows, active, start)
	if starts != 1199 {
		t.Fatal("duplicate group loops")
	}
	rows[1].Scope = "auto_requirement"
	reconcileDailyFormalGroups(context.Background(), rows[:2], active, start)
	if len(active) != 0 || contexts["oc_1"].Err() == nil || contexts["oc_1199"].Err() == nil {
		t.Fatal("removed/reclassified group not stopped")
	}
	rows[1].Scope = "other_binding"
	rows[1].Generation = 2
	reconcileDailyFormalGroups(context.Background(), rows[:2], active, start)
	if starts != 1200 || contexts["oc_1"].Err() != nil {
		t.Fatal("rejoin not started")
	}
	for _, cancel := range active {
		cancel()
	}
	if err := s.replace(rows, false, now); err == nil {
		t.Fatal("partial inventory accepted")
	}
	if _, fresh, _ := view.DailyChatCandidates(context.Background(), "prod", "app", now, 10*time.Minute, 1); fresh {
		t.Fatal("old cache survived invalid refresh")
	}
	rows[1] = rows[0]
	if err := s.replace(rows, true, now); err == nil {
		t.Fatal("duplicate inventory accepted")
	}
}

func TestDailyFormalAllChatsEnvironmentAndBudget(t *testing.T) {
	c := formalAllChatsConfig(t)
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("test all groups needs explicit opt-in")
	}
	c.DailySummaryTestAllAutoChatsEnabled = true
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err != nil {
		t.Fatal(err)
	}
	if _, err := validateAbeeOrdinaryPublicationConfig("staging", c); err == nil {
		t.Fatal("staging scope expanded")
	}
	for _, n := range []int{-1, 100001} {
		c.DailySummaryAllChatsMaxGroups = n
		if _, err := validateAbeeOrdinaryPublicationConfig("prod", c); err == nil {
			t.Fatal("invalid budget")
		}
	}
}

func TestDailyFormalAllChatsNaturalDaySchedule(t *testing.T) {
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, abeeDailyZone)
	for _, scope := range []string{"unbound", "other_binding", "auto_requirement"} {
		for _, hour := range []int{5, 6, 7, 8, 9} {
			c := formalAllChatsConfig(t)
			r, s := ordinaryRuntimeFixture([]repo.AbeeDailyChatCandidate{{ChatID: "oc_target", Scope: scope, Generation: 1, JoinedAt: day.Add(-time.Hour)}}, c)
			if err := r.tick(context.Background(), day.Add(time.Duration(hour)*time.Hour)); err != nil {
				t.Fatal(err)
			}
			want := 0
			if scope != "auto_requirement" && (hour == 6 || hour == 7) {
				want = 1
			}
			if len(s.daily) != want || len(s.debug) != 0 {
				t.Fatalf("scope=%s hour=%d daily=%d", scope, hour, len(s.daily))
			}
			if want == 1 && (!s.daily[0].WindowStart.Equal(day.AddDate(0, 0, -1)) || !s.daily[0].WindowEnd.Equal(day)) {
				t.Fatal("natural day changed")
			}
		}
	}
	due, err := abeeDailyDeliveryTime(day, "08:30")
	if err != nil || !due.Equal(day.Add(8*time.Hour+30*time.Minute)) {
		t.Fatalf("formal send clock %v %v", due, err)
	}
}

type formalAllChatsBlockingStore struct {
	ordinaryRuntimeStoreSpy
	entered chan struct{}
	release chan struct{}
}

func (s *formalAllChatsBlockingStore) ListOrdinaryBackfillJobs(ctx context.Context, _ string, _ string, _ []string, _ int, _ time.Duration) ([]repo.AbeeDailySummaryJob, error) {
	s.entered <- struct{}{}
	select {
	case <-s.release:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestDailyFormalAllChatsPreparationConcurrencyIncludesBackfill(t *testing.T) {
	gate := make(chan struct{}, 30)
	entered := make(chan struct{}, 60)
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := ordinaryRuntimeFixture(nil, config.LarkAbeeConf{DailySummaryAllChatsEnabled: true})
			r.gate = gate
			r.store = &formalAllChatsBlockingStore{entered: entered, release: release}
			if err := r.prepareNext(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	for i := 0; i < 30; i++ {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("30 workers failed to start")
		}
	}
	select {
	case <-entered:
		t.Error("backfill exceeded configured concurrency")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	if len(entered) != 30 || len(gate) != 0 {
		t.Fatal("queued groups failed to drain or leaked permit")
	}
}

type formalAllChatsBlockingDelivery struct {
	repo.AbeeDailyQueuedDeliveryRepository
	entered chan struct{}
	release chan struct{}
}

func (s formalAllChatsBlockingDelivery) Claim(ctx context.Context) (*repo.AbeeDailyQueuedDelivery, error) {
	s.entered <- struct{}{}
	select {
	case <-s.release:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestDailyFormalAllChatsDeliveryConcurrency(t *testing.T) {
	gate := make(chan struct{}, 30)
	entered := make(chan struct{}, 60)
	release := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := &abeeDailySummaryProcessor{deliveryGate: gate, deliveries: formalAllChatsBlockingDelivery{entered: entered, release: release}}
			if _, err := p.deliverNext(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	for i := 0; i < 30; i++ {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("30 deliveries failed to start")
		}
	}
	select {
	case <-entered:
		t.Error("delivery exceeded configured concurrency")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	if len(entered) != 30 || len(gate) != 0 {
		t.Fatal("deliveries failed to drain or leaked permit")
	}
}
