package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeDailyMessageIndexOnlyPersistsEligibleAutoRequirementGroup(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyMessageIndex(db)
	created := time.Date(2026, 9, 30, 1, 2, 3, 0, time.UTC)
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_message_index.*SELECT.*FROM lark_chat_bindings.*object_type = 'requirement'.*bind_source = 'auto'.*deleted_at IS NULL.*ON CONFLICT`).
		WithArgs("test", "app-1", "oc_group", "om_message", "ou_sender", created, "oc_group").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.Observe(context.Background(), "test", "app-1", "oc_group", "om_message", "ou_sender", created); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyMessageIndexIgnoresUnboundGroup(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_message_index.*FROM lark_chat_bindings.*bind_source = 'auto'.*ON CONFLICT`).
		WithArgs("test", "app-1", "oc_other", "om_message", "ou_sender", sqlmock.AnyArg(), "oc_other").
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := NewAbeeDailyMessageIndex(db).Observe(context.Background(), "test", "app-1", "oc_other", "om_message", "ou_sender", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyMessageIndexSchemaKeepsCoordinatesOnly(t *testing.T) {
	data, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_message_index.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema := string(data)
	for _, column := range []string{"environment", "app_id", "chat_id", "message_id", "sender_open_id", "created_at"} {
		if !strings.Contains(schema, column) {
			t.Fatalf("missing column %s", column)
		}
	}
	if strings.Contains(schema, "body_content") || strings.Contains(schema, "access_token") {
		t.Fatal("message index must not persist message bodies or tokens")
	}
}

func TestAbeeDailyRecallIndexOnlyPersistsEligibleAutoRequirementGroup(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	recalled := time.Date(2026, 9, 30, 1, 2, 3, 0, time.UTC)
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_message_events.*SELECT.*'recalled'.*FROM lark_chat_bindings.*bind_source = 'auto'.*ON CONFLICT`).
		WithArgs("test", "app-1", "oc_group", "om_message", recalled, "oc_group").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := NewAbeeDailyMessageIndex(db).ObserveRecall(context.Background(), "test", "app-1", "oc_group", "om_message", recalled); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
