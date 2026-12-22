package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type fakeInfoExecutionStore struct {
	rounds []review.AIReviewRound
	err    error
}

func (s *fakeInfoExecutionStore) ListExecutionRounds(context.Context, string) ([]review.AIReviewRound, error) {
	return s.rounds, s.err
}

type fakeQualityExecutionStore struct {
	unit   *review.QualityReviewUnit
	rounds []review.QualityReviewRound
	err    error
}

func (s *fakeQualityExecutionStore) GetUnitBySource(context.Context, string, string) (*review.QualityReviewUnit, error) {
	return s.unit, s.err
}

func (s *fakeQualityExecutionStore) ListRoundsByUnit(context.Context, string) ([]review.QualityReviewRound, error) {
	return s.rounds, s.err
}

func newInnerReviewExecutionTimeTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatal(err)
	}
	return db, mock, func() { _ = sqlDB.Close() }
}

func expectReviewExecutionWorkItem(mock sqlmock.Sqlmock, workItemID, reviewType, sourceWorkItemID string) {
	mock.ExpectQuery(`(?is)select id,.*source_work_item_id.*review_type.*from work_items.*work_item_type = 'review'`).
		WithArgs(workItemID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "source_work_item_id", "review_type"}).
			AddRow(workItemID, sourceWorkItemID, reviewType))
}

