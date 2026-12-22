package repo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDailyPublishedReadReturnsActualSendTimeAndOrderPostgres(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	zone := time.FixedZone("UTC+8", 8*3600)
	day := j.LocalDate.Format(time.DateOnly)
	j.WindowStart, j.WindowEnd = j.LocalDate.Add(8*time.Hour), j.LocalDate.Add(8*time.Hour+10*time.Minute)
	newerWindow := j.LocalDate.Add(12 * time.Hour)
	laterSent := j.LocalDate.Add(20*time.Hour + 20*time.Second)
	earlierSent := laterSent.Add(-time.Hour)
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='metadata-old',window_start=?,window_end=?,status='SENT',locked_until=NULL WHERE id=?::uuid`, j.WindowStart, j.WindowEnd, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	addIntent := func(id, mid string, at time.Time) {
		t.Helper()
		if err := db.Exec(`INSERT INTO lark_abee_daily_summary_send_intents(job_id,chat_id,intent_id,content,content_hash,status,message_id,sent_at) VALUES (?::uuid,?,?,?,?, 'SENT',?,?)`, id, j.ChatID, "intent-"+mid, `{"header":{"title":{"content":"总结"}}}`, strings.Repeat("a", 64), mid, at).Error; err != nil {
			t.Fatal(err)
		}
	}
	addIntent(j.ID, "om_old_window_late_sent", laterSent)
	second := uuid.NewString()
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?::uuid,?,?,?,?, 'debug','metadata-fixture',?,?,'SENT')`, second, j.Environment, j.AppID, j.ChatID, day, newerWindow, newerWindow.Add(10*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	addIntent(second, "om_new_window_early_sent", earlierSent)
	rows, err := NewAbeeDailyPublishedCardReader(db).PublishedCards(context.Background(), j.Environment, j.AppID, j.ChatID, day, day, nil)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%d %v", len(rows), err)
	}
	if rows[0].MessageID != "om_old_window_late_sent" || rows[0].SentAt == nil || !rows[0].SentAt.Equal(laterSent) || rows[1].SentAt == nil || !rows[1].SentAt.Equal(earlierSent) {
		t.Fatalf("actual send time/order lost: %+v", rows)
	}
	if rows[0].SentAt.In(zone).Format(time.RFC3339) == rows[0].WindowEnd.In(zone).Format(time.RFC3339) {
		t.Fatal("window boundary used as send time")
	}
}
