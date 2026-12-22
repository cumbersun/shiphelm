package review

import (
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRequirementInfoReviewConfirmationAuditCastsActorIDToUUID(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	confirmedAt := time.Date(2026, 8, 17, 12, 0, 0, 0, time.UTC)
	expectedSQL := `
		INSERT INTO audit_logs (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at)
		VALUES ('REQUIREMENT', $1, 'REQUIREMENT_INFO_REVIEW_CONFIRMED', NULLIF($2, '')::uuid, NULLIF($3, ''), NULL, $4::jsonb, $5::jsonb, $6)
	`
	mock.ExpectExec(regexp.QuoteMeta(expectedSQL)).
		WithArgs("requirement-1", "11111111-1111-4111-8111-111111111111", "Reviewer", `{}`, `{}`, confirmedAt).
		WillReturnResult(sqlmock.NewResult(0, 1))

	result := db.Exec(
		insertRequirementInfoReviewConfirmationAuditSQL,
		"requirement-1",
		"11111111-1111-4111-8111-111111111111",
		"Reviewer",
		`{}`,
		`{}`,
		confirmedAt,
	)
	if result.Error != nil {
		t.Fatal(result.Error)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