func TestInnerReviewExecutionTimesReturnsAllInformationAttemptsNewestFirst(t *testing.T) {
	db, mock, closeDB := newInnerReviewExecutionTimeTestDB(t)
	defer closeDB()
	expectReviewExecutionWorkItem(mock, "review-1", review.TypeRequirementInfo, "")

	started := time.Date(2026, 9, 3, 10, 0, 0, 0, time.UTC)
	completed := started.Add(65 * time.Second)
	store := &fakeInfoExecutionStore{
		rounds: []review.AIReviewRound{
			{RoundID: "round-1", RoundNo: 1, Attempts: []review.ReviewAttempt{
				{AttemptNo: 1, Status: "succeeded", StartedAt: &started, CompletedAt: &completed},
			}},
			{RoundID: "round-2", RoundNo: 2, Attempts: []review.ReviewAttempt{
				{AttemptNo: 2, Status: "succeeded", StartedAt: &started, CompletedAt: &completed},
				{AttemptNo: 1, Status: "failed", StartedAt: &started, CompletedAt: &started},
			}},
		},
	}

	got, err := newInnerReviewExecutionTimeLogic(context.Background(), db, store, nil).Get("review-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ReviewType != review.TypeRequirementInfo || len(got.Executions) != 3 {
		t.Fatalf("unexpected execution result: %+v", got)
	}
	latest := got.Executions[0]
	if latest.AttemptNo != 2 || latest.Status != "succeeded" || latest.RoundID == nil || *latest.RoundID != "round-2" || latest.RoundNo == nil || *latest.RoundNo != 2 || latest.CycleID != nil {
		t.Fatalf("unexpected latest execution: %+v", latest)
	}
	if latest.StartedAt == nil || *latest.StartedAt != started.Unix() || latest.CompletedAt == nil || *latest.CompletedAt != completed.Unix() {
		t.Fatalf("unexpected timestamps: %+v", latest)
	}
	if latest.DurationSeconds == nil || *latest.DurationSeconds != 65 {
		t.Fatalf("duration_seconds = %v, want 65", latest.DurationSeconds)
	}
	if got.Executions[2].RoundID == nil || *got.Executions[2].RoundID != "round-1" {
		t.Fatalf("oldest execution = %+v", got.Executions[2])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInnerReviewExecutionTimesReturnsAllQualityAttemptsAcrossCyclesNewestFirst(t *testing.T) {
	db, mock, closeDB := newInnerReviewExecutionTimeTestDB(t)
	defer closeDB()
	expectReviewExecutionWorkItem(mock, "quality-review-1", review.TypeRequirementQuality, "source-1")

	oldStarted := time.Date(2026, 9, 3, 9, 0, 0, 0, time.UTC)
	oldCompleted := oldStarted.Add(50 * time.Second)
	failedStarted := oldStarted.Add(time.Hour)
	failedCompleted := failedStarted.Add(20 * time.Second)
	runningStarted := failedStarted.Add(time.Hour)
	store := &fakeQualityExecutionStore{unit: &review.QualityReviewUnit{
		UnitID: "unit-1", CycleID: "cycle-2",
		Attempts: []review.QualityAttempt{
			{AttemptNo: 10, CycleID: "cycle-2", MessageID: "message-2", Status: "failed", StartedAt: failedStarted, CompletedAt: &failedCompleted},
			{AttemptNo: 9, CycleID: "cycle-1", MessageID: "message-1", Status: "succeeded", StartedAt: oldStarted, CompletedAt: &oldCompleted},
			{AttemptNo: 11, CycleID: "cycle-2", MessageID: "message-3", Status: "running", StartedAt: runningStarted},
		},
	}, rounds: []review.QualityReviewRound{
		{RoundID: "round-1", UnitID: "unit-1", CycleID: "cycle-1", RoundNo: 1, AttemptMessageID: "message-1"},
	}}

	got, err := newInnerReviewExecutionTimeLogic(context.Background(), db, nil, store).Get("quality-review-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ReviewType != review.TypeRequirementQuality || len(got.Executions) != 3 {
		t.Fatalf("unexpected execution result: %+v", got)
	}
	if got.Executions[0].AttemptNo != 11 || got.Executions[0].Status != "running" || got.Executions[0].CycleID == nil || *got.Executions[0].CycleID != "cycle-2" {
		t.Fatalf("latest execution = %+v", got.Executions[0])
	}
	if got.Executions[0].CompletedAt != nil || got.Executions[0].DurationSeconds != nil || got.Executions[0].RoundID != nil {
		t.Fatalf("running attempt must not have completion or round values: %+v", got.Executions[0])
	}
	if got.Executions[1].AttemptNo != 10 || got.Executions[1].RoundID != nil {
		t.Fatalf("failed execution = %+v", got.Executions[1])
	}
	if got.Executions[2].AttemptNo != 9 || got.Executions[2].RoundID == nil || *got.Executions[2].RoundID != "round-1" || got.Executions[2].RoundNo == nil || *got.Executions[2].RoundNo != 1 {
		t.Fatalf("historical successful execution = %+v", got.Executions[2])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInnerReviewExecutionTimesReturnsExplicitNotFoundWhenNoAttemptExists(t *testing.T) {
	db, mock, closeDB := newInnerReviewExecutionTimeTestDB(t)
	defer closeDB()
	expectReviewExecutionWorkItem(mock, "review-1", review.TypeRequirementInfo, "")
	store := &fakeInfoExecutionStore{rounds: []review.AIReviewRound{{RoundID: "round-current"}}}

	_, err := newInnerReviewExecutionTimeLogic(context.Background(), db, store, nil).Get("review-1")
	var typed *review.Error
	if !errors.As(err, &typed) || typed.HTTPStatus != 404 || typed.Code != "REVIEW_EXECUTION_NOT_FOUND" {
		t.Fatalf("error = %#v, want 404 REVIEW_EXECUTION_NOT_FOUND", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInnerReviewExecutionTimesReturnsStorageUnavailable(t *testing.T) {
	db, mock, closeDB := newInnerReviewExecutionTimeTestDB(t)
	defer closeDB()
	expectReviewExecutionWorkItem(mock, "review-1", review.TypeRequirementInfo, "")

	_, err := newInnerReviewExecutionTimeLogic(context.Background(), db, nil, nil).Get("review-1")
	var typed *review.Error
	if !errors.As(err, &typed) || typed.HTTPStatus != 503 || typed.Code != "REVIEW_STORAGE_UNAVAILABLE" {
		t.Fatalf("error = %#v, want 503 REVIEW_STORAGE_UNAVAILABLE", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInnerReviewExecutionTimesKeepsMissingStartAndDurationNullable(t *testing.T) {
	db, mock, closeDB := newInnerReviewExecutionTimeTestDB(t)
	defer closeDB()
	expectReviewExecutionWorkItem(mock, "review-1", review.TypeRequirementInfo, "")
	completed := time.Date(2026, 9, 3, 10, 0, 0, 0, time.UTC)
	store := &fakeInfoExecutionStore{
		rounds: []review.AIReviewRound{{RoundID: "round-current", Attempts: []review.ReviewAttempt{
			{AttemptNo: 1, Status: "failed", CompletedAt: &completed},
		}}},
	}

	got, err := newInnerReviewExecutionTimeLogic(context.Background(), db, store, nil).Get("review-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Executions) != 1 || got.Executions[0].StartedAt != nil || got.Executions[0].CompletedAt == nil || got.Executions[0].DurationSeconds != nil {
		t.Fatalf("missing start must keep started_at and duration_seconds null: %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
