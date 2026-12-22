package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"

	"github.com/google/uuid"
)

const (
	activityEventStatusCreated = "created"
	activityActorUser          = "user"
	activityActorSystem        = "system"
)

var (
	ErrActivityEventHidden      = errors.New("activity event has no visible fields")
	ErrActivitySummaryForbidden = errors.New("activity event summary is reserved for aggregate events")
)

type ActivityEventActorInput struct {
	Type      string `json:"type"`
	UserID    string `json:"userId,omitempty"`
	SystemKey string `json:"systemKey,omitempty"`
}

// ActivityFieldChange contains display snapshots. Visibility is resolved before
// detail persistence and summary rendering, preventing field-value leaks.
type ActivityFieldChange struct {
	Field      string                   `json:"field" bson:"field"`
	Label      string                   `json:"label,omitempty" bson:"label,omitempty"`
	OldValue   any                      `json:"oldValue,omitempty" bson:"old_value,omitempty"`
	NewValue   any                      `json:"newValue,omitempty" bson:"new_value,omitempty"`
	OldDisplay *ActivityDisplaySnapshot `json:"oldDisplay,omitempty" bson:"old_display,omitempty"`
	NewDisplay *ActivityDisplaySnapshot `json:"newDisplay,omitempty" bson:"new_display,omitempty"`
	Visible    *bool                    `json:"visible,omitempty" bson:"-"`
}

type ActivityEventDetailInput struct {
	Sentence     *ActivityEventSentence `json:"sentence,omitempty" bson:"sentence,omitempty"`
	Changes      []ActivityFieldChange  `json:"changes,omitempty" bson:"changes,omitempty"`
	DetailTarget map[string]any         `json:"detailTarget,omitempty" bson:"detail_target,omitempty"`
}

// CreateActivityEventCommand is the internal boundary for all system events.
// SourceSequence optionally carries trusted transaction-time business order;
// zero preserves the legacy delivery-time allocator.
type CreateActivityEventCommand struct {
	ObjectType           string                    `json:"objectType"`
	ObjectID             string                    `json:"objectId"`
	EventType            string                    `json:"eventType"`
	ActionType           string                    `json:"actionType"`
	Actor                ActivityEventActorInput   `json:"actor"`
	OccurredAt           time.Time                 `json:"occurredAt"`
	Source               string                    `json:"source"`
	Detail               *ActivityEventDetailInput `json:"detail,omitempty"`
	Summary              string                    `json:"summary,omitempty"`
	Reason               string                    `json:"reason,omitempty"`
	DedupeKey            string                    `json:"dedupeKey"`
	OperationID          string                    `json:"operationId,omitempty"`
	SourceSequence       int64                     `json:"sourceSequence,omitempty"`
	FeedbackNotification *FeedbackNotification     `json:"feedbackCardNotification,omitempty"`
}

// Group cards require a group-aware worker. A worker that only understands
// private cards must not claim a creation intent and complete it after a DM.
func (c CreateActivityEventCommand) MarshalJSON() ([]byte, error) {
	type command CreateActivityEventCommand
	wire := struct {
		command
		GroupCard *FeedbackNotification `json:"feedbackGroupCardNotification,omitempty"`
	}{command: command(c)}
	if notice := c.FeedbackNotification; notice != nil && notice.Action == "create" && len(notice.CollaborationGroups) > 0 {
		wire.GroupCard = notice
		wire.command.FeedbackNotification = nil
	}
	return json.Marshal(wire)
}

