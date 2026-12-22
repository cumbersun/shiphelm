package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type dailyPanicHistory struct {
	abeeDailyHistoryFake
	observed context.Context
}

func (h *dailyPanicHistory) ListChats(ctx context.Context) ([]larkopenapi.ChatSummary, error) {
	h.observed = ctx
	panic("private dependency response must not leak")
}

func TestDailyGenerationDependencyPanicBecomesRetryAndReleasesContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	jobs := &dailyProcessorJobsFake{}
	history := &dailyPanicHistory{}
	p := &abeeDailySummaryProcessor{jobs: jobs, history: history, debugRun: &AbeeDailyDebugRun{}, groupTimeout: time.Second}
	j := repo.AbeeDailySummaryJob{ID: "panic-generation", ChatID: "oc_bad", RunKind: "debug", AttemptCount: 1}
	var escaped any
	func() { defer func() { escaped = recover() }(); p.processClaimed(ctx, j) }()
	if escaped != nil {
		t.Fatalf("dependency panic escaped job boundary: %T", escaped)
	}
	if jobs.finishStatus != "RETRYABLE" || jobs.finishCode != "PROCESSING_ERROR" {
		t.Fatalf("failed job not durably released: %s/%s", jobs.finishStatus, jobs.finishCode)
	}
	if history.observed == nil || history.observed.Err() == nil {
		t.Fatal("attempt/heartbeat context left running")
	}
}

func TestDailyGenerationPanicDoesNotStarveOtherChatsOrNextWindows(t *testing.T) {
	for _, n := range []int{10, 20, 30} {
		for _, bad := range []int{1, 5, n} {
			t.Run(fmt.Sprintf("c%d-bad%d", n, bad), func(t *testing.T) {
				// Run sequentially inside each real batch worker, using a separate dependency
				// fake per chat. Only dependencies are injected; the processor and batch are real.
				var jobs []repo.AbeeDailySummaryJob
				base := time.Now().Truncate(10 * time.Minute).Add(-time.Hour)
				for g := 0; g < n; g++ {
					for w := 0; w < 2; w++ {
						jobs = append(jobs, repo.AbeeDailySummaryJob{ID: fmt.Sprintf("%d/%d", g, w), Environment: "test", AppID: "app", ChatID: fmt.Sprintf("oc_%d", g), RunKind: "debug", AttemptCount: 1, LocalDate: time.Now(), WindowStart: base.Add(time.Duration(w) * 10 * time.Minute), WindowEnd: base.Add(time.Duration(w+1) * 10 * time.Minute)})
					}
				}
				outcomes := make(chan string, len(jobs))
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				runAbeeDailyClaimedBatchLimited(ctx, jobs, n, func(ctx context.Context, j repo.AbeeDailySummaryJob) {
					var group, window int
					fmt.Sscanf(j.ID, "%d/%d", &group, &window)
					state := &dailyProcessorJobsFake{}
					p := &abeeDailySummaryProcessor{jobs: state, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, groupTimeout: time.Second}
					if group < bad && window == 0 {
						p.debugRun = &AbeeDailyDebugRun{}
						p.history = &dailyPanicHistory{}
					}
					var escaped any
					func() { defer func() { escaped = recover() }(); p.processClaimed(ctx, j) }()
					if escaped != nil {
						outcomes <- "escaped"
						return
					}
					if state.finishStatus == "RETRYABLE" {
						outcomes <- "retry"
					} else if state.noChangeReason == repo.AbeeDailyNoMessages || state.debugNoChange {
						outcomes <- "healthy"
					} else {
						outcomes <- "wrong"
					}
				})
				close(outcomes)
				counts := map[string]int{}
				for o := range outcomes {
					counts[o]++
				}
				if ctx.Err() != nil || counts["retry"] != bad || counts["healthy"] != 2*n-bad {
					t.Fatalf("isolation failed: %v ctx=%v", counts, ctx.Err())
				}
			})
		}
	}
}

type dailyPanicSender struct{ calls int }

func (s *dailyPanicSender) SendMessageWithUUID(context.Context, string, string, string, string, string) (string, error) {
	s.calls++
	panic("private send result")
}
func TestDailyDeliveryPanicCannotEscapeOrRepeatFrozenSend(t *testing.T) {
	j := repo.AbeeDailySummaryJob{ID: "panic-send", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowEnd: time.Now()}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: []byte(`{"elements":[]}`), StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: dailyTestBodySources(t), BodySourcesComplete: true}, LeaseID: "fake"}}
	sender := &dailyPanicSender{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	var err error
	var escaped any
	func() { defer func() { escaped = recover() }(); _, err = p.deliverNext(context.Background()) }()
	if escaped != nil {
		t.Fatalf("send panic escaped delivery worker: %T", escaped)
	}
	if err == nil || strings.Contains(err.Error(), "private") || sender.calls != 1 || f.retries != 0 || f.messageID != "" {
		t.Fatalf("uncertain send unsafe calls=%d retries=%d err=%v", sender.calls, f.retries, err)
	}
	if claimed, e := p.deliverNext(context.Background()); e != nil || claimed || sender.calls != 1 {
		t.Fatal("frozen send repeated")
	}
}
func TestDailyDeliveryPrecheckPanicReleasesDraftWithoutSending(t *testing.T) {
	j := repo.AbeeDailySummaryJob{ID: "panic-precheck", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowEnd: time.Now()}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, FactsLayout: true, StateSnapshot: []byte(`[]`), NoPublishReason: repo.AbeeDailyNoMessages}, LeaseID: "fake"}}
	sender := &dailyProcessorSenderFake{}
	h := &dailyPanicHistory{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: h, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	var err error
	var escaped any
	func() { defer func() { escaped = recover() }(); _, err = p.deliverNext(context.Background()) }()
	if escaped != nil {
		t.Fatalf("precheck panic escaped: %T", escaped)
	}
	if err == nil || strings.Contains(err.Error(), "private") || f.retries != 1 || sender.calls != 0 || h.observed == nil || h.observed.Err() == nil {
		t.Fatalf("precheck not released: retries=%d sends=%d err=%v", f.retries, sender.calls, err)
	}
	p.history = &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}
	if _, e := p.deliverNext(context.Background()); e != nil || sender.calls != 0 || f.quietReason != repo.AbeeDailyNoMessages {
		t.Fatalf("precheck retry did not finish: %v", e)
	}
}

