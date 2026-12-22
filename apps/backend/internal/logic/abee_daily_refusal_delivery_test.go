package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type dailyRefusalDeliveryFake struct {
	dailyTwoPhaseDeliveryFake
	rejected int
	retryAt  time.Time
}

func (f *dailyRefusalDeliveryFake) RetryRejectedSend(ctx context.Context, c repo.AbeeDailyQueuedDelivery, due time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	f.rejected++
	f.retryAt = due
	return nil
}
func TestDailyDeliveryRefusalSchedulesDurableRetryButUnknownDoesNot(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want int
	}{
		{"explicit_refusal", &larkopenapi.MessageRateLimitError{RetryAfterSeconds: 120}, 1},
		{"response_lost", errors.New("response lost after server accepted"), 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			j := repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", LocalDate: time.Now(), WindowEnd: time.Now()}
			f := &dailyRefusalDeliveryFake{dailyTwoPhaseDeliveryFake: dailyTwoPhaseDeliveryFake{claim: &repo.AbeeDailyDraftClaim{Job: j, Draft: repo.AbeeDailyDeliveryDraft{Version: 2, BaseCard: []byte(`{"elements":[]}`), StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`), BodySources: dailyTestBodySources(t), BodySourcesComplete: true}, LeaseID: "fake"}}}
			sender := &dailyProcessorSenderFake{err: tt.err}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{dailyTestBodyMessage()}}, deliveries: f, sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
			before := time.Now()
			if claimed, err := p.deliverDailyDraft(context.Background()); !claimed || err == nil || sender.calls != 1 || f.rejected != tt.want || f.retries != 0 || f.messageID != "" {
				t.Fatalf("claimed=%v err=%v sends=%d rejected=%d retries=%d", claimed, err, sender.calls, f.rejected, f.retries)
			}
			if tt.want == 1 && f.retryAt.Before(before.Add(120*time.Second)) {
				t.Fatal("server cooldown shortened")
			}
			if claimed, err := p.deliverDailyDraft(context.Background()); claimed || err != nil || sender.calls != 1 {
				t.Fatal("immediate resend or occupied worker")
			}
		})
	}
}
