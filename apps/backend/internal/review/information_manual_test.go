package review

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestManualInformationRoundConfirmationAndContract(t *testing.T) {
	for _, status := range []string{RoundPendingConfirm, RoundConfirming, RoundWaitingAI, RoundCompleted, RoundSuperseded} {
		t.Run(status, func(t *testing.T) {
			raw, err := bson.Marshal(bson.M{"manualReview": true, "status": status, "reviewType": TypeRequirementInfo})
			if err != nil {
				t.Fatal(err)
			}
			var round AIReviewRound
			if err := bson.Unmarshal(raw, &round); err != nil {
				t.Fatal(err)
			}
			want := status == RoundPendingConfirm || status == RoundConfirming
			if got := canConfirmInformationRound(&round); got != want {
				t.Fatalf("confirm = %v, want %v", got, want)
			}
			response, err := json.Marshal(ToReviewRoundResponse(&round))
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(response, &body); err != nil {
				t.Fatal(err)
			}
			if body["manualReview"] != true {
				t.Fatalf("missing manualReview in response: %s", response)
			}
			if len(body["attempts"].([]any)) != 0 {
				t.Fatal("manual review must not invent AI attempts")
			}
		})
	}
	if canConfirmInformationRound(&AIReviewRound{Status: RoundPendingConfirm}) {
		t.Fatal("legacy round without AI result must remain blocked")
	}
}

func TestEnsureInformationRoundCreatesManualAndPreservesLegacy(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("new round", func(mt *mtest.T) {
		store := NewMongoStore(mt.DB)
		instance := bson.D{{Key: "instanceId", Value: "instance-1"}, {Key: "currentRoundNo", Value: 0}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, instance),
			mtest.CreateSuccessResponse(),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, instance),
		)
		snapshot := ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{Title: "Original title"}}
		_, round, err := store.EnsureRound(context.Background(), TriggerInput{RequirementNodeID: "node-1", CompletionVersion: "v2", CompletedAt: time.Now()}, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if round == nil || !round.ManualReview || round.Status != RoundPendingConfirm || len(round.Attempts) != 0 || round.CurrentAttemptNo != 0 || round.AISuggestion != nil || round.SourceSnapshot.EditableFields.Title != "Original title" {
			t.Fatalf("unexpected new round: %+v", round)
		}
		var sawInsert, sawAttach bool
		for _, event := range mt.GetAllStartedEvents() {
			switch event.CommandName {
			case "insert":
				docs, _ := event.Command.Lookup("documents").Array().Values()
				doc := docs[0].Document()
				sawInsert = doc.Lookup("manualReview").Boolean() && doc.Lookup("status").StringValue() == RoundPendingConfirm
			case "update":
				updates, _ := event.Command.Lookup("updates").Array().Values()
				sawAttach = updates[0].Document().Lookup("u").Document().Lookup("$set").Document().Lookup("status").StringValue() == InstancePendingConfirm
			}
		}
		if !sawInsert || !sawAttach {
			t.Fatal("manual round and instance must both be persisted pending confirmation")
		}
	})
	mt.Run("existing AI round", func(mt *mtest.T) {
		old := bson.D{{Key: "roundId", Value: "old-round"}, {Key: "status", Value: RoundWaitingAI}, {Key: "attempts", Value: bson.A{bson.D{{Key: "status", Value: AttemptQueued}, {Key: "attemptNo", Value: 1}}}}}
		instance := bson.D{{Key: "instanceId", Value: "instance-1"}, {Key: "currentRoundId", Value: "old-round"}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, old),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, instance),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, instance),
		)
		_, round, err := NewMongoStore(mt.DB).EnsureRound(context.Background(), TriggerInput{}, ReviewSourceSnapshot{})
		if err != nil {
			t.Fatal(err)
		}
		if round.ManualReview || round.Status != RoundWaitingAI || len(round.Attempts) != 1 {
			t.Fatalf("legacy AI changed: %+v", round)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				t.Fatalf("legacy round should remain untouched: %s", event.CommandName)
			}
		}
	})
	mt.Run("storage failure", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 123, Message: "storage unavailable"}))
		_, round, err := NewMongoStore(mt.DB).EnsureRound(context.Background(), TriggerInput{}, ReviewSourceSnapshot{})
		if err == nil || round != nil {
			t.Fatal("storage failure must not produce a confirmable round")
		}
	})
}

