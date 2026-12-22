package logic

import (
	"database/sql"
	"database/sql/driver"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/sqladapter"
)

func newWebhookUsersModelSQLMock(t *testing.T) (model.UsersModel, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	return model.NewUsersModel(sqladapter.ModelConnFromDB(db)), mock, func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("users sql expectations: %v", err)
		}
		_ = db.Close()
	}
}

func expectWebhookUsersByKeys(mock sqlmock.Sqlmock, keys []string, users ...*model.Users) {
	rows := sqlmock.NewRows([]string{
		"id",
		"user_key",
		"username",
		"avatar_url",
		"department",
		"status",
		"last_login_at",
		"created_at",
		"updated_at",
		"created_by",
		"updated_by",
		"deleted_at",
		"extra",
	})
	now := time.Unix(1800000000, 0).UTC()
	for _, user := range users {
		rows.AddRow(
			user.Id,
			user.UserKey,
			user.Username,
			sql.NullString{},
			sql.NullString{},
			firstNonEmpty(user.Status, "active"),
			sql.NullTime{},
			now,
			now,
			sql.NullString{},
			sql.NullString{},
			sql.NullTime{},
			user.Extra,
		)
	}
	args := make([]driver.Value, 0, len(keys))
	for _, key := range keys {
		args = append(args, key)
	}
	mock.ExpectQuery(`select .* from .*users.*where`).
		WithArgs(args...).
		WillReturnRows(rows)
}
