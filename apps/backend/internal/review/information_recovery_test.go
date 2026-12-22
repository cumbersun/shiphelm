package review

import (
	"bytes"
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

// Exercise the real store transitions; only the Mongo wire boundary is mocked.
func TestInformationCreateTerminateRestart(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("manual review recovers without a new round", func(mt *mtest.T) {
		store := NewMongoStore(mt.DB)
		now := time.Now().UTC().Truncate(time.Millisecond)
		instance := AIReviewInstance{InstanceID: "instance-1", RequirementID: "req-1", WorkItemID: "work-1", RequirementNodeID: "node-1", ReviewType: TypeRequirementInfo}
		cursor := func(collection string, value any) bson.D {
			if value == nil {
				return mtest.CreateCursorResponse(0, mt.DB.Name()+"."+collection, mtest.FirstBatch)
			}
			data, err := bson.Marshal(value)
			if err != nil {
				mt.Fatal(err)
			}
			var doc bson.D
			if err := bson.Unmarshal(data, &doc); err != nil {
				mt.Fatal(err)
			}
			return mtest.CreateCursorResponse(0, mt.DB.Name()+"."+collection, mtest.FirstBatch, doc)
		}
		updated := func() bson.D {
			return mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
		}
		mt.AddMockResponses(cursor(RoundsCollection, nil), cursor(InstancesCollection, instance), mtest.CreateSuccessResponse(), updated(), cursor(InstancesCollection, instance))
		_, round, err := store.EnsureRound(context.Background(), TriggerInput{RequirementID: "req-1", WorkItemID: "work-1", RequirementNodeID: "node-1", CompletedAt: now, CompletionVersion: now.Format(time.RFC3339Nano)}, ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{Title: "original"}})
		if err != nil {
			mt.Fatal(err)
		}
		instance.CurrentRoundID, instance.CurrentRoundNo, instance.CurrentTriggerAt = &round.RoundID, round.RoundNo, &now
		instance.Status = InstancePendingConfirm
		mt.AddMockResponses(cursor(InstancesCollection, instance), cursor(RoundsCollection, round), updated(), updated())
		if err := store.SupersedeByWorkItem(context.Background(), "work-1"); err != nil {
			mt.Fatal(err)
		}
		round.Status = RoundSuperseded
		instance.CurrentRoundID, instance.Status = nil, InstancePending
		mt.AddMockResponses(cursor(InstancesCollection, instance), cursor(RoundsCollection, round), updated(), updated())
		got, changed, err := store.RestoreInformation(context.Background(), "req-1", "work-1", "node-1")
		if err != nil {
			mt.Fatal(err)
		}
		if !changed || got.RoundID != round.RoundID || got.Status != RoundPendingConfirm || got.SourceSnapshot.EditableFields.Title != "original" {
			mt.Fatalf("recovery: %+v changed=%v", got, changed)
		}
		instance.CurrentRoundID, instance.Status = &round.RoundID, InstancePendingConfirm
		round.Status = RoundPendingConfirm
		mt.AddMockResponses(cursor(InstancesCollection, instance), cursor(RoundsCollection, round))
		_, changed, err = store.RestoreInformation(context.Background(), "req-1", "work-1", "node-1")
		if err != nil || changed {
			mt.Fatalf("repeat recovery changed=%v err=%v", changed, err)
		}
		inserts := 0
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "insert" {
				inserts++
			}
		}
		if inserts != 1 {
			mt.Fatalf("recovery inserted another round: %d inserts", inserts)
		}
	})
}

func recoveryCursor(mt *mtest.T, collection string, value any) bson.D {
	if value == nil {
		return mtest.CreateCursorResponse(0, mt.DB.Name()+"."+collection, mtest.FirstBatch)
	}
	data, err := bson.Marshal(value)
	if err != nil {
		mt.Fatal(err)
	}
	var doc bson.D
	if err := bson.Unmarshal(data, &doc); err != nil {
		mt.Fatal(err)
	}
	return mtest.CreateCursorResponse(0, mt.DB.Name()+"."+collection, mtest.FirstBatch, doc)
}

