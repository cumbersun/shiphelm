package repo

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAbeeDailyQueuedDeliveryStagesThenClaimsAndMarksSent(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailyQueuedDeliveryRepository(db, "prod", "app-1", "")
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", Environment: "prod", AppID: "app-1", ChatID: "oc_one", RunKind: "daily", AttemptCount: 1}
	due := time.Date(2026, 10, 20, 8, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)INSERT INTO lark_abee_daily_summary_send_intents.*ON CONFLICT.*RETURNING`).
		WithArgs(job.ID, job.ChatID, job.ID, "card", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content", "content_hash", "status"}).
			AddRow(job.ID, job.ChatID, job.ID, "card", "8367cd66fdd136bba8ba23f8805bb050dd6289401c8ec3b0be44a3c233eef90d", "PREPARED"))
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*status = 'READY_TO_SEND'.*state_snapshot`).
		WithArgs("[]", due.UTC(), job.ID, "prod", "app-1", "daily", 1).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.Stage(context.Background(), job, "card", []byte("[]"), due); err != nil {
		t.Fatal(err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT j.id::text AS job_id.*j.group_scope = 'auto_requirement'.*status = 'READY_TO_SEND'.*FOR UPDATE OF j SKIP LOCKED`).
		WithArgs("prod", "app-1").
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content"}).AddRow(job.ID, job.ChatID, job.ID, "card"))
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SEND_UNKNOWN'`).WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SEND_UNKNOWN'`).WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	card, err := store.Claim(context.Background())
	if err != nil || card == nil || card.Content != "card" || card.ChatID != job.ChatID {
		t.Fatalf("claim=%+v err=%v", card, err)
	}

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT'`).WithArgs("om_card", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT'`).WithArgs(job.ID, "prod", "app-1", "daily").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.MarkSent(context.Background(), job.ID, "om_card"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyQueuedDeliveryRejectsExpiredClaimWithoutSavingIntent(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailyQueuedDeliveryRepository(db, "prod", "app-1", "")
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", Environment: "prod", AppID: "app-1", ChatID: "oc_one", RunKind: "daily", AttemptCount: 1}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)INSERT INTO lark_abee_daily_summary_send_intents.*RETURNING`).WillReturnRows(
		sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content", "content_hash", "status"}).
			AddRow(job.ID, job.ChatID, job.ID, "card", "8367cd66fdd136bba8ba23f8805bb050dd6289401c8ec3b0be44a3c233eef90d", "PREPARED"))
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*status = 'READY_TO_SEND'`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	if err := store.Stage(context.Background(), job, "card", []byte("[]"), time.Now()); err == nil {
		t.Fatal("expired generation claim must not stage a card")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyQueuedDeliveryChecksOneClickAgeAtSendTime(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailyQueuedDeliveryRepository(db, "prod", "app-1", "", 3)
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT j.id::text AS job_id.*active.bind_source = 'auto'.*MIN\(old.created_at\).*make_interval\(months => \$3\) >= now\(\).*FOR UPDATE OF j SKIP LOCKED`).
		WithArgs("prod", "app-1", 3).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content"}))
	mock.ExpectCommit()
	card, err := store.Claim(context.Background())
	if err != nil || card != nil {
		t.Fatalf("expired one-click chat must not be delivered: card=%+v err=%v", card, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyQueuedDebugDeliveryUsesSameDurableQueue(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailyQueuedDebugDeliveryRepository(db, "app-test", "req5237-delay-20261019-1320")
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000004", Environment: "test", AppID: "app-test", ChatID: "oc_four", RunKind: "debug", DebugRunID: "req5237-delay-20261019-1320", AttemptCount: 1}
	due := time.Date(2026, 10, 19, 13, 45, 0, 0, time.FixedZone("UTC+8", 8*3600))
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)INSERT INTO lark_abee_daily_summary_send_intents.*ON CONFLICT.*RETURNING`).
		WithArgs(job.ID, job.ChatID, job.ID, "card", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content", "content_hash", "status"}).
			AddRow(job.ID, job.ChatID, job.ID, "card", "8367cd66fdd136bba8ba23f8805bb050dd6289401c8ec3b0be44a3c233eef90d", "PREPARED"))
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*run_kind = \$6.*status = 'CLAIMED'`).
		WithArgs("[]", due.UTC(), job.ID, "test", "app-test", "debug", 1).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.Stage(context.Background(), job, "card", []byte("[]"), due); err != nil {
		t.Fatal(err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT j.id::text AS job_id.*j.run_kind = 'debug'.*j.debug_run_id = \$3.*FOR UPDATE OF j SKIP LOCKED`).
		WithArgs("test", "app-test", job.DebugRunID).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content"}).AddRow(job.ID, job.ChatID, job.ID, "card"))
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SEND_UNKNOWN'`).WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SEND_UNKNOWN'`).WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	card, err := store.Claim(context.Background())
	if err != nil || card == nil || card.ChatID != job.ChatID {
		t.Fatalf("claim=%+v err=%v", card, err)
	}

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT'`).WithArgs("om_debug", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT'.*debug_run_id=\$5`).WithArgs(job.ID, "test", "app-test", "debug", job.DebugRunID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.MarkSent(context.Background(), job.ID, "om_debug"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
