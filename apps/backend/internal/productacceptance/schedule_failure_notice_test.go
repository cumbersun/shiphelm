package productacceptance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestScheduleFailureNoticeUsesConfiguredRecipientWithoutTrackingTables(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(db)
	scope := AlertScope{Environment: "production", PolicyKey: "weekly-v1", AlertRecipientUserKey: "Hankin-BE"}
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	var ids []string
	sender := testAlertSender(func(ctx context.Context, n AlertNotice) (string, error) {
		if n.RecipientID != "hankin-id" || !n.HasActive || n.ScheduledAt != at || len(n.Details) != 1 || n.Details[0].ReasonCode != "establishment_failed" {
			t.Fatalf("wrong failure notice: %+v", n)
		}
		ids = append(ids, n.ID)
		return "message", nil
	})
	for i := 0; i < 2; i++ {
		mock.ExpectQuery(`SELECT id::text FROM users WHERE user_key=`).WithArgs("Hankin-BE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("hankin-id"))
		if err := store.NotifyScheduleFailure(context.Background(), scope, at, "establishment_failed", sender); err != nil {
			t.Fatal(err)
		}
	}
	if len(ids) != 2 || ids[0] == "" || ids[0] != ids[1] {
		t.Fatal("failure notice identity changed on retry", ids)
	}
	unavailable := errors.New("recipient lookup unavailable")
	mock.ExpectQuery(`SELECT id::text FROM users WHERE user_key=`).WithArgs("Hankin-BE").WillReturnError(unavailable)
	if err := store.NotifyScheduleFailure(context.Background(), scope, at, "worker_busy", sender); !errors.Is(err, unavailable) {
		t.Fatal("lookup error suppressed", err)
	}

	providerFailure := errors.New("notice provider unavailable")
	mock.ExpectQuery(`SELECT id::text FROM users WHERE user_key=`).WithArgs("Hankin-BE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("hankin-id"))
	if err := store.NotifyScheduleFailure(context.Background(), scope, at, "timer_late", testAlertSender(func(context.Context, AlertNotice) (string, error) { return "", providerFailure })); !errors.Is(err, providerFailure) {
		t.Fatal("provider error suppressed", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
