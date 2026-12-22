package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

// Models the app-wide Task GET admission gate, not independent per-call sleeps.
type dailyPacedStatusGetter struct {
	gate     chan struct{}
	mu       sync.Mutex
	reads    []string
	interval time.Duration
}

func (g *dailyPacedStatusGetter) GetTodoTask(ctx context.Context, guid string) (*larktask.Task, error) {
	select {
	case g.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-g.gate }()
	select {
	case <-time.After(g.interval):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	g.mu.Lock()
	g.reads = append(g.reads, guid)
	g.mu.Unlock()
	return &larktask.Task{Guid: strPtr(guid), Status: strPtr("todo")}, nil
}

func TestDailyPacedTaskInventoryDoesNotExhaustPublicationContext(t *testing.T) {
	end := time.Now()
	rows := &abeeTodoStatusCandidatesFake{}
	prior := &abeeDailyTodoStatusSnapshotFake{}
	for i := 0; i < 142; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		rows.items = append(rows.items, repo.AbeeTodoItem{ID: id, Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: fmt.Sprintf("guid-%d", i)})
		prior.previous = append(prior.previous, repo.AbeeDailyTodoStatusItem{ItemID: id, Status: "todo"})
	}
	getter := &dailyPacedStatusGetter{gate: make(chan struct{}, 1), interval: 5 * time.Millisecond}
	s := &abeeDailyTodoStatusSupport{candidates: rows, getter: getter, snapshots: prior}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	change, err := s.prepare(ctx, repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end})
	if err != nil || ctx.Err() != nil || len(change.current) != 142 {
		t.Fatalf("paced inventory blocked publication: count=%d error=%v parent=%v", len(change.current), err, ctx.Err())
	}
	if len(change.changed) != 0 {
		t.Fatal("read-budget exhaustion fabricated a business transition")
	}
	verified, unknown := 0, 0
	for _, f := range change.current {
		switch f.Status {
		case "todo":
			verified++
		case "unverified":
			unknown++
		default:
			t.Fatalf("unexpected state %s", f.Status)
		}
	}
	if verified == 0 || unknown == 0 {
		t.Fatalf("expected bounded partial remote checks with complete inventory, verified=%d unverified=%d", verified, unknown)
	}
	var snapshot []repo.AbeeDailyTodoStatusItem
	if err := json.Unmarshal(change.snapshot, &snapshot); err != nil || len(snapshot) != 142 {
		t.Fatalf("incomplete comparison baseline: %v / %d", err, len(snapshot))
	}
	for _, f := range snapshot {
		if f.Status != "todo" {
			t.Fatal("uncertainty erased previous verified baseline")
		}
	}
}

func TestDailyBudgetedInventoryStillSendsVerifiedDiscussion(t *testing.T) {
	end := time.Now()
	j := repo.AbeeDailySummaryJob{ID: "budgeted-card", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: end, WindowStart: end.Add(-24 * time.Hour), WindowEnd: end}
	prepared, err := PrepareAbeeDailyPublication(end.Format(time.DateOnly), j.ChatID, []byte("[]"), AbeeDailySummaryResult{SchemaVersion: abeeDailyMarkdownVersion, Outcome: "changes", CardBody: "**验收结论**：保留中文列名。", Items: []AbeeDailySummaryItem{}})
	if err != nil {
		t.Fatal(err)
	}
	rows := &abeeTodoStatusCandidatesFake{}
	prior := &abeeDailyTodoStatusSnapshotFake{}
	for i := 0; i < 142; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		source := fmt.Sprintf("om_old_%d", i)
		if i == 141 {
			source = "om_body"
		}
		rows.items = append(rows.items, repo.AbeeTodoItem{ID: id, Environment: "test", AppID: "app", ChatID: j.ChatID, RunKind: "daily", RecognizedAt: end.Add(-time.Minute), SourceMessageID: source, Status: "CREATED", TaskGUID: fmt.Sprintf("guid-%d", i)})
		prior.previous = append(prior.previous, repo.AbeeDailyTodoStatusItem{ItemID: id, Status: "todo"})
	}
	getter := &dailyPacedStatusGetter{gate: make(chan struct{}, 1), interval: 10 * time.Millisecond}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, LeaseID: "fenced", Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: prepared.CardContent, StateSnapshot: prepared.StateSnapshot, PreviousStateSnapshot: []byte("[]"), BodySources: dailyTestBodySources(t), BodySourcesComplete: true}}}
	sender := &dailyProcessorSenderFake{messageID: "om_final"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: getter, snapshots: prior, readMaxSeconds: 1}}
	started := time.Now()
	if _, err := p.deliverNext(context.Background()); err != nil || sender.calls != 1 || f.retries != 0 || !strings.Contains(f.frozenContent, "保留中文列名") {
		t.Fatalf("bounded status checks blocked verified discussion: sends=%d retries=%d error=%v", sender.calls, f.retries, err)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatal("preflight failed to reserve time for discussion/source checks")
	}
	getter.mu.Lock()
	defer getter.mu.Unlock()
	found := false
	for i, guid := range getter.reads {
		if guid == "guid-141" {
			found = true
			if i >= 4 {
				t.Fatalf("current-card source was behind historical inventory: index=%d", i)
			}
		}
	}
	if !found {
		t.Fatal("current-card task was not checked before the read budget")
	}
}

