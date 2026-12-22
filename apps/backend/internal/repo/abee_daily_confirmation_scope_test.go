package repo

import (
	"context"
	"testing"
	"time"
)

func TestDailyUnknownConfirmationCannotCrossScope(t *testing.T) {
	for _, mode := range []string{"chat", "group_scope", "campaign"} {
		t.Run(mode, func(t *testing.T) {
			db, r, job, draft := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			claim := dailyTwoPhaseClaim(t, r, job, draft)
			if _, err := r.FreezeDraft(ctx, *claim, `{"window":"unknown"}`, []byte(`[]`), time.Now(), ""); err != nil {
				t.Fatal(err)
			}
			wrong := *r
			switch mode {
			case "chat":
				wrong.chatID = "oc_other"
			case "group_scope":
				if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=now() WHERE id=?::uuid`, job.ID).Error; err != nil {
					t.Fatal(err)
				}
			case "campaign":
				if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='actual-campaign' WHERE id=?::uuid`, job.ID).Error; err != nil {
					t.Fatal(err)
				}
				wrong.debugMode, wrong.debugRunID = true, "other-campaign"
			}
			if err := wrong.MarkSent(ctx, job.ID, "om_unrelated"); err == nil {
				t.Fatal("unrelated scope confirmed unknown delivery")
			}
			var count int64
			if err := db.Table("lark_abee_daily_summary_send_intents").Where("job_id=? AND status='SEND_UNKNOWN' AND message_id IS NULL", job.ID).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("failed confirmation changed immutable intent: count=%d err=%v", count, err)
			}
			// A rejected cross-scope confirmation must not poison a later valid receipt.
			if mode == "chat" {
				if err := r.MarkSent(ctx, job.ID, "om_exact"); err != nil {
					t.Fatal(err)
				}
				if err := db.Table("lark_abee_daily_summary_send_intents").Where("job_id=? AND status='SENT' AND message_id='om_exact'", job.ID).Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("valid confirmation failed: count=%d err=%v", count, err)
				}
			}
		})
	}
}
