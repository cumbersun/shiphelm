package taskurge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	record   *Record
	status   string
	message  string
	failSend bool
}

func (s *fakeStore) Insert(_ context.Context, record *Record) error {
	copied := *record
	s.record = &copied
	return nil
}
func (s *fakeStore) MarkDelivery(_ context.Context, _, status, messageID, _ string, _ time.Time) error {
	s.status = status
	s.message = messageID
	return nil
}
func (s *fakeStore) ListForRecipient(context.Context, string, time.Time) ([]InboxItem, error) {
	return nil, nil
}
func (s *fakeStore) MarkRead(context.Context, string, string, time.Time) (bool, error) {
	return false, nil
}
func (s *fakeStore) UrgedWorkItemIDs(context.Context, string) ([]string, error) { return nil, nil }

type fakeMessenger struct {
	ready    bool
	idType   string
	content  string
	intentID string
	err      error
}

func (m *fakeMessenger) Ready() bool { return m.ready }
func (m *fakeMessenger) SendMessageWithUUID(_ context.Context, _, idType, msgType, content, intentID string) (string, error) {
	if msgType != "interactive" {
		return "", errors.New("msg type")
	}
	m.idType = idType
	m.content = content
	m.intentID = intentID
	if m.err != nil {
		return "", m.err
	}
	return "om_1", nil
}

func TestCreateSendsOpenIDCardAndKeepsSuccessWhenLarkFails(t *testing.T) {
	store := &fakeStore{}
	messenger := &fakeMessenger{ready: true, err: errors.New("down")}
	service := &Service{Store: store, Messenger: messenger, BaseURL: "https://codrive.example.com", Now: func() time.Time { return time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC) }}
	_, err := service.Create(context.Background(), CreateInput{
		Task:           Task{ID: "work-1", RequirementID: "req-1", Title: "写方案", Status: "in_progress", AssigneeUserID: "user-2", NodeCode: "research_1"},
		OperatorUserID: "user-1",
		OperatorName:   "Ada",
		Recipient:      Recipient{ID: "ou_2", IDType: "open_id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.status != "failed" || messenger.idType != "open_id" || messenger.intentID != store.record.ID {
		t.Fatalf("status=%s type=%s intent=%s record=%s", store.status, messenger.idType, messenger.intentID, store.record.ID)
	}
	if !strings.Contains(messenger.content, "/project-space/requirements/req-1/work-items/work-1") || !strings.Contains(messenger.content, "cardId=research_1") || !strings.Contains(messenger.content, "requirements/req-1?") || !strings.Contains(messenger.content, "workItemId=work-1") || !strings.Contains(messenger.content, "intent=complete") || strings.Contains(messenger.content, "requirements-v2") {
		t.Fatalf("card url: %s", messenger.content)
	}
}

func TestCreateRejectsCompletedAndMissingAssignee(t *testing.T) {
	service := &Service{Store: &fakeStore{}}
	if _, err := service.Create(context.Background(), CreateInput{Task: Task{Status: "completed", AssigneeUserID: "u"}}); !errors.Is(err, ErrCompleted) {
		t.Fatalf("completed: %v", err)
	}
	if _, err := service.Create(context.Background(), CreateInput{Task: Task{Status: "pending"}}); !errors.Is(err, ErrNoAssignee) {
		t.Fatalf("assignee: %v", err)
	}
}
