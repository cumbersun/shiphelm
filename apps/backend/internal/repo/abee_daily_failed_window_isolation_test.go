package repo

import (
	"context"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestDailyFormalDeferredWindowDoesNotBlockLaterWindow(t *testing.T) {
	for _, status := range []string{"RETRYABLE", "INCOMPLETE", "READY_TO_SEND", "PENDING", "CLAIMED"} {
		t.Run(status, func(t *testing.T) {
			db, _, old, _ := dailyTwoPhaseFixture(t)
			if e := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; e != nil {
				t.Fatal(e)
			}
			if e := db.Exec(`INSERT INTO lark_abee_daily_thread_coverage VALUES(?,?,?,now()-interval '1 year',now()+interval '1 year')`, old.Environment, old.AppID, old.ChatID).Error; e != nil {
				t.Fatal(e)
			}
			if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status=?,locked_until=CASE WHEN ?='CLAIMED' THEN now()+interval '1 hour' ELSE NULL END,available_at=now()+interval '1 hour' WHERE id=?::uuid`, status, status, old.ID).Error; e != nil {
				t.Fatal(e)
			}
			if status == "PENDING" {
				if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 hour' WHERE id=?::uuid`, old.ID).Error; e != nil {
					t.Fatal(e)
				}
			}
			if status == "CLAIMED" {
				if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET locked_until=now()+interval '1 hour' WHERE id=?::uuid`, old.ID).Error; e != nil {
					t.Fatal(e)
				}
			}
			next := old
			next.ID = uuid.NewString()
			next.WindowStart = old.WindowEnd
			next.WindowEnd = next.WindowStart.Add(24 * time.Hour)
			next.LocalDate = old.LocalDate.AddDate(0, 0, 1)
			if e := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,status,available_at)VALUES(?::uuid,?,?,?,?,?,?,?,?,now()-interval '1 minute')`, next.ID, next.Environment, next.AppID, next.ChatID, next.LocalDate.Format(time.DateOnly), next.RunKind, next.WindowStart, next.WindowEnd, "PENDING").Error; e != nil {
				t.Fatal(e)
			}
			jobs, e := NewAbeeDailySummaryJobRepositoryForChat(db, old.Environment, old.AppID, old.ChatID).Claim(context.Background(), 1, 60)
			if status == "CLAIMED" {
				if e != nil || len(jobs) != 0 {
					t.Fatalf("overlapped active same-chat claim: %v %v", jobs, e)
				}
				return
			}
			want := next.ID
			if status == "PENDING" {
				want = old.ID
			}
			if e != nil || len(jobs) != 1 || jobs[0].ID != want {
				t.Fatalf("old %s blocked later window: jobs=%v err=%v", status, jobs, e)
			}
			if status == "RETRYABLE" || status == "INCOMPLETE" {
				ctx := context.Background()
				store := NewAbeeDailySummaryJobRepositoryForChat(db, old.Environment, old.AppID, old.ChatID)
				if ok, err := store.FinishNoChangeWithSnapshot(ctx, jobs[0], []byte(`[]`), AbeeDailyNoMessages); err != nil || !ok {
					t.Fatalf("later window finish: %v %v", ok, err)
				}
				// Advance only the disposable fixture's due clock, preserving identity,
				// attempts and payload. A fresh repository represents a restarted worker.
				if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 second' WHERE id=?::uuid`, old.ID).Error; err != nil {
					t.Fatal(err)
				}
				store = NewAbeeDailySummaryJobRepositoryForChat(db, old.Environment, old.AppID, old.ChatID)
				retry, err := store.Claim(ctx, 1, 60)
				if err != nil || len(retry) != 1 || retry[0].ID != old.ID || retry[0].AttemptCount != 2 {
					t.Fatalf("durable retry lost: %v %v", retry, err)
				}
				if ok, err := store.FinishNoChangeWithSnapshot(ctx, retry[0], []byte(`[]`), AbeeDailyNoMessages); err != nil || !ok {
					t.Fatalf("original retry finish: %v %v", ok, err)
				}
			}
		})
	}
}
