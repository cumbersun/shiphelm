package logic

import (
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestEnsureSessionItemCreatesSessionWhenDateIsNew(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sql mock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	const topicID = "0d8bf10f-4e9d-4fa7-ae5e-93d484669257"
	const shareDate = "2026-09-25"

	mock.ExpectBegin()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin transaction: %v", tx.Error)
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "id" FROM "vibe_share_sessions" WHERE space_id IS NULL AND share_date=$1 AND archive_status='active' ORDER BY "vibe_share_sessions"."id" LIMIT $2`)).
		WithArgs(shareDate, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(MAX(session_no),0)+1 FROM "vibe_share_sessions" WHERE space_id IS NULL`)).
		WillReturnRows(sqlmock.NewRows([]string{"session_no"}).AddRow(1))
	mock.ExpectExec(`INSERT INTO "vibe_share_sessions"`).
		WithArgs(sqlmock.AnyArg(), 1, shareDate, nil).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(`SELECT "session_id" FROM "vibe_share_session_items" WHERE topic_id=\$1.*`).
		WithArgs(topicID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"session_id"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(MAX(sort_order),0) FROM "vibe_share_session_items" WHERE session_id=$1`)).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"sort_order"}).AddRow(0))
	mock.ExpectExec(`INSERT INTO "vibe_share_session_items"`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectRollback()

	logic := &VibeShareLogic{}
	if err := logic.ensureSessionItem(tx, topicID, shareDate); err != nil {
		t.Fatalf("ensureSessionItem() error = %v", err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback transaction: %v", err)
	}
}
func TestEnsureSessionItemMovesExistingTopicToExistingSession(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sql mock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet SQL expectations: %v", err)
		}
		_ = sqlDB.Close()
	})

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	const topicID = "0d8bf10f-4e9d-4fa7-ae5e-93d484669257"
	const shareDate = "2026-10-09"
	const targetSessionID = "d57b546b-47ac-4684-89e5-a1551d06989b"

	mock.ExpectBegin()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin transaction: %v", tx.Error)
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT "id" FROM "vibe_share_sessions" WHERE space_id IS NULL AND share_date=$1 AND archive_status='active' ORDER BY "vibe_share_sessions"."id" LIMIT $2`)).
		WithArgs(shareDate, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(targetSessionID))
	mock.ExpectQuery(`SELECT "session_id" FROM "vibe_share_session_items" WHERE topic_id=\$1.*`).
		WithArgs(topicID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"session_id"}).AddRow("old-session"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(MAX(sort_order),0) FROM "vibe_share_session_items" WHERE session_id=$1`)).
		WithArgs(targetSessionID).
		WillReturnRows(sqlmock.NewRows([]string{"sort_order"}).AddRow(34))
	mock.ExpectExec(`UPDATE "vibe_share_session_items"`).
		WithArgs(targetSessionID, 35, topicID).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectRollback()

	logic := &VibeShareLogic{}
	if err := logic.ensureSessionItem(tx, topicID, shareDate); err != nil {
		t.Fatalf("ensureSessionItem() error = %v", err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback transaction: %v", err)
	}
}
