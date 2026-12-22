package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestRecurringCoveragePreparationDoesNotConsumeFailureBudget(t *testing.T) {
	db, _, old, _ := dailyTwoPhaseFixture(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_threads.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	start := old.LocalDate.Add(time.Hour)
	id := "qc-daily-" + start.Format("20060102-1504")
	if err = db.Exec(`UPDATE lark_chat_bindings SET created_at=? WHERE chat_id=?`, old.LocalDate, old.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=?,window_start=?,window_end=?,status='PENDING',attempt_count=0,locked_until=NULL WHERE id=?::uuid`, id, start, start.Add(10*time.Minute), old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`INSERT INTO lark_chat_bindings(chat_id,created_at) VALUES ('oc_ready',?)`, old.LocalDate).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?,?,'oc_ready',?,'debug',?,?,?,'PENDING')`, old.Environment, old.AppID, old.LocalDate.Format(time.DateOnly), id, start, start.Add(10*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	index := NewAbeeDailyThreadRepository(db)
	if err = index.MarkCovered(context.Background(), old.Environment, old.AppID, "oc_ready", old.LocalDate, start); err != nil {
		t.Fatal(err)
	}
	r := NewAbeeDailySummaryJobRepositoryForChat(db, old.Environment, old.AppID, "").(*abeeDailySummaryJobRepository)
	got, err := r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 30, 120)
	if err != nil || len(got) != 1 || got[0].ChatID != "oc_ready" {
		t.Fatalf("unprepared group occupied model slot: %+v %v", got, err)
	}
	for n := 0; n < 5; n++ {
		got, err = r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 30, 120)
		if err != nil || len(got) != 0 {
			t.Fatalf("unprepared group claimed: %+v %v", got, err)
		}
	}
	var row struct {
		Status       string
		AttemptCount int
	}
	if err = db.Raw(`SELECT status,attempt_count FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, old.ID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "PENDING" || row.AttemptCount != 0 {
		t.Fatalf("preparation exhausted business budget: %+v", row)
	}
	if err = index.MarkCovered(context.Background(), old.Environment, old.AppID, old.ChatID, old.LocalDate, start); err != nil {
		t.Fatal(err)
	}
	got, err = r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 30, 120)
	if err != nil || len(got) != 1 || got[0].ID != old.ID || got[0].AttemptCount != 1 {
		t.Fatalf("prepared original did not resume normally: %+v %v", got, err)
	}
}

// Existing ordering fixtures represent groups whose preparation has finished.
func seedRecurringClaimCoverage(t *testing.T, db *gorm.DB, job AbeeDailySummaryJob) {
	t.Helper()
	if err := db.Exec(`UPDATE lark_chat_bindings SET created_at=? WHERE chat_id=?`, job.LocalDate, job.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,created_at) VALUES ('oc_other',?)`, job.LocalDate).Error; err != nil {
		t.Fatal(err)
	}
	index := NewAbeeDailyThreadRepository(db)
	for _, chat := range []string{job.ChatID, "oc_other"} {
		if err := index.MarkCovered(context.Background(), job.Environment, job.AppID, chat, job.LocalDate, job.LocalDate.Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
}
