package logic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
)

func TestDailyDiscoveryHangLeavesParentBudgetForSummary(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	asker := dailyDeliveryAskerFunc(func(ctx context.Context, _ larkabee.AskInput) (string, []map[string]any, error) {
		<-ctx.Done()
		return "", nil, ctx.Err()
	})
	_, err := DiscoverAbeeDailyReferences(parent, asker, dailyDiscoveryInput())
	if !errors.Is(err, context.DeadlineExceeded) || parent.Err() != nil {
		t.Fatalf("optional discovery consumed parent summary budget: child=%v parent=%v", err, parent.Err())
	}
}

func TestDailyAuthorHangDoesNotConsumeSummaryOrNextAuthor(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	a := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 今天推进"}`)
	b := dailyRefMessage("om_b", "ou_b", `{"text":"BUG-3036 仍阻塞"}`)
	for _, m := range []*larkopenapi.ChatMessage{&a, &b} {
		m.ChatID = "oc_group"
		m.CreateTime = strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	}
	calls := []string{}
	verifier := dailyVerifyAskerFunc(func(ctx context.Context, in larkabee.AskInput) (string, error) {
		calls = append(calls, in.UserID)
		if in.UserID == "user-a" {
			<-ctx.Done()
			return "", ctx.Err()
		}
		return `{"schema_version":"1","results":[{"source_message_id":"om_b","reference":"BUG-3036","object_type":"bug","object_id":"","status":"tool_error"}]}`, nil
	})
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{a, b}}
	_, err := GenerateAbeeDailyDraft(parent, verifier, summary, dailyVerifyResolverFunc(func(_ context.Context, id string) (larkabee.UserIdentity, error) {
		return larkabee.UserIdentity{UserID: strings.Replace(id, "ou_", "user-", 1), UserKey: id}, nil
	}), larkabee.SessionIssuerFunc(func(_ context.Context, id larkabee.UserIdentity) (string, error) {
		return "delegated-" + id.UserID, nil
	}), input)
	if err != nil || parent.Err() != nil || summary.calls != 1 || len(calls) != 2 {
		t.Fatalf("one author blocked next author or summary: err=%v parent=%v calls=%v summary_calls=%d", err, parent.Err(), calls, summary.calls)
	}
	if !strings.Contains(summary.input.Prompt, `"status":"unverified"`) || strings.Contains(summary.input.Prompt, `"status":"verified"`) {
		t.Fatal("timed-out author was not kept unverified")
	}
}

func TestDailyEnrichmentBudgetBoundsAndParentCancellation(t *testing.T) {
	for _, v := range []struct {
		seconds int
		want    time.Duration
	}{{0, time.Minute}, {1, time.Second}, {120, 2 * time.Minute}} {
		got, err := dailyEnrichmentBudget(v.seconds)
		if err != nil || got != v.want {
			t.Fatalf("configured enrichment budget %d: %v %v", v.seconds, got, err)
		}
	}
	for _, v := range []int{-1, 121} {
		if _, err := dailyEnrichmentBudget(v); err == nil {
			t.Fatalf("invalid enrichment limit %d accepted", v)
		}
	}
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	child, stop, err := dailyEnrichmentContext(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !errors.Is(child.Err(), context.Canceled) {
		t.Fatal("enrichment escaped parent cancellation")
	}
}

func TestDailyOrdinaryDiscoveryTimeoutStillStagesIndependentBusiness(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Date(2026, 10, 20, 0, 0, 0, 0, abeeDailyZone)
	joined := start.Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), MembershipGeneration: 1, MembershipJoinedAt: &joined, AttemptCount: 1}
	m := larkopenapi.ChatMessage{MessageID: "om_discussion", ChatID: j.ChatID, CreateTime: millis(start.Add(time.Hour).UnixMilli()), MsgType: "text"}
	m.Sender.ID = "ou_author"
	m.Sender.SenderType = "user"
	m.Body.Content = `{"text":"对账说明改为周五发布，今天先核验来源。"}`
	store := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
	healthy := &ordinaryDailyAskerFake{reply: `{"decision":"publish","markdown":"**发布调整**：对账说明改为周五发布，今天先核验来源。"}`, snapshot: []map[string]any{{"type": "ai", "content": "done"}}}
	ask := dailyDeliveryAskerFunc(func(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
		if strings.Contains(in.Prompt, `"mode":"discover_codrive_references"`) {
			<-ctx.Done()
			return "", nil, ctx.Err()
		}
		return healthy.AskWithSnapshot(ctx, in)
	})
	delivery := &dailyTwoPhaseDeliveryFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: store, ordinary: store, ordinaryMaxAge: 5 * time.Minute, ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) { return ask, nil }, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{m}}, deliveries: delivery, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{}}
	if err := p.processOne(parent, j); err != nil || parent.Err() != nil || !strings.Contains(string(delivery.draft.BaseCard), "周五发布") {
		t.Fatalf("optional discovery held the independent durable draft: err=%v parent=%v staged=%s", err, parent.Err(), delivery.draft.BaseCard)
	}
	if !strings.Contains(healthy.input.Prompt, "本轮自然语言业务对象识别未完成") {
		t.Fatal("failed discovery was presented as a verified absence")
	}
}

func TestDailyDiscoveryDependencyPanicIsSafeFailure(t *testing.T) {
	var escaped any
	var err error
	func() {
		defer func() { escaped = recover() }()
		_, err = DiscoverAbeeDailyReferences(context.Background(), dailyDeliveryAskerFunc(func(context.Context, larkabee.AskInput) (string, []map[string]any, error) {
			panic("private upstream payload")
		}), dailyDiscoveryInput())
	}()
	if escaped != nil || err == nil || strings.Contains(err.Error(), "private upstream payload") {
		t.Fatal("discovery dependency panic escaped its optional-stage boundary")
	}
}

func TestDailyAuthorDependencyFailureDoesNotLoseBusiness(t *testing.T) {
	for _, mode := range []string{"panic", "429"} {
		t.Run(mode, func(t *testing.T) {
			input := dailyDiscoveryInput()
			input.Messages[0].Body.Content = `{"text":"REQ-5237 明早确认回归范围"}`
			summary := &dailySummaryAskerFake{reply: dailySkipReply}
			verify := dailyVerifyAskerFunc(func(context.Context, larkabee.AskInput) (string, error) {
				if mode == "panic" {
					panic("private upstream payload")
				}
				return "", errors.New("429 rate limit")
			})
			var escaped any
			var err error
			func() {
				defer func() { escaped = recover() }()
				_, err = GenerateAbeeDailyDraft(context.Background(), verify, summary, dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
					return larkabee.UserIdentity{UserID: "user-a", UserKey: "author-a"}, nil
				}), larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "delegated-a", nil }), input)
			}()
			if escaped != nil || err != nil || summary.calls != 1 || !strings.Contains(summary.input.Prompt, `"status":"unverified"`) || strings.Contains(summary.input.Prompt, "private upstream payload") {
				t.Fatal("optional author dependency failure lost the business summary or leaked diagnostics")
			}
		})
	}
}
