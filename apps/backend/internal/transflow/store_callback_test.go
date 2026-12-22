package transflow

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestApplyTranslationCallbackSnapshotEnablesRequirementInSameTransaction(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	now := time.Date(2026, 9, 2, 8, 0, 0, 0, time.UTC)
	snapshot := Snapshot{
		RequirementID:     "req-1",
		OrderID:           "order-1",
		AssociationStatus: AssociationActive,
		UpdatedAt:         now,
		Order: OrderSnapshot{
			TaskTitle:  "Codrive 对接翻译平台",
			StatusCode: "3",
			DetailURL:  "https://trans-flow.halftrust.xyz/translation-tasks/order-1",
			CreatedAt:  now,
		},
		LinkedAt: &now,
	}
	wantErr := errors.New("stop after requirement update")
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE requirements SET requires_translation = TRUE, updated_at = NOW\(\) WHERE id = \$1 AND deleted_at IS NULL AND requires_translation = FALSE`).
		WithArgs("req-1").
		WillReturnError(wantErr)
	mock.ExpectRollback()

	store := NewStore(db, "trans-flow.halftrust.xyz")
	_, err = store.ApplyTranslationCallbackSnapshot(context.Background(), snapshot)
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplyTranslationCallbackSnapshotCommitsRequirementAndRelation(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	now := time.Date(2026, 9, 2, 8, 0, 0, 0, time.UTC)
	snapshot := Snapshot{
		RequirementID:     "req-1",
		OrderID:           "order-1",
		AssociationStatus: AssociationActive,
		UpdatedAt:         now,
		Order: OrderSnapshot{
			TaskTitle:  "Codrive 对接翻译平台",
			StatusCode: "3",
			DetailURL:  "https://trans-flow.halftrust.xyz/translation-tasks/order-1",
			CreatedAt:  now,
		},
		LinkedAt: &now,
	}
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE requirements SET requires_translation = TRUE, updated_at = NOW\(\) WHERE id = \$1 AND deleted_at IS NULL AND requires_translation = FALSE`).
		WithArgs("req-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	insertArgs := make([]driver.Value, 25)
	for index := range insertArgs {
		insertArgs[index] = sqlmock.AnyArg()
	}
	mock.ExpectExec(`INSERT INTO "requirement_translation_orders"`).
		WithArgs(insertArgs...).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	store := NewStore(db, "trans-flow.halftrust.xyz")
	result, err := store.ApplyTranslationCallbackSnapshot(context.Background(), snapshot)
	if err != nil {
		t.Fatalf("apply callback snapshot: %v", err)
	}
	if result != ApplyCreated {
		t.Fatalf("result = %s, want %s", result, ApplyCreated)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
