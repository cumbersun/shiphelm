package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type dailyConfirmedReceiptStore struct {
	dailyTwoPhaseDeliveryFake
	saved   string
	bounded bool
}

func (s *dailyConfirmedReceiptStore) MarkSent(ctx context.Context, jobID, messageID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, ok := ctx.Deadline()
	s.bounded = ok && time.Until(deadline) > 0 && time.Until(deadline) <= 4*time.Second
	s.saved = messageID
	return nil
}

type dailyCancelAfterSuccessSender struct {
	cancel context.CancelFunc
	calls  int
}

func (s *dailyCancelAfterSuccessSender) SendMessageWithUUID(context.Context, string, string, string, string, string) (string, error) {
	s.calls++
	s.cancel()
	return "om_confirmed", nil
}
func TestDailyConfirmedReceiptSurvivesCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j := repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowEnd: time.Now()}
	store := &dailyConfirmedReceiptStore{dailyTwoPhaseDeliveryFake: dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: []byte(`{"elements":[]}`), StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: dailyTestBodySources(t), BodySourcesComplete: true}, LeaseID: "fake"}}}
	sender := &dailyCancelAfterSuccessSender{cancel: cancel}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: store, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if claimed, err := p.deliverDailyDraft(ctx); !claimed || err != nil || store.saved != "om_confirmed" || !store.bounded || sender.calls != 1 {
		t.Fatalf("confirmed receipt lost: claimed=%v err=%v saved=%q bounded=%v sends=%d", claimed, err, store.saved, store.bounded, sender.calls)
	}
}

func TestDailyQueuedConfirmedReceiptSurvivesCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &dailyConfirmedReceiptStore{}
	store.card = &repo.AbeeDailyQueuedDelivery{JobID: "job", ChatID: "oc_group", IntentID: "intent", Content: `{}`}
	sender := &dailyCancelAfterSuccessSender{cancel: cancel}
	p := &abeeDailySummaryProcessor{deliveries: store, sender: sender}
	if claimed, err := p.deliverNext(ctx); !claimed || err != nil || store.saved != "om_confirmed" || !store.bounded || sender.calls != 1 {
		t.Fatalf("queued confirmed receipt lost: claimed=%v err=%v saved=%q bounded=%v sends=%d", claimed, err, store.saved, store.bounded, sender.calls)
	}
}
