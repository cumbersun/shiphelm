package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
)

type dailyTwoPhaseDeliveryFake struct {
	dailyQueuedDeliveryFake
	draft         repo.AbeeDailyDeliveryDraft
	claim         *repo.AbeeDailyDraftClaim
	frozenContent string
	finalSnapshot []byte
	quietReason   string
	retries       int
	freezeErr     error
}

func (f *dailyTwoPhaseDeliveryFake) StageDraft(_ context.Context, j repo.AbeeDailySummaryJob, d repo.AbeeDailyDeliveryDraft, due time.Time) error {
	f.draft = d
	f.dueAt = due
	f.claim = &repo.AbeeDailyDraftClaim{Job: j, Draft: d, LeaseID: "fake-lease", Attempt: 1}
	return nil
}
func (f *dailyTwoPhaseDeliveryFake) ClaimDraft(context.Context) (*repo.AbeeDailyDraftClaim, error) {
	c := f.claim
	f.claim = nil
	return c, nil
}
func (f *dailyTwoPhaseDeliveryFake) RetryDraft(_ context.Context, c repo.AbeeDailyDraftClaim, _ string) error {
	f.retries++
	f.claim = &c
	return nil
}
func (f *dailyTwoPhaseDeliveryFake) FreezeDraft(_ context.Context, c repo.AbeeDailyDraftClaim, content string, snapshot []byte, _ time.Time, reason string) (*repo.AbeeDailyQueuedDelivery, error) {
	if f.freezeErr != nil {
		return nil, f.freezeErr
	}
	f.frozenContent = content
	f.finalSnapshot = snapshot
	f.quietReason = reason
	if content == "" {
		return nil, nil
	}
	return &repo.AbeeDailyQueuedDelivery{JobID: c.Job.ID, ChatID: c.Job.ChatID, IntentID: c.Job.ID, Content: content}, nil
}

type dailyTwoPhaseFailingCandidates struct{ fail bool }

func TestAbeeDailyTwoPhaseReadabilityFailureDoesNotSendHistoricalTasks(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1)}
	id := uuid.NewString()
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: id, Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", RecognizedAt: start.Add(-time.Hour), SourceMessageID: "om_old", Summary: "旧任务", Status: "CREATED", TaskGUID: "task-1"}}}
	baseline := &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: id, Status: "todo"}}}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, FactsLayout: true, StateSnapshot: []byte("[]"), NoPublishReason: repo.AbeeDailyNoMessages}, LeaseID: "fake"}}
	sender := &dailyProcessorSenderFake{messageID: "om_must_not_send"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: &fakeAbeeTodoTaskGetter{}, snapshots: baseline}}
	if _, err := p.deliverNext(context.Background()); err != nil || sender.calls != 0 || f.quietReason != repo.AbeeDailyNoMessages || f.frozenContent != "" {
		t.Fatalf("readability failure published historical work: calls=%d reason=%s content=%s err=%v", sender.calls, f.quietReason, f.frozenContent, err)
	}
}

func (f *dailyTwoPhaseFailingCandidates) ListStatusCandidates(context.Context, string, string, string, string, string, time.Time, repo.AbeeTodoStatusCursor, int) ([]repo.AbeeTodoItem, repo.AbeeTodoStatusCursor, bool, error) {
	if f.fail {
		return nil, repo.AbeeTodoStatusCursor{}, false, errors.New("database unavailable")
	}
	return nil, repo.AbeeTodoStatusCursor{}, true, nil
}

func TestAbeeDailyTwoPhasePreparationFailureRetriesWithoutSendingOrRegeneration(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1)}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 1, StateSnapshot: []byte("[]"), NoPublishReason: repo.AbeeDailyNoMessages}, LeaseID: "fake"}}
	rows := &dailyTwoPhaseFailingCandidates{fail: true}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if _, err := p.deliverNext(context.Background()); err == nil || f.retries != 1 || sender.calls != 0 || len(f.finalSnapshot) != 0 {
		t.Fatal("prepare error crossed send boundary")
	}
	rows.fail = false
	if _, err := p.deliverNext(context.Background()); err != nil || sender.calls != 0 || f.quietReason != repo.AbeeDailyNoMessages {
		t.Fatalf("draft retry=%v", err)
	}
}

func TestAbeeDailyTwoPhaseDraftNeverUsesLLMAtDelivery(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	prepared, err := PrepareAbeeDailyPublication("2026-10-19", "oc_group", []byte("[]"), AbeeDailySummaryResult{SchemaVersion: abeeDailyMarkdownVersion, Outcome: "changes", CardBody: "**发布**：回归通过。", Items: []AbeeDailySummaryItem{}})
	if err != nil {
		t.Fatal(err)
	}
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1)}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: prepared.CardContent, StateSnapshot: prepared.StateSnapshot, PreviousStateSnapshot: []byte(`[]`), BodySources: dailyTestBodySources(t), BodySourcesComplete: true}, LeaseID: "fake"}}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if _, err := p.deliverNext(context.Background()); err != nil || sender.calls != 1 || !strings.Contains(f.frozenContent, "回归通过") {
		t.Fatalf("deterministic send failed: %v %s", err, f.frozenContent)
	}
}

