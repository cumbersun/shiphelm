package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/gorm"
)

const activityEventsCollection = "activity_events"

type activitySourceContextKey struct{}

func withActivitySource(ctx context.Context, source string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, activitySourceContextKey{}, normalizeActivitySource(source))
}

func activitySourceFromContext(ctx context.Context) string {
	if ctx != nil {
		if source, ok := ctx.Value(activitySourceContextKey{}).(string); ok {
			return normalizeActivitySource(source)
		}
	}
	return "web"
}

func normalizeActivitySource(source string) string {
	switch strings.TrimSpace(source) {
	case "system", "sync", "import", "mcp":
		return strings.TrimSpace(source)
	default:
		return "web"
	}
}

type mongoActivityEventStore struct{ collection *mongo.Collection }

func newMongoActivityEventStore(db *mongo.Database) activityEventStore {
	if db == nil {
		return nil
	}
	return &mongoActivityEventStore{collection: db.Collection(activityEventsCollection)}
}

func (s *mongoActivityEventStore) Insert(ctx context.Context, document activityEventDocument) error {
	if s == nil || s.collection == nil {
		return errors.New("activity event store is not configured")
	}
	if _, err := s.collection.InsertOne(ctx, document); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return nil
		}
		return err
	}
	return nil
}

const activitySequenceCollection = "activity_sequences"

func (s *mongoActivityEventStore) NextSequence(ctx context.Context) (int64, error) {
	if s == nil || s.collection == nil {
		return 0, errors.New("activity event store is not configured")
	}
	var sequence struct {
		Value int64 `bson:"value"`
	}
	err := s.collection.Database().Collection(activitySequenceCollection).FindOneAndUpdate(
		ctx,
		bson.D{{Key: "_id", Value: "timeline"}},
		bson.D{{Key: "$inc", Value: bson.D{{Key: "value", Value: 1}}}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	).Decode(&sequence)
	if err != nil {
		return 0, err
	}
	return sequence.Value, nil
}

// CreateActivityEvent persists an already committed outbox command. Business
// mutations use WriteOutboxInTransaction so their PostgreSQL update and
// delivery intent commit atomically.
func CreateActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, command CreateActivityEventCommand) error {
	if svcCtx == nil {
		return errors.New("activity service context is not configured")
	}
	return newActivityEventService(svcCtx.UsersModel, newMongoActivityEventStore(svcCtx.MongoDB)).CreateActivityEvent(ctx, command)
}

// WriteOutboxInTransaction is the sole write boundary for business mutations.
// tx must be the GORM handle bound to their surrounding PostgreSQL transaction.
func WriteOutboxInTransaction(ctx context.Context, repository repo.ActivityOutboxRepository, tx *gorm.DB, command CreateActivityEventCommand) error {
	if repository == nil || tx == nil {
		return errors.New("activity outbox transaction is not configured")
	}
	normalized, err := normalizeActivityCommand(ctx, command, time.Now().UTC())
	if err != nil {
		return err
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		return fmt.Errorf("marshal activity outbox payload: %w", err)
	}
	if _, err := repository.CreateInTx(ctx, tx, repo.CreateActivityOutboxInput{
		OperationID:  normalized.OperationID,
		EventPayload: payload,
	}); err != nil {
		return fmt.Errorf("write activity outbox: %w", err)
	}
	return nil
}

func writeActivityOutboxInTransaction(ctx context.Context, svcCtx *svc.ServiceContext, command CreateActivityEventCommand) error {
	if svcCtx == nil {
		return errors.New("activity service context is not configured")
	}
	return WriteOutboxInTransaction(ctx, svcCtx.ActivityOutboxRepo, svcCtx.DefaultDB, command)
}

func activityActorFromContext(ctx context.Context) ActivityEventActorInput {
	if userID, err := GetUserIDFromCtx(ctx); err == nil && strings.TrimSpace(userID) != "" {
		return ActivityEventActorInput{Type: activityActorUser, UserID: userID}
	}
	return ActivityEventActorInput{Type: activityActorSystem, SystemKey: "codrive_system"}
}

func enqueueActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, command CreateActivityEventCommand) error {
	if svcCtx == nil || svcCtx.DefaultDB == nil || svcCtx.ActivityOutboxRepo == nil {
		return nil
	}
	if err := enqueueFeedbackDependencyNotifications(ctx, svcCtx, command); err != nil {
		return err
	}
	return writeActivityOutboxInTransaction(ctx, svcCtx, command)
}

// activityOutboxBackoff grows exponentially and caps at 32 seconds.
func activityOutboxBackoff(retryCount int) time.Duration {
	if retryCount < 0 {
		retryCount = 0
	}
	if retryCount > 5 {
		retryCount = 5
	}
	return time.Second * time.Duration(1<<retryCount)
}
