package logic

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/mongox"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// User-directory lookups are the only boundary fake. Business state, SQL
// outbox, Mongo documents/indexes, audit and the dispatcher remain real.
type acceptanceOutboxUsers struct{ model.UsersModel }

func (acceptanceOutboxUsers) FindOne(_ context.Context, id string) (*model.Users, error) {
	return &model.Users{Id: id, Username: "验收测试用户"}, nil
}

func TestAcceptanceCreationOutboxMongoRecovery(t *testing.T) {
	dsn, uri := os.Getenv("PRODUCT_ACCEPTANCE_MONGO_TEST_DSN"), os.Getenv("PRODUCT_ACCEPTANCE_TEST_MONGO_URI")
	if dsn == "" || uri == "" {
		t.Skip("requires disposable acceptance PostgreSQL and local MongoDB")
	}
	endpoint, err := url.Parse(uri)
	if err != nil || endpoint.Scheme != "mongodb" || (endpoint.Hostname() != "127.0.0.1" && endpoint.Hostname() != "localhost") {
		t.Fatal("local MongoDB required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_mongo_") {
		t.Fatalf("dedicated disposable database required: %s %v %v", name, marker, err)
	}
	if err := db.Exec(`CREATE TABLE activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	failedClient, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	if err := failedClient.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	var base productacceptance.Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&base).Error; err != nil {
		t.Fatal(err)
	}
	var original productacceptance.SelectionRecord
	if err := db.Where("id=?", base.SelectionID).Take(&original).Error; err != nil {
		t.Fatal(err)
	}
	var frozen productacceptance.FrozenFacts
	if err := json.Unmarshal(original.FrozenFacts, &frozen); err != nil {
		t.Fatal(err)
	}
	for _, auditOnly := range []bool{false, true} {
		scenario := "event unavailable"
		if auditOnly {
			scenario = "audit unavailable after event"
		}
		t.Run(scenario, func(t *testing.T) {
			mongoDB := client.Database("product_acceptance_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
			defer mongoDB.Drop(context.Background())
			if err := mongox.EnsureIndexes(ctx, mongoDB); err != nil {
				t.Fatal(err)
			}
			failedDB := failedClient.Database(mongoDB.Name())
			// Valid frozen facts are the producer's dependency boundary. This
			// test exercises creation/delivery, not source qualification.
			facts := frozen
			facts.RequirementID = uuid.NewString()
			facts.RequirementNo = "REQ-MONGO"
			facts.Title = "动态恢复验证"
			selection := uuid.NewString()
			snapshot, sourceTask, report := uuid.NewString(), uuid.NewString(), uuid.NewString()
			facts.SnapshotIDs = []string{snapshot}
			body, err := json.Marshal(facts)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Transaction(func(tx *gorm.DB) error {
				project := uuid.NewString()
				if err := tx.Exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, facts.SpaceID).Error; err != nil {
					return err
				}
				if err := tx.Exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,?,?,?,?,'L3')`, facts.RequirementID, facts.RequirementNo, facts.Title, project, facts.BusinessID).Error; err != nil {
					return err
				}
				if err := tx.Exec(`INSERT INTO product_acceptance_snapshots(id,requirement_id,work_item_id,report_id,report_version,submitted_by,submitted_at,completed_at,content,attachments) VALUES (?,?,?,?,1,?,?,?,'{"testEvidence":"frozen report"}','[]')`, snapshot, facts.RequirementID, sourceTask, report, base.ReviewerID, time.Now().UTC().Add(-time.Minute), time.Now().UTC()).Error; err != nil {
					return err
				}
				if err := tx.Exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, facts.RequirementID).Error; err != nil {
					return err
				}
				return tx.Exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,reservation_active) VALUES (?,?,1,'owner','manual',?::jsonb,'{}',?,'assigned',true)`, selection, facts.RequirementID, string(body), base.ReviewerID).Error
			}); err != nil {
				t.Fatal(err)
			}
			service := &svc.ServiceContext{DefaultDB: db, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db), ModelStores: svc.ModelStores{UsersModel: acceptanceOutboxUsers{}}, MongoDB: failedDB}
			actionCtx := context.WithValue(ctx, ctxkey.UserIDKey, base.ReviewerID)
			producer := NewMissionService(actionCtx, service)
			store := productacceptance.NewStore(db)
			input := productacceptance.CreateReviewInput{SelectionID: selection, RequirementURL: "https://codrive.test/board/" + facts.RequirementID, CreatedAt: time.Now().UTC()}
			task, err := store.CreateReview(ctx, input, producer.acceptanceEventWriter)
			if err != nil {
				t.Fatal(err)
			}
			repeat, err := store.CreateReview(ctx, input, producer.acceptanceEventWriter)
			if err != nil || repeat.ID != task.ID {
				t.Fatalf("creation replay: %+v %v", repeat, err)
			}
			for i, result := range []productacceptance.Result{productacceptance.Passed, productacceptance.ConditionalPassed} {
				in := productacceptance.ResultInput{MissionID: task.ID, ActorID: base.ReviewerID, Result: result, ExpectedVersion: int64(i), IdempotencyKey: uuid.NewString()}
				if _, err := store.SaveResult(ctx, in, producer.acceptanceEventWriter); err != nil {
					t.Fatal(err)
				}
				if _, err := store.SaveResult(ctx, in, producer.acceptanceEventWriter); err != nil {
					t.Fatal(err)
				}
			}
			action := productacceptance.ActionInput{MissionID: task.ID, ActorID: base.ReviewerID, ExpectedResultVersion: 2}
			for i, kind := range []productacceptance.Action{productacceptance.Start, productacceptance.Complete, productacceptance.Reopen, productacceptance.Complete} {
				action.Action = kind
				action.ExpectedMissionVersion = int64(i + 1)
				action.IdempotencyKey = uuid.NewString()
				action.CanManage = kind == productacceptance.Reopen
				action.Reason = "补充复核"
				if _, err := store.ApplyAction(ctx, action, producer.acceptanceEventWriter); err != nil {
					t.Fatal(err)
				}
				if _, err := store.ApplyAction(ctx, action, producer.acceptanceEventWriter); err != nil {
					t.Fatal(err)
				}
			}
			countSQL := func(status string) int64 {
				t.Helper()
				var n int64
				if err := db.Table("activity_outbox").Where("status=? AND event_payload->>'objectId' IN (?,?)", status, facts.RequirementID, task.ID).Count(&n).Error; err != nil {
					t.Fatal(err)
				}
				return n
			}
			if n := countSQL("pending"); n != 12 {
				t.Fatalf("producer decisions duplicated or missing: %d", n)
			}
			if auditOnly {
				service.MongoDB = mongoDB
				dispatchActivityOutboxWithWriters(ctx, service, 100, CreateActivityEvent, func(ctx context.Context, s *svc.ServiceContext, command CreateActivityAuditLogCommand) error {
					failed := *s
					failed.MongoDB = failedDB
					return CreateActivityAuditLog(ctx, &failed, command)
				})
			} else {
				dispatchActivityOutbox(ctx, service, 100)
			}
			if countSQL("pending") != 12 || countSQL("processing") != 0 {
				t.Fatal("failed delivery did not retain all retry intents")
			}
			filter := bson.M{"object_id": bson.M{"$in": []string{facts.RequirementID, task.ID}}}
			countMongo := func(collection string, query bson.M, want int64) {
				t.Helper()
				n, err := mongoDB.Collection(collection).CountDocuments(ctx, query)
				if err != nil || n != want {
					t.Fatalf("%s count=%d want=%d err=%v", collection, n, want, err)
				}
			}
			wantEvents := int64(0)
			if auditOnly {
				wantEvents = 12
			}
			countMongo(activityEventsCollection, filter, wantEvents)
			auditFilter := bson.M{"resource_id": bson.M{"$in": []string{facts.RequirementID, task.ID}}}
			countMongo(activityAuditLogsCollection, auditFilter, 0)
			service.MongoDB = mongoDB
			if err := db.Exec(`UPDATE activity_outbox SET next_retry_at=now() WHERE status='pending'`).Error; err != nil {
				t.Fatal(err)
			}
			dispatchActivityOutbox(ctx, service, 100)
			if countSQL("pending") != 0 || countSQL("processing") != 0 || countSQL("done") != 12 {
				t.Fatal("recovery left pending work")
			}
			// Lost acknowledgement replays every command through real unique
			// Mongo indexes and audit storage, without rerunning domain writes.
			if err := db.Exec(`UPDATE activity_outbox SET status='pending',next_retry_at=now() WHERE event_payload->>'objectId' IN (?,?)`, facts.RequirementID, task.ID).Error; err != nil {
				t.Fatal(err)
			}
			dispatchActivityOutbox(ctx, service, 100)
			dispatchActivityOutbox(ctx, service, 100)
			if countSQL("done") != 12 {
				t.Fatal("acknowledgement recovery did not finish original queue rows")
			}
			countMongo(activityEventsCollection, filter, 12)
			countMongo(activityAuditLogsCollection, auditFilter, 12)
			var source []activityEventDocument
			cursor, err := mongoDB.Collection(activityEventsCollection).Find(ctx, bson.M{"object_type": "requirement", "object_id": facts.RequirementID}, options.Find().SetSort(bson.D{{Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}}))
			if err != nil {
				t.Fatal(err)
			}
			if err := cursor.All(ctx, &source); err != nil {
				t.Fatal(err)
			}
			kinds := map[string]int{}
			for _, event := range source {
				kinds[event.EventType]++
				if event.Detail == nil || event.Detail.DetailTarget["objectId"] != task.ID || !strings.Contains(event.Summary, formatMissionNo(task.MissionNo)) {
					t.Fatalf("source link/display lost: %+v", event)
				}
			}
			if len(source) != 5 || len(kinds) != 4 || kinds["product_acceptance.task_created"] != 1 || kinds["product_acceptance.result_confirmed"] != 1 || kinds["product_acceptance.result_changed"] != 1 || kinds["product_acceptance.task_completed"] != 2 || source[0].EventType != "product_acceptance.task_completed" {
				t.Fatalf("source event classes/order: %+v", kinds)
			}
			var taskCount, deliveryCount int64
			if err := db.Table("missions").Where("description=? AND task_type='acceptance'", input.RequirementURL).Count(&taskCount).Error; err != nil || taskCount != 1 {
				t.Fatalf("duplicate created tasks: %d %v", taskCount, err)
			}
			if err := db.Table("product_acceptance_deliveries").Where("mission_id=?", task.ID).Count(&deliveryCount).Error; err != nil || deliveryCount != 1 {
				t.Fatalf("duplicate creation notifications: %d %v", deliveryCount, err)
			}
			var final struct {
				Status string
			}
			if err := db.Table("missions").Where("id=?", task.ID).Take(&final).Error; err != nil || final.Status != "completed" {
				t.Fatalf("delivery changed business state: %+v %v", final, err)
			}
			var latest productacceptance.Record
			if err := db.Where("mission_id=?", task.ID).Take(&latest).Error; err != nil || latest.Result == nil || *latest.Result != productacceptance.ConditionalPassed || latest.ResultVersion != 2 {
				t.Fatalf("delivery changed result: %+v %v", latest, err)
			}
		})
	}
}
