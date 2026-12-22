package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/mongo"
)

const activityAuditLogsCollection = "audit_logs"

const activityEventAuditActionType = "activity_event"

// CreateActivityAuditLogCommand is the internal, append-only audit boundary.
// It preserves business snapshots independently of the presentation-oriented
// activity event stream.
type CreateActivityAuditLogCommand struct {
	ResourceType   string
	ResourceID     string
	ActionType     string
	Actor          ActivityEventActorInput
	OccurredAt     time.Time
	Source         string
	BeforeSnapshot map[string]any
	AfterSnapshot  map[string]any
	Changes        []ActivityFieldChange
	RequestID      string
	OperationID    string
	DedupeKey      string
}

type activityAuditLogDocument struct {
	AuditID        string                `bson:"audit_id"`
	ResourceType   string                `bson:"resource_type"`
	ResourceID     string                `bson:"resource_id"`
	ActionType     string                `bson:"action_type"`
	Actor          activityEventActor    `bson:"actor"`
	Source         string                `bson:"source"`
	RequestID      string                `bson:"request_id,omitempty"`
	OperationID    string                `bson:"operation_id,omitempty"`
	DedupeKey      string                `bson:"dedupe_key"`
	OccurredAt     time.Time             `bson:"occurred_at"`
	CreatedAt      time.Time             `bson:"created_at"`
	BeforeSnapshot map[string]any        `bson:"before_snapshot,omitempty"`
	AfterSnapshot  map[string]any        `bson:"after_snapshot,omitempty"`
	Changes        []ActivityFieldChange `bson:"changes,omitempty"`
}

type activityAuditStore interface {
	Insert(context.Context, activityAuditLogDocument) error
}

type mongoActivityAuditStore struct{ collection *mongo.Collection }

func newMongoActivityAuditStore(db *mongo.Database) activityAuditStore {
	if db == nil {
		return nil
	}
	return &mongoActivityAuditStore{collection: db.Collection(activityAuditLogsCollection)}
}

func (s *mongoActivityAuditStore) Insert(ctx context.Context, document activityAuditLogDocument) error {
	if s == nil || s.collection == nil {
		return errors.New("activity audit store is not configured")
	}
	if _, err := s.collection.InsertOne(ctx, document); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil
		}
		return err
	}
	return nil
}

type activityAuditService struct {
	users activityUserFinder
	store activityAuditStore
	now   func() time.Time
}

func newActivityAuditService(users activityUserFinder, store activityAuditStore) *activityAuditService {
	return &activityAuditService{users: users, store: store, now: func() time.Time { return time.Now().UTC() }}
}

// CreateActivityAuditLog records an immutable full-operation audit document.
// It is intentionally separate from CreateActivityEvent: audit records retain
// snapshots while activity events retain only display-safe change details.
func CreateActivityAuditLog(ctx context.Context, svcCtx *svc.ServiceContext, command CreateActivityAuditLogCommand) error {
	if svcCtx == nil {
		return errors.New("activity service context is not configured")
	}
	return newActivityAuditService(svcCtx.UsersModel, newMongoActivityAuditStore(svcCtx.MongoDB)).Create(ctx, command)
}

func (s *activityAuditService) Create(ctx context.Context, command CreateActivityAuditLogCommand) error {
	if s == nil || s.store == nil {
		return errors.New("activity audit store is not configured")
	}
	command, err := normalizeActivityAuditCommand(command, s.now())
	if err != nil {
		return err
	}
	actor, err := newActivityEventService(s.users, nil).snapshotActor(ctx, command.Actor)
	if err != nil {
		return err
	}
	document := activityAuditLogDocument{
		AuditID:        uuid.NewString(),
		ResourceType:   command.ResourceType,
		ResourceID:     command.ResourceID,
		ActionType:     command.ActionType,
		Actor:          actor,
		Source:         command.Source,
		RequestID:      command.RequestID,
		OperationID:    command.OperationID,
		DedupeKey:      command.DedupeKey,
		OccurredAt:     command.OccurredAt,
		CreatedAt:      s.now().UTC(),
		BeforeSnapshot: cloneActivityAuditSnapshot(command.BeforeSnapshot),
		AfterSnapshot:  cloneActivityAuditSnapshot(command.AfterSnapshot),
		Changes:        cloneActivityAuditChanges(command.Changes),
	}
	return s.store.Insert(ctx, document)
}

