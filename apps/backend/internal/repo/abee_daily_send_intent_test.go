package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeDailyPublishedCardIsScopedToYesterdayAndSentDailyJob(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySendIntentRepository(db)
	day := time.Date(2026, 9, 29, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	mock.ExpectQuery(`(?s)SELECT i.content.*FROM lark_abee_daily_summary_send_intents i.*JOIN lark_abee_daily_summary_jobs j.*i.status = 'SENT'.*j.run_kind = 'daily'.*j.environment = \$1.*j.app_id = \$2.*j.chat_id = \$3.*j.local_date = \$4::date`).
		WithArgs("test", "cli_abee", "oc_group", "2026-09-29").
		WillReturnRows(sqlmock.NewRows([]string{"content"}).AddRow(`{"card":"published"}`))
	card, found, err := store.PublishedCard(context.Background(), "test", "cli_abee", "oc_group", day)
	if err != nil || !found || card != `{"card":"published"}` {
		t.Fatalf("PublishedCard = %q, %v, %v", card, found, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyPublishedCardsListsOnlySentDailyRowsInGroupAndRange(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySendIntentRepository{db: db}
	mock.ExpectQuery(`(?s)SELECT j.local_date, j.run_kind, j.window_start, j.window_end, i.content, i.message_id.*j.run_kind = 'daily' OR .*j.run_kind = 'debug'.*i.status = 'SENT'.*j.environment = \$2.*j.app_id = \$3.*j.chat_id = \$4.*j.local_date >= \$5::date.*j.local_date <= \$6::date.*ORDER BY i.sent_at DESC NULLS LAST, i.message_id DESC`).
		WithArgs("test", "test", "cli_abee", "oc_group", "2026-09-28", "2026-10-04").
		WillReturnRows(sqlmock.NewRows([]string{"local_date", "run_kind", "window_start", "window_end", "content", "message_id"}).AddRow(time.Date(2026, 9, 29, 0, 0, 0, 0, time.UTC), "daily", time.Date(2026, 9, 29, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), `{"header":{"title":{"content":"09-29"}},"elements":[{"tag":"div","text":{"content":"日报正文"}}]}`, "om_1"))
	rows, err := store.PublishedCards(context.Background(), "test", "cli_abee", "oc_group", "2026-09-28", "2026-10-04", nil)
	if err != nil || len(rows) != 1 || rows[0].RunKind != "daily" || rows[0].MessageID != "om_1" || rows[0].LocalDate != "2026-09-29" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyPublishedCardsIncludeSentTestWindowsWithExactRange(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySendIntentRepository{db: db}
	start := time.Date(2026, 10, 10, 0, 25, 0, 0, time.FixedZone("UTC+8", 8*3600))
	end := start.Add(5 * time.Minute)
	mock.ExpectQuery(`(?s)SELECT j.local_date, j.run_kind, j.window_start, j.window_end, i.content, i.message_id.*j.run_kind = 'daily' OR .*j.run_kind = 'debug'.*i.status = 'SENT'.*ORDER BY i.sent_at DESC NULLS LAST, i.message_id DESC`).
		WithArgs("test", "test", "cli_abee", "oc_group", "2026-10-10", "2026-10-10").
		WillReturnRows(sqlmock.NewRows([]string{"local_date", "run_kind", "window_start", "window_end", "content", "message_id"}).
			AddRow(start, "debug", start, end, `{"header":{"title":{"content":"讨论总结"}}}`, "om_debug"))
	rows, err := store.PublishedCards(context.Background(), "test", "cli_abee", "oc_group", "2026-10-10", "2026-10-10", nil)
	if err != nil || len(rows) != 1 || rows[0].RunKind != "debug" || rows[0].MessageID != "om_debug" || !rows[0].WindowStart.Equal(start) || !rows[0].WindowEnd.Equal(end) {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyPublishedCardsFilterExactTimeRange(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySendIntentRepository{db: db}
	start := time.Date(2026, 10, 11, 10, 40, 0, 0, time.FixedZone("UTC+8", 8*3600))
	exact := &AbeeDailyTimeRange{Start: start, End: start.Add(15 * time.Minute)}
	mock.ExpectQuery(`(?s)SELECT j.local_date.*j.window_start >= \$7 AND j.window_end <= \$8.*ORDER BY`).
		WithArgs("test", "test", "cli_abee", "oc_group", "2026-10-11", "2026-10-11", exact.Start, exact.End).
		WillReturnRows(sqlmock.NewRows([]string{"local_date", "run_kind", "window_start", "window_end", "content", "message_id"}).
			AddRow(start, "debug", start, start.Add(5*time.Minute), `{"header":{"title":{"content":"短窗"}}}`, "om_one"))
	rows, err := store.PublishedCards(context.Background(), "test", "cli_abee", "oc_group", "2026-10-11", "2026-10-11", exact)
	if err != nil || len(rows) != 1 || rows[0].MessageID != "om_one" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyProcessingOutcomesAreScopedAndAggregated(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySendIntentRepository{db: db}
	before := time.Date(2026, 10, 11, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	start := before.Add(-10 * time.Minute)
	mock.ExpectQuery(`(?s)SELECT local_date, run_kind, min\(window_start\).*FROM lark_abee_daily_summary_jobs.*run_kind = 'daily' OR .*run_kind = 'debug'.*environment = \$2 AND app_id = \$3 AND chat_id = \$4.*window_end <= \$7.*status <> 'SENT'.*GROUP BY`).
		WithArgs("test", "test", "cli_abee", "oc_group", "2026-10-11", "2026-10-11", before).
		WillReturnRows(sqlmock.NewRows([]string{"local_date", "run_kind", "window_start", "window_end", "status", "reason", "count"}).
			AddRow(start, "debug", start, start.Add(5*time.Minute), "NO_CHANGE", AbeeDailyAgentSkipped, 2))
	rows, err := store.ProcessingOutcomes(context.Background(), "test", "cli_abee", "oc_group", "2026-10-11", "2026-10-11", before, nil)
	if err != nil || len(rows) != 1 || rows[0].Count != 2 || rows[0].Reason != AbeeDailyAgentSkipped {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyExactTimeReadReturnsIndividualProcessingWindows(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySendIntentRepository{db: db}
	start := time.Date(2026, 10, 11, 10, 40, 0, 0, time.FixedZone("UTC+8", 8*3600))
	exact := &AbeeDailyTimeRange{Start: start, End: start.Add(15 * time.Minute)}
	before := start.Add(time.Hour)
	mock.ExpectQuery(`(?s)SELECT local_date, run_kind, window_start, window_end,.*1 AS count.*FROM lark_abee_daily_summary_jobs.*window_start >= \$8 AND window_end <= \$9.*ORDER BY`).
		WithArgs("test", "test", "cli_abee", "oc_group", "2026-10-11", "2026-10-11", before, exact.Start, exact.End).
		WillReturnRows(sqlmock.NewRows([]string{"local_date", "run_kind", "window_start", "window_end", "status", "reason", "count"}).
			AddRow(start, "debug", start, start.Add(5*time.Minute), "NO_CHANGE", AbeeDailyNoMessages, 1).
			AddRow(start, "debug", start.Add(10*time.Minute), start.Add(15*time.Minute), "NO_CHANGE", AbeeDailyAgentSkipped, 1))
	rows, err := store.ProcessingOutcomes(context.Background(), "test", "cli_abee", "oc_group", "2026-10-11", "2026-10-11", before, exact)
	if err != nil || len(rows) != 2 || rows[0].Count != 1 || rows[1].Reason != AbeeDailyAgentSkipped || !rows[1].WindowStart.Equal(start.Add(10*time.Minute)) {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyPublishedCardRejectsMissingScope(t *testing.T) {
	_, _, err := NewAbeeDailySendIntentRepository(nil).PublishedCard(context.Background(), "", "app", "chat", time.Now())
	if err == nil {
		t.Fatal("missing scope accepted")
	}
}

func TestAbeeDailySendIntentPersistsStablePayloadBeforeSend(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySendIntentRepository(db)
	content := `{"card":"day summary"}`
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	mock.ExpectQuery(`(?s)INSERT INTO lark_abee_daily_summary_send_intents.*ON CONFLICT \(job_id\) DO UPDATE.*RETURNING`).
		WithArgs("00000000-0000-0000-0000-000000000001", "oc_group", "intent-1", content, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"job_id", "chat_id", "intent_id", "content", "content_hash", "status", "message_id"}).
			AddRow("00000000-0000-0000-0000-000000000001", "oc_group", "intent-1", content, hash, "PREPARED", ""))
	got, err := store.Prepare(context.Background(), AbeeDailySendIntent{JobID: "00000000-0000-0000-0000-000000000001", ChatID: "oc_group", IntentID: "intent-1", Content: content})
	if err != nil || got.Status != "PREPARED" || got.IntentID != "intent-1" || got.Content != content {
		t.Fatalf("intent=%+v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySendIntentTracksUnknownThenConfirmedSend(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySendIntentRepository(db)
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_send_intents SET status = 'SEND_UNKNOWN'.*status = 'PREPARED'`).
		WithArgs("00000000-0000-0000-0000-000000000001").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.MarkUnknown(context.Background(), "00000000-0000-0000-0000-000000000001"); err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT'.*status IN \('PREPARED', 'SEND_UNKNOWN'\)`).
		WithArgs("om_sent", "00000000-0000-0000-0000-000000000001").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.MarkSent(context.Background(), "00000000-0000-0000-0000-000000000001", "om_sent"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func newAbeeDailySendIntentTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		sqlDB.Close()
		t.Fatal(err)
	}
	return db, mock, func() { _ = sqlDB.Close() }
}
