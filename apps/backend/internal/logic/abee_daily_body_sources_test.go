package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

func TestDailyBodyWithoutFrozenSourceVersionsCannotPublish(t *testing.T) {
	j := repo.AbeeDailySummaryJob{ID: "legacy", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowStart: time.Now().Add(-24 * time.Hour), WindowEnd: time.Now()}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 1, BaseCard: []byte(`{"elements":[{"tag":"div","text":{"tag":"lark_md","content":"旧消息承诺周五上线"}},{"tag":"div","text":{"tag":"lark_md","content":"原消息来源"}}]}`), StateSnapshot: []byte(`[]`)}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}, deliveries: f, sender: &dailyProcessorSenderFake{messageID: "om_bad"}}
	_, _ = p.deliverDailyDraft(context.Background())
	if strings.Contains(f.frozenContent, "旧消息承诺周五上线") {
		t.Fatal("discussion without persisted source versions crossed the send boundary")
	}
}

type dailyBodyHistoryFake struct {
	abeeDailyHistoryFake
	rows []larkopenapi.ChatMessage
	err  error
}

func (f *dailyBodyHistoryFake) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return f.rows, f.err
}

func TestDailyBodySourceOutcomesAcrossBothGroupScopesWithoutModel(t *testing.T) {
	for _, scope := range []string{"auto_requirement", "unbound"} {
		for _, scenario := range []string{"unchanged", "edited", "recalled", "missing", "unavailable", "duplicate", "incomplete", "over_budget"} {
			t.Run(scope+"/"+scenario, func(t *testing.T) {
				now := time.Now()
				joined := now.Add(-48 * time.Hour)
				j := repo.AbeeDailySummaryJob{ID: "j", Environment: "test", AppID: "app", ChatID: "oc_group", GroupScope: scope, RunKind: "daily", LocalDate: now, WindowStart: now.Add(-24 * time.Hour), WindowEnd: now, MembershipGeneration: 1, MembershipJoinedAt: &joined}
				m := dailyRefMessage("om_discussion", "ou_author", `{"text":"旧消息承诺周五上线"}`)
				m.ChatID = j.ChatID
				sources, complete := freezeDailyBodySources([]larkopenapi.ChatMessage{m}, 128)
				c := &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: []byte(`{"elements":[{"tag":"div","text":{"tag":"lark_md","content":"旧消息承诺周五上线"}},{"tag":"div","text":{"tag":"lark_md","content":"原消息来源"}}]}`), StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: sources, BodySourcesComplete: complete}}
				h := &dailyBodyHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, rows: []larkopenapi.ChatMessage{m}}
				expected := "changed"
				switch scenario {
				case "unchanged":
					expected = "verified"
				case "edited":
					h.rows[0].Body.Content = `{"text":"改为周一评估，尚未承诺上线"}`
				case "recalled":
					h.rows[0].Deleted = true
				case "missing":
					h.rows = nil
				case "unavailable":
					h.err = errors.New("read unavailable")
					expected = "unverified"
				case "duplicate":
					h.rows = append(h.rows, m)
					expected = "unverified"
				case "incomplete":
					c.Draft.BodySourcesComplete = false
					expected = "unverified"
				case "over_budget":
					c.Draft.BodySources = append(c.Draft.BodySources, c.Draft.BodySources[0])
					expected = "unverified"
				}
				ordinary := &ordinaryDailyProcessorStoreFake{publication: true}
				rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: j.ChatID, RunKind: "daily", SourceMessageID: "om_independent_task", RecognizedAt: j.WindowStart, Summary: "独立核实任务", TaskGUID: "task_live", Status: "CREATED"}}}
				taskGetter := &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task_live"), Status: strPtr("todo")}}
				p := &abeeDailySummaryProcessor{environment: "test", appID: "app", history: h, jobs: &dailyProcessorJobsFake{}, ordinary: ordinary, ordinaryMaxAge: time.Minute, bodySourceLimit: 1, todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, ordinaryCandidates: func(int) abeeTodoStatusCandidatesReader { return rows }, getter: taskGetter, snapshots: &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: rows.items[0].ID, Status: "done"}}}}}
				content, _, checked, reason, err := p.prepareDailyDraft(context.Background(), c)
				if err != nil || reason != "" || checked.IsZero() {
					t.Fatalf("prepare failed: %v", err)
				}
				if !strings.Contains(content, "未完成（Lark 已核实）") {
					t.Fatal("independent live Task facts lost during discussion source handling")
				}
				if c.BodySourceCheck == nil || c.BodySourceCheck.Outcome != expected {
					t.Fatalf("check=%+v expected=%s", c.BodySourceCheck, expected)
				}
				if expected == "verified" {
					if !strings.Contains(content, "旧消息承诺周五上线") || c.DiscardDiscussionState {
						t.Fatal("unchanged discussion lost")
					}
				} else if expected == "unverified" {
					if !strings.Contains(content, "旧消息承诺周五上线") || strings.Count(content, "发送前未能再次核对原消息") != 1 || c.DiscardDiscussionState {
						t.Fatalf("unread discussion must publish once with a note: %s", content)
					}
				} else {
					if strings.Contains(content, "旧消息承诺周五上线") || strings.Contains(content, "本次不展示") || !c.DiscardDiscussionState {
						t.Fatalf("invalid discussion escaped or baseline advanced: %s", content)
					}
				}
			})
		}
	}
}