// Existing queued cards and pre-card intents remain readable by newer workers.
func (c *CreateActivityEventCommand) UnmarshalJSON(data []byte) error {
	type command CreateActivityEventCommand
	var wire struct {
		command
		GroupCard *FeedbackNotification `json:"feedbackGroupCardNotification"`
		Legacy    *FeedbackNotification `json:"feedbackNotification"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*c = CreateActivityEventCommand(wire.command)
	if wire.GroupCard != nil {
		c.FeedbackNotification = wire.GroupCard
	} else if c.FeedbackNotification == nil {
		c.FeedbackNotification = wire.Legacy
	}
	return nil
}

type activityEventActor struct {
	Type      string `bson:"type"`
	ID        string `bson:"id,omitempty"`
	Name      string `bson:"name"`
	AvatarURL string `bson:"avatar_url,omitempty"`
	SystemKey string `bson:"system_key,omitempty"`
}

type activityEventDocument struct {
	EventID      string                    `bson:"event_id"`
	ObjectType   string                    `bson:"object_type"`
	ObjectID     string                    `bson:"object_id"`
	EventType    string                    `bson:"event_type"`
	ActionType   string                    `bson:"action_type"`
	Actor        activityEventActor        `bson:"actor"`
	Summary      string                    `bson:"summary"`
	Detail       *ActivityEventDetailInput `bson:"detail,omitempty"`
	DetailTarget map[string]any            `bson:"detail_target,omitempty"`
	Reason       string                    `bson:"reason,omitempty"`
	Source       string                    `bson:"source"`
	OccurredAt   time.Time                 `bson:"occurred_at"`
	CreatedAt    time.Time                 `bson:"created_at"`
	Sequence     int64                     `bson:"sequence"`
	DedupeKey    string                    `bson:"dedupe_key"`
	OperationID  string                    `bson:"operation_id,omitempty"`
	Status       string                    `bson:"status"`
}

type activityUserFinder interface {
	FindOne(context.Context, string) (*model.Users, error)
}

type activityEventStore interface {
	Insert(context.Context, activityEventDocument) error
	NextSequence(context.Context) (int64, error)
}

type ActivityEventService struct {
	users activityUserFinder
	store activityEventStore
	now   func() time.Time
}

func newActivityEventService(users activityUserFinder, store activityEventStore) *ActivityEventService {
	return &ActivityEventService{users: users, store: store, now: func() time.Time { return time.Now().UTC() }}
}

func (s *ActivityEventService) CreateActivityEvent(ctx context.Context, command CreateActivityEventCommand) error {
	if s == nil || s.store == nil {
		return errors.New("activity event store is not configured")
	}
	command, err := normalizeActivityCommand(ctx, command, s.now())
	if err != nil {
		return err
	}
	detail, visible := sanitizeActivityDetailForObject(command.ObjectType, command.Detail)
	if command.Detail != nil && len(command.Detail.Changes) > 0 && !visible {
		return ErrActivityEventHidden
	}
	detail = enrichActivityEventDetail(ctx, s.users, command.ObjectType, command.EventType, detail)
	actor, err := s.snapshotActor(ctx, command.Actor)
	if err != nil {
		return err
	}
	summary := strings.TrimSpace(command.Summary)
	if summary != "" && command.EventType != "project_requirement_added_summary" {
		return ErrActivitySummaryForbidden
	}
	if summary == "" {
		summary = renderActivitySummaryFromDetail(command.ObjectType, command.EventType, detail)
	}
	if summary == "" {
		return errors.New("activity event summary cannot be rendered")
	}
	sequence := command.SourceSequence
	if sequence == 0 {
		sequence, err = s.store.NextSequence(ctx)
		if err != nil {
			return fmt.Errorf("allocate activity sequence: %w", err)
		}
	}
	now := s.now()
	document := activityEventDocument{
		EventID: uuid.NewString(), ObjectType: command.ObjectType, ObjectID: command.ObjectID,
		EventType: command.EventType, ActionType: command.ActionType, Actor: actor, Summary: summary,
		Detail: detail, Reason: strings.TrimSpace(command.Reason), Source: command.Source,
		OccurredAt: command.OccurredAt, CreatedAt: now, Sequence: sequence,
		DedupeKey: command.DedupeKey, OperationID: command.OperationID, Status: activityEventStatusCreated,
	}
	if detail != nil {
		document.DetailTarget = detail.DetailTarget
	}
	return s.store.Insert(ctx, document)
}

func normalizeActivityCommand(ctx context.Context, command CreateActivityEventCommand, now time.Time) (CreateActivityEventCommand, error) {
	command.ObjectType = strings.TrimSpace(command.ObjectType)
	command.ObjectID = strings.TrimSpace(command.ObjectID)
	command.EventType = strings.TrimSpace(command.EventType)
	command.ActionType = strings.TrimSpace(command.ActionType)
	command.Source = strings.TrimSpace(command.Source)
	command.Summary = strings.TrimSpace(command.Summary)
	command.Reason = strings.TrimSpace(command.Reason)
	command.DedupeKey = strings.TrimSpace(command.DedupeKey)
	command.OperationID = normalizeActivityOperationID(command.OperationID)
	if command.SourceSequence < 0 {
		return command, errors.New("activity source sequence cannot be negative")
	}
	if command.OperationID == "" {
		command.OperationID = activityOperationID(ctx)
	}
	if command.DedupeKey == "" && command.OperationID != "" && command.ObjectType != "" && command.ObjectID != "" && command.EventType != "" {
		command.DedupeKey = activityDedupeKey(command.OperationID, command.ObjectType, command.ObjectID, command.EventType, "")
	}
	if command.ObjectType == "" || command.ObjectID == "" || command.EventType == "" || command.ActionType == "" || command.Source == "" || command.DedupeKey == "" {
		return command, errors.New("activity event requires objectType, objectId, eventType, actionType, source and dedupeKey")
	}
	if command.OccurredAt.IsZero() {
		command.OccurredAt = now
	}
	command.OccurredAt = command.OccurredAt.UTC()
	return command, nil
}

func sanitizeActivityDetail(detail *ActivityEventDetailInput) (*ActivityEventDetailInput, bool) {
	return sanitizeActivityDetailForObject("", detail)
}

func cloneActivityDetailTarget(target map[string]any) map[string]any {
	if len(target) == 0 {
		return nil
	}
	copy := make(map[string]any, len(target))
	for key, value := range target {
		copy[key] = value
	}
	return copy
}

func (s *ActivityEventService) snapshotActor(ctx context.Context, input ActivityEventActorInput) (activityEventActor, error) {
	switch strings.TrimSpace(input.Type) {
	case activityActorSystem:
		key := strings.TrimSpace(input.SystemKey)
		if key == "" {
			key = "codrive_system"
		}
		name := "Codrive 系统"
		if key == "nimbus" {
			name = "云枢"
		}
		return activityEventActor{Type: activityActorSystem, Name: name, SystemKey: key}, nil
	case activityActorUser:
		userID := strings.TrimSpace(input.UserID)
		if userID == "" {
			return activityEventActor{}, errors.New("user activity actor requires userId")
		}
		if s.users == nil {
			return activityEventActor{}, errors.New("activity user store is not configured")
		}
		user, err := s.users.FindOne(ctx, userID)
		if err != nil {
			return activityEventActor{}, fmt.Errorf("snapshot activity actor: %w", err)
		}
		actor := activityEventActor{Type: activityActorUser, ID: userID, Name: strings.TrimSpace(user.Username)}
		if user.AvatarURL.Valid {
			actor.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
		}
		return actor, nil
	default:
		return activityEventActor{}, errors.New("activity actor type must be user or system")
	}
}

func activityDisplayValue(value any) string {
	if value == nil {
		return "未设置"
	}
	if text := strings.TrimSpace(fmt.Sprint(value)); text != "" {
		return text
	}
	return "未设置"
}

func activityObjectName(objectType string) string {
	switch objectType {
	case "requirement":
		return "需求"
	case "task":
		return "任务"
	case "project":
		return "项目"
	case "bug":
		return "BUG"
	case "feedback":
		return "反馈单"
	case "mission":
		return "临时任务"
	default:
		return "对象"
	}
}
