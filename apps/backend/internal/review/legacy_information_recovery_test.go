package review

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestLegacyInformationRecoveryStandalone(t *testing.T) {
	uri := os.Getenv("REVIEW_RECOVERY_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("dedicated standalone Mongo required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetRetryWrites(false))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	for _, failure := range []string{"service", "none", "round insert", "instance publish", "snapshot", "completed"} {
		t.Run(failure, func(t *testing.T) {
			db := client.Database("legacy_recovery_test_" + uuid.NewString())
			defer db.Drop(context.Background())
			if err := EnsureIndexes(ctx, db); err != nil {
				t.Fatal(err)
			}
			store := NewMongoStore(db)
			now := time.Now().UTC().Truncate(time.Millisecond)
			old := AIReviewRound{RoundID: "old", InstanceID: "instance", RequirementID: "req", WorkItemID: "wi", ReviewType: TypeRequirementInfo, RoundNo: 3, Status: RoundSuperseded, CurrentAttemptNo: 1, Attempts: []ReviewAttempt{{AttemptNo: 1, Status: AttemptRunning, ExpiresAt: now.Add(-time.Hour)}}, Trigger: ReviewTrigger{NodeID: "node", NodeCompletedAt: now, CompletionVersion: "original-version", IdempotencyKey: "original-key"}, SourceSnapshot: ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{Title: "old title"}}}
			if failure == "completed" {
				old.Status = RoundCompleted
				old.Confirmation = &ReviewConfirmation{}
			}
			instance := AIReviewInstance{InstanceID: "instance", RequirementID: "req", WorkItemID: "wi", RequirementNodeID: "node", ReviewType: TypeRequirementInfo, Status: InstancePending, CurrentRoundNo: 3, CurrentTriggerAt: &now}
			if _, err := db.Collection(InstancesCollection).InsertOne(ctx, instance); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Collection(RoundsCollection).InsertOne(ctx, old); err != nil {
				t.Fatal(err)
			}
			before, _ := store.GetRound(ctx, "old")
			var snapErr error
			if failure == "snapshot" {
				snapErr = context.DeadlineExceeded
			}
			calls := 0
			snapshot := func(map[string]any) (ReviewSourceSnapshot, error) {
				calls++
				return ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{Title: "current title"}}, snapErr
			}
			collection := ""
			if failure == "round insert" {
				collection = RoundsCollection
			}
			if failure == "instance publish" {
				collection = InstancesCollection
			}
			if collection != "" {
				if err := db.RunCommand(ctx, bson.D{{Key: "collMod", Value: collection}, {Key: "validator", Value: bson.M{"status": bson.M{"$ne": RoundPendingConfirm}}}}).Err(); err != nil {
					t.Fatal(err)
				}
			}
			var got *AIReviewRound
			var changed bool
			var err error
			if failure == "service" {
				sqlDB, mock, e := sqlmock.New()
				if e != nil {
					t.Fatal(e)
				}
				defer sqlDB.Close()
				pg, e := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
				if e != nil {
					t.Fatal(e)
				}
				mock.ExpectQuery(`(?s)FROM work_items wi`).WithArgs("wi").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "status", "review_type", "node_code", "completed_at", "requirement_status"}).AddRow("wi", "req", "node", "in_progress", TypeRequirementInfo, "start_1", now, "ACTIVE"))
				mock.ExpectQuery(`(?s)SELECT r.id, r.title.*FROM requirements r`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "title"}).AddRow("req", "current title"))
				mock.ExpectQuery(`(?s)FROM requirement_business rb`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
				mock.ExpectQuery(`(?s)FROM requirement_participants rp`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
				result, e := NewService(pg, db, nil, time.Second).RecoverInformationForMaintenance(ctx, "wi")
				if e != nil {
					t.Fatal(e)
				}
				changed = result.Recovered
				got, err = store.GetRound(ctx, result.RoundID)
				if e := mock.ExpectationsWereMet(); e != nil {
					t.Fatal(e)
				}
			} else {
				got, changed, err = store.restoreInformation(ctx, "req", "wi", "node", snapshot)
			}
			if failure == "completed" {
				if err == nil || changed || calls != 0 {
					t.Fatalf("completed round touched: %v", err)
				}
				after, _ := store.GetRound(ctx, "old")
				if !reflect.DeepEqual(before, after) {
					t.Fatal("completed history changed")
				}
				return
			}
			if failure != "none" && failure != "service" {
				if err == nil {
					t.Fatal("injected failure ignored")
				}
				i, e := store.GetInstanceByWorkItem(ctx, "wi")
				if e != nil || i.CurrentRoundID != nil || i.CurrentRoundNo != 3 {
					t.Fatal("partial write published")
				}
				count, _ := db.Collection(RoundsCollection).CountDocuments(ctx, bson.M{})
				want := int64(1)
				if failure == "instance publish" {
					want = 2
				}
				if count != want {
					t.Fatalf("partial round count=%d", count)
				}
				if collection != "" {
					if e := db.RunCommand(ctx, bson.D{{Key: "collMod", Value: collection}, {Key: "validator", Value: bson.M{}}}).Err(); e != nil {
						t.Fatal(e)
					}
				}
				snapErr = nil
				got, changed, err = store.restoreInformation(ctx, "req", "wi", "node", snapshot)
			}
			if err != nil || !changed || got.RoundID == "old" || got.RoundNo != 4 || !got.ManualReview || len(got.Attempts) != 0 || got.Status != RoundPendingConfirm || got.SourceSnapshot.EditableFields.Title != "current title" {
				t.Fatalf("recovery=%+v changed=%v err=%v", got, changed, err)
			}
			if failure == "instance publish" && calls != 1 {
				t.Fatal("retry rebuilt persisted snapshot")
			}
			recoveredID := got.RoundID
			// Late success, failure, timeout and provider callbacks cannot revive history.
			for _, err := range []error{store.MarkAttemptSucceeded(ctx, "old", 1, AISuggestion{}), store.MarkAttemptFailed(ctx, "old", 1, ReviewAttemptError{}), store.MarkAttemptFailedForManualConfirmation(ctx, "old", 1, ReviewAttemptError{}), store.SetAttemptProviderIDs(ctx, "old", 1, "late-thread", "", 1, 0)} {
				typed, ok := IsReviewError(err)
				if !ok || typed.Code != "REVIEW_ROUND_STALE" {
					t.Fatalf("late callback accepted: %v", err)
				}
			}
			if expired, err := store.ExpireCurrentAttempt(ctx, &old, now); err != nil || expired {
				t.Fatalf("late timeout accepted: %v", err)
			}
			got, changed, err = store.restoreInformation(ctx, "req", "wi", "node", snapshot)
			if err != nil || changed || got.RoundID != recoveredID || got.AISuggestion != nil || got.CurrentAttemptNo != 0 {
				t.Fatalf("repeat/late result changed current round: %+v %v", got, err)
			}
			after, _ := store.GetRound(ctx, "old")
			if !reflect.DeepEqual(before, after) {
				t.Fatal("old history changed")
			}
			count, _ := db.Collection(RoundsCollection).CountDocuments(ctx, bson.M{})
			if count != 2 {
				t.Fatalf("duplicate round count=%d", count)
			}
		})
	}
}
