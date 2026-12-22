package review

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Only a dedicated disposable Mongo instance may be supplied. Each case creates
// its own database; validators inject real failures at the document boundary.
func TestInformationRecoveryStandalone(t *testing.T) {
	uri := os.Getenv("REVIEW_RECOVERY_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("dedicated standalone Mongo URI not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetRetryWrites(false))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, failAt := range []string{"none", "round", "instance", "completed", "unmarked pending"} {
		t.Run(failAt, func(t *testing.T) {
			db := client.Database("review_recovery_test_" + uuid.NewString())
			defer db.Drop(context.Background())
			store := NewMongoStore(db)
			now := time.Now().UTC().Truncate(time.Millisecond)
			instance := AIReviewInstance{InstanceID: "i", RequirementID: "req", WorkItemID: "wi", RequirementNodeID: "node", ReviewType: TypeRequirementInfo, Status: InstancePending, CurrentRoundNo: 1, CurrentTriggerAt: &now}
			round := AIReviewRound{RoundID: "r", InstanceID: "i", RequirementID: "req", WorkItemID: "wi", ReviewType: TypeRequirementInfo, RoundNo: 1, Status: RoundSuperseded, ManualReview: true, Trigger: ReviewTrigger{NodeID: "node", NodeCompletedAt: now}, SourceSnapshot: ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{Title: "unchanged snapshot"}}}
			if failAt == "completed" {
				round.Status = RoundCompleted
			}
			if failAt == "unmarked pending" {
				round.Status = RoundPendingConfirm
			}
			if _, err := db.Collection(InstancesCollection).InsertOne(ctx, instance); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Collection(RoundsCollection).InsertOne(ctx, round); err != nil {
				t.Fatal(err)
			}
			var before bson.M
			if err := db.Collection(RoundsCollection).FindOne(ctx, bson.M{"roundId": "r"}).Decode(&before); err != nil {
				t.Fatal(err)
			}
			validatorCollection := ""
			if failAt == "round" {
				validatorCollection = RoundsCollection
			}
			if failAt == "instance" {
				validatorCollection = InstancesCollection
			}
			if validatorCollection != "" {
				status := RoundSuperseded
				if failAt == "instance" {
					status = InstancePending
				}
				if err := db.RunCommand(ctx, bson.D{{Key: "collMod", Value: validatorCollection}, {Key: "validator", Value: bson.M{"status": status}}}).Err(); err != nil {
					t.Fatal(err)
				}
			}
			got, changed, err := store.RestoreInformation(ctx, "req", "wi", "node")
			if failAt == "completed" || failAt == "unmarked pending" {
				if err == nil || changed {
					t.Fatalf("unsafe round restored: %+v %v", got, err)
				}
				var after bson.M
				if err := db.Collection(RoundsCollection).FindOne(ctx, bson.M{"roundId": "r"}).Decode(&after); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatal("protected round changed")
				}
				return
			}
			if validatorCollection != "" {
				if err == nil {
					t.Fatal("injected write failure was ignored")
				}
				i, readErr := store.GetInstanceByWorkItem(ctx, "wi")
				if readErr != nil || i.CurrentRoundID != nil {
					t.Fatalf("failed recovery published round: %+v %v", i, readErr)
				}
				r, readErr := store.GetRound(ctx, "r")
				want := RoundSuperseded
				if failAt == "instance" {
					want = RoundPendingConfirm
				}
				if readErr != nil || r.Status != want || (failAt == "instance" && !r.InformationRecoveryPrepared) {
					t.Fatalf("partial state: %+v %v", r, readErr)
				}
				if err := db.RunCommand(ctx, bson.D{{Key: "collMod", Value: validatorCollection}, {Key: "validator", Value: bson.M{}}}).Err(); err != nil {
					t.Fatal(err)
				}
				got, changed, err = store.RestoreInformation(ctx, "req", "wi", "node")
			}
			if err != nil || !changed || got.RoundID != "r" || got.Status != RoundPendingConfirm {
				t.Fatalf("recovery failed: %+v changed=%v err=%v", got, changed, err)
			}
			if !reflect.DeepEqual(got.SourceSnapshot, round.SourceSnapshot) {
				t.Fatal("snapshot changed")
			}
			published, err := store.GetInstanceByWorkItem(ctx, "wi")
			if err != nil || published.CurrentRoundID == nil || *published.CurrentRoundID != "r" || published.Status != InstancePendingConfirm {
				t.Fatalf("instance not restored: %+v %v", published, err)
			}
			priorRound, err := store.GetRound(ctx, "r")
			if err != nil {
				t.Fatal(err)
			}
			// Also models a successful instance write whose response was lost to caller.
			got, changed, err = store.RestoreInformation(ctx, "req", "wi", "node")
			if err != nil || changed || got.RoundID != "r" {
				t.Fatalf("repeat recovery: %+v changed=%v err=%v", got, changed, err)
			}
			afterInstance, err := store.GetInstanceByWorkItem(ctx, "wi")
			if err != nil || !reflect.DeepEqual(published, afterInstance) || !reflect.DeepEqual(priorRound, got) {
				t.Fatal("duplicate recovery modified persisted documents")
			}
			count, err := db.Collection(RoundsCollection).CountDocuments(ctx, bson.M{})
			if err != nil || count != 1 {
				t.Fatalf("round count=%d err=%v", count, err)
			}
		})
	}
}
