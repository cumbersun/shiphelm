package repo

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackRepositoryWritesRequireRealTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := NewFeedbackRepository(gdb)
	ctx := context.Background()
	if err := r.Create(ctx, &FeedbackTicketRecord{}); !errors.Is(err, ErrFeedbackTransactionRequired) {
		t.Fatalf("unbound write: %v", err)
	}
	if _, err := r.Lock(ctx, "ticket"); !errors.Is(err, ErrFeedbackTransactionRequired) {
		t.Fatalf("unbound lock: %v", err)
	}
	if err := r.AppendReceipt(ctx, FeedbackReceiptInput{}); !errors.Is(err, ErrFeedbackTransactionRequired) {
		t.Fatalf("unbound audit: %v", err)
	}
	if err := r.CreateLink(ctx, &FeedbackLinkRecord{}); !errors.Is(err, ErrFeedbackTransactionRequired) {
		t.Fatalf("unbound link: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackReceiptIsActorScopedAndNoExpiration(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "audit_logs" WHERE resource_type = $1 AND actor_id = $2 AND context ->> 'recordKind' = $3 AND context ->> 'idempotencyKey' = $4`)+`.*`).
		WithArgs("FEEDBACK", "actor", "feedback_mutation", "key", 1).
		WillReturnRows(sqlmock.NewRows([]string{"resource_id", "context"}).AddRow("ticket", `{"recordKind":"feedback_mutation","schemaVersion":1,"idempotencyKey":"key","requestFingerprint":"hash","receipt":{"feedbackId":"ticket","operationId":"op","httpStatus":201}}`))
	receipt, err := NewFeedbackRepository(gdb).FindReceipt(context.Background(), "actor", "key")
	if err != nil || receipt == nil || receipt.Receipt.FeedbackID != "ticket" || receipt.RequestFingerprint != "hash" {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackLinkRejectsInvalidTargetsBeforeDatabaseWrite(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	requirementID, bugID, empty := "requirement", "bug", ""
	mock.ExpectBegin()
	mock.ExpectCommit()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		r := NewFeedbackRepository(tx)
		for _, row := range []*FeedbackLinkRecord{
			nil,
			{FeedbackID: "feedback", CreatedBy: "actor", Source: "created"},
			{FeedbackID: "feedback", CreatedBy: "actor", Source: "created", RequirementID: &requirementID, BugID: &bugID},
			{FeedbackID: "feedback", CreatedBy: "actor", Source: "created", RequirementID: &empty},
			{FeedbackID: "feedback", CreatedBy: "actor", Source: "unknown", RequirementID: &requirementID},
			{FeedbackID: "feedback", Source: "created", RequirementID: &requirementID},
			{CreatedBy: "actor", Source: "created", RequirementID: &requirementID},
			{FeedbackID: "feedback", CreatedBy: "actor", Source: "created", RequirementID: &requirementID, DeletedBy: &bugID},
		} {
			if err := r.CreateLink(context.Background(), row); err == nil {
				t.Fatalf("invalid link accepted: %+v", row)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
