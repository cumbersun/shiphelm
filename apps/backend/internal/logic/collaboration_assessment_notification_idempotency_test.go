package logic

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newCollaborationNotificationClaimDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		sqlDB.Close()
		t.Fatal(err)
	}
	return db, mock, func() { _ = sqlDB.Close() }
}

func TestClaimCollaborationAssessmentNotificationIsAtomicAndIdempotent(t *testing.T) {
	db, mock, cleanup := newCollaborationNotificationClaimDB(t)
	defer cleanup()

	insertPattern := `INSERT INTO collaboration_assessment_notification_tasks\s+\(unit_id, cycle_id, round_id, recipient_user_id, recipient_receive_id, recipient_receive_id_type, message_payload\)\s+VALUES \(\$1, \$2, \$3, \$4, \$5, \$6, \$7::jsonb\)\s+ON CONFLICT \(unit_id, cycle_id, round_id, recipient_user_id\) DO NOTHING\s+RETURNING id`
	mock.ExpectQuery(insertPattern).
		WithArgs("unit-1", "cycle-1", "round-1", "user-1", "lark-user-1", "user_id", `{"title":"ready"}`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("claim-1"))
	claimID, err := claimCollaborationAssessmentNotification(context.Background(), db, "unit-1", "cycle-1", "round-1", "user-1", "lark-user-1", "user_id", []byte(`{"title":"ready"}`))
	if err != nil || claimID != "claim-1" {
		t.Fatalf("first claim=(%q,%v), want claim-1,nil", claimID, err)
	}

	mock.ExpectQuery(insertPattern).
		WithArgs("unit-1", "cycle-1", "round-1", "user-1", "lark-user-1", "user_id", `{"title":"ready"}`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	duplicateID, err := claimCollaborationAssessmentNotification(context.Background(), db, "unit-1", "cycle-1", "round-1", "user-1", "lark-user-1", "user_id", []byte(`{"title":"ready"}`))
	if err != nil || duplicateID != "" {
		t.Fatalf("duplicate claim=(%q,%v), want empty,nil", duplicateID, err)
	}

	mock.ExpectExec(`UPDATE collaboration_assessment_notification_tasks SET status = \$1, sent_at = \$2, last_error = \$3, updated_at = NOW\(\) WHERE id = \$4`).
		WithArgs("sent", sqlmock.AnyArg(), "", "claim-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	finishCollaborationAssessmentNotification(context.Background(), db, "claim-1", nil)

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
