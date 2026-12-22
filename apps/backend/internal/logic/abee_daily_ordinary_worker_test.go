package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"strings"
	"testing"
	"time"
)

type ordinaryDailyProcessorStoreFake struct {
	dailyProcessorJobsFake
	ordinaryCollectionIndexFake
	publication bool
}

func (f *ordinaryDailyProcessorStoreFake) CreatorForChat(context.Context, string) (string, string, error) {
	panic("ordinary group borrowed creator")
}
func (f *ordinaryDailyProcessorStoreFake) LatestPublishedOrdinaryItems(context.Context, repo.AbeeDailySummaryJob) ([]byte, error) {
	return []byte(`[]`), nil
}
func (f *ordinaryDailyProcessorStoreFake) OrdinaryDailyPublicationQualified(context.Context, repo.AbeeDailySummaryJob, time.Duration) (bool, error) {
	return f.publication, nil
}

func TestAbeeOrdinaryWorkerDraftsWithoutCreatorAndPublishesWithoutModel(t *testing.T) {
	start := time.Date(2026, 10, 20, 0, 0, 0, 0, abeeDailyZone)
	joined := start.Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), MembershipGeneration: 1, MembershipJoinedAt: &joined, AttemptCount: 1}
	m := larkopenapi.ChatMessage{MessageID: "om_discussion", ChatID: j.ChatID, CreateTime: millis(start.Add(time.Hour).UnixMilli()), MsgType: "text"}
	m.Sender.ID = "ou_author"
	m.Sender.SenderType = "user"
	m.Body.Content = `{"text":"对账说明改为周五发布，今天先核验来源。"}`
	f := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
	asker := &ordinaryDailyAskerFake{reply: `{"decision":"publish","markdown":"**发布调整**：对账说明改为周五发布，今天先核验来源。"}`, snapshot: []map[string]any{{"type": "ai", "content": "done"}}}
	deliveries := &dailyTwoPhaseDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_final"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: f, ordinary: f, ordinaryMaxAge: 5 * time.Minute, ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) { return asker, nil }, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{m}}, deliveries: deliveries, deliveryClock: "08:30", sender: sender, todoStatus: &abeeDailyTodoStatusSupport{ordinaryCandidates: func(int) abeeTodoStatusCandidatesReader { return &abeeTodoStatusCandidatesFake{} }, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if err := p.processOne(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || !strings.Contains(string(deliveries.draft.BaseCard), "周五发布") || asker.input.UserID != "" || asker.input.SessionToken != "" || !strings.Contains(asker.input.Prompt, `"group_scope":"unbound"`) {
		t.Fatal("ordinary draft lost body/scope or borrowed identity")
	}
	p.ordinaryAskerForJob = nil
	if _, err := p.deliverNext(context.Background()); err != nil || sender.calls != 1 {
		t.Fatalf("ordinary delivery err=%v sends=%d", err, sender.calls)
	}
}

func TestAbeeOrdinaryWorkerRejectsLostPublicationQualification(t *testing.T) {
	joined := time.Now().Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: joined, MembershipGeneration: 1, MembershipJoinedAt: &joined}
	f := &ordinaryDailyProcessorStoreFake{publication: false}
	d := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 1, BaseCard: []byte(`{"elements":[]}`), StateSnapshot: []byte(`[]`)}, LeaseID: "lease"}}
	sender := &dailyProcessorSenderFake{messageID: "om_bad"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: f, ordinary: f, ordinaryMaxAge: 5 * time.Minute, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, deliveries: d, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{}}
	if _, err := p.deliverNext(context.Background()); err == nil || sender.calls != 0 || d.retries != 1 {
		t.Fatal("departed/rebound ordinary draft reached send")
	}
}

func TestAbeeOrdinaryWorkerConfigurationSeparatesPublishAndPrefill(t *testing.T) {
	c := config.LarkAbeeConf{AppID: "app", DailySummaryEnabled: true, DailySummaryCollectEnabled: true, DailySummaryOrdinaryEnabled: true, DailySummaryOrdinaryTestChatIDs: []string{"oc_plain"}, DailySummaryTodoStatusEnabled: true, DailySummarySendTime: "08:30"}
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err != nil {
		t.Fatal(err)
	}
	c.DailySummaryOrdinaryEnabled = false
	c.DailySummaryOrdinaryPrefillEnabled = true
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("prefill alone authorized publication")
	}
	c.DailySummaryOrdinaryEnabled = true
	c.DailySummaryDebugEnabled = true
	c.DailySummaryDebugRunID = "debug"
	c.TodoDebugRunID = "other"
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("unmapped debug task scope allowed")
	}
}