func TestDailyBodySourcesIncludeContextAndRejectConflictingDuplicates(t *testing.T) {
	a := dailyRefMessage("om_main", "ou_a", `{"text":"本轮讨论"}`)
	a.ChatID = "oc_group"
	b := dailyRefMessage("om_context", "ou_b", `{"text":"旧线程上下文"}`)
	b.ChatID = "oc_group"
	xs, ok := freezeDailyBodySources([]larkopenapi.ChatMessage{a, b, a}, 2)
	if !ok || len(xs) != 2 {
		t.Fatal("context evidence absent or duplicate consumed budget")
	}
	b.Body.Content = `{"text":"新版本"}`
	if _, ok = freezeDailyBodySources([]larkopenapi.ChatMessage{a, b, a, b}, 1); ok {
		t.Fatal("source budget bypassed")
	}
	if _, ok = freezeDailyBodySources([]larkopenapi.ChatMessage{a, b, a, func() larkopenapi.ChatMessage { c := a; c.Deleted = true; return c }()}, 3); ok {
		t.Fatal("conflicting input versions accepted")
	}
}

func dailyTestBodyMessage() larkopenapi.ChatMessage {
	m := dailyRefMessage("om_body", "ou_author", `{"text":"已核对的讨论正文"}`)
	m.ChatID = "oc_group"
	return m
}
func dailyTestBodySources(t *testing.T) []repo.AbeeDailyBodySource {
	t.Helper()
	s, ok := freezeDailyBodySources([]larkopenapi.ChatMessage{dailyTestBodyMessage()}, 128)
	if !ok {
		t.Fatal("body fixture unavailable")
	}
	return s
}

type dailyBodyBlockingReader struct{ abeeDailyHistoryFake }

func (f *dailyBodyBlockingReader) GetMessageContents(ctx context.Context, _ string) ([]larkopenapi.ChatMessage, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestDailyBodySourceChecksRespectCallerDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	p := &abeeDailySummaryProcessor{history: &dailyBodyBlockingReader{}, bodySourceLimit: 1}
	before := time.Now()
	check := p.checkDailyBodySources(ctx, repo.AbeeDailyDeliveryDraft{BodySources: dailyTestBodySources(t), BodySourcesComplete: true})
	if check.Outcome != "unverified" || check.Checked != 0 || time.Since(before) > time.Second {
		t.Fatal("source read ignored deadline or invented verification")
	}
}