func TestManualInformationCurrentPermissions(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, canConfirm := range []bool{false, true} {
		mt.Run(fmt.Sprintf("canConfirm=%v", canConfirm), func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type", "auto_passed"}).AddRow("work-1", "req-1", "in_progress", TypeRequirementInfo, true))
			mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Latest title", "Latest description"))
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "manual-1"}, {Key: "status", Value: InstancePendingConfirm}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, bson.D{{Key: "roundId", Value: "manual-1"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualReview", Value: true}, {Key: "sourceSnapshot", Value: bson.M{"editableFields": bson.M{"title": "Original title"}}}}),
			)
			got, err := NewService(db, mt.DB, nil, time.Minute).GetCurrent(context.Background(), "work-1", true, canConfirm)
			if err != nil {
				t.Fatal(err)
			}
			response := ToCurrentReviewResponse(got)
			if response.Permissions.CanConfirm != canConfirm || response.Permissions.CanRetry || response.AIStatus != "" || response.ReviewStatus != InstancePendingConfirm || !response.CurrentRound.ManualReview || response.Error != nil || response.LatestContent == nil || response.LatestContent.Description != "Latest description" || response.SourceSnapshot == nil || response.SourceSnapshot.EditableFields.Title != "Original title" {
				t.Fatalf("unexpected manual review response: %+v", response)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestManualInformationConfirmPersistsAndFinalizes(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("confirm without AI", func(mt *mtest.T) {
		sqlDB, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer sqlDB.Close()
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectQuery("FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work-1", "req-1", "in_progress", TypeRequirementInfo))
		mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
		mock.ExpectQuery("SELECT info_review_sites FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"info_review_sites"}).AddRow(nil))
		mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Original title", "Original description"))
		mock.ExpectExec("UPDATE work_items SET status = 'completed'").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("INSERT INTO audit_logs").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		round := bson.D{{Key: "roundId", Value: "manual-1"}, {Key: "instanceId", Value: "instance-1"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualReview", Value: true}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "manual-1"}}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}),
			mtest.CreateSuccessResponse(),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			mtest.CreateSuccessResponse(),
			mtest.CreateSuccessResponse(),
		)
		service := NewService(db, mt.DB, nil, time.Minute)
		values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Manual title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "project-1", LeadBusinessID: "business-1", InitiatingBusinessID: "business-2", CollaborationBusinessIDs: []string{"business-2"}}
		var wrote, finalized bool
		service.SetConfirmationWriter(func(_ context.Context, _ *gorm.DB, requirementID string, got RequirementInfoValues, _ time.Time, actorID string) (RequirementInfoValues, error) {
			wrote = requirementID == "req-1" && actorID == "actor-1" && got.Title == values.Title && got.Complexity == values.Complexity
			if !reflect.DeepEqual(got.CollaborationBusinessIDs, values.CollaborationBusinessIDs) {
				t.Fatal("confirm service dropped initiator collaboration before writer")
			}
			return got, nil
		})
		service.SetConfirmationFinalizer(func(_ context.Context, _ *gorm.DB, requirementID string, _ time.Time, actorID string) error {
			finalized = requirementID == "req-1" && actorID == "actor-1"
			return nil
		})
		got, err := service.Confirm(context.Background(), "work-1", "manual-1", "actor-1", "Reviewer", values, &RequirementInfoContent{Title: "Original title", Description: "Original description"}, sitesBaseline())
		if err != nil {
			t.Fatal(err)
		}
		if !wrote || !finalized || got.ConfirmedValues.Title != values.Title {
			t.Fatalf("confirmation did not preserve write/finalize behavior: %+v", got)
		}
		if !reflect.DeepEqual(got.ConfirmedValues.CollaborationBusinessIDs, values.CollaborationBusinessIDs) {
			t.Fatal("confirmation response dropped initiator collaboration")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestManualInformationConfirmRejectsExternalContentChange(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("conflict rolls back without saving", func(mt *mtest.T) {
		sqlDB, mock, err := sqlmock.New()
		if err != nil {
			mt.Fatal(err)
		}
		defer sqlDB.Close()
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			mt.Fatal(err)
		}
		mock.ExpectQuery("FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work-1", "req-1", "in_progress", TypeRequirementInfo))
		mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
		mock.ExpectQuery("SELECT info_review_sites FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"info_review_sites"}).AddRow(nil))
		mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Original title", "External description"))
		mock.ExpectRollback()
		mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
		round := bson.D{{Key: "roundId", Value: "manual-1"}, {Key: "instanceId", Value: "instance-1"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualReview", Value: true}}
		mt.AddMockResponses(
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "manual-1"}}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}),
			mtest.CreateSuccessResponse(),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
			mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
			mtest.CreateSuccessResponse(),
		)
		service := NewService(db, mt.DB, nil, time.Minute)
		service.SetConfirmationWriter(func(context.Context, *gorm.DB, string, RequirementInfoValues, time.Time, string) (RequirementInfoValues, error) {
			mt.Fatal("conflict must not write requirement fields")
			return RequirementInfoValues{}, nil
		})
		values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Original title", Description: "Review description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "project-1", LeadBusinessID: "business-1"}
		_, err = service.Confirm(context.Background(), "work-1", "manual-1", "actor-1", "Reviewer", values, &RequirementInfoContent{Title: "Original title", Description: "Original description"}, sitesBaseline())
		typed, ok := IsReviewError(err)
		if !ok || typed.Code != "REVIEW_CONTENT_CHANGED" || typed.HTTPStatus != 409 {
			mt.Fatalf("expected conflict, got %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
		var reverted bool
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "update" {
				continue
			}
			updates, _ := event.Command.Lookup("updates").Array().Values()
			status := updates[0].Document().Lookup("u").Document().Lookup("$set").Document().Lookup("status")
			if value, ok := status.StringValueOK(); ok && value == RoundPendingConfirm {
				reverted = true
			}
		}
		if !reverted {
			mt.Fatal("failed confirmation must return to pending confirmation")
		}
	})
}

func TestRequirementInfoContentGuardAndRequestContract(t *testing.T) {
	var request ConfirmReviewRequest
	if err := json.Unmarshal([]byte(`{"roundId":"r1","expectedContent":{"title":"Old","description":"Before"}}`), &request); err != nil {
		t.Fatal(err)
	}
	if request.ExpectedContent == nil || request.ExpectedContent.Description != "Before" {
		t.Fatal("missing request baseline")
	}
	for _, test := range []struct {
		name     string
		current  RequirementInfoContent
		values   RequirementInfoValues
		conflict bool
	}{
		{"unchanged server", RequirementInfoContent{"Old", "Before"}, RequirementInfoValues{Title: "Edited", Description: "Edited"}, false},
		{"external title", RequirementInfoContent{"Outside", "Before"}, RequirementInfoValues{Title: "Old", Description: "Before"}, true},
		{"external description", RequirementInfoContent{"Old", "Outside"}, RequirementInfoValues{Title: "Old", Description: "Before"}, true},
		{"same desired content", RequirementInfoContent{"Old", "Outside"}, RequirementInfoValues{Title: "Old", Description: "Outside"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateRequirementInfoContent(&test.current, request.ExpectedContent, test.values); (err != nil) != test.conflict {
				t.Fatalf("conflict=%v err=%v", test.conflict, err)
			}
		})
	}
	// Confirmation recovery must use the same baseline that was accepted before the transaction.
	raw, err := bson.Marshal(ReviewConfirmation{ExpectedContent: request.ExpectedContent})
	if err != nil {
		t.Fatal(err)
	}
	var persisted ReviewConfirmation
	if err := bson.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.ExpectedContent == nil || *persisted.ExpectedContent != *request.ExpectedContent {
		t.Fatal("lost recovery baseline")
	}
}

func TestLoadRequirementInfoContentErrorsAndResponseContract(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing=%v", missing), func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			query := mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1")
			if missing {
				query.WillReturnRows(sqlmock.NewRows([]string{"title", "description"}))
			} else {
				query.WillReturnError(fmt.Errorf("database unavailable"))
			}
			got, err := loadRequirementInfoContent(context.Background(), db, "req-1")
			if got != nil || err == nil {
				t.Fatal("read failure must not fall back to stale snapshot")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
	raw, err := json.Marshal(ToCurrentReviewResponse(&CurrentReview{LatestContent: &RequirementInfoContent{Title: "Latest", Description: "External"}}))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		LatestContent RequirementInfoContent `json:"latestContent"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.LatestContent.Description != "External" {
		t.Fatalf("response lost live content: %s", raw)
	}
}

func TestLegacyAIInformationCurrentPermissions(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		canConfirm bool
		fallback   bool
	}{
		{false, false}, {true, false}, {false, true}, {true, true},
	} {
		mt.Run(fmt.Sprintf("canConfirm=%v/fallback=%v", tc.canConfirm, tc.fallback), func(mt *mtest.T) {
			canConfirm := tc.canConfirm
			attemptStatus := AttemptSucceeded
			if tc.fallback {
				attemptStatus = AttemptFailed
			}
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work-1", "req-1", "in_progress", TypeRequirementInfo))
			mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Latest title", "Latest description"))
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "manual-1"}, {Key: "status", Value: InstancePendingConfirm}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, bson.D{{Key: "roundId", Value: "manual-1"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualFallback", Value: tc.fallback}, {Key: "attempts", Value: bson.A{bson.D{{Key: "status", Value: attemptStatus}}}}}),
			)
			got, err := NewService(db, mt.DB, nil, time.Minute).GetCurrent(context.Background(), "work-1", true, canConfirm)
			if err != nil {
				mt.Fatal(err)
			}
			response := ToCurrentReviewResponse(got)
			if response.Permissions.CanConfirm != canConfirm || response.Permissions.CanRetry || response.AIStatus != attemptStatus || response.ReviewStatus != InstancePendingConfirm || response.CurrentRound.ManualReview || response.CurrentRound.ManualFallback != tc.fallback || response.Error != nil || response.LatestContent == nil || response.LatestContent.Title != "Latest title" || response.LatestContent.Description != "Latest description" {
				mt.Fatalf("unexpected manual review response: %+v", response)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func TestLegacyAIInformationConfirmPersistsAndFinalizes(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, attemptStatus := range []string{AttemptSucceeded, AttemptFailed} {
		mt.Run(attemptStatus, func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work-1", "req-1", "in_progress", TypeRequirementInfo))
			mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
			mock.ExpectQuery("SELECT info_review_sites FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"info_review_sites"}).AddRow(nil))
			mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Original title", "Original description"))
			mock.ExpectExec("UPDATE work_items SET status = 'completed'").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("INSERT INTO audit_logs").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			round := bson.D{{Key: "roundId", Value: "manual-1"}, {Key: "instanceId", Value: "instance-1"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualFallback", Value: attemptStatus == AttemptFailed}, {Key: "attempts", Value: bson.A{bson.D{{Key: "status", Value: attemptStatus}}}}}
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "manual-1"}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
				mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}),
				mtest.CreateSuccessResponse(),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
				mtest.CreateSuccessResponse(),
				mtest.CreateSuccessResponse(),
			)
			service := NewService(db, mt.DB, nil, time.Minute)
			values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Manual title", Description: "Description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "project-1", LeadBusinessID: "business-1"}
			var wrote, finalized bool
			service.SetConfirmationWriter(func(_ context.Context, _ *gorm.DB, requirementID string, got RequirementInfoValues, _ time.Time, actorID string) (RequirementInfoValues, error) {
				wrote = requirementID == "req-1" && actorID == "actor-1" && got.Title == values.Title && got.Complexity == values.Complexity
				return got, nil
			})
			service.SetConfirmationFinalizer(func(_ context.Context, _ *gorm.DB, requirementID string, _ time.Time, actorID string) error {
				finalized = requirementID == "req-1" && actorID == "actor-1"
				return nil
			})
			got, err := service.Confirm(context.Background(), "work-1", "manual-1", "actor-1", "Reviewer", values, &RequirementInfoContent{Title: "Original title", Description: "Original description"}, sitesBaseline())
			if err != nil {
				mt.Fatal(err)
			}
			if !wrote || !finalized || got.ConfirmedValues.Title != values.Title {
				mt.Fatalf("confirmation did not preserve write/finalize behavior: %+v", got)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

func TestLegacyAIInformationConfirmRejectsExternalContentChange(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, attemptStatus := range []string{AttemptSucceeded, AttemptFailed} {
		mt.Run(attemptStatus, func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "review_type"}).AddRow("work-1", "req-1", "in_progress", TypeRequirementInfo))
			mock.ExpectQuery("SELECT id::text AS id, status FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id::text AS id, status.*FROM requirements.*FOR UPDATE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"))
			mock.ExpectQuery("SELECT info_review_sites FROM requirements").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"info_review_sites"}).AddRow(nil))
			mock.ExpectQuery("SELECT title, COALESCE").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"title", "description"}).AddRow("Original title", "External description"))
			mock.ExpectRollback()
			mock.ExpectQuery("SELECT status = 'completed' FROM work_items").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"completed"}).AddRow(false))
			round := bson.D{{Key: "roundId", Value: "manual-1"}, {Key: "instanceId", Value: "instance-1"}, {Key: "reviewType", Value: TypeRequirementInfo}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualFallback", Value: attemptStatus == AttemptFailed}, {Key: "attempts", Value: bson.A{bson.D{{Key: "status", Value: attemptStatus}}}}}
			mt.AddMockResponses(
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+InstancesCollection, mtest.FirstBatch, bson.D{{Key: "currentRoundId", Value: "manual-1"}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
				mtest.CreateSuccessResponse(bson.E{Key: "value", Value: round}),
				mtest.CreateSuccessResponse(),
				mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+RoundsCollection, mtest.FirstBatch, round),
				mtest.CreateSuccessResponse(),
			)
			service := NewService(db, mt.DB, nil, time.Minute)
			service.SetConfirmationWriter(func(context.Context, *gorm.DB, string, RequirementInfoValues, time.Time, string) (RequirementInfoValues, error) {
				mt.Fatal("conflict must not write requirement fields")
				return RequirementInfoValues{}, nil
			})
			values := RequirementInfoValues{Sites: []string{"MAIN"}, Title: "Original title", Description: "Review description", Priority: "P2", Complexity: "L2", RequirementType: "其它", ClientTypes: []string{"web"}, ProjectID: "project-1", LeadBusinessID: "business-1"}
			_, err = service.Confirm(context.Background(), "work-1", "manual-1", "actor-1", "Reviewer", values, &RequirementInfoContent{Title: "Original title", Description: "Original description"}, sitesBaseline())
			typed, ok := IsReviewError(err)
			if !ok || typed.Code != "REVIEW_CONTENT_CHANGED" || typed.HTTPStatus != 409 {
				mt.Fatalf("expected conflict, got %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
			var reverted bool
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName != "update" {
					continue
				}
				updates, _ := event.Command.Lookup("updates").Array().Values()
				status := updates[0].Document().Lookup("u").Document().Lookup("$set").Document().Lookup("status")
				if value, ok := status.StringValueOK(); ok && value == RoundPendingConfirm {
					reverted = true
				}
			}
			if !reverted {
				mt.Fatal("failed confirmation must return to pending confirmation")
			}
		})
	}
}