func TestAbeeOrdinaryWorkerQuietDraftStillReadsCurrentTaskGenerationAtSend(t *testing.T) {
	start := time.Now().In(abeeDailyZone).Add(-24 * time.Hour)
	joined := start.Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.Add(24 * time.Hour), MembershipGeneration: 3, MembershipJoinedAt: &joined}
	f := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
	d := &dailyTwoPhaseDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_task_change"}
	getter := &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("guid-latest"), Status: strPtr("done")}}
	reads := 0
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: f, ordinary: f, ordinaryMaxAge: time.Minute, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, deliveries: d, deliveryClock: "08:30", sender: sender,
		ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) {
			t.Fatal("quiet draft called model")
			return nil, nil
		},
		todoStatus: &abeeDailyTodoStatusSupport{getter: getter, snapshots: &abeeDailyTodoStatusSnapshotFake{}, ordinaryCandidates: func(g int) abeeTodoStatusCandidatesReader {
			reads++
			if g != 3 {
				t.Fatalf("wrong generation %d", g)
			}
			return &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: uuid.NewString(), Environment: j.Environment, AppID: j.AppID, ChatID: j.ChatID, RunKind: "daily", SourceMessageID: "om_source", Status: "CREATED", TaskGUID: "guid-latest", RecognizedAt: start}}}
		}},
	}
	if err := p.processOne(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if reads != 0 || getter.guid != "" || sender.calls != 0 {
		t.Fatal("draft froze task facts too early")
	}
	p.ordinaryAskerForJob = nil
	if _, err := p.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reads != 1 || getter.guid != "guid-latest" || sender.calls != 0 || !strings.Contains(string(d.finalSnapshot), `"status":"done"`) {
		t.Fatalf("latest task missing: reads=%d sent=%d snapshot=%s", reads, sender.calls, d.finalSnapshot)
	}
}

func TestAbeeOrdinaryStatusRefusesGenericReaderAndMissingGeneration(t *testing.T) {
	joined := time.Now().Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 2, MembershipJoinedAt: &joined}
	s := &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}
	if _, err := s.prepare(context.Background(), j); err == nil {
		t.Fatal("ordinary status fell back to unscoped candidate reader")
	}
	s.ordinaryCandidates = func(int) abeeTodoStatusCandidatesReader { return &abeeTodoStatusCandidatesFake{} }
	j.MembershipJoinedAt = nil
	if _, err := s.prepare(context.Background(), j); err == nil {
		t.Fatal("ordinary status accepted missing join boundary")
	}
}

func TestAbeeOrdinaryDebugConfigurationRecoversDueDraftAndBoundsParallelGroups(t *testing.T) {
	c := config.LarkAbeeConf{AppID: "app", DailySummaryOrdinaryEnabled: true, DailySummaryOrdinaryTestChatIDs: []string{"oc_plain"}, DailySummaryTodoStatusEnabled: true, DailySummaryDebugEnabled: true, DailySummaryDebugRunID: "ordinary-run", TodoDebugRunID: "ordinary-run", DailySummaryDebugWindowStart: "2026-10-19T06:00:00+08:00", DailySummaryDebugWindowEnd: "2026-10-19T07:00:00+08:00", DailySummarySendTime: "08:30"}
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err != nil {
		t.Fatalf("past-due persistent queue cannot restart: %v", err)
	}
	c.DailySummaryDebugAllAutoChatsEnabled = true
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("unbounded auto scope allowed")
	}
	c.DailySummaryDebugChatIDs = []string{"oc_req"}
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err != nil {
		t.Fatalf("explicit dual scope refused: %v", err)
	}
	c.DailySummaryDebugChatIDs = []string{"oc_plain"}
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("same group in both scopes allowed")
	}
	c.DailySummaryDebugChatIDs = []string{"oc_req", "oc_req"}
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("duplicate auto scope allowed")
	}
	c.DailySummaryDebugChatIDs = []string{"oc_req"}
	c.DailySummaryDebugWindowStart = "2026-10-17T06:00:00+08:00"
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("over-24-hour window allowed")
	}
}

type ordinaryDiscoverAsker struct{ discoveries int }

