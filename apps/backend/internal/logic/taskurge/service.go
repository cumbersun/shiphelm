package taskurge

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrCompleted  = errors.New("task already completed")
	ErrNoAssignee = errors.New("task has no assignee")
)

type Task struct {
	ID               string
	RequirementID    string
	Title            string
	Status           string
	AssigneeUserID   string
	NodeCode         string
	PlannedEndAt     *time.Time
	RequirementNo    string
	RequirementTitle string
	SpaceID          string
}

type Record struct {
	ID              string
	WorkItemID      string
	RequirementID   string
	OperatorUserID  string
	RecipientUserID string
	CreatedAt       time.Time
	DeliveryStatus  string
	DeliveryError   string
	LarkMessageID   string
}

type InboxItem struct {
	ID               string
	WorkItemID       string
	RequirementID    string
	RequirementNo    string
	RequirementTitle string
	SpaceID          string
	TaskTitle        string
	TaskStatus       string
	NodeCode         string
	OperatorID       string
	OperatorName     string
	OperatorAvatar   string
	CreatedAt        time.Time
	Read             bool `gorm:"column:is_read"`
}

type Store interface {
	Insert(ctx context.Context, record *Record) error
	MarkDelivery(ctx context.Context, id, status, messageID, deliveryError string, at time.Time) error
	ListForRecipient(ctx context.Context, userID string, since time.Time) ([]InboxItem, error)
	MarkRead(ctx context.Context, id, userID string, at time.Time) (bool, error)
	UrgedWorkItemIDs(ctx context.Context, requirementID string) ([]string, error)
}

type Messenger interface {
	Ready() bool
	SendMessageWithUUID(ctx context.Context, receiveID, receiveIDType, msgType, content, intentID string) (string, error)
}

type Recipient struct {
	ID       string
	IDType   string
	Username string
}

type Service struct {
	Store     Store
	Messenger Messenger
	BaseURL   string
	Now       func() time.Time
}

type CreateInput struct {
	Task           Task
	OperatorUserID string
	OperatorName   string
	Recipient      Recipient
}

func (s *Service) Create(ctx context.Context, input CreateInput) (*Record, error) {
	if strings.EqualFold(strings.TrimSpace(input.Task.Status), "completed") {
		return nil, ErrCompleted
	}
	assignee := strings.TrimSpace(input.Task.AssigneeUserID)
	if assignee == "" {
		return nil, ErrNoAssignee
	}
	now := s.now()
	record := &Record{
		ID:              uuid.NewString(),
		WorkItemID:      input.Task.ID,
		RequirementID:   input.Task.RequirementID,
		OperatorUserID:  strings.TrimSpace(input.OperatorUserID),
		RecipientUserID: assignee,
		CreatedAt:       now,
		DeliveryStatus:  "pending",
	}
	if err := s.Store.Insert(ctx, record); err != nil {
		return nil, err
	}
	s.deliver(ctx, record, input, now)
	return record, nil
}

func (s *Service) deliver(ctx context.Context, record *Record, input CreateInput, now time.Time) {
	base := strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	status := "skipped"
	messageID := ""
	deliveryError := ""
	if strings.HasPrefix(base, "https://") && s.Messenger != nil && s.Messenger.Ready() {
		receiveID := strings.TrimSpace(input.Recipient.ID)
		receiveType := strings.TrimSpace(input.Recipient.IDType)
		if receiveID == "" || receiveType == "" {
			status = "skipped_no_identity"
		} else {
			openURL := TaskPageURL(base, input.Task.RequirementID, input.Task.SpaceID, input.Task.ID, input.Task.NodeCode, record.ID, "open")
			completeURL := TaskPageURL(base, input.Task.RequirementID, input.Task.SpaceID, input.Task.ID, input.Task.NodeCode, record.ID, "complete")
			card, err := BuildCard(CardInput{
				OperatorName:     input.OperatorName,
				TaskTitle:        input.Task.Title,
				RequirementNo:    input.Task.RequirementNo,
				RequirementTitle: input.Task.RequirementTitle,
				PlannedEndAt:     input.Task.PlannedEndAt,
				OpenURL:          openURL,
				CompleteURL:      completeURL,
				Now:              now,
			})
			if err != nil {
				status = "failed"
				deliveryError = err.Error()
			} else if messageID, err = s.Messenger.SendMessageWithUUID(ctx, receiveID, receiveType, "interactive", card, record.ID); err != nil {
				status = "failed"
				deliveryError = err.Error()
			} else {
				status = "sent"
			}
		}
	}
	record.DeliveryStatus = status
	record.LarkMessageID = messageID
	record.DeliveryError = deliveryError
	if err := s.Store.MarkDelivery(ctx, record.ID, status, messageID, deliveryError, s.now()); err != nil && deliveryError == "" {
		record.DeliveryError = err.Error()
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}