type dailyPanicBodyReader struct{ abeeDailyHistoryFake }

func (*dailyPanicBodyReader) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	panic("simulated source fault")
}
func TestDailyParallelBodySourcePanicIsUnverified(t *testing.T) {
	m := dailyTestBodyMessage()
	sources, complete := freezeDailyBodySources([]larkopenapi.ChatMessage{m}, 128)
	p := &abeeDailySummaryProcessor{history: &dailyPanicBodyReader{}}
	c := p.checkDailyBodySources(context.Background(), repo.AbeeDailyDeliveryDraft{BodySources: sources, BodySourcesComplete: complete})
	if c.Outcome != "unverified" || c.Checked != 0 || c.CheckedAt.IsZero() {
		t.Fatalf("panic became trusted source: %+v", c)
	}
	p.history = &dailyBodyHistoryFake{rows: []larkopenapi.ChatMessage{m}}
	if after := p.checkDailyBodySources(context.Background(), repo.AbeeDailyDeliveryDraft{BodySources: sources, BodySourcesComplete: complete}); after.Outcome != "verified" {
		t.Fatalf("next healthy source blocked: %+v", after)
	}
}

type dailyPanicTaskGetter struct{}

func (dailyPanicTaskGetter) GetTodoTask(context.Context, string) (*larktask.Task, error) {
	panic("simulated task getter fault")
}
func TestDailyParallelTaskGetterPanicIsUnverified(t *testing.T) {
	end := time.Now()
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: "task-1"}, {ID: "two", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "PENDING"}}}
	facts, e := collectAbeeTodoStatusFacts(context.Background(), rows, dailyPanicTaskGetter{}, AbeeTodoStatusScope{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}, end, 10, 2)
	if e != nil || len(facts) != 2 || facts[0].Status != "unverified" || facts[1].Status != "queued" {
		t.Fatalf("parallel task fault corrupted other facts: %+v %v", facts, e)
	}
}
func TestDailyParallelObjectReaderPanicIsUnverified(t *testing.T) {
	s, r, j := dailyObjectFixture(t)
	s.read = func(context.Context, larkabee.UserIdentity, repo.AbeeDailyObjectReference) (string, error) {
		panic("simulated object fault")
	}
	raw, facts, e := s.prepare(context.Background(), j, []repo.AbeeDailyObjectReference{r})
	if e != nil || len(facts) != 1 || facts[0].Outcome != "unverified" || facts[0].Status != "" || len(raw) == 0 {
		t.Fatalf("panic became trusted object: %+v %v", facts, e)
	}
	s.read = func(context.Context, larkabee.UserIdentity, repo.AbeeDailyObjectReference) (string, error) {
		return "IN_PROGRESS", nil
	}
	if _, facts, e = s.prepare(context.Background(), j, []repo.AbeeDailyObjectReference{r}); e != nil || len(facts) != 1 || facts[0].Outcome != "verified" {
		t.Fatalf("next object read blocked: %+v %v", facts, e)
	}
}
func TestDailyHeartbeatPanicLosesLeaseWithoutStaleFinish(t *testing.T) {
	jobs := &renewalCancellationJobs{entered: make(chan struct{}), renew: func(context.Context) (bool, error) { panic("simulated heartbeat failure") }}
	p := &abeeDailySummaryProcessor{jobs: jobs, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: time.Second}
	p.processClaimedWithHeartbeat(context.Background(), repo.AbeeDailySummaryJob{ID: "lease-panic", Environment: "test", AppID: "app", ChatID: "oc_bound", WindowStart: time.Now().Add(-time.Hour), WindowEnd: time.Now(), AttemptCount: 1}, time.Millisecond)
	if jobs.finishStatus != "" || jobs.finishLive {
		t.Fatal("uncertain renewal wrote stale claim")
	}
}

type dailyPanicFinishStore struct{ dailyProcessorJobsFake }

func (*dailyPanicFinishStore) Finish(context.Context, repo.AbeeDailySummaryJob, string, time.Time, string) (bool, error) {
	panic("simulated unavailable receipt store")
}
func TestDailyFailureReceiptPanicDoesNotEscapeWorker(t *testing.T) {
	h := &dailyPanicHistory{}
	p := &abeeDailySummaryProcessor{jobs: &dailyPanicFinishStore{}, history: h, debugRun: &AbeeDailyDebugRun{}, groupTimeout: time.Second}
	var escaped any
	func() {
		defer func() { escaped = recover() }()
		p.processClaimed(context.Background(), repo.AbeeDailySummaryJob{ID: "fenced-original", RunKind: "debug", AttemptCount: 1})
	}()
	if escaped != nil {
		t.Fatalf("failure persistence panic escaped: %T", escaped)
	}
	if h.observed == nil || h.observed.Err() == nil {
		t.Fatal("broken persistence retained attempt context")
	}
	// A failed persistence call cannot be claimed as success. The original durable
	// claim must expire and be recovered by the existing repository fencing.
}
