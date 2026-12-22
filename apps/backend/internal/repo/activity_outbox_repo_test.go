package repo

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newOutboxSQLMock(t *testing.T) (ActivityOutboxRepository, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	cleanup := func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	}
	return NewActivityOutboxRepository(gdb), mock, cleanup
}

func TestActivityOutboxRepository_NilDBReturnsError(t *testing.T) {
	repo := NewActivityOutboxRepository(nil)
	if repo != nil {
		t.Fatal("expected nil repo when gorm.DB is nil")
	}

	r := &sqlActivityOutboxRepository{db: nil}
	ctx := context.Background()

	_, err := r.Create(ctx, CreateActivityOutboxInput{})
	if !errors.Is(err, ErrActivityOutboxRepositoryNotConfigured) {
		t.Fatalf("expected ErrActivityOutboxRepositoryNotConfigured, got %v", err)
	}

	_, err = r.FetchPending(ctx, 10, time.Now())
	if !errors.Is(err, ErrActivityOutboxRepositoryNotConfigured) {
		t.Fatalf("expected ErrActivityOutboxRepositoryNotConfigured, got %v", err)
	}

	err = r.MarkProcessing(ctx, "id-1")
	if !errors.Is(err, ErrActivityOutboxRepositoryNotConfigured) {
		t.Fatalf("expected ErrActivityOutboxRepositoryNotConfigured, got %v", err)
	}

	err = r.MarkDone(ctx, "id-1")
	if !errors.Is(err, ErrActivityOutboxRepositoryNotConfigured) {
		t.Fatalf("expected ErrActivityOutboxRepositoryNotConfigured, got %v", err)
	}

	err = r.MarkFailed(ctx, "id-1", errors.New("fail"), time.Now(), false)
	if !errors.Is(err, ErrActivityOutboxRepositoryNotConfigured) {
		t.Fatalf("expected ErrActivityOutboxRepositoryNotConfigured, got %v", err)
	}
}

func TestActivityOutboxRepository_CreateAndFetchPending(t *testing.T) {
	repository, mock, cleanup := newOutboxSQLMock(t)
	defer cleanup()

	ctx := context.Background()
	payload := json.RawMessage(`{"eventType":"requirement_created","objectId":"req-1"}`)

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO "activity_outbox"`)+`.*`).
		WithArgs(
			sqlmock.AnyArg(), // id
			"op-123",
			string(payload),
			ActivityOutboxStatusPending,
			0,
			sqlmock.AnyArg(), // next_retry_at
			sqlmock.AnyArg(), // last_error
			sqlmock.AnyArg(), // created_at
			sqlmock.AnyArg(), // updated_at
		).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	record, err := repository.Create(ctx, CreateActivityOutboxInput{
		OperationID:  "op-123",
		EventPayload: payload,
	})
	if err != nil {
		t.Fatalf("create activity outbox record failed: %v", err)
	}
	if record.OperationID != "op-123" || record.Status != ActivityOutboxStatusPending {
		t.Fatalf("unexpected record fields: %+v", record)
	}

	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "operation_id", "event_payload", "status", "retry_count", "next_retry_at", "last_error", "created_at", "updated_at",
	}).AddRow("outbox-1", "op-123", string(payload), ActivityOutboxStatusPending, 0, now, nil, now, now)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "activity_outbox" WHERE (status = $1 AND next_retry_at <= $2) OR (status = $3 AND updated_at <= $4) ORDER BY next_retry_at ASC, created_at ASC LIMIT $5`)).
		WithArgs(ActivityOutboxStatusPending, sqlmock.AnyArg(), ActivityOutboxStatusProcessing, sqlmock.AnyArg(), 50).
		WillReturnRows(rows)

	pending, err := repository.FetchPending(ctx, 50, now)
	if err != nil {
		t.Fatalf("fetch pending failed: %v", err)
	}
	if len(pending) != 1 || pending[0].ID != "outbox-1" {
		t.Fatalf("unexpected pending result: %+v", pending)
	}
}

func TestActivityOutboxRepository_MarkStatusTransitions(t *testing.T) {
	repository, mock, cleanup := newOutboxSQLMock(t)
	defer cleanup()

	ctx := context.Background()

	// 1. MarkProcessing
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "activity_outbox" SET "status"=$1,"updated_at"=$2 WHERE id = $3 AND status IN ($4,$5)`)).
		WithArgs(ActivityOutboxStatusProcessing, sqlmock.AnyArg(), "outbox-1", ActivityOutboxStatusPending, ActivityOutboxStatusProcessing).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repository.MarkProcessing(ctx, "outbox-1"); err != nil {
		t.Fatalf("mark processing failed: %v", err)
	}

	// 2. MarkDone
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "activity_outbox" SET "status"=$1,"updated_at"=$2 WHERE id = $3 AND status = $4`)).
		WithArgs(ActivityOutboxStatusDone, sqlmock.AnyArg(), "outbox-1", ActivityOutboxStatusProcessing).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repository.MarkDone(ctx, "outbox-1"); err != nil {
		t.Fatalf("mark done failed: %v", err)
	}

	// 3. MarkFailed (retryable)
	nextRetry := time.Now().Add(10 * time.Second)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "activity_outbox" SET "last_error"=$1,"next_retry_at"=$2,"retry_count"=retry_count + 1,"status"=$3,"updated_at"=$4 WHERE id = $5 AND status = $6`)).
		WithArgs("temporary network timeout", sqlmock.AnyArg(), ActivityOutboxStatusPending, sqlmock.AnyArg(), "outbox-1", ActivityOutboxStatusProcessing).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repository.MarkFailed(ctx, "outbox-1", errors.New("temporary network timeout"), nextRetry, false); err != nil {
		t.Fatalf("mark failed (retryable) failed: %v", err)
	}

	// 4. MarkFailed (final)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "activity_outbox" SET "last_error"=$1,"next_retry_at"=$2,"retry_count"=retry_count + 1,"status"=$3,"updated_at"=$4 WHERE id = $5 AND status = $6`)).
		WithArgs("max retries exhausted", sqlmock.AnyArg(), ActivityOutboxStatusFailed, sqlmock.AnyArg(), "outbox-1", ActivityOutboxStatusProcessing).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repository.MarkFailed(ctx, "outbox-1", errors.New("max retries exhausted"), nextRetry, true); err != nil {
		t.Fatalf("mark failed (final) failed: %v", err)
	}
}

func TestActivityOutboxRepository_NotFoundErrors(t *testing.T) {
	repository, mock, cleanup := newOutboxSQLMock(t)
	defer cleanup()

	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE "activity_outbox" SET "status"=$1,"updated_at"=$2 WHERE id = $3 AND status IN ($4,$5)`)).
		WithArgs(ActivityOutboxStatusProcessing, sqlmock.AnyArg(), "non-existent", ActivityOutboxStatusPending, ActivityOutboxStatusProcessing).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	err := repository.MarkProcessing(ctx, "non-existent")
	if !errors.Is(err, ErrActivityOutboxNotFound) {
		t.Fatalf("expected ErrActivityOutboxNotFound, got %v", err)
	}
}
