package logic

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/mongox"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Only author lookup is faked. The business transaction, outbox repository,
// Mongo serialization, production indexes and worker writers remain real.
type feedbackOutboxTestUsers struct{ model.UsersModel }

func (feedbackOutboxTestUsers) FindOne(_ context.Context, id string) (*model.Users, error) {
	return &model.Users{Id: id, Username: "反馈测试用户"}, nil
}

// Scope delivery to this test's operation so other package fixtures are never
// consumed. Eligibility and state updates still use the SQL repository.
type feedbackScopedOutbox struct {
	repo.ActivityOutboxRepository
	operationID string
	rows        int
}

func (r feedbackScopedOutbox) FetchPending(ctx context.Context, _ int, now time.Time) ([]repo.ActivityOutboxRecord, error) {
	rows, err := r.ActivityOutboxRepository.FetchPending(ctx, r.rows+1, now)
	var result []repo.ActivityOutboxRecord
	for _, row := range rows {
		if row.OperationID == r.operationID {
			result = append(result, row)
		}
	}
	return result, err
}

func TestFeedbackOutboxMongoRecoveryDoesNotDuplicate(t *testing.T) {
	dsn, uri := os.Getenv("FEEDBACK_TEST_DSN"), os.Getenv("FEEDBACK_TEST_MONGO_URI")
	if dsn == "" || uri == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL and MongoDB")
	}
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "mongodb" || (parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost") {
		t.Fatal("refusing non-local MongoDB test endpoint")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test PostgreSQL database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	mongoDB := client.Database("req4364_feedback_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	defer mongoDB.Drop(context.Background())
	if err := mongox.EnsureIndexes(ctx, mongoDB); err != nil {
		t.Fatal(err)
	}
	// Disconnect only a second client; the owned Mongo service remains available.
	failedClient, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	if err := failedClient.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	failedDB := failedClient.Database(mongoDB.Name())
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	for _, auditOnly := range []bool{false, true} {
		name := "event_store_unavailable"
		if auditOnly {
			name = "audit_store_unavailable_after_event"
		}
		t.Run(name, func(t *testing.T) {
			id, operationID, key := uuid.NewString(), uuid.NewString(), uuid.NewString()
			service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb), Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: true, SpaceIDs: []string{space}}}}
			row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "动态故障恢复", CreatedBy: actor, UpdatedBy: actor}
			if err := gdb.Transaction(func(tx *gorm.DB) error {
				return repo.NewFeedbackRepository(tx).Create(ctx, row)
			}); err != nil {
				t.Fatal(err)
			}
			actionCtx := context.WithValue(ctx, ctxkey.UserIDKey, actor)
			actionCtx = context.WithValue(actionCtx, ctxkey.ActivityOperationIDKey, operationID)
			actionCtx = context.WithValue(actionCtx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
			version := int64(1)
			request := FeedbackActionRequest{Action: "accept", ExpectedVersion: &version}
			response, err := ExecuteFeedbackAction(actionCtx, service, id, key, "mongo-recovery:"+id, request)
			if err != nil || response.OperationID != operationID {
				t.Fatalf("SQL action depended on MongoDB: response=%+v err=%v", response, err)
			}
			var total int
			if err := db.QueryRow(`SELECT count(*) FROM activity_outbox`).Scan(&total); err != nil {
				t.Fatal(err)
			}
			service.ActivityOutboxRepo = feedbackScopedOutbox{service.ActivityOutboxRepo, operationID, total}
			service.UsersModel = feedbackOutboxTestUsers{}
			service.MongoDB = failedDB
			if auditOnly {
				service.MongoDB = mongoDB
				dispatchActivityOutboxWithWriters(ctx, service, 10, CreateActivityEvent,
					func(ctx context.Context, s *svc.ServiceContext, command CreateActivityAuditLogCommand) error {
						failed := *s
						failed.MongoDB = failedDB
						return CreateActivityAuditLog(ctx, &failed, command)
					})
			} else {
				dispatchActivityOutbox(ctx, service, 10)
			}
			var status string
			var retries int
			if err := db.QueryRow(`SELECT status,retry_count FROM activity_outbox WHERE operation_id=$1`, operationID).Scan(&status, &retries); err != nil || status != "pending" || retries != 1 {
				t.Fatalf("failed delivery lost retry: status=%s retries=%d err=%v", status, retries, err)
			}
			assertCount := func(collection string, filter bson.M, want int64) {
				count, err := mongoDB.Collection(collection).CountDocuments(ctx, filter)
				if err != nil || count != want {
					t.Fatalf("%s count=%d want=%d err=%v", collection, count, want, err)
				}
			}
			filter := bson.M{"operation_id": operationID}
			beforeEvents := int64(0)
			if auditOnly {
				beforeEvents = 1
			}
			assertCount(activityEventsCollection, filter, beforeEvents)
			assertCount(activityAuditLogsCollection, filter, 0)
			latest, err := service.FeedbackRepo.FindOne(ctx, id)
			if err != nil || latest.Version != 2 || latest.CurrentStep != "issue_evaluation" {
				t.Fatalf("Mongo failure changed SQL result: ticket=%+v err=%v", latest, err)
			}
			// Advance only this fixture's retry eligibility instead of sleeping.
			if _, err := db.Exec(`UPDATE activity_outbox SET next_retry_at=now() WHERE operation_id=$1`, operationID); err != nil {
				t.Fatal(err)
			}
			service.MongoDB = mongoDB
			dispatchActivityOutbox(ctx, service, 10)
			if err := db.QueryRow(`SELECT status FROM activity_outbox WHERE operation_id=$1`, operationID).Scan(&status); err != nil || status != "done" {
				t.Fatalf("recovery did not finish: status=%s err=%v", status, err)
			}
			// Simulate acknowledgement loss: redelivery must hit the real unique indexes.
			if _, err := db.Exec(`UPDATE activity_outbox SET status='pending',next_retry_at=now() WHERE operation_id=$1`, operationID); err != nil {
				t.Fatal(err)
			}
			dispatchActivityOutbox(ctx, service, 10)
			dispatchActivityOutbox(ctx, service, 10)
			assertCount(activityEventsCollection, filter, 1)
			assertCount(activityAuditLogsCollection, filter, 1)
			var event activityEventDocument
			if err := mongoDB.Collection(activityEventsCollection).FindOne(ctx, filter).Decode(&event); err != nil || event.ObjectType != "feedback" || event.ObjectID != id || !strings.Contains(event.Summary, "受理中") {
				t.Fatalf("feedback event serialization/display mismatch: event=%+v err=%v", event, err)
			}
			replay, err := ExecuteFeedbackAction(actionCtx, service, id, key, "mongo-recovery:"+id, request)
			if err != nil || replay.OperationID != operationID {
				t.Fatalf("replay=%+v err=%v", replay, err)
			}
			for _, query := range []string{`SELECT count(*) FROM audit_logs WHERE resource_id=$1`, `SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=$1`} {
				var count int
				if err := db.QueryRow(query, id).Scan(&count); err != nil || count != 1 {
					t.Fatalf("SQL effects duplicated: count=%d err=%v", count, err)
				}
			}
		})
	}
}
