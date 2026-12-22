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

func TestAbeeDailySummaryCreatorMustBeUnambiguous(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	mock.ExpectQuery(`(?s)SELECT DISTINCT.*FROM lark_chat_bindings.*bind_source = 'auto'.*`).WithArgs("oc_one").WillReturnRows(
		sqlmock.NewRows([]string{"user_id", "user_key"}).AddRow("creator-1", "jory-ai"))
	userID, userKey, err := store.CreatorForChat(context.Background(), "oc_one")
	if err != nil || userID != "creator-1" || userKey != "jory-ai" {
		t.Fatalf("creator=(%q,%q) err=%v", userID, userKey, err)
	}
	mock.ExpectQuery(`(?s)SELECT DISTINCT.*FROM lark_chat_bindings.*bind_source = 'auto'.*`).WithArgs("oc_ambiguous").WillReturnRows(
		sqlmock.NewRows([]string{"user_id", "user_key"}).AddRow("creator-1", "jory-ai").AddRow("creator-2", "other"))
	if _, _, err := store.CreatorForChat(context.Background(), "oc_ambiguous"); err == nil {
		t.Fatal("two binding creators must not be collapsed into one identity")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryDebugCreatorIsExactUserKey(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	mock.ExpectQuery(`(?s)SELECT.*FROM users.*lower\(btrim\(user_key\)\).*`).WithArgs("jory-ai").WillReturnRows(
		sqlmock.NewRows([]string{"user_id", "user_key"}).AddRow("creator-1", "jory-ai"))
	userID, userKey, err := store.UserForKey(context.Background(), "jory-ai")
	if err != nil || userID != "creator-1" || userKey != "jory-ai" {
		t.Fatalf("creator=(%q,%q) err=%v", userID, userKey, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryEnqueueAndClaim(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepository(db)
	day := time.Date(2026, 9, 29, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	job := AbeeDailySummaryJob{
		Environment: "test", AppID: "app-test", ChatID: "chat-1", LocalDate: day,
		RunKind: "daily", WindowStart: day, WindowEnd: day.Add(24 * time.Hour),
	}
	mock.ExpectQuery(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*ON CONFLICT.*DO NOTHING RETURNING id`).
		WithArgs(job.Environment, job.AppID, job.ChatID, "2026-09-29", job.RunKind, job.DebugRunID,
			job.WindowStart.UTC(), job.WindowEnd.UTC()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("job-1"))
	created, err := store.Enqueue(context.Background(), job)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}

	mock.ExpectQuery(`(?s)WITH exhausted AS \(.*status = 'FAILED_FINAL'.*group_scope = 'auto_requirement'.*\), candidates AS \(.*status IN \('PENDING', 'RETRYABLE', 'INCOMPLETE'\).*attempt_count - interruption_count < 4.*group_scope = 'auto_requirement'.*FOR UPDATE SKIP LOCKED.*UPDATE lark_abee_daily_summary_jobs.*RETURNING`).
		WithArgs(10, 90).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end", "attempt_count"}).
			AddRow("job-1", "test", "app-test", "chat-1", day, "daily", "", day, day.Add(24*time.Hour), 1))
	claimed, err := store.Claim(context.Background(), 10, 90)
	if err != nil || len(claimed) != 1 || claimed[0].ID != "job-1" || claimed[0].AttemptCount != 1 {
		t.Fatalf("claimed=%+v err=%v", claimed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryClaimsOnlyNamedDebugRun(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySummaryJobRepository{db: db}
	mock.ExpectQuery(`(?s)WITH exhausted AS .*run_kind = 'debug' AND debug_run_id = \$1.*candidates AS .*run_kind = 'debug' AND debug_run_id = \$2.*FOR UPDATE SKIP LOCKED.*UPDATE lark_abee_daily_summary_jobs`).
		WithArgs("run-1", "run-1", 1, 300).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end"}))
	if _, err := store.ClaimDebug(context.Background(), "run-1", 1, 300); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryClaimsRetryableRunsByPrefix(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySummaryJobRepository{db: db}
	mock.ExpectQuery(`(?s)WITH exhausted AS .*run_kind = 'debug' AND \(debug_run_id = \$1 OR left\(debug_run_id, length\(\$2\) \+ 1\) = \$3 \|\| '-'\).*candidates AS .*run_kind = 'debug' AND \(debug_run_id = \$4 OR left\(debug_run_id, length\(\$5\) \+ 1\) = \$6 \|\| '-'\).*FOR UPDATE SKIP LOCKED.*UPDATE lark_abee_daily_summary_jobs`).
		WithArgs("req5237-e2e", "req5237-e2e", "req5237-e2e", "req5237-e2e", "req5237-e2e", "req5237-e2e", 5, 900).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end"}))
	if _, err := store.ClaimDebugPrefix(context.Background(), "req5237-e2e", 5, 900); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyDebugPublicationDoesNotAdvanceDailySnapshot(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySummaryJobRepository{db: db}
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", AttemptCount: 1, RunKind: "debug"}
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs SET status = 'NO_CHANGE'.*run_kind = 'debug'.*status = 'CLAIMED'`).
		WithArgs(job.ID, job.AttemptCount).WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err := store.FinishDebugNoChange(context.Background(), job)
	if err != nil || !updated {
		t.Fatalf("debug no-change updated=%v err=%v", updated, err)
	}

	mock.ExpectBegin()
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT'.*job_id = \$2::uuid`).
		WithArgs("om_debug", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs SET status = 'SENT'.*run_kind = 'debug'.*status = 'CLAIMED'`).
		WithArgs(job.ID, job.AttemptCount).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.MarkDebugSent(context.Background(), job, "om_debug"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryEnqueuesOnlyAutoRequirementChats(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepository(db)
	day := time.Date(2026, 9, 29, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*SELECT \$1, \$2, b\.chat_id.*b\.object_type = 'requirement'.*b\.bind_source = 'auto'.*b\.deleted_at IS NULL.*HAVING date_trunc\('day', MIN\(b.created_at\) AT TIME ZONE 'Asia/Shanghai'\).*<= \$6.*ON CONFLICT DO NOTHING`).
		WithArgs("test", "abee-app", "2026-09-29", day.UTC(), day.Add(24*time.Hour).UTC(), day.UTC()).
		WillReturnResult(sqlmock.NewResult(0, 2))
	count, err := store.EnqueueEligibleDailyChats(context.Background(), "test", "abee-app", day, day, day.Add(24*time.Hour))
	if err != nil || count != 2 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyFormalTestScopeRestrictsEnqueueAndClaim(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepositoryForChat(db, "test", "abee-app", "oc_target")
	day := time.Date(2026, 10, 11, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	if _, err := store.EnqueueEligibleDailyChats(context.Background(), "prod", "abee-app", day, day, day.Add(24*time.Hour)); err == nil {
		t.Fatal("scope mismatch should fail before SQL")
	}
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*b\.chat_id = \$6.*HAVING .*<= \$7.*ON CONFLICT`).
		WithArgs("test", "abee-app", "2026-10-11", day.UTC(), day.Add(24*time.Hour).UTC(), "oc_target", day.UTC()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if count, err := store.EnqueueEligibleDailyChats(context.Background(), "test", "abee-app", day, day, day.Add(24*time.Hour)); err != nil || count != 1 {
		t.Fatalf("scoped enqueue count=%d err=%v", count, err)
	}
	mock.ExpectQuery(`(?s)WITH exhausted AS .*chat_id = \$3 AND run_kind = 'daily'.*candidates AS .*chat_id = \$6 AND run_kind = 'daily'.*FOR UPDATE SKIP LOCKED`).
		WithArgs("test", "abee-app", "oc_target", "test", "abee-app", "oc_target", 1, 300).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end", "status", "phase", "attempt_count", "locked_until", "last_error_code"}))
	if _, err := store.Claim(context.Background(), 1, 300); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyFormalAllAutoScopeClaimsOnlyItsDailyJobs(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepositoryForChat(db, "test", "abee-app", "")
	day := time.Date(2026, 10, 12, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	if _, err := store.EnqueueEligibleDailyChats(context.Background(), "prod", "abee-app", day, day, day.Add(24*time.Hour)); err == nil {
		t.Fatal("all-auto scope must reject another environment")
	}
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*b\.bind_source = 'auto'.*HAVING .*<= \$6.*ON CONFLICT`).
		WithArgs("test", "abee-app", "2026-10-12", day.UTC(), day.Add(24*time.Hour).UTC(), day.UTC()).
		WillReturnResult(sqlmock.NewResult(0, 2))
	if count, err := store.EnqueueEligibleDailyChats(context.Background(), "test", "abee-app", day, day, day.Add(24*time.Hour)); err != nil || count != 2 {
		t.Fatalf("all-auto enqueue count=%d err=%v", count, err)
	}
	mock.ExpectQuery(`(?s)WITH exhausted AS .*environment = \$1 AND lark_abee_daily_summary_jobs\.app_id = \$2 AND run_kind = 'daily'.*candidates AS .*environment = \$3 AND lark_abee_daily_summary_jobs\.app_id = \$4 AND run_kind = 'daily'.*NOT EXISTS \(.*related\.chat_id = lark_abee_daily_summary_jobs\.chat_id.*related\.group_scope = 'auto_requirement'.*related\.status = 'CLAIMED'.*related\.window_start < lark_abee_daily_summary_jobs\.window_start.*FOR UPDATE SKIP LOCKED`).
		WithArgs("test", "abee-app", "test", "abee-app", 1, 300).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end", "status", "phase", "attempt_count", "locked_until", "last_error_code"}))
	if _, err := store.Claim(context.Background(), 1, 300); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyAutoChatAgeLimitsEnqueueAndCancelsOldPendingCards(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepositoryForChat(db, "prod", "app-1", "", 3)
	day := time.Date(2026, 10, 19, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*MIN\(old.created_at\).*make_interval\(months => \$7\) >= now\(\).*ON CONFLICT`).
		WithArgs("prod", "app-1", "2026-10-19", day.UTC(), day.Add(24*time.Hour).UTC(), day.UTC(), 3).
		WillReturnResult(sqlmock.NewResult(0, 2))
	count, err := store.EnqueueEligibleDailyChats(context.Background(), "prod", "app-1", day, day, day.Add(24*time.Hour))
	if err != nil || count != 2 {
		t.Fatalf("new auto chats queued=%d err=%v", count, err)
	}
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs AS jobs.*status IN \('PENDING', 'RETRYABLE', 'INCOMPLETE', 'CLAIMED', 'READY_TO_SEND'\).*bind_source = 'auto'.*make_interval\(months => \$3\) < now\(\)`).
		WithArgs("prod", "app-1", 3).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.CancelExpiredDailyJobs(context.Background(), "prod", "app-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryClaimWaitsForCompleteThreadCoverage(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepository(db)
	mock.ExpectQuery(`(?s)WITH exhausted AS .*candidates AS \(.*AND \(run_kind = 'debug' OR EXISTS .*lark_abee_daily_thread_coverage.*covered_until >= lark_abee_daily_summary_jobs\.window_start.*date_trunc\('day', MIN\(binding\.created_at\) AT TIME ZONE 'Asia/Shanghai'\).*FOR UPDATE SKIP LOCKED.*UPDATE lark_abee_daily_summary_jobs`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end", "status", "phase", "attempt_count", "locked_until", "last_error_code"}))
	if _, err := store.Claim(context.Background(), 1, 300); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryFencesStaleAttempts(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepository(db)
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", AttemptCount: 2, Phase: "GENERATING"}
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*WHERE id = \$2::uuid AND status = 'CLAIMED' AND attempt_count = \$3 AND locked_until > now\(\)`).
		WithArgs("VERIFYING", job.ID, job.AttemptCount).
		WillReturnResult(sqlmock.NewResult(0, 0))
	updated, err := store.SetPhase(context.Background(), job, "VERIFYING")
	if err != nil || updated {
		t.Fatalf("updated=%v err=%v", updated, err)
	}
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*WHERE id = \$2::uuid AND status = 'CLAIMED' AND attempt_count = \$3 AND locked_until > now\(\)`).
		WithArgs(120, job.ID, job.AttemptCount).
		WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err = store.ExtendLease(context.Background(), job, 120)
	if err != nil || !updated {
		t.Fatalf("extended=%v err=%v", updated, err)
	}
	retryAt := time.Date(2026, 9, 30, 2, 0, 0, 0, time.UTC)
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*WHERE id = \$5::uuid AND status = 'CLAIMED' AND attempt_count = \$6 AND locked_until > now\(\)`).
		WithArgs("RETRYABLE", "RETRYABLE", retryAt, "LLM_TIMEOUT", job.ID, job.AttemptCount).
		WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err = store.Finish(context.Background(), job, "RETRYABLE", retryAt, "LLM_TIMEOUT")
	if err != nil || !updated {
		t.Fatalf("finished=%v err=%v", updated, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryMakesFourthFailedAttemptFinal(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailySummaryJobRepository(db)
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000004", AttemptCount: 4, Phase: "GENERATING"}
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*WHERE id = \$5::uuid AND status = 'CLAIMED' AND attempt_count = \$6 AND locked_until > now\(\)`).
		WithArgs("FAILED_FINAL", "FAILED_FINAL", sqlmock.AnyArg(), "LARK_PAGE_FAILED", job.ID, job.AttemptCount).
		WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err := store.Finish(context.Background(), job, "INCOMPLETE", time.Time{}, "LARK_PAGE_FAILED")
	if err != nil || !updated {
		t.Fatalf("finished=%v err=%v", updated, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySummaryJobRepositoryRejectsInvalidJobAndClaimBounds(t *testing.T) {
	store := NewAbeeDailySummaryJobRepository(nil)
	if _, err := store.Enqueue(context.Background(), AbeeDailySummaryJob{}); err == nil {
		t.Fatal("expected invalid job error")
	}
	if _, err := store.Claim(context.Background(), 0, 90); err == nil {
		t.Fatal("expected invalid claim limit error")
	}
	if err := validateAbeeDailySummaryJob(AbeeDailySummaryJob{
		Environment: "test", AppID: "app", ChatID: "chat", LocalDate: time.Now(),
		RunKind: "daily", WindowStart: time.Now(), WindowEnd: time.Now().Add(-time.Second),
	}); err == nil {
		t.Fatal("expected invalid window error")
	}
	if validAbeeDailySummaryErrorCode("token=secret") || validAbeeDailySummaryErrorCode(strings.Repeat("A", 65)) {
		t.Fatal("sensitive or oversized error text must not be persisted as an error code")
	}
}

func TestAbeeDailySummaryDueIndexIncludesIncompleteJobs(t *testing.T) {
	contents, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_summary_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(contents)
	if !strings.Contains(sql, "WHERE status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE')") {
		t.Fatal("due index must cover incomplete jobs eligible for retry")
	}
	if !strings.Contains(sql, "CHECK (attempt_count >= 0 AND attempt_count <= 4)") {
		t.Fatal("job attempt count must be bounded to initial attempt plus three retries")
	}
	if !strings.Contains(sql, "WHERE status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND attempt_count < 4") {
		t.Fatal("due index must exclude jobs past the maximum attempt count")
	}
}

func TestAbeeDailyStateAdvancesOnlyAfterConfirmedTerminalOutcome(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	day := time.Date(2026, 9, 29, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", AttemptCount: 1, Phase: "GENERATING", RunKind: "daily", LocalDate: day}
	snapshot := []byte(`[{"key":"k","title":"title","summary":"summary","change":"new"}]`)
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs.*status = 'NO_CHANGE'.*state_snapshot = \$1::jsonb.*no_publish_reason = \$2.*status = 'CLAIMED'.*attempt_count = \$4`).
		WithArgs(string(snapshot), AbeeDailyAgentSkipped, job.ID, job.AttemptCount).WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err := store.FinishNoChangeWithSnapshot(context.Background(), job, snapshot, AbeeDailyAgentSkipped)
	if err != nil || !updated {
		t.Fatalf("quiet finish updated=%v err=%v", updated, err)
	}

	mock.ExpectBegin()
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT'.*job_id = \$2::uuid`).
		WithArgs("om_sent", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs SET status = 'SENT'.*state_snapshot = \$1::jsonb.*status = 'CLAIMED'.*attempt_count = \$3`).
		WithArgs(string(snapshot), job.ID, job.AttemptCount).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.MarkSentWithSnapshot(context.Background(), job, "om_sent", snapshot); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyLatestPublishedItemsIsGroupAndDayScoped(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	day := time.Date(2026, 9, 30, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	job := AbeeDailySummaryJob{Environment: "test", AppID: "abee", ChatID: "oc_group", LocalDate: day, RunKind: "daily"}
	mock.ExpectQuery(`(?s)SELECT state_snapshot FROM lark_abee_daily_summary_jobs.*environment = \$1.*app_id = \$2.*chat_id = \$3.*run_kind = 'daily'.*group_scope = 'auto_requirement'.*local_date < \$4::date.*status IN \('SENT', 'NO_CHANGE'\).*ORDER BY local_date DESC`).
		WithArgs("test", "abee", "oc_group", "2026-09-30").
		WillReturnRows(sqlmock.NewRows([]string{"state_snapshot"}).AddRow(`[{"key":"active","title":"title","summary":"summary","change":"updated"}]`))
	got, err := store.LatestPublishedItems(context.Background(), job)
	if err != nil || string(got) != `[{"key":"active","title":"title","summary":"summary","change":"updated"}]` {
		t.Fatalf("state=%s err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyDebugStateIncludesAdjacentPreviousWindow(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	start := time.Date(2026, 10, 8, 3, 55, 0, 0, time.FixedZone("UTC+8", 8*3600))
	job := AbeeDailySummaryJob{Environment: "test", AppID: "abee", ChatID: "oc_group", LocalDate: start, RunKind: "debug", DebugRunID: "req5237-20261008-0355", WindowStart: start}
	mock.ExpectQuery(`(?s)SELECT state_snapshot FROM lark_abee_daily_summary_jobs.*environment = \$1.*run_kind = 'debug'.*group_scope = 'auto_requirement'.*local_date = \$4::date.*debug_run_id.*right.*window_end <= \$\d+.*status IN \('SENT', 'NO_CHANGE'\).*ORDER BY window_end DESC`).
		WithArgs("test", "abee", "oc_group", "2026-10-08", "req5237", "req5237", "req5237", start.UTC()).
		WillReturnRows(sqlmock.NewRows([]string{"state_snapshot"}).AddRow(`[{"key":"item-1","title":"title","summary":"summary","change":"new"}]`))
	got, err := store.LatestPublishedItems(context.Background(), job)
	if err != nil || !strings.Contains(string(got), `"item-1"`) {
		t.Fatalf("debug state=%s err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyDebugStateAdvancesOnlyAfterDeliveredSummaryOrNoChange(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", AttemptCount: 1, RunKind: "debug"}
	snapshot := []byte(`[{"key":"item-1","title":"title","summary":"summary","change":"new"}]`)

	mock.ExpectBegin()
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT'.*job_id = \$2::uuid`).
		WithArgs("om_debug", job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs SET status = 'SENT'.*state_snapshot = \$1::jsonb.*run_kind = 'debug'.*status = 'CLAIMED'`).
		WithArgs(string(snapshot), job.ID, job.AttemptCount).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.MarkDebugSentWithSnapshot(context.Background(), job, "om_debug", snapshot); err != nil {
		t.Fatal(err)
	}

	mock.ExpectExec(`(?s)UPDATE lark_abee_daily_summary_jobs SET status = 'NO_CHANGE'.*state_snapshot = \$1::jsonb.*no_publish_reason = \$2.*run_kind = 'debug'.*status = 'CLAIMED'`).
		WithArgs(string(snapshot), AbeeDailyNoMessages, job.ID, job.AttemptCount).WillReturnResult(sqlmock.NewResult(0, 1))
	if updated, err := store.FinishDebugNoChangeWithSnapshot(context.Background(), job, snapshot, AbeeDailyNoMessages); err != nil || !updated {
		t.Fatalf("debug no-change updated=%v err=%v", updated, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailySnapshotMustBeJSONArray(t *testing.T) {
	for _, snapshot := range []string{`{"key":"not-array"}`, `null`, `[{"key":""}]`, `[{"key":"x","title":"t","summary":"s","change":"unknown"}]`} {
		if validateAbeeDailySnapshot([]byte(snapshot)) == nil {
			t.Fatalf("invalid item snapshot accepted: %s", snapshot)
		}
	}
}

func TestAbeeDailySnapshotCannotAdvanceFromDebugOrGenericFinish(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeDailySummaryJobRepository(db)
	job := AbeeDailySummaryJob{ID: "00000000-0000-4000-8000-000000000001", AttemptCount: 1, RunKind: "debug"}
	if _, err := store.FinishNoChangeWithSnapshot(context.Background(), job, []byte(`[]`), AbeeDailyNoMessages); err == nil {
		t.Fatal("debug run must not advance official daily state")
	}
	if _, err := store.Finish(context.Background(), job, "NO_CHANGE", time.Time{}, ""); err == nil {
		t.Fatal("generic finish must not bypass atomic state snapshot persistence")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
