package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type dailyObjectHistoryFake struct {
	history repo.AbeeDailyObjectHistory
	err     error
}

func (f dailyObjectHistoryFake) LoadPublishedObjects(context.Context, repo.AbeeDailySummaryJob, int) (repo.AbeeDailyObjectHistory, error) {
	return f.history, f.err
}

type dailyObjectSourcesFake struct {
	message larkopenapi.ChatMessage
	members []string
	err     error
}

func (f dailyObjectSourcesFake) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return []larkopenapi.ChatMessage{f.message}, f.err
}
func (f dailyObjectSourcesFake) ListChatMemberOpenIDs(context.Context, string) ([]string, error) {
	return f.members, f.err
}
func dailyObjectFixture(t *testing.T) (*abeeDailyObjectSupport, repo.AbeeDailyObjectReference, repo.AbeeDailySummaryJob) {
	t.Helper()
	m := dailyRefMessage("om_actual", "ou_source", `{"text":"REQ-6493今天已讨论"}`)
	m.ChatID = "oc_actual"
	m.CreateTime = "1792500000000"
	v, e := abeeTodoMessageVersion(m)
	if e != nil {
		t.Fatal(e)
	}
	r := repo.AbeeDailyObjectReference{SourceMessageID: m.MessageID, AuthorOpenID: m.Sender.ID, SourceVersion: v, Reference: "REQ-6493", ObjectType: "requirement", ObjectID: "11111111-1111-4111-8111-111111111111", SeenAt: time.Now().Add(-24 * time.Hour)}
	s := &abeeDailyObjectSupport{days: 7, limit: 12, history: dailyObjectHistoryFake{}, sources: dailyObjectSourcesFake{message: m, members: []string{"ou_source"}}, resolver: dailyVerifyResolverFunc(func(_ context.Context, source string) (larkabee.UserIdentity, error) {
		if source != "ou_source" {
			t.Fatal("used another author")
		}
		return larkabee.UserIdentity{UserID: "original-user", UserKey: "original-key"}, nil
	}), read: func(_ context.Context, id larkabee.UserIdentity, _ repo.AbeeDailyObjectReference) (string, error) {
		if id.UserID != "original-user" {
			t.Fatal("creator fallback")
		}
		return "DONE", nil
	}}
	return s, r, repo.AbeeDailySummaryJob{Environment: "test", AppID: "dev", ChatID: "oc_actual", GroupScope: "unbound", LocalDate: time.Now()}
}
func TestDailyObjectSilentDayRereadsAndComparesOnlyPublishedFacts(t *testing.T) {
	s, r, j := dailyObjectFixture(t)
	s.history = dailyObjectHistoryFake{history: repo.AbeeDailyObjectHistory{References: []repo.AbeeDailyObjectReference{r}, Facts: []repo.AbeeDailyObjectFact{{AbeeDailyObjectReference: r, Outcome: "verified", Status: "IN_PROGRESS", CheckedAt: time.Now().Add(-time.Hour)}}}}
	raw, changed, e := s.prepare(context.Background(), j, []repo.AbeeDailyObjectReference{r})
	if e != nil || len(changed) != 1 || changed[0].Status != "DONE" || !json.Valid(raw) {
		t.Fatalf("silent day changed facts lost: %s %v", raw, e)
	}
	card, e := appendAbeeDailyObjectStatusCard(nil, j, changed)
	if e != nil || !strings.Contains(string(card), "Codrive 已核实") || !strings.Contains(string(card), "DONE") {
		t.Fatalf("visible exit missing: %s %v", card, e)
	}
	var facts []repo.AbeeDailyObjectFact
	_ = json.Unmarshal(raw, &facts)
	s.history = dailyObjectHistoryFake{history: repo.AbeeDailyObjectHistory{Facts: facts}}
	_, changed, e = s.prepare(context.Background(), j, []repo.AbeeDailyObjectReference{r})
	if e != nil || len(changed) != 0 {
		t.Fatalf("unchanged facts republished: %+v %v", changed, e)
	}
}
func TestDailyObjectRevokedSourceAndFailedAccessNeverBecomeDone(t *testing.T) {
	for _, kind := range []string{"recalled", "edited", "left", "source_error", "identity_error", "object_error"} {
		t.Run(kind, func(t *testing.T) {
			s, r, j := dailyObjectFixture(t)
			src := s.sources.(dailyObjectSourcesFake)
			reads := 0
			s.read = func(context.Context, larkabee.UserIdentity, repo.AbeeDailyObjectReference) (string, error) {
				reads++
				return "", errors.New("denied")
			}
			switch kind {
			case "recalled":
				src.message.Deleted = true
			case "edited":
				src.message.Body.Content = `{"text":"换成别的需求"}`
			case "left":
				src.members = nil
			case "source_error":
				src.err = errors.New("incomplete pages")
			case "identity_error":
				s.resolver = dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
					return larkabee.UserIdentity{}, errors.New("no account")
				})
			}
			s.sources = src
			raw, changed, e := s.prepare(context.Background(), j, []repo.AbeeDailyObjectReference{r})
			if e != nil || len(changed) != 1 || changed[0].Outcome == "verified" || changed[0].Status != "" {
				t.Fatalf("failed source invented completion: %s %v", raw, e)
			}
			if kind != "object_error" && reads != 0 {
				t.Fatalf("unauthorized read attempted: %d", reads)
			}
		})
	}
}
func TestDailyObjectExpiredAndOverCapacityReferencesAreExplicit(t *testing.T) {
	s, r, j := dailyObjectFixture(t)
	r.SeenAt = time.Now().Add(-8 * 24 * time.Hour)
	s.history = dailyObjectHistoryFake{history: repo.AbeeDailyObjectHistory{References: []repo.AbeeDailyObjectReference{r}}}
	refs, e := s.references(context.Background(), j, nil)
	if e != nil || len(refs) != 0 {
		t.Fatal("expired source retained")
	}
	r.SeenAt = time.Now()
	other := r
	other.SourceMessageID = "om_second"
	s.limit = 1
	if _, e = s.references(context.Background(), j, []repo.AbeeDailyObjectReference{r, other}); e == nil {
		t.Fatal("capacity overflow silently dropped")
	}
}