func normalizeActivityAuditCommand(command CreateActivityAuditLogCommand, now time.Time) (CreateActivityAuditLogCommand, error) {
	command.ResourceType = strings.TrimSpace(command.ResourceType)
	command.ResourceID = strings.TrimSpace(command.ResourceID)
	command.ActionType = strings.TrimSpace(command.ActionType)
	command.Source = normalizeActivitySource(command.Source)
	command.RequestID = strings.TrimSpace(command.RequestID)
	command.OperationID = strings.TrimSpace(command.OperationID)
	command.DedupeKey = strings.TrimSpace(command.DedupeKey)
	if command.ResourceType == "" || command.ResourceID == "" || command.ActionType == "" {
		return command, fmt.Errorf("activity audit requires resourceType, resourceId and actionType")
	}
	if command.OccurredAt.IsZero() {
		command.OccurredAt = now
	}
	command.OccurredAt = command.OccurredAt.UTC()
	return command, nil
}

func cloneActivityAuditSnapshot(snapshot map[string]any) map[string]any {
	if len(snapshot) == 0 {
		return nil
	}
	clone := make(map[string]any, len(snapshot))
	for key, value := range snapshot {
		clone[key] = cloneActivityAuditValue(value)
	}
	return clone
}

func cloneActivityAuditChanges(changes []ActivityFieldChange) []ActivityFieldChange {
	if len(changes) == 0 {
		return nil
	}
	clone := make([]ActivityFieldChange, len(changes))
	for i, change := range changes {
		clone[i] = ActivityFieldChange{
			Field: change.Field, Label: change.Label,
			OldValue: cloneActivityAuditValue(change.OldValue), NewValue: cloneActivityAuditValue(change.NewValue),
		}
	}
	return clone
}

func cloneActivityAuditValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneActivityAuditSnapshot(typed)
	case []any:
		clone := make([]any, len(typed))
		for i, item := range typed {
			clone[i] = cloneActivityAuditValue(item)
		}
		return clone
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}

// activityAuditCommandFromEvent projects field-level before/after snapshots
// from the durable event command. Callers with a richer full-resource snapshot
// can separately create an action-specific audit log.
func activityAuditCommandFromEvent(command CreateActivityEventCommand) CreateActivityAuditLogCommand {
	changes := activityAuditChanges(command.Detail)
	before, after := activityAuditSnapshots(changes)
	dedupeKey := ""
	if eventDedupeKey := strings.TrimSpace(command.DedupeKey); eventDedupeKey != "" {
		dedupeKey = "activity-event:" + eventDedupeKey
	}
	return CreateActivityAuditLogCommand{
		ResourceType:   command.ObjectType,
		ResourceID:     command.ObjectID,
		ActionType:     activityEventAuditActionType,
		Actor:          command.Actor,
		OccurredAt:     command.OccurredAt,
		Source:         command.Source,
		BeforeSnapshot: before,
		AfterSnapshot:  after,
		Changes:        changes,
		OperationID:    command.OperationID,
		DedupeKey:      dedupeKey,
	}
}

func activityAuditChanges(detail *ActivityEventDetailInput) []ActivityFieldChange {
	if detail == nil {
		return nil
	}
	return detail.Changes
}

func activityAuditSnapshots(changes []ActivityFieldChange) (map[string]any, map[string]any) {
	if len(changes) == 0 {
		return nil, nil
	}
	before := make(map[string]any, len(changes))
	after := make(map[string]any, len(changes))
	for _, change := range changes {
		field := strings.TrimSpace(change.Field)
		if field == "" {
			continue
		}
		before[field] = cloneActivityAuditValue(change.OldValue)
		after[field] = cloneActivityAuditValue(change.NewValue)
	}
	if len(before) == 0 {
		return nil, nil
	}
	return before, after
}