type dailyTwoPhaseReboundJobs struct {
	dailyProcessorJobsFake
	reads int
}

func (f *dailyTwoPhaseReboundJobs) CreatorForChat(context.Context, string) (string, string, error) {
	f.reads++
	if f.reads > 1 {
		return "new-creator", "new-key", nil
	}
	return "original-creator", "original-key", nil
}
func TestAbeeDailyTwoPhaseBindingDriftBetweenTaskReadsStopsSend(t *testing.T) {
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowEnd: time.Now()}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 1, StateSnapshot: []byte(`[]`), NoPublishReason: repo.AbeeDailyNoMessages}, LeaseID: "fake"}}
	jobs := &dailyTwoPhaseReboundJobs{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: jobs, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if _, err := p.deliverNext(context.Background()); err == nil || f.retries != 1 || sender.calls != 0 || len(f.finalSnapshot) > 0 {
		t.Fatal("binding drift reached final freeze or send")
	}
}
func TestAbeeDailyTwoPhaseUncertainSendDoesNotRegenerateOrReleaseDraft(t *testing.T) {
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowEnd: time.Now()}
	f := &dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: []byte(`{"elements":[]}`), StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: dailyTestBodySources(t), BodySourcesComplete: true}, LeaseID: "fake"}}
	sender := &dailyProcessorSenderFake{err: errors.New("response lost after possible send")}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if _, err := p.deliverNext(context.Background()); err == nil || sender.calls != 1 || f.retries != 0 || f.messageID != "" {
		t.Fatal("uncertain send was retried or confirmed")
	}
	if claimed, err := p.deliverNext(context.Background()); err != nil || claimed || sender.calls != 1 {
		t.Fatal("uncertain send was sent twice")
	}
}

func TestAbeeDailyRecurringDraftUsesWindowDelayAcrossMidnight(t *testing.T) {
	end := time.Date(2026, 10, 28, 23, 55, 0, 0, abeeDailyZone)
	store := &dailyTwoPhaseDeliveryFake{}
	p := &abeeDailySummaryProcessor{todoStatus: &abeeDailyTodoStatusSupport{}, deliveries: store, queuedDebug: true, debugInterval: 5 * time.Minute, deliveryClock: "01:10"}
	job := repo.AbeeDailySummaryJob{RunKind: "debug", WindowStart: end.Add(-5 * time.Minute), WindowEnd: end}
	if err := p.stageDailyDraft(context.Background(), job, AbeeDailyPreparedPublication{StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`)}, repo.AbeeDailyNoMessages); err != nil {
		t.Fatal(err)
	}
	if !store.dueAt.Equal(end.Add(5 * time.Minute)) {
		t.Fatalf("rolling publication used fixed clock: %v", store.dueAt)
	}
}

type dailyMembershipProbe struct {
	abeeDailyHistoryFake
	joined    bool
	err       error
	checked   []string
	listCalls int
}

func (h *dailyMembershipProbe) IsInChat(_ context.Context, chatID string) (bool, error) {
	h.checked = append(h.checked, chatID)
	return h.joined, h.err
}
func (h *dailyMembershipProbe) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	h.listCalls++
	return nil, errors.New("inventory unavailable")
}

func TestDailyDraftChecksTargetMembershipBeforeAndAfterPreparation(t *testing.T) {
	h := &dailyMembershipProbe{joined: true}
	p := abeeDailySummaryProcessor{history: h, jobs: &dailyProcessorJobsFake{}, environment: "prod", appID: "app"}
	job := repo.AbeeDailySummaryJob{Environment: "prod", AppID: "app", ChatID: "oc_target", GroupScope: "auto_requirement"}
	_, err := p.dailyPublicationGroup(context.Background(), job)
	if err != nil {
		t.Fatalf("positive membership: %v", err)
	}
	h.joined = false
	if _, err := p.dailyPublicationGroup(context.Background(), job); err == nil {
		t.Fatal("left group accepted")
	}
	h.err = errors.New("query failed")
	if _, err := p.dailyPublicationGroup(context.Background(), job); err == nil {
		t.Fatal("unknown membership accepted")
	}
	if strings.Join(h.checked, ",") != "oc_target,oc_target,oc_target" || h.listCalls != 0 {
		t.Fatal("target checks must not enumerate other chats or reuse stale membership")
	}
}
