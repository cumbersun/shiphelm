package repo

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestDailyRegenerationPostgresTransfersOnlyUnsentOwnedDraft(t *testing.T) {
	for _, state := range []string{"ready", "expired_lease", "unknown", "sent"} {
		t.Run(state, func(t *testing.T) {
			db, r, j, d := dailyTwoPhaseFixture(t)
			d.GenerationEvidence = json.RawMessage(`{"Messages":[{"message_id":"om_source"}]}`)
			c := dailyTwoPhaseClaim(t, r, j, d)
			c.BodySourceCheck = &AbeeDailyBodySourceCheck{Outcome: "changed", Expected: 1, Checked: 1, CheckedAt: time.Now()}
			switch state {
			case "expired_lease":
				if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET locked_until=now()-interval '1 second' WHERE id=?::uuid`, j.ID).Error; e != nil {
					t.Fatal(e)
				}
			case "unknown", "sent":
				copyClaim := *c
				copyClaim.BodySourceCheck = nil
				if _, e := r.FreezeDraft(context.Background(), copyClaim, `{"elements":[]}`, []byte(`[]`), time.Now(), ""); e != nil {
					t.Fatal(e)
				}
				if state == "sent" {
					if e := r.MarkSent(context.Background(), j.ID, "om_sent"); e != nil {
						t.Fatal(e)
					}
				}
			}
			err := r.RegenerateDraft(context.Background(), *c)
			if state != "ready" {
				if err == nil {
					t.Fatal("unowned/sent draft regenerated")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Status      string
				Draft       json.RawMessage `gorm:"column:delivery_draft"`
				LockedUntil *time.Time
			}
			if err = db.Raw(`SELECT status,delivery_draft,locked_until FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, j.ID).Scan(&got).Error; err != nil {
				t.Fatal(err)
			}
			var stored AbeeDailyDeliveryDraft
			if json.Unmarshal(got.Draft, &stored) != nil || got.Status != "RETRYABLE" || got.LockedUntil != nil || stored.RegenerationCount != 1 || len(stored.RegenerationHistory) != 1 {
				t.Fatal("regeneration lost history or claim state")
			}
			dailyTwoPhaseNoIntent(t, db)
			migration, e := os.ReadFile("../../sql/migrations/add_lark_abee_daily_threads.sql")
			if e != nil {
				t.Fatal(e)
			}
			if e = db.Exec(string(migration)).Error; e != nil {
				t.Fatal(e)
			}
			if e = db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='regeneration' WHERE id=?::uuid`, j.ID).Error; e != nil {
				t.Fatal(e)
			}
			generator := &abeeDailySummaryJobRepository{db: db}
			claimed, claimErr := generator.ClaimDebug(context.Background(), "regeneration", 1, 60)
			if claimErr != nil || len(claimed) != 1 {
				t.Fatalf("generation reclaim: %d %v", len(claimed), claimErr)
			}
			var reclaimed AbeeDailyDeliveryDraft
			if json.Unmarshal(claimed[0].DeliveryDraft, &reclaimed) != nil || reclaimed.RegenerationCount != 1 || string(reclaimed.GenerationEvidence) != string(stored.GenerationEvidence) {
				t.Fatal("generation claim lost original evidence and regeneration history")
			}

			if r.RegenerateDraft(context.Background(), *c) == nil {
				t.Fatal("old lease replay accepted")
			}
		})
	}
}

func TestDailyRegenerationOrdinaryClaimRetainsEvidence(t *testing.T) {
	db, _, j, d := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	joined := j.WindowStart
	j.GroupScope = "unbound"
	j.MembershipGeneration = 1
	j.MembershipJoinedAt = &joined
	if e := db.Exec(`DELETE FROM lark_chat_bindings`).Error; e != nil {
		t.Fatal(e)
	}
	members := NewAbeeGroupMembershipRepository(db)
	for _, at := range []time.Time{joined, time.Now().Add(-time.Second)} {
		if _, e := members.ApplyCompleteSnapshot(ctx, j.Environment, j.AppID, []string{j.ChatID}, at); e != nil {
			t.Fatal(e)
		}
	}
	if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=? WHERE id=?::uuid`, joined, j.ID).Error; e != nil {
		t.Fatal(e)
	}
	jobs := NewAbeeDailyOrdinaryScopedJobRepository(db, j.Environment, j.AppID, j.ChatID, "", "08:30")
	if e := jobs.AdvanceOrdinaryThreadCoverage(ctx, j, joined, j.WindowEnd, nil, 5*time.Minute); e != nil {
		t.Fatal(e)
	}
	delivery := NewAbeeDailyOrdinaryDeliveryRepository(db, j.Environment, j.AppID, j.ChatID, "", 5*time.Minute).(*abeeDailyQueuedDeliveryRepository)
	d.GenerationEvidence = json.RawMessage(`{"Messages":[{"message_id":"om_original"}]}`)
	c := dailyTwoPhaseClaim(t, delivery, j, d)
	c.BodySourceCheck = &AbeeDailyBodySourceCheck{Outcome: "changed", Expected: 1, Checked: 1, CheckedAt: time.Now()}
	if e := delivery.RegenerateDraft(ctx, *c); e != nil {
		t.Fatal(e)
	}
	claimed, e := jobs.ClaimOrdinaryDailyJobs(ctx, j.Environment, j.AppID, 1, 60, 5*time.Minute)
	if e != nil || len(claimed) != 1 {
		t.Fatalf("claim: %d %v", len(claimed), e)
	}
	var prior AbeeDailyDeliveryDraft
	if json.Unmarshal(claimed[0].DeliveryDraft, &prior) != nil || prior.RegenerationCount != 1 || len(prior.GenerationEvidence) == 0 {
		t.Fatal("ordinary generation lost evidence")
	}
	if e = delivery.StageDraft(ctx, claimed[0], prior, time.Now().Add(-time.Second)); e != nil {
		t.Fatal(e)
	}
	next, e := delivery.ClaimDraft(ctx)
	if e != nil || next == nil || next.Draft.RegenerationCount != 1 || len(next.Draft.RegenerationHistory) != 1 {
		t.Fatalf("restaged history lost: %v", e)
	}
	dailyTwoPhaseNoIntent(t, db)
}
