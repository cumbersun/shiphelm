package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestDailyRegenerationRetainsIndependentSourcesAndChecksCurrentCorrections(t *testing.T) {
	start := time.Date(2026, 11, 3, 12, 0, 0, 0, abeeDailyZone)
	ms := func(at time.Time) string { return strconv.FormatInt(at.UnixMilli(), 10) }
	j := repo.AbeeDailySummaryJob{ChatID: "oc_group", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	a := dailyRefMessage("om_a", "ou_author", `{"text":"A下午三点交付"}`)
	a.ChatID = j.ChatID
	a.CreateTime = ms(start.Add(time.Minute))
	a.UpdateTime = a.CreateTime
	c := a
	c.MessageID = "om_c"
	c.Body.Content = `{"text":"C独立交付"}`
	original := AbeeDailyCollection{Messages: []larkopenapi.ChatMessage{a, c}}
	raw, _ := json.Marshal(original)
	a.UpdateTime = ms(start.Add(15 * time.Minute))
	a.Body.Content = `{"text":"A改六点；C仍独立交付"}`
	reader := &dailyBodyHistoryFake{rows: []larkopenapi.ChatMessage{a, c}}
	got, err := refreshDailyRegenerationEvidence(context.Background(), reader, j, raw, start.Add(20*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 || got.Messages[0].Body.Content != c.Body.Content || len(got.Corrections) != 1 || got.Corrections[0].Body.Content != a.Body.Content {
		t.Fatalf("lost correction/healthy source: %+v", got.Messages)
	}
	if got.Corrections[0].UpdateTime != a.UpdateTime {
		t.Fatal("must not forge original-window update timestamp")
	}
	for _, scenario := range []string{"wrong_group", "duplicate", "missing", "future", "author_changed"} {
		t.Run(scenario, func(t *testing.T) {
			rows := []larkopenapi.ChatMessage{a, c}
			switch scenario {
			case "wrong_group":
				rows[0].ChatID = "oc_other"
			case "duplicate":
				rows = append(rows, a)
			case "missing":
				rows = rows[1:]
			case "future":
				rows[0].UpdateTime = ms(start.Add(time.Hour))
			case "author_changed":
				rows[0].Sender.ID = "ou_other"
			}
			_, err := refreshDailyRegenerationEvidence(context.Background(), &dailyBodyHistoryFake{rows: rows}, j, raw, start.Add(20*time.Minute))
			if err == nil {
				t.Fatal("invalid source refresh accepted")
			}
		})
	}
}

type dailyRegenerationDeliveryFake struct {
	dailyTwoPhaseDeliveryFake
	regenerated int
}

func (f *dailyRegenerationDeliveryFake) RegenerateDraft(_ context.Context, c repo.AbeeDailyDraftClaim) error {
	f.regenerated++
	if c.BodySourceCheck == nil || c.BodySourceCheck.Outcome != "changed" {
		return fmt.Errorf("missing changed proof")
	}
	return nil
}

func TestDailyRegenerationChangedDraftReturnsToWorkerWithoutSendingNotice(t *testing.T) {
	now := time.Now()
	j := repo.AbeeDailySummaryJob{ID: "j", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: now, WindowStart: now.Add(-24 * time.Hour), WindowEnd: now}
	m := dailyRefMessage("om_source", "ou_author", `{"text":"A下午三点交付"}`)
	m.ChatID = j.ChatID
	sources, complete := freezeDailyBodySources([]larkopenapi.ChatMessage{m}, 128)
	evidence, _ := json.Marshal(AbeeDailyCollection{Messages: []larkopenapi.ChatMessage{m}})
	draft := repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`), PreviousStateSnapshot: json.RawMessage(`[]`), BodySources: sources, BodySourcesComplete: complete, GenerationEvidence: evidence}
	f := &dailyRegenerationDeliveryFake{dailyTwoPhaseDeliveryFake: dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: draft}}}
	m.Body.Content = `{"text":"A和C都已取消"}`
	sender := &dailyProcessorSenderFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &dailyBodyHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, rows: []larkopenapi.ChatMessage{m}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	did, err := p.deliverDailyDraft(context.Background())
	if err != nil || !did || f.regenerated != 1 || f.frozenContent != "" || sender.calls != 0 {
		t.Fatalf("changed discussion was sent/dropped instead of re-reviewed: regenerated=%d sent=%d err=%v", f.regenerated, sender.calls, err)
	}
}

func TestDailyRegenerationCorrectionIsNotNewPublicationSource(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	in.LocalDate = in.WindowStart.Format(time.DateOnly)
	correction := in.Messages[0]
	correction.MessageID = "om_corrected"
	correction.Body.Content = `{"text":"刚才A和C两项都取消，不再安排"}`
	correction.UpdateTime = strconv.FormatInt(in.WindowEnd.Add(time.Minute).UnixMilli(), 10)
	in.correctionMessages = []larkopenapi.ChatMessage{correction}
	prompt, err := BuildAbeeDailySummaryPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "source_corrections") || !strings.Contains(prompt, "两项都取消") {
		t.Fatal("generator did not receive cross-source cancellation")
	}
	if abeeDailyEditorSourceIDs(in)[correction.MessageID] {
		t.Fatal("correction incorrectly eligible for new publication")
	}
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	reviewer := &dailyEditorFake{reply: dailySourceRewriteFixture("仅iOS仍需验收。")}
	_, _ = ReviewAbeeDailySummary(context.Background(), reviewer, in, draft)
	if !strings.Contains(reviewer.input.Prompt, "两项都取消") || !strings.Contains(reviewer.input.Prompt, "不作为本窗口新增事实") {
		t.Fatal("independent reviewer lost revision restriction")
	}
}

func TestDailyChangedDraftPublishesUnaffectedFactsWhenRewriteIsOver(t *testing.T) {
	for name, tc := range map[string]struct {
		change      func(*repo.AbeeDailyDraftClaim)
		regenerated int
	}{
		"granted replays do not use up rewrites": {func(c *repo.AbeeDailyDraftClaim) { c.Job.AttemptCount, c.Job.InterruptionCount = 8, 6 }, 1},
		"attempts used up":                       {func(c *repo.AbeeDailyDraftClaim) { c.Job.AttemptCount, c.Job.InterruptionCount = 8, 4 }, 0},
		"rewrite refused before":                 {func(c *repo.AbeeDailyDraftClaim) { c.Job.LastErrorCode = repo.AbeeDailyRegenerationDeferred }, 0},
		"rewrites used up":                       {func(c *repo.AbeeDailyDraftClaim) { c.Draft.RegenerationCount = 3 }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			j := repo.AbeeDailySummaryJob{ID: "j", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: now, WindowStart: now.Add(-24 * time.Hour), WindowEnd: now}
			changed, kept := dailyRefMessage("om_changed", "ou_author", `{"text":"A下午三点交付"}`), dailyRefMessage("om_kept", "ou_author", `{"text":"B已经上线"}`)
			changed.ChatID, kept.ChatID = j.ChatID, j.ChatID
			sources, complete := freezeDailyBodySources([]larkopenapi.ChatMessage{changed, kept}, 128)
			evidence, _ := json.Marshal(AbeeDailyCollection{Messages: []larkopenapi.ChatMessage{changed, kept}})
			fact := func(key, id string) repo.AbeeDailyDisplayFact {
				return repo.AbeeDailyDisplayFact{Key: key, Category: "stage_result", Title: "标题" + key, Conclusion: "结论" + key, SyncedAt: now, SourceMessageIDs: []string{id}}
			}
			claim := &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, FactsLayout: true, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`), PreviousStateSnapshot: json.RawMessage(`[]`), BodySources: sources, BodySourcesComplete: complete, GenerationEvidence: evidence, DisplayFacts: []repo.AbeeDailyDisplayFact{fact("甲", "om_changed"), fact("乙", "om_kept")}}}
			tc.change(claim)
			changed.Body.Content = `{"text":"A已取消"}`
			f := &dailyRegenerationDeliveryFake{dailyTwoPhaseDeliveryFake: dailyTwoPhaseDeliveryFake{claim: claim}}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &dailyBodyHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, rows: []larkopenapi.ChatMessage{changed, kept}}, deliveries: f, sender: &dailyProcessorSenderFake{}, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
			_, err := p.deliverDailyDraft(context.Background())
			if f.regenerated != tc.regenerated {
				t.Fatalf("regenerated=%d err=%v", f.regenerated, err)
			}
			if tc.regenerated == 1 {
				if f.frozenContent != "" {
					t.Fatal("published before the rewrite")
				}
				return
			}
			if strings.Contains(f.frozenContent, "结论甲") || !strings.Contains(f.frozenContent, "结论乙") {
				t.Fatalf("content=%s err=%v", f.frozenContent, err)
			}
		})
	}
}