func TestInformationRecoveryRejectsUnsafeHistory(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, name := range []string{"legacy AI", "wrong work item", "confirmation exists", "round missing", "trigger differs", "instance write fails", "round CAS miss", "instance CAS miss", "legacy mismatched trigger"} {
		mt.Run(name, func(mt *mtest.T) {
			now := time.Now().UTC().Truncate(time.Millisecond)
			i := AIReviewInstance{InstanceID: "i", RequirementID: "req", WorkItemID: "wi", RequirementNodeID: "node", ReviewType: TypeRequirementInfo, Status: InstancePending, CurrentRoundNo: 1, CurrentTriggerAt: &now}
			r := AIReviewRound{RoundID: "r", InstanceID: "i", RequirementID: "req", WorkItemID: "wi", ReviewType: TypeRequirementInfo, RoundNo: 1, Status: RoundSuperseded, ManualReview: true, Trigger: ReviewTrigger{NodeID: "node", NodeCompletedAt: now}}
			switch name {
			case "legacy AI":
				r.ManualReview = false
			case "legacy mismatched trigger":
				r.ManualReview = false
				r.Trigger.NodeCompletedAt = now.Add(time.Hour)
			case "wrong work item":
				r.WorkItemID = "other"
			case "confirmation exists":
				r.Confirmation = &ReviewConfirmation{}
			case "trigger differs":
				r.Trigger.NodeCompletedAt = now.Add(time.Hour)
			}
			mt.AddMockResponses(recoveryCursor(mt, InstancesCollection, i))
			if name == "round missing" {
				mt.AddMockResponses(recoveryCursor(mt, RoundsCollection, nil))
			} else {
				mt.AddMockResponses(recoveryCursor(mt, RoundsCollection, r))
			}
			if name == "round CAS miss" {
				mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}))
			}
			if name == "instance CAS miss" {
				mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}), mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}))
			}
			if name == "instance write fails" {
				mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}), mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 121, Message: "instance write rejected"}))
			}
			_, _, err := NewMongoStore(mt.DB).RestoreInformation(context.Background(), "req", "wi", "node")
			if err == nil {
				mt.Fatal("unsafe restoration succeeded")
			}
			if errors.Is(err, ErrLegacyInformationRecovery) != (name == "legacy AI") {
				mt.Fatalf("incorrect skippable classification: %v", err)
			}
			updates := 0
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName == "update" {
					updates++
				}
				if event.CommandName == "commitTransaction" || event.CommandName == "abortTransaction" || event.Command.Lookup("autocommit").Type != 0 {
					mt.Fatal("recovery used a transaction")
				}
			}
			expectedUpdates := 0
			if name == "round CAS miss" {
				expectedUpdates = 1
			}
			if name == "instance CAS miss" || name == "instance write fails" {
				expectedUpdates = 2
			}
			if updates != expectedUpdates {
				mt.Fatalf("unexpected writes after conflict: got=%d want=%d", updates, expectedUpdates)
			}
		})
	}
}

func TestInformationRecoveryDoesNotChangeCompletedOrInactiveWork(t *testing.T) {
	for _, tc := range []struct {
		name, status, requirementStatus, reviewType string
		wantError                                   bool
	}{
		{"completed", "completed", "ACTIVE", TypeRequirementInfo, false},
		{"terminated", "in_progress", "TERMINATED", TypeRequirementInfo, true},
		{"pending", "pending", "ACTIVE", TypeRequirementInfo, true},
		{"quality", "in_progress", "ACTIVE", TypeRequirementQuality, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery(regexp.QuoteMeta("FROM work_items wi")).WithArgs("wi").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "status", "review_type", "node_code", "completed_at", "requirement_status"}).AddRow("wi", "req", "node", tc.status, tc.reviewType, "start_1", time.Now(), tc.requirementStatus))
			result, err := NewService(db, nil, nil, time.Second).RecoverInformationForMaintenance(context.Background(), "wi")
			if (err != nil) != tc.wantError {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if !tc.wantError && (result.Recovered || result.Status != "completed") {
				t.Fatalf("completed work modified: %+v", result)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTerminatePreservesCompletedInformationRound(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("completed", func(mt *mtest.T) {
		id := "round"
		mt.AddMockResponses(recoveryCursor(mt, InstancesCollection, AIReviewInstance{InstanceID: "i", CurrentRoundID: &id}), recoveryCursor(mt, RoundsCollection, AIReviewRound{RoundID: id, Status: RoundCompleted}))
		if err := NewMongoStore(mt.DB).SupersedeByWorkItem(context.Background(), "wi"); err != nil {
			mt.Fatal(err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				mt.Fatalf("completed review mutated: %s", event.CommandName)
			}
		}
	})
}

func TestInformationRecoveryLogsRawMongoError(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("storage failure retains diagnostics", func(mt *mtest.T) {
		var logs bytes.Buffer
		logx.SetWriter(logx.NewWriter(&logs))
		defer logx.SetWriter(logx.NewWriter(os.Stderr))
		sqlDB, mock, err := sqlmock.New()
		if err != nil {
			mt.Fatal(err)
		}
		defer sqlDB.Close()
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			mt.Fatal(err)
		}
		mock.ExpectQuery(regexp.QuoteMeta("FROM work_items wi")).WithArgs("wi").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "status", "review_type", "node_code", "completed_at", "requirement_status"}).AddRow("wi", "req", "node", "in_progress", TypeRequirementInfo, "start_1", time.Now(), "ACTIVE"))
		raw := "Transaction numbers are only allowed on a replica set member or mongos"
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 20, Message: raw}))
		ctx := logx.ContextWithFields(context.Background(), logx.Field("rid", "test-recovery-rid"))
		_, err = NewService(db, mt.DB, nil, time.Second).RecoverInformation(ctx, "wi")
		typed, ok := IsReviewError(err)
		if !ok || typed.Code != "REVIEW_STORAGE_UNAVAILABLE" || !typed.Retryable || strings.Contains(err.Error(), raw) {
			mt.Fatalf("unexpected public error: %v", err)
		}
		for _, want := range []string{raw, `"rid":"test-recovery-rid"`, `"work_item_id":"wi"`, `"operation":"restore_information"`} {
			if !strings.Contains(logs.String(), want) {
				mt.Fatalf("missing %q in log: %s", want, logs.String())
			}
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}
