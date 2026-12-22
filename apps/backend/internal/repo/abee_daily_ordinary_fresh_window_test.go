package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOrdinaryRecurringFreshWindowRunsBeforeDueRetryAndRetryRemainsRecoverable(t *testing.T) {
	for _, state := range []string{"RETRYABLE", "INCOMPLETE"} {
		t.Run(state, func(t *testing.T) {
			db, _, old, _ := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			joined := old.WindowStart.Add(-time.Hour)
			old.GroupScope, old.RunKind = "unbound", "debug"
			old.WindowEnd = old.WindowStart.Add(5 * time.Minute)
			old.DebugRunID = "qc-daily-" + old.WindowStart.Format("20060102-1504")
			old.MembershipGeneration, old.MembershipJoinedAt = 1, &joined
			if err := db.Exec(`DELETE FROM lark_chat_bindings`).Error; err != nil {
				t.Fatal(err)
			}
			members := NewAbeeGroupMembershipRepository(db)
			for _, at := range []time.Time{joined, time.Now().Add(-time.Second)} {
				if _, err := members.ApplyCompleteSnapshot(ctx, old.Environment, old.AppID, []string{old.ChatID}, at); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=?,run_kind='debug',debug_run_id=?,window_end=?,status=?,locked_until=NULL,available_at=now()-interval '30 minutes' WHERE id=?::uuid`, joined, old.DebugRunID, old.WindowEnd, state, old.ID).Error; err != nil {
				t.Fatal(err)
			}
			jobs := NewAbeeDailyOrdinaryRecurringJobRepository(db, old.AppID, old.ChatID, "qc-daily", "08:30", time.Now().Add(time.Hour))
			fresh := old
			fresh.ID = uuid.NewString()
			fresh.WindowStart, fresh.WindowEnd = old.WindowEnd, old.WindowEnd.Add(5*time.Minute)
			fresh.DebugRunID = "qc-daily-" + fresh.WindowStart.Format("20060102-1504")
			if ok, err := jobs.EnqueueOrdinaryDebugChat(ctx, fresh, time.Now(), 5*time.Minute); err != nil || !ok {
				t.Fatalf("enqueue fresh: %v %v", ok, err)
			}
			if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, fresh, joined, fresh.WindowEnd, nil, 5*time.Minute); err != nil {
				t.Fatal(err)
			}
			got, err := jobs.ClaimOrdinaryDailyJobs(ctx, old.Environment, old.AppID, 1, 60, 5*time.Minute)
			if err != nil || len(got) != 1 || got[0].DebugRunID != fresh.DebugRunID || got[0].AttemptCount != 1 {
				t.Fatalf("due %s retry overtook fresh first attempt: %+v %v", state, got, err)
			}
			if ok, err := jobs.FinishDebugNoChangeWithSnapshot(ctx, got[0], []byte(`[]`), AbeeDailyNoMessages); err != nil || !ok {
				t.Fatalf("finish fresh: %v %v", ok, err)
			}
			restarted := NewAbeeDailyOrdinaryRecurringJobRepository(db, old.AppID, old.ChatID, "qc-daily", "08:30", time.Now().Add(time.Hour))
			got, err = restarted.ClaimOrdinaryDailyJobs(ctx, old.Environment, old.AppID, 1, 60, 5*time.Minute)
			if err != nil || len(got) != 1 || got[0].ID != old.ID || got[0].AttemptCount != old.AttemptCount+1 {
				t.Fatalf("original retry lost after fresh finish and repository restart: %+v %v", got, err)
			}
		})
	}
}

// The natural-day queue must have the same failure isolation as short windows.
// Only a live claim or an earlier due first attempt may serialize this group;
// a parked failed/prepared/uncertain window must not block the following day.
func TestOrdinaryNaturalDayFailureDoesNotBlockLaterDay(t *testing.T) {
	for _, state := range []string{"RETRYABLE", "INCOMPLETE", "READY_TO_SEND", "SEND_UNKNOWN", "CLAIMED", "PENDING"} {
		t.Run(state, func(t *testing.T) {
			db, _, old, _ := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			joined := old.WindowStart
			if e := db.Exec(`DELETE FROM lark_chat_bindings`).Error; e != nil {
				t.Fatal(e)
			}
			m := NewAbeeGroupMembershipRepository(db)
			for _, at := range []time.Time{joined, time.Now().Add(-time.Second)} {
				if _, e := m.ApplyCompleteSnapshot(ctx, old.Environment, old.AppID, []string{old.ChatID}, at); e != nil {
					t.Fatal(e)
				}
			}
			lock := "NULL"
			if state == "CLAIMED" {
				lock = "now()+interval '1 minute'"
			}
			eligibleAt := "now()+interval '10 minutes'"
			if state == "RETRYABLE" || state == "INCOMPLETE" {
				// Even an already-due retry must not starve a fresh first attempt.
				eligibleAt = "now()-interval '30 minutes'"
			}
			if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=?,status=?,locked_until=`+lock+`,available_at=`+eligibleAt+` WHERE id=?::uuid`, joined, state, old.ID).Error; e != nil {
				t.Fatal(e)
			}
			fresh := old
			fresh.ID = uuid.NewString()
			fresh.GroupScope = "unbound"
			fresh.MembershipGeneration = 1
			fresh.MembershipJoinedAt = &joined
			fresh.LocalDate = old.WindowEnd
			fresh.WindowStart = old.WindowEnd
			fresh.WindowEnd = fresh.WindowStart.Add(24 * time.Hour)
			if e := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,group_scope,membership_generation,membership_joined_at,available_at) VALUES(?::uuid,?,?,?,?, 'daily',?,?,'unbound',1,?,now()-interval '1 minute')`, fresh.ID, fresh.Environment, fresh.AppID, fresh.ChatID, fresh.LocalDate.Format(time.DateOnly), fresh.WindowStart, fresh.WindowEnd, joined).Error; e != nil {
				t.Fatal(e)
			}
			jobs := NewAbeeDailyOrdinaryScopedJobRepository(db, old.Environment, old.AppID, old.ChatID, "", "08:30")
			for _, span := range [][2]time.Time{{joined, old.WindowEnd}, {old.WindowEnd, fresh.WindowEnd}} {
				if e := jobs.AdvanceOrdinaryThreadCoverage(ctx, fresh, span[0], span[1], nil, 5*time.Minute); e != nil {
					t.Fatal(e)
				}
			}
			got, e := jobs.ClaimOrdinaryDailyJobs(ctx, old.Environment, old.AppID, 1, 60, 5*time.Minute)
			if state == "CLAIMED" {
				if e != nil || len(got) != 0 {
					t.Fatalf("overlapping active group: %+v %v", got, e)
				}
				return
			}
			if e != nil || len(got) != 1 || got[0].ID != fresh.ID {
				t.Fatalf("parked %s blocked later day: %+v %v", state, got, e)
			}
			if ok, e := jobs.FinishNoChangeWithSnapshot(ctx, got[0], []byte(`[]`), AbeeDailyNoMessages); e != nil || !ok {
				t.Fatalf("finish later day: %v %v", ok, e)
			}
			if state == "RETRYABLE" || state == "INCOMPLETE" {
				if e := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET available_at=now()-interval '1 second' WHERE id=?::uuid`, old.ID).Error; e != nil {
					t.Fatal(e)
				}
				restarted := NewAbeeDailyOrdinaryScopedJobRepository(db, old.Environment, old.AppID, old.ChatID, "", "08:30")
				got, e = restarted.ClaimOrdinaryDailyJobs(ctx, old.Environment, old.AppID, 1, 60, 5*time.Minute)
				if e != nil || len(got) != 1 || got[0].ID != old.ID || got[0].AttemptCount != old.AttemptCount+1 {
					t.Fatalf("original durable retry lost: %+v %v", got, e)
				}
			}
		})
	}
}