func TestDailyBodySourceLimitIsConfigurableAndBounded(t *testing.T) {
	for _, n := range []int{-1, 0, 1, 128, 1000, 1001} {
		err := validateDailyObjectConfig(config.LarkAbeeConf{DailySummarySourceMaxMessages: n})
		if (err != nil) != (n < 0 || n > 1000) {
			t.Fatalf("invalid config acceptance for %d", n)
		}
	}
	if dailyBodySourceLimit(0) != 128 {
		t.Fatal("unexpected source budget default")
	}
}

type dailyBatchSourceReader struct {
	abeeDailyHistoryFake
	messages map[string]larkopenapi.ChatMessage
}

func (r *dailyBatchSourceReader) GetMessageContents(ctx context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	timer := time.NewTimer(1400 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return []larkopenapi.ChatMessage{r.messages[id]}, nil
	}
}
func TestDailyBodySourceBudgetCoversMultipleBatches(t *testing.T) {
	var messages []larkopenapi.ChatMessage
	reader := &dailyBatchSourceReader{messages: map[string]larkopenapi.ChatMessage{}}
	for i := 0; i < 17; i++ {
		m := dailyTestBodyMessage()
		m.MessageID = fmt.Sprintf("om_batch_%d", i)
		messages = append(messages, m)
		reader.messages[m.MessageID] = m
	}
	sources, complete := freezeDailyBodySources(messages, 128)
	p := &abeeDailySummaryProcessor{history: reader, bodySourceLimit: 128}
	began := time.Now()
	check := p.checkDailyBodySources(context.Background(), repo.AbeeDailyDeliveryDraft{BodySources: sources, BodySourcesComplete: complete})
	if check.Outcome != "verified" || check.Checked != 17 {
		t.Fatalf("fixed total timeout starved valid later batches: %+v after %s", check, time.Since(began))
	}
}