func (a *ordinaryDiscoverAsker) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	if strings.Contains(in.Prompt, "discover_codrive_references") {
		a.discoveries++
		return `{"schema_version":"1","references":[{"source_message_id":"om_named","reference":"群聊总结核实能力","claim_kind":"fact"}]}`, []map[string]any{{"type": "ai", "content": "discovered"}}, nil
	}
	return `{"decision":"publish","markdown":"**群聊总结核实能力**：今天先补验来源与正式状态；需求归属已核实，完成情况以发送前真实回读为准。"}`, []map[string]any{{"type": "ai", "content": "summarized"}}, nil
}
func TestAbeeOrdinaryNaturalNameDiscoveryReachesAuthorAndFrozenReference(t *testing.T) {
	start := time.Date(2026, 10, 20, 0, 0, 0, 0, abeeDailyZone)
	joined := start.Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), MembershipGeneration: 1, MembershipJoinedAt: &joined, AttemptCount: 1}
	m := dailyRefMessage("om_named", "ou_a", `{"text":"群聊总结核实能力今天先补验来源与正式状态。"}`)
	m.ChatID = j.ChatID
	m.CreateTime = millis(start.Add(time.Hour).UnixMilli())
	store := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
	ask := &ordinaryDiscoverAsker{}
	d := &dailyTwoPhaseDeliveryFake{}
	v := &dailyDraftVerifier{reply: `{"schema_version":"1","results":[{"source_message_id":"om_named","reference":"群聊总结核实能力","object_type":"requirement","object_id":"11111111-1111-4111-8111-111111111111","status":"verified"}]}`, snapshot: []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "resolve", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "群聊总结核实能力"}}}},
		{"type": "tool", "tool_call_id": "resolve", "content": `{"ok":true,"status":"succeeded","result":{"resolution":"resolved","entity":{"entity_type":"requirement","id":"11111111-1111-4111-8111-111111111111"}}}`},
	}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: store, ordinary: store, ordinaryMaxAge: 5 * time.Minute, ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) { return ask, nil }, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{m}}, deliveries: d, deliveryClock: "08:30", verifier: v, resolver: dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
		return larkabee.UserIdentity{UserID: "user-a", UserKey: "key-a"}, nil
	}), issuer: larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "author-session", nil }), todoStatus: &abeeDailyTodoStatusSupport{}, objectStatus: &abeeDailyObjectSupport{history: dailyObjectHistoryFake{}, days: 7, limit: 12}}
	if e := p.processOne(context.Background(), j); e != nil {
		t.Fatal(e)
	}
	if ask.discoveries != 1 || len(v.calls) != 1 || v.calls[0] != "user-a:author-session" || len(d.draft.ObjectReferences) != 1 || d.draft.ObjectReferences[0].AuthorOpenID != "ou_a" {
		t.Fatalf("ordinary discovery not joined: discovery=%d calls=%v refs=%+v", ask.discoveries, v.calls, d.draft.ObjectReferences)
	}
}

func TestAbeeOrdinaryMixedMediaCannotBlockReadableDiscussion(t *testing.T) {
	for _, hasText := range []bool{true, false} {
		t.Run(map[bool]string{true: "mixed", false: "media only"}[hasText], func(t *testing.T) {
			start := time.Date(2026, 10, 20, 0, 0, 0, 0, abeeDailyZone)
			joined := start.Add(-time.Hour)
			j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), MembershipGeneration: 1, MembershipJoinedAt: &joined, AttemptCount: 1}
			m := larkopenapi.ChatMessage{MessageID: "om_text", ChatID: j.ChatID, CreateTime: millis(start.Add(time.Hour).UnixMilli()), MsgType: "text"}
			m.Sender.ID, m.Sender.SenderType = "ou_author", "user"
			m.Body.Content = `{"text":"对账说明改为周五发布，今天先核验来源。"}`
			var messages []larkopenapi.ChatMessage
			if hasText {
				messages = append(messages, m)
			}
			for _, kind := range []string{"audio", "video", "media"} {
				v := m
				v.MessageID, v.MsgType = "om_"+kind, kind
				v.Body.Content = `{"text":"UNREADABLE_TRANSCRIPT_全部验收完毕","file_key":"unused"}`
				messages = append(messages, v)
			}
			store := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
			asker := &ordinaryDailyAskerFake{reply: `{"decision":"publish","markdown":"**发布调整**：对账说明改为周五发布，今天先核验来源。"}`, snapshot: []map[string]any{{"type": "ai", "content": "done"}}}
			delivery := &dailyTwoPhaseDeliveryFake{}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: store, ordinary: store, ordinaryMaxAge: 5 * time.Minute, ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) { return asker, nil }, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: messages}, deliveries: delivery, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{}}
			if err := p.processOne(context.Background(), j); err != nil {
				t.Fatalf("unsupported media blocked entire ordinary window: %v", err)
			}
			if hasText {
				if asker.calls == 0 || !strings.Contains(string(delivery.draft.BaseCard), "周五发布") || len(delivery.draft.BodySources) != 1 || delivery.draft.BodySources[0].MessageID != "om_text" {
					t.Fatal("readable discussion failed to reach durable draft")
				}
			} else if asker.calls != 0 || len(delivery.draft.BaseCard) > 0 {
				t.Fatal("media-only window fabricated discussion")
			}
			if strings.Contains(asker.input.Prompt, "UNREADABLE_TRANSCRIPT") {
				t.Fatal("unsupported media transcript entered inference")
			}
		})
	}
}
