package repo

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDailyExplicitRefusalSurvivesRestartAndClaimsOnce(t *testing.T) {
	db, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	claim := dailyTwoPhaseClaim(t, r, j, draft)
	frozen, err := r.FreezeDraft(ctx, *claim, `{"card":"original"}`, []byte(`[]`), time.Now(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.RetryRejectedSend(ctx, *frozen, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// The same scope is reconstructed as after restart, with no in-memory queue.
	restarted := NewAbeeDailyQueuedDeliveryRepository(db, j.Environment, j.AppID, "", 0).(*abeeDailyQueuedDeliveryRepository)
	if c, e := restarted.ClaimDraft(ctx); e != nil || c != nil {
		t.Fatalf("backoff ignored: %v", e)
	}
	if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 second' WHERE id=?::uuid`, j.ID).Error; e != nil {
		t.Fatal(e)
	}
	var n atomic.Int32
	var wg sync.WaitGroup
	var got *AbeeDailyDraftClaim
	var mu sync.Mutex
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, e := restarted.ClaimDraft(ctx)
			if e != nil {
				t.Error(e)
			}
			if c != nil {
				n.Add(1)
				mu.Lock()
				got = c
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if n.Load() != 1 || got.Job.ID != frozen.JobID {
		t.Fatalf("duplicate/changed retry: claims=%d", n.Load())
	}
	latest, e := restarted.FreezeDraft(ctx, *got, frozen.Content, []byte(`[]`), time.Now(), "")
	if e != nil || latest == nil || latest.IntentID != frozen.IntentID {
		t.Fatalf("retry freeze: %v", e)
	}
	if e := r.RetryRejectedSend(ctx, *frozen, time.Now().Add(time.Minute)); e == nil {
		t.Fatal("stale refusal overwrote newer attempt")
	}
	if e := restarted.MarkSent(ctx, j.ID, "om_confirmed"); e != nil {
		t.Fatal(e)
	}
	if e := restarted.RetryRejectedSend(ctx, *latest, time.Now().Add(time.Minute)); e == nil {
		t.Fatal("confirmed send reset")
	}
	if c, e := restarted.ClaimDraft(ctx); e != nil || c != nil {
		t.Fatal("confirmed send reclaimed")
	}
}
func TestDailyUnknownIsNeverClaimedAsRejected(t *testing.T) {
	_, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	claim := dailyTwoPhaseClaim(t, r, j, draft)
	if _, err := r.FreezeDraft(ctx, *claim, `{"card":"uncertain"}`, []byte(`[]`), time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if c, e := r.ClaimDraft(ctx); e != nil || c != nil {
		t.Fatal("unknown resend")
	}
}

func TestDailyRefusalCannotCrossScopeOrOverwriteMembership(t *testing.T) {
	db, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	claim := dailyTwoPhaseClaim(t, r, j, draft)
	frozen, err := r.FreezeDraft(ctx, *claim, `{"card":"original"}`, []byte(`[]`), time.Now(), "")
	if err != nil {
		t.Fatal(err)
	}
	wrong := NewAbeeDailyQueuedDeliveryRepository(db, "prod", j.AppID, "", 0).(*abeeDailyQueuedDeliveryRepository)
	if err = wrong.RetryRejectedSend(ctx, *frozen, time.Now().Add(time.Minute)); err == nil {
		t.Fatal("cross-environment reset")
	}
	if err = r.RetryRejectedSend(ctx, *frozen, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 second' WHERE id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	retry, err := r.ClaimDraft(ctx)
	if err != nil || retry == nil {
		t.Fatal(err)
	}
	if err = db.Exec(`UPDATE lark_chat_bindings SET deleted_at=now() WHERE chat_id=?`, j.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = r.FreezeDraft(ctx, *retry, frozen.Content, []byte(`[]`), time.Now(), ""); err == nil {
		t.Fatal("refused send bypassed current binding check")
	}
}

func TestDailyRefusalCooldownDoesNotBlockFollowingWindow(t *testing.T) {
	db, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	claim := dailyTwoPhaseClaim(t, r, j, draft)
	frozen, e := r.FreezeDraft(ctx, *claim, `{"card":"old"}`, []byte(`[]`), time.Now(), "")
	if e != nil {
		t.Fatal(e)
	}
	if e = r.RetryRejectedSend(ctx, *frozen, time.Now().Add(time.Minute)); e != nil {
		t.Fatal(e)
	}
	next := j
	next.ID = "ffffffff-0000-4000-8000-000000000001"
	next.LocalDate = j.LocalDate.AddDate(0, 0, 1)
	next.WindowStart = j.WindowEnd
	next.WindowEnd = j.WindowEnd.AddDate(0, 0, 1)
	if e = db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,status,attempt_count,locked_until) VALUES (?::uuid,?,?,?,?,?,?,?,'CLAIMED',1,now()+interval '1 hour')`, next.ID, next.Environment, next.AppID, next.ChatID, next.LocalDate.Format(time.DateOnly), next.RunKind, next.WindowStart, next.WindowEnd).Error; e != nil {
		t.Fatal(e)
	}
	if e = r.StageDraft(ctx, next, draft, time.Now().Add(-time.Minute)); e != nil {
		t.Fatal(e)
	}
	c, e := r.ClaimDraft(ctx)
	if e != nil || c == nil || c.Job.ID != next.ID {
		t.Fatalf("old cooldown blocks later window: claim=%v error=%v", c, e)
	}
}