func TestDailyBodySourceCheckCapConfiguration(t *testing.T) {
	for _, n := range []int{-1, 0, 5, 6, 15, 30, 31} {
		var c config.LarkAbeeConf
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"DailySummarySourceCheckMaxSeconds":%d}`, n)), &c); err != nil {
			t.Fatal(err)
		}
		err := validateDailyObjectConfig(c)
		wantInvalid := n != 0 && (n < 6 || n > 30)
		if (err != nil) != wantInvalid {
			t.Fatalf("source check cap %d: err=%v", n, err)
		}
	}
}

func TestDailyBodySourceCheckBatchBudgetBounds(t *testing.T) {
	for _, c := range []struct{ count, cap, seconds int }{{1, 0, 6}, {4, 0, 6}, {5, 0, 8}, {17, 0, 14}, {65, 0, 30}, {1000, 0, 30}, {65, 6, 6}, {65, 15, 15}, {65, 31, 0}} {
		got := dailyBodySourceCheckBudget(c.count, c.cap)
		if got != time.Duration(c.seconds)*time.Second {
			t.Fatalf("count=%d cap=%d got=%s", c.count, c.cap, got)
		}
		if c.seconds > 0 && 14*time.Second+got >= 90*time.Second {
			t.Fatal("preparation exceeds draft lease")
		}
	}
}

func TestDailyBodySourceDeliveryCompletesAllBatchesWithinClaimLease(t *testing.T) {
	t.Parallel()
	in := dailyFactsInput()
	reader := &dailyBatchSourceReader{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: in.ChatID}}}, messages: map[string]larkopenapi.ChatMessage{}}
	first := in.Messages[0]
	for i := 1; i < 65; i++ {
		m := first
		m.MessageID = fmt.Sprintf("om_delivery_%d", i)
		in.Messages = append(in.Messages, m)
	}
	for _, m := range in.Messages {
		reader.messages[m.MessageID] = m
	}
	r, e := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("plan", "plan", "周五提测。")}), in, nil)
	if e != nil {
		t.Fatal(e)
	}
	prepared, e := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte("[]"), r)
	if e != nil {
		t.Fatal(e)
	}
	prepared.BodySources, prepared.BodySourcesComplete = freezeDailyBodySources(in.Messages, 128)
	job := repo.AbeeDailySummaryJob{ID: "batch-budget", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "daily", LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}
	store := &dailyTwoPhaseDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_batch_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: reader, bodySourceLimit: 128, deliveries: store, sender: sender, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if e = p.stageDailyDraft(context.Background(), job, prepared, ""); e != nil {
		t.Fatal(e)
	}
	began := time.Now()
	if _, e = p.deliverDailyDraft(context.Background()); e != nil {
		t.Fatal(e)
	}
	if sender.calls != 1 || !strings.Contains(store.frozenContent, "周五提测") || strings.Contains(store.frozenContent, "本次不展示") {
		t.Fatalf("parent preparation deadline discarded valid later batches: %s", store.frozenContent)
	}
	if time.Since(began) >= 90*time.Second {
		t.Fatal("source verification exceeded durable lease")
	}
}

type dailyForwardSnapshotReader struct {
	abeeDailyHistoryFake
	contents map[string][]larkopenapi.ChatMessage
}

func (r *dailyForwardSnapshotReader) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	return r.contents[id], nil
}
func TestDailyBodyForwardSnapshotsKeepContainerIdentity(t *testing.T) {
	base := dailyFactsInput().Messages[0]
	a, b := base, base
	a.MessageID, a.MsgType = "om_forward_a", "merge_forward"
	b.MessageID, b.MsgType = "om_forward_b", "merge_forward"
	old, newer := base, base
	old.MessageID, old.ChatID, old.UpperMessageID = "om_child", "oc_origin", a.MessageID
	old.Body.Content = `{"text":"待核对"}`
	newer = old
	newer.UpperMessageID = b.MessageID
	newer.Body.Content = `{"text":"已核对"}`
	newer.UpdateTime = "1792567200000"
	sources, complete := freezeDailyBodySources([]larkopenapi.ChatMessage{a, b, old, newer}, 128)
	if !complete || len(sources) != 4 {
		t.Fatalf("distinct forwarded snapshots rejected: complete=%v sources=%v", complete, sources)
	}
	raw, _ := json.Marshal(sources)
	var persisted []repo.AbeeDailyBodySource
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	reader := &dailyForwardSnapshotReader{contents: map[string][]larkopenapi.ChatMessage{a.MessageID: {a, old}, b.MessageID: {b, newer}}}
	p := &abeeDailySummaryProcessor{history: reader}
	check := p.checkDailyBodySources(context.Background(), repo.AbeeDailyDeliveryDraft{BodySources: persisted, BodySourcesComplete: true})
	if check.Outcome != "verified" || check.Checked != 4 {
		t.Fatalf("forwarded evidence not verified: %+v", check)
	}
	tampered := old
	tampered.Body.Content = `{"text":"另一段内容"}`
	reader.contents[a.MessageID] = []larkopenapi.ChatMessage{a, tampered}
	if c := p.checkDailyBodySources(context.Background(), repo.AbeeDailyDeliveryDraft{BodySources: persisted, BodySourcesComplete: true}); c.Outcome != "changed" {
		t.Fatalf("changed child accepted: %+v", c)
	}
	reader.contents[a.MessageID] = []larkopenapi.ChatMessage{a, newer}
	if c := p.checkDailyBodySources(context.Background(), repo.AbeeDailyDeliveryDraft{BodySources: persisted, BodySourcesComplete: true}); c.Outcome != "changed" {
		t.Fatalf("different container accepted: %+v", c)
	}
	if _, ok := freezeDailyBodySources([]larkopenapi.ChatMessage{old}, 128); ok {
		t.Fatal("orphan forward source accepted")
	}
}

// An already recalled message is negative input to generation, not a source
// that newly changed after generation. Verify its tombstone and keep unrelated
// healthy discussion, including after the draft crossed a process boundary.
func TestDailyKnownRecallRetainsHealthyFinalDiscussionAcrossScopes(t *testing.T) {
	for _, scope := range []string{"auto_requirement", "unbound"} {
		for _, scenario := range []string{"known recall", "later recall", "reappeared", "wrong chat", "missing", "legacy tombstone"} {
			t.Run(scope+"/"+scenario, func(t *testing.T) {
				now := time.Now()
				joined := now.Add(-48 * time.Hour)
				j := repo.AbeeDailySummaryJob{ID: "j", Environment: "test", AppID: "app", ChatID: "oc_group", GroupScope: scope, RunKind: "daily", LocalDate: now, WindowStart: now.Add(-24 * time.Hour), WindowEnd: now, MembershipGeneration: 1, MembershipJoinedAt: &joined}
				healthy := dailyRefMessage("om_healthy", "ou_author", `{"text":"独立健康事项仍需处理"}`)
				healthy.ChatID = j.ChatID
				tomb := healthy
				tomb.MessageID = "om_recalled"
				tomb.Deleted = scenario != "later recall"
				tomb.Body.Content = ""
				sources, complete := freezeDailyBodySources([]larkopenapi.ChatMessage{healthy, tomb}, 128)
				raw, e := json.Marshal(sources)
				if e != nil {
					t.Fatal(e)
				}
				if scenario == "legacy tombstone" {
					var old []map[string]any
					if json.Unmarshal(raw, &old) != nil {
						t.Fatal("decode")
					}
					for _, s := range old {
						delete(s, "deleted")
					}
					raw, _ = json.Marshal(old)
				}
				var frozen []repo.AbeeDailyBodySource
				if json.Unmarshal(raw, &frozen) != nil {
					t.Fatal("persisted source decode")
				}
				c := &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: []byte(`{"elements":[{"tag":"div","text":{"tag":"lark_md","content":"独立健康事项仍需处理"}},{"tag":"div","text":{"tag":"lark_md","content":"原消息来源"}}]}`), StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: frozen, BodySourcesComplete: complete}}
				currentTomb := tomb
				currentTomb.Body.Content = `{"text":""}` // IM list/get expose different tombstone shapes.
				expected := "changed"
				switch scenario {
				case "known recall":
					expected = "verified"
				case "later recall":
					currentTomb.Deleted = true
				case "reappeared":
					currentTomb.Deleted = false
				case "wrong chat":
					currentTomb.ChatID = "oc_other"
				}
				rows := []larkopenapi.ChatMessage{healthy, currentTomb}
				if scenario == "missing" {
					rows = rows[:1]
				}
				h := &dailyBodyHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, rows: rows}
				candidates := &abeeTodoStatusCandidatesFake{}
				p := &abeeDailySummaryProcessor{environment: "test", appID: "app", history: h, jobs: &dailyProcessorJobsFake{}, ordinary: &ordinaryDailyProcessorStoreFake{publication: true}, ordinaryMaxAge: time.Minute, todoStatus: &abeeDailyTodoStatusSupport{candidates: candidates, ordinaryCandidates: func(int) abeeTodoStatusCandidatesReader { return candidates }, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
				content, _, _, _, err := p.prepareDailyDraft(context.Background(), c)
				if err != nil {
					t.Fatal(err)
				}
				if c.BodySourceCheck == nil || c.BodySourceCheck.Outcome != expected {
					t.Fatalf("check=%+v expected=%s", c.BodySourceCheck, expected)
				}
				if expected == "verified" {
					if !strings.Contains(content, "独立健康事项仍需处理") || strings.Contains(content, "本次不展示") || c.DiscardDiscussionState {
						t.Fatal("known recall suppressed healthy final discussion")
					}
				} else if strings.Contains(content, "独立健康事项仍需处理") || !c.DiscardDiscussionState {
					t.Fatal("changed or unproven source crossed final boundary")
				}
			})
		}
	}
}