func TestDailyObjectTwoPhaseSilentDraftDoesNotPublishFirstInventory(t *testing.T) {
	s, r, _ := dailyObjectFixture(t)
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	j := repo.AbeeDailySummaryJob{WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), ID: "11111111-1111-4111-8111-111111111111", Environment: "test", AppID: "app", ChatID: "oc_actual", RunKind: "daily", LocalDate: start}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 1, StateSnapshot: []byte("[]"), NoPublishReason: repo.AbeeDailyNoMessages, ObjectReferences: []repo.AbeeDailyObjectReference{r}}, LeaseID: "lease"}}
	sender := &dailyProcessorSenderFake{messageID: "om_object_final"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	p.objectStatus = s
	// No summary or verifier is installed. Delivery must be deterministic.
	p.summary = nil
	p.verifier = nil
	if _, e := p.deliverNext(context.Background()); e != nil {
		t.Fatal(e)
	}
	if sender.calls != 0 || f.frozenContent != "" {
		t.Fatalf("silent day published first inventory: %s", f.frozenContent)
	}
}

func TestOrdinaryDiscoveryRejectsUnexpectedBusinessToolCalls(t *testing.T) {
	input := dailyDiscoveryInput()
	input.GroupScope = "unbound"
	asker := &dailyDraftVerifier{reply: `{"schema_version":"1","references":[]}`, snapshot: []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "bad", "name": "mcp__codriver_agent_mcp__codrive_requirement_context"}}}}}
	if _, e := DiscoverAbeeDailyReferences(context.Background(), asker, input); e == nil {
		t.Fatal("ordinary discovery accepted business tool call")
	}
}

func TestDailyObjectRequirementAndWorkItemStayIndependent(t *testing.T) {
	s, r, j := dailyObjectFixture(t)
	wi := r
	wi.ObjectType = "work_item"
	wi.ObjectID = "22222222-2222-4222-8222-222222222222"
	wi.Reference = "WI-11126"
	s.read = func(_ context.Context, _ larkabee.UserIdentity, r repo.AbeeDailyObjectReference) (string, error) {
		if r.ObjectType == "work_item" {
			return "completed", nil
		}
		return "in_progress", nil
	}
	_, facts, e := s.prepare(context.Background(), j, []repo.AbeeDailyObjectReference{r, wi})
	if e != nil || len(facts) != 2 || facts[0].Status != "in_progress" || facts[1].Status != "completed" {
		t.Fatalf("WI completion promoted parent REQ: %+v %v", facts, e)
	}
	card, e := appendAbeeDailyObjectStatusCard(nil, j, facts)
	if e != nil || !strings.Contains(string(card), "进行中") || !strings.Contains(string(card), "已完成") {
		t.Fatalf("independent state outlet missing: %s %v", card, e)
	}
}

