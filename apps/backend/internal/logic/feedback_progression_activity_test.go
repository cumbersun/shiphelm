package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

type feedbackProgressionActivityOutbox struct {
	repo.ActivityOutboxRepository
	payload json.RawMessage
}

func (s *feedbackProgressionActivityOutbox) CreateInTx(_ context.Context, _ *gorm.DB, input repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	s.payload = input.EventPayload
	return repo.ActivityOutboxRecord{ID: "outbox", EventPayload: input.EventPayload}, nil
}

// Only storage boundaries are faked: exercise the emitted command through the
// production Activity Service's validation, filtering and sentence renderer.
func TestFeedbackProgressionEventsFollowActivitySummaryContract(t *testing.T) {
	for _, test := range []struct {
		action, want string
		changes      []ActivityFieldChange
	}{
		{"auto_advance", "关联项全部完成，自动进入确认中", []ActivityFieldChange{{Field: "stage", Label: "状态", OldValue: "processing", NewValue: "pending_confirmation"}}},
		{"linked_status_changed", "关联需求或 Bug 状态已变化", nil},
		{"progression_blocked", "关联异常，自动推进已阻止", nil},
	} {
		t.Run(test.action, func(t *testing.T) {
			row := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "issue", CurrentStep: "ts_confirmation", ProcessingGeneration: 1}
			outbox := &feedbackProgressionActivityOutbox{}
			service := &svc.ServiceContext{DefaultDB: &gorm.DB{}, FeedbackRepo: &feedbackRoleFake{}, ActivityOutboxRepo: outbox}
			l := NewLifecycleAPILogic(context.Background(), service)
			if err := l.writeFeedbackProgressionEvent(row, &repo.FeedbackProgressionJob{ID: "job", ProcessingGeneration: 1}, nil, "revision", test.action, test.changes, "submission"); err != nil {
				t.Fatal(err)
			}
			var command CreateActivityEventCommand
			if err := json.Unmarshal(outbox.payload, &command); err != nil {
				t.Fatal(err)
			}
			store := &activityEventTestStore{sequence: 1}
			if err := newActivityEventService(nil, store).CreateActivityEvent(context.Background(), command); err != nil {
				t.Fatalf("automatic event cannot be delivered: %v", err)
			}
			if command.Summary != "" || !store.insertCalled || store.document.Summary != test.want || store.document.Detail.Sentence == nil || store.document.Detail.Sentence.Template != ActivitySentenceAction {
				t.Fatalf("command summary=%q stored event=%+v", command.Summary, store.document)
			}
			if command.Detail.DetailTarget["progressionKey"] != feedbackProgressionKey(row.ID, 1) || command.ActionType != test.action || command.Actor.Type != activityActorSystem {
				t.Fatalf("automatic event metadata lost: %+v", command)
			}
		})
	}
}
