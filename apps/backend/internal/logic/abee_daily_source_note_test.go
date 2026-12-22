package logic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type dailyPerMessageReader struct {
	abeeDailyHistoryFake
	mu    sync.Mutex
	rows  map[string]larkopenapi.ChatMessage
	fail  map[string]error
	calls int
}

func (r *dailyPerMessageReader) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if err := r.fail[id]; err != nil {
		return nil, err
	}
	return []larkopenapi.ChatMessage{r.rows[id]}, nil
}

func dailySourceNoteFixture(t *testing.T) (*abeeDailySummaryProcessor, *dailyPerMessageReader, *dailyTwoPhaseDeliveryFake, *dailyProcessorSenderFake) {
	t.Helper()
	in := dailyFactsInput()
	second := in.Messages[0]
	second.MessageID = "om_second"
	in.Messages = append(in.Messages[:1:1], second)
	reader := &dailyPerMessageReader{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: in.ChatID}}}, rows: map[string]larkopenapi.ChatMessage{}, fail: map[string]error{}}
	for _, m := range in.Messages {
		reader.rows[m.MessageID] = m
	}
	sources, complete := freezeDailyBodySources(in.Messages, 128)
	facts := []repo.AbeeDailyDisplayFact{
		{Key: "a", Category: "plan", Title: "甲事项", Conclusion: "周五提测", SourceMessageIDs: []string{in.Messages[0].MessageID}, SyncedAt: in.WindowStart},
		{Key: "b", Category: "plan", Title: "乙事项", Conclusion: "周一评审", SourceMessageIDs: []string{"om_second"}, SyncedAt: in.WindowStart},
	}
	base := []byte(`{"elements":[{"tag":"div","text":{"tag":"lark_md","content":"正文"}},{"tag":"div","text":{"tag":"lark_md","content":"来源"}}]}`)
	job := repo.AbeeDailySummaryJob{ID: "note", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "daily", LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}
	store := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: job, LeaseID: "lease", Attempt: abeeDailySourceCheckAttempts, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, FactsLayout: true, BaseCard: base, DisplayFacts: facts, StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: sources, BodySourcesComplete: complete}}}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: reader, bodySourceLimit: 128, deliveries: store, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	return p, reader, store, sender
}