func TestDailyObjectRuntimeConfigRejectsUnboundedAndFormalDebugCampaign(t *testing.T) {
	c := config.LarkAbeeConf{DailySummaryObjectStatusEnabled: true, DailySummaryTodoStatusEnabled: true, DailySummaryObjectTrackDays: 7, DailySummaryObjectMaxReferences: 12}
	if e := validateDailyObjectRuntime("test", c); e != nil {
		t.Fatal(e)
	}
	c.DailySummaryObjectMaxReferences = 0
	if e := validateDailyObjectRuntime("test", c); e == nil {
		t.Fatal("unbounded references accepted")
	}
	c.DailySummaryObjectMaxReferences = 12
	c.DailySummaryObjectDebugCampaignID = "req6493-two-windows"
	c.DailySummaryDebugEnabled = true
	if e := validateDailyObjectRuntime("prod", c); e == nil {
		t.Fatal("prod accepted debug ledger")
	}
}

func TestDailyObjectDiscussionAlwaysShowsCurrentFactsBeforeHistoricalProse(t *testing.T) {
	for _, outcome := range []string{"verified", "unverified", "source_invalid", "quiet_unchanged"} {
		t.Run(outcome, func(t *testing.T) {
			s, r, _ := dailyObjectFixture(t)
			start := time.Date(2026, 10, 21, 13, 0, 0, 0, abeeDailyZone)
			j := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_actual", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.Add(time.Minute)}
			status, priorOutcome := "completed", outcome
			if outcome == "quiet_unchanged" {
				priorOutcome = "verified"
			}
			if priorOutcome != "verified" {
				status = ""
			}
			s.history = dailyObjectHistoryFake{history: repo.AbeeDailyObjectHistory{Facts: []repo.AbeeDailyObjectFact{{AbeeDailyObjectReference: r, Outcome: priorOutcome, Status: status, CheckedAt: time.Now().Add(-time.Hour)}}}}
			s.read = func(context.Context, larkabee.UserIdentity, repo.AbeeDailyObjectReference) (string, error) {
				if outcome == "unverified" {
					return "", errors.New("permission revoked")
				}
				return "completed", nil
			}
			if outcome == "source_invalid" {
				src := s.sources.(dailyObjectSourcesFake)
				src.message.Deleted = true
				s.sources = src
			}
			base := []byte(`{"elements":[{"tag":"div","text":{"tag":"lark_md","content":"REQ-6493仍待处理，尚未完成。"}},{"tag":"div","text":{"tag":"lark_md","content":"来源"}}]}`)
			if outcome == "quiet_unchanged" {
				base = nil
			}
			claim := &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: base, PreviousStateSnapshot: []byte(`[]`), BodySources: dailyTestBodySources(t), BodySourcesComplete: true, NoPublishReason: repo.AbeeDailyNoMessages, ObjectReferences: []repo.AbeeDailyObjectReference{r}}}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}, objectStatus: s}
			content, _, _, reason, err := p.prepareDailyDraft(context.Background(), claim)
			if err != nil {
				t.Fatal(err)
			}
			if outcome == "quiet_unchanged" {
				if content != "" || reason != repo.AbeeDailyNoMessages {
					t.Fatal("unchanged quiet window emitted a card")
				}
				return
			}
			var card abeeDailyCard
			if json.Unmarshal([]byte(content), &card) != nil || len(card.Elements) < 3 {
				t.Fatalf("current facts omitted when baseline unchanged: %s", content)
			}
			first := card.Elements[0].Text.Content
			if !strings.Contains(first, "发送前核实") || !strings.Contains(first, "讨论回顾") {
				t.Fatalf("latest facts do not precede historical prose: %s", first)
			}
			want := "已完成"
			if outcome == "unverified" {
				want = "未核实"
			}
			if outcome == "source_invalid" {
				want = "来源已失效"
			}
			if !strings.Contains(first, want) {
				t.Fatalf("current outcome missing %s: %s", want, first)
			}
			if !strings.Contains(card.Elements[1].Text.Content, "仍待处理") {
				t.Fatal("historical discussion was rewritten")
			}
		})
	}
}
