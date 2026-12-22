package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMemInbox_AcceptDedupsEventID(t *testing.T) {
	t.Parallel()
	box := newMemLarkDocInbox()
	job := LarkDocEditJob{FileToken: "dox_1", FileType: "docx", EventID: "evt-1"}
	if err := box.accept(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if err := box.accept(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	due, err := box.claimDue(context.Background(), 10)
	if err != nil || len(due) != 1 || due[0].EventID != "evt-1" {
		t.Fatalf("due %+v err=%v", due, err)
	}
	due, err = box.claimDue(context.Background(), 10)
	if err != nil || len(due) != 0 {
		t.Fatalf("second claim %+v err=%v", due, err)
	}
}

func TestMemInbox_RetryThenClaim(t *testing.T) {
	t.Parallel()
	box := newMemLarkDocInbox()
	if err := box.accept(context.Background(), LarkDocEditJob{FileToken: "dox_1", FileType: "docx", EventID: "evt-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := box.claimDue(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if err := box.markRetry(context.Background(), "dox_1", errors.New("429")); err != nil {
		t.Fatal(err)
	}
	due, err := box.claimDue(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("should wait backoff, due=%+v", due)
	}
	box.mu.Lock()
	box.rows["evt-1"].availableAt = time.Now().Add(-time.Second)
	box.mu.Unlock()
	due, err = box.claimDue(context.Background(), 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("after backoff %+v err=%v", due, err)
	}
}

func TestLarkDocDBInbox_AcceptIgnoresConflict(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec(`INSERT INTO lark_doc_event_inbox`).
		WithArgs("evt-1", "dox_1", "docx", larkDocInboxPending).
		WillReturnResult(sqlmock.NewResult(1, 1))
	if err := (larkDocDBInbox{db: db}).Accept("dox_1", "docx", "evt-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