func TestDailyUnreadSourcesPublishWithNotes(t *testing.T) {
	for _, scenario := range []string{"one", "all"} {
		t.Run(scenario, func(t *testing.T) {
			p, reader, store, sender := dailySourceNoteFixture(t)
			reader.fail["om_second"] = errors.New("unavailable")
			if scenario == "all" {
				for id := range reader.rows {
					reader.fail[id] = errors.New("unavailable")
				}
			}
			if _, err := p.deliverDailyDraft(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := store.frozenContent
			if sender.calls != 1 || !strings.Contains(got, "周五提测") || !strings.Contains(got, "周一评审") || strings.Count(got, "发送前未能再次核对原消息") != 1 || strings.Contains(got, "本次不展示") {
				t.Fatalf("sends=%d content=%s", sender.calls, got)
			}
			if marked := strings.Contains(got, "周一评审（发送前未能再次核对原消息）"); marked != (scenario == "one") {
				t.Fatalf("note placement is wrong: %s", got)
			}
		})
	}
}

func TestDailyUnreadContextDoesNotQualifyConfirmedConclusions(t *testing.T) {
	facts := []repo.AbeeDailyDisplayFact{{Conclusion: "周五提测", SourceMessageIDs: []string{"om_read"}}}
	kept, note := annotateDailySources(facts, repo.AbeeDailyBodySourceCheck{Outcome: "unverified", UnreadMessageIDs: []string{"om_context"}})
	if len(kept) != 1 || kept[0].Conclusion != "周五提测" || note != "" {
		t.Fatalf("kept=%+v note=%q", kept, note)
	}
}

func TestDailyUnreadSourcesRetryBeforePublishing(t *testing.T) {
	p, reader, store, sender := dailySourceNoteFixture(t)
	reader.fail["om_second"] = errors.New("unavailable")
	store.claim.Attempt = 1
	if _, err := p.deliverDailyDraft(context.Background()); !errors.Is(err, errDailySourceUnread) || store.retries != 1 || sender.calls != 0 {
		t.Fatalf("first failed check must defer: err=%v retries=%d sends=%d", err, store.retries, sender.calls)
	}
	delete(reader.fail, "om_second")
	store.claim.Attempt = 2
	if _, err := p.deliverDailyDraft(context.Background()); err != nil || sender.calls != 1 || strings.Contains(store.frozenContent, "未能再次核对") {
		t.Fatalf("healthy retry must publish without a note: err=%v content=%s", err, store.frozenContent)
	}
}

func TestDailyChangedSourcesRemoveOnlyTheirConclusions(t *testing.T) {
	p, reader, store, sender := dailySourceNoteFixture(t)
	edited := reader.rows["om_second"]
	edited.Body.Content = `{"text":"已改期"}`
	reader.rows["om_second"] = edited
	if _, err := p.deliverDailyDraft(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := store.frozenContent
	if sender.calls != 1 || !strings.Contains(got, "周五提测") || strings.Contains(got, "周一评审") || !strings.Contains(got, "部分结论的原消息已修改或撤回") {
		t.Fatalf("content=%s", got)
	}
	p, reader, store, sender = dailySourceNoteFixture(t)
	for id, m := range reader.rows {
		m.Body.Content = `{"text":"已改期"}`
		reader.rows[id] = m
	}
	if _, err := p.deliverDailyDraft(context.Background()); err != nil || sender.calls != 0 || store.quietReason != repo.AbeeDailyNoVisibleChange {
		t.Fatalf("nothing left to say must stay silent: err=%v sends=%d reason=%s", err, sender.calls, store.quietReason)
	}
}

func dailyRateLimitedError(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "tenant_access_token") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"t","expire":7200}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"code":99991400,"msg":"request trigger frequency limit"}`)
	}))
	defer srv.Close()
	_, err := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, AppID: "a", AppSecret: "s", BaseURL: srv.URL}).GetMessageContents(context.Background(), "om_x")
	return err
}

func TestDailyRateLimitPausesEveryReadUntilTheNextMinute(t *testing.T) {
	limited := dailyRateLimitedError(t)
	if !larkopenapi.IsRateLimited(limited) || larkopenapi.IsRateLimited(errors.New("code=99991400")) {
		t.Fatalf("only Lark's structured refusal counts: %v", limited)
	}
	p, reader, store, sender := dailySourceNoteFixture(t)
	p.sourcePacer = &abeeDailySourcePacer{}
	for id := range reader.rows {
		reader.fail[id] = limited
	}
	store.claim.Attempt = 1
	// Keep the pause longer than the check budget regardless of the wall clock.
	p.sourcePacer.resume = time.Now().Add(-time.Second)
	check := func() repo.AbeeDailyBodySourceCheck {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		return p.checkDailyBodySources(ctx, store.claim.Draft)
	}()
	if check.Outcome != "unverified" || len(check.UnreadMessageIDs) != 2 || !p.sourcePacer.resume.After(time.Now()) {
		t.Fatalf("check=%+v resume=%s", check, p.sourcePacer.resume)
	}
	before := reader.calls
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.deliverDailyDraft(ctx); !errors.Is(err, context.DeadlineExceeded) || store.claim == nil || store.retries != 0 || sender.calls != 0 || reader.calls != before {
		t.Fatalf("a paused draft must stay unclaimed: err=%v", err)
	}
}

func TestDailySourcePacerSpacesReadsAndRespectsDeadlines(t *testing.T) {
	p := &abeeDailySourcePacer{interval: 10 * time.Millisecond}
	began := time.Now()
	for range 6 {
		if err := p.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(began); elapsed < 45*time.Millisecond {
		t.Fatalf("reads are not spaced: %s", elapsed)
	}
	p.next = time.Now().Add(time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := p.wait(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Until(p.next) > time.Hour+time.Second {
		t.Fatalf("an impossible turn must fail without reserving: %v", err)
	}
	if abeeDailySourceReadInterval*1000 < 80*time.Second {
		t.Fatal("pace must leave part of Lark's minute quota to TODO recognition")
	}
}

type dailyConcurrentReader struct {
	dailyPerMessageReader
	active, peak atomic.Int32
}

func (r *dailyConcurrentReader) GetMessageContents(ctx context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	n := r.active.Add(1)
	defer r.active.Add(-1)
	for {
		peak := r.peak.Load()
		if n <= peak || r.peak.CompareAndSwap(peak, n) {
			break
		}
	}
	time.Sleep(20 * time.Millisecond)
	return r.dailyPerMessageReader.GetMessageContents(ctx, id)
}

func TestDailySourceGateBoundsConcurrentDeliveriesAndIsReleased(t *testing.T) {
	gate := make(chan struct{}, 1)
	reader := &dailyConcurrentReader{}
	var wg sync.WaitGroup
	for range 4 {
		p, base, _, _ := dailySourceNoteFixture(t)
		reader.rows, reader.fail, reader.chats = base.rows, base.fail, base.chats
		p.history, p.sourceGate = reader, gate
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.deliverDailyDraft(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(gate) != 0 || reader.peak.Load() > 2 {
		t.Fatalf("held=%d peak reads=%d", len(gate), reader.peak.Load())
	}
}
