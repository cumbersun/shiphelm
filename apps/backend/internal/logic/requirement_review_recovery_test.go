package logic

import (
	"context"
	"database/sql"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

type recoveryRestartRequirements struct {
	replacementRequirementsModel
	locked bool
}

func (m *recoveryRestartRequirements) FindOneForUpdate(ctx context.Context, id string) (*model.Requirements, error) {
	m.locked = true
	return m.FindOne(ctx, id)
}

func TestRestartInvokesInformationRecoveryBeforeSuccess(t *testing.T) {
	for _, status := range []string{"TERMINATED", "ACTIVE"} {
		t.Run(status, func(t *testing.T) {
			l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
			defer closeDB()
			models := &recoveryRestartRequirements{replacementRequirementsModel: replacementRequirementsModel{rows: map[string]*model.Requirements{"req": {Id: "req", Status: status, CreatedBy: sql.NullString{String: "creator", Valid: true}, Extra: "{}"}}}}
			l.svcCtx.RequirementsModel = models
			l.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "creator")
			failure := errors.New("review history unavailable")
			mock.ExpectQuery(`(?s)SELECT id FROM work_items.*status = 'in_progress'.*FOR UPDATE`).WithArgs("req", "REQUIREMENT_INFO_REVIEW").WillReturnError(failure)
			_, err := l.startRequirementInTx("req")
			if !errors.Is(err, failure) {
				t.Fatalf("restart reported success without restoring reviews: %v", err)
			}
			if !models.locked {
				t.Fatal("restart did not lock requirement")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLateTerminationCannotDetachRestartedReview(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id, status, deleted_at FROM requirements WHERE id = .* FOR UPDATE`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "deleted_at"}).AddRow("req", "ACTIVE", nil))
	mock.ExpectCommit()
	// Mongo is intentionally absent: a stale callback must not even contact it.
	if err := supersedeReviewsIfTerminal(context.Background(), l.svcCtx, "req", []string{"wi"}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRestartExcludesCompletedInformationWorkItems(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	mock.ExpectQuery(`(?s)SELECT id FROM work_items.*status = 'in_progress'.*reviewType.*FOR UPDATE`).WithArgs("req", "REQUIREMENT_INFO_REVIEW").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if err := l.recoverInformationReviewsInTx("req"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func recoveryMongoCursor(mt *mtest.T, collection string, value any) bson.D {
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

func TestRestartLegacyAIReviewDoesNotBlockOtherRecovery(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("legacy skipped and next manual review recovered", func(mt *mtest.T) {
		l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(mt.T)
		defer closeDB()
		l.svcCtx.MongoDB = mt.DB
		now := time.Now().UTC().Truncate(time.Millisecond)
		mock.ExpectQuery(`(?s)SELECT id FROM work_items.*status = 'in_progress'.*FOR UPDATE`).WithArgs("req", review.TypeRequirementInfo).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("old").AddRow("new"))
		for _, id := range []string{"old", "new"} {
			mock.ExpectQuery(`(?s)FROM work_items wi`).WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "status", "review_type", "node_code", "completed_at", "requirement_status"}).AddRow(id, "req", "node", "in_progress", review.TypeRequirementInfo, "start_1", now, "ACTIVE"))
			i := review.AIReviewInstance{InstanceID: id, RequirementID: "req", WorkItemID: id, RequirementNodeID: "node", ReviewType: review.TypeRequirementInfo, Status: review.InstancePending, CurrentRoundNo: 1, CurrentTriggerAt: &now}
			r := review.AIReviewRound{RoundID: id, InstanceID: id, RequirementID: "req", WorkItemID: id, ReviewType: review.TypeRequirementInfo, RoundNo: 1, Status: review.RoundSuperseded, ManualReview: id == "new", Trigger: review.ReviewTrigger{NodeID: "node", NodeCompletedAt: now}}
			if id == "old" {
				r.Attempts = []review.ReviewAttempt{{}}
			}
			mt.AddMockResponses(recoveryMongoCursor(mt, review.InstancesCollection, i), recoveryMongoCursor(mt, review.RoundsCollection, r))
			if id == "new" {
				updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
				mt.AddMockResponses(updated, updated)
			}
		}
		mock.ExpectExec(`INSERT INTO audit_logs`).WillReturnResult(sqlmock.NewResult(0, 1))
		if err := l.recoverInformationReviewsInTx("req"); err != nil {
			mt.Fatal(err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "update" && strings.Contains(event.Command.String(), `"old"`) {
				mt.Fatal("legacy history modified")
			}
		}
	})
}

func TestTerminationCleanupContinuesAfterSingleFailure(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("failed first item does not skip pending or completed items", func(mt *mtest.T) {
		l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(mt.T)
		defer closeDB()
		l.svcCtx.MongoDB = mt.DB
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT id, status, deleted_at FROM requirements WHERE id = .* FOR UPDATE`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "deleted_at"}).AddRow("req", "TERMINATED", nil))
		mock.ExpectCommit()
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 121, Message: "first item read failed"}))
		id := "pending-round"
		done := "completed-round"
		updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
		mt.AddMockResponses(recoveryMongoCursor(mt, review.InstancesCollection, review.AIReviewInstance{InstanceID: "second", CurrentRoundID: &id}), recoveryMongoCursor(mt, review.RoundsCollection, review.AIReviewRound{RoundID: id, Status: review.RoundPendingConfirm}), updated, updated,
			recoveryMongoCursor(mt, review.InstancesCollection, review.AIReviewInstance{InstanceID: "third", CurrentRoundID: &done}), recoveryMongoCursor(mt, review.RoundsCollection, review.AIReviewRound{RoundID: done, Status: review.RoundCompleted}))
		err := supersedeReviewsIfTerminal(context.Background(), l.svcCtx, "req", []string{"first", "second", "third"})
		if err == nil || !strings.Contains(err.Error(), "first") {
			mt.Fatalf("failure not reported: %v", err)
		}
		writes, finds := 0, 0
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName == "find" {
				finds++
			}
			if event.CommandName == "update" {
				writes++
				if strings.Contains(event.Command.String(), "completed-round") || strings.Contains(event.Command.String(), "third") {
					mt.Fatal("completed review modified")
				}
			}
		}
		if writes != 2 || finds != 5 {
			mt.Fatalf("cleanup stopped early: finds=%d writes=%d", finds, writes)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}
