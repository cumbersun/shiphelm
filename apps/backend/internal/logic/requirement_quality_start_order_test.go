package logic

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/event"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type qualityProjectionResult struct{ committed *atomic.Bool }

func (qualityProjectionResult) LastInsertId() (int64, error) { return 0, nil }
func (r qualityProjectionResult) RowsAffected() (int64, error) {
	r.committed.Store(true)
	return 1, nil
}

func TestQualityAttemptCommitsWorkItemBeforeReadingExecution(t *testing.T) {
	var committed, earlyRead atomic.Bool
	var reads atomic.Int32
	readBoth := make(chan struct{})
	monitor := &event.CommandMonitor{
		Started: func(_ context.Context, e *event.CommandStartedEvent) {
			if e.CommandName == "find" && !committed.Load() {
				earlyRead.Store(true)
			}
		},
		Succeeded: func(_ context.Context, e *event.CommandSucceededEvent) {
			if e.CommandName == "find" && reads.Add(1) == 2 {
				close(readBoth)
			}
		},
	}
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock).ClientOptions(options.Client().SetMonitor(monitor)))
	mt.Run("pending task projection precedes dispatch", func(mt *mtest.T) {
		svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(mt.T)
		defer closeDB()
		logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: svcCtx, store: review.NewQualityMongoStore(mt.DB)}
		unit := review.QualityReviewUnit{UnitID: "unit", ReviewWorkItemID: "review", CycleID: "cycle", Status: review.QualityWaitingAI}
		// A cancellation after admission makes the background read terminate without
		// touching a real model. Both that read and the response must see committed PG.
		cancelled := unit
		cancelled.Status = review.QualityDeleted
		updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
		mt.AddMockResponses(updated, updated,
			recoveryMongoCursor(mt, review.QualityUnitsCollection, cancelled),
			recoveryMongoCursor(mt, review.QualityUnitsCollection, cancelled))
		mock.ExpectExec(`(?s)UPDATE work_items`).
			WithArgs("in_progress", "in_progress", sqlmock.AnyArg(), "in_progress", sqlmock.AnyArg(), sqlmock.AnyArg(), "review").
			WillReturnResult(qualityProjectionResult{committed: &committed})
		if _, err := logic.queueAttempt(&unit, &review.QualityArtifactRef{ArtifactID: "prd"}, "actor"); err != nil {
			mt.Fatal(err)
		}
		select {
		case <-readBoth:
		case <-time.After(time.Second):
			mt.Fatal("response or asynchronous execution did not read the persisted unit")
		}
		if earlyRead.Load() || !committed.Load() {
			mt.Fatal("execution read the unit before its work-item projection committed")
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}

func TestQualityAttemptProjectionFailureRemainsRetryableWithoutDispatch(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, transaction := range []bool{false, true} {
		name := "statement failure"
		if transaction {
			name = "commit failure"
		}
		mt.Run(name, func(mt *mtest.T) {
			svcCtx, mock, closeDB := newRequirementReviewHotfixTestDB(mt.T)
			defer closeDB()
			logic := &RequirementQualityReviewLogic{ctx: context.Background(), svcCtx: svcCtx, store: review.NewQualityMongoStore(mt.DB)}
			unit := review.QualityReviewUnit{UnitID: "unit", ReviewWorkItemID: "review", CycleID: "cycle", Status: review.QualityWaitingAI}
			failed := unit
			failed.Status = review.QualityFailed
			failed.Error = &review.QualityReviewError{Code: "REVIEW_STORAGE_UNAVAILABLE", Retryable: true}
			updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
			mt.AddMockResponses(updated, updated, updated, recoveryMongoCursor(mt, review.QualityUnitsCollection, failed))
			projectionErr := errors.New("projection unavailable")
			if transaction {
				svcCtx.ActivityOutboxRepo = repo.NewActivityOutboxRepository(svcCtx.DefaultDB)
				mock.ExpectBegin()
				mock.ExpectQuery(`(?s)SELECT requirement_id.*FROM work_items`).WithArgs("review").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow(""))
				mock.ExpectExec(`(?s)UPDATE work_items`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit().WillReturnError(projectionErr)
			} else {
				mock.ExpectExec(`(?s)UPDATE work_items`).WillReturnError(projectionErr)
			}
			if _, err := logic.queueAttempt(&unit, &review.QualityArtifactRef{ArtifactID: "prd"}, "actor"); !errors.Is(err, projectionErr) {
				mt.Fatalf("queue error = %v, want original projection error", err)
			}
			var updates []*event.CommandStartedEvent
			for _, e := range mt.GetAllStartedEvents() {
				if e.CommandName == "update" {
					updates = append(updates, e)
				}
			}
			if len(updates) != 3 {
				mt.Fatalf("attempt append and terminal failure writes = %d, want 3", len(updates))
			}
			ops, err := updates[2].Command.Lookup("updates").Array().Values()
			if err != nil || len(ops) != 1 {
				mt.Fatalf("failure update operations = %v, error %v", ops, err)
			}
			op := ops[0].Document()
			set := op.Lookup("u").Document().Lookup("$set").Document()
			if op.Lookup("q").Document().Lookup("cycleId").StringValue() != unit.CycleID || set.Lookup("status").StringValue() != review.QualityFailed || !set.Lookup("error").Document().Lookup("retryable").Boolean() {
				mt.Fatal("dispatch failure must remain fenced to this cycle and become retryable")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}