func TestDailyRemoteBudgetDoesNotHideInventoryOrParentFailure(t *testing.T) {
	end := time.Now()
	scope := AbeeTodoStatusScope{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: "x", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: "x"}}, bad: true}
	expired, cancel := context.WithCancel(context.Background())
	cancel()
	getter := &dailyPacedStatusGetter{gate: make(chan struct{}, 1), interval: time.Millisecond}
	if _, err := collectAbeeTodoStatusFactsWithReadContext(context.Background(), expired, rows, getter, scope, end, 100, 4, 0, nil); err == nil {
		t.Fatal("read expiry bypassed candidate scope validation")
	}
	rows.bad = false
	if _, err := collectAbeeTodoStatusFactsWithReadContext(expired, context.Background(), rows, getter, scope, end, 100, 4, 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("parent cancellation became a successful partial scan: %v", err)
	}
	for _, n := range []int{-1, 11} {
		if _, err := dailyTaskCheckBudget(n); err == nil {
			t.Fatal("unsafe remote check budget accepted")
		}
	}
}

func TestDailyThirtyGroupsSharePacingWithoutLosingCandidateCoverage(t *testing.T) {
	getter := &dailyPacedStatusGetter{gate: make(chan struct{}, 1), interval: time.Millisecond}
	var wg sync.WaitGroup
	failures := make(chan error, 30)
	for n := 0; n < 30; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			end := time.Now()
			chat := fmt.Sprintf("oc_group_%d", n)
			rows := &abeeTodoStatusCandidatesFake{}
			prior := &abeeDailyTodoStatusSnapshotFake{}
			for i := 0; i < 142; i++ {
				id := fmt.Sprintf("00000000-0000-4000-8000-%012d", n*1000+i)
				rows.items = append(rows.items, repo.AbeeTodoItem{ID: id, Environment: "test", AppID: "app", ChatID: chat, RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: id})
				prior.previous = append(prior.previous, repo.AbeeDailyTodoStatusItem{ItemID: id, Status: "todo"})
			}
			// One malformed inventory remains a real failure, isolated from 29 healthy groups.
			rows.bad = n == 7
			s := &abeeDailyTodoStatusSupport{candidates: rows, getter: getter, snapshots: prior, readMaxSeconds: 1}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			result, err := s.prepare(ctx, repo.AbeeDailySummaryJob{ID: chat, Environment: "test", AppID: "app", ChatID: chat, RunKind: "daily", WindowEnd: end})
			if n == 7 {
				if err == nil {
					failures <- fmt.Errorf("invalid group accepted")
				}
				return
			}
			if err != nil || len(result.current) != 142 || len(result.changed) != 0 || ctx.Err() != nil {
				failures <- fmt.Errorf("group %d blocked or lost inventory: %d/%v/%v", n, len(result.current), err, ctx.Err())
			}
		}(n)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
}

type dailyCancellationReceiptStore struct{ dailyTwoPhaseDeliveryFake }

func (s *dailyCancellationReceiptStore) RetryDraft(ctx context.Context, c repo.AbeeDailyDraftClaim, reason string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.dailyTwoPhaseDeliveryFake.RetryDraft(ctx, c, reason)
}

type dailyCancelParentGetter struct{ cancel context.CancelFunc }

func (g dailyCancelParentGetter) GetTodoTask(ctx context.Context, _ string) (*larktask.Task, error) {
	g.cancel()
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestDailyCancelledPreflightReleasesOwnedDraftIndependently(t *testing.T) {
	end := time.Now()
	j := repo.AbeeDailySummaryJob{ID: "cancelled-draft", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}
	f := &dailyCancellationReceiptStore{dailyTwoPhaseDeliveryFake: dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, LeaseID: "owned", Draft: repo.AbeeDailyDeliveryDraft{Version: 2, NoPublishReason: repo.AbeeDailyNoMessages}}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: "00000000-0000-4000-8000-000000000001", Environment: "test", AppID: "app", ChatID: j.ChatID, RunKind: "daily", RecognizedAt: end.Add(-time.Minute), Status: "CREATED", TaskGUID: "task"}}}
	sender := &dailyProcessorSenderFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: dailyCancelParentGetter{cancel}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if _, err := p.deliverNext(ctx); !errors.Is(err, context.Canceled) || f.retries != 1 || sender.calls != 0 {
		t.Fatalf("cancelled parent stranded owned draft: retries=%d sends=%d err=%v", f.retries, sender.calls, err)
	}
}
