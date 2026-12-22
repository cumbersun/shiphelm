package repo

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func TestAbeeDailyOrdinaryRecurringScopeIncludesOnlyCanonicalWindows(t *testing.T) {
	start := time.Date(2026, 10, 28, 4, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	joined := start.Add(-time.Hour)
	r := NewAbeeDailyOrdinaryRecurringJobRepository(&gorm.DB{}, "app", "oc_plain", "qc-daily", "08:30", start.Add(time.Hour))
	j := AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "debug", DebugRunID: "qc-daily-20261028-0430", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), MembershipGeneration: 1, MembershipJoinedAt: &joined}
	if err := r.validOrdinaryThreadJob(j); err != nil {
		t.Fatalf("valid recurring ordinary window rejected: %v", err)
	}
	sql := r.ordinaryRunSQL("j")
	if !strings.Contains(sql, "to_char(j.window_start") || !strings.Contains(sql, "now() <") {
		t.Fatalf("missing canonical window or expiry fence: %s", sql)
	}
	for _, bad := range []AbeeDailySummaryJob{func() AbeeDailySummaryJob { x := j; x.DebugRunID = "qc-daily-20261028-0435"; return x }(), func() AbeeDailySummaryJob { x := j; x.WindowEnd = x.WindowEnd.Add(time.Minute); return x }(), func() AbeeDailySummaryJob { x := j; x.ChatID = "oc_other"; return x }()} {
		if r.validOrdinaryThreadJob(bad) == nil {
			t.Fatal("foreign or malformed ordinary window accepted")
		}
	}
}

func TestAbeeDailyOrdinaryRecurringIntegrationOrdersAndPublishesWithinExactScope(t *testing.T) {
	for _, window := range []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute} {
		t.Run(window.String(), func(t *testing.T) {
			db, _, job, draft := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			joined := job.WindowStart.Add(-time.Hour)
			job.GroupScope = "unbound"
			job.RunKind = "debug"
			job.WindowEnd = job.WindowStart.Add(window)
			job.DebugRunID = "qc-daily-" + job.WindowStart.Format("20060102-1504")
			job.MembershipGeneration = 1
			job.MembershipJoinedAt = &joined
			if err := db.Exec(`DELETE FROM lark_chat_bindings`).Error; err != nil {
				t.Fatal(err)
			}
			members := NewAbeeGroupMembershipRepository(db)
			if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, joined); err != nil {
				t.Fatal(err)
			}
			if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, time.Now().Add(-time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=?,run_kind='debug',debug_run_id=?,window_end=? WHERE id=?::uuid`, joined, job.DebugRunID, job.WindowEnd, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(time.Hour)
			jobs := NewAbeeDailyOrdinaryRecurringJobRepository(db, job.AppID, job.ChatID, "qc-daily", "08:30", until)
			next := job
			next.ID = uuid.NewString()
			next.WindowStart, next.WindowEnd = job.WindowEnd, job.WindowEnd.Add(window)
			next.DebugRunID = "qc-daily-" + next.WindowStart.Format("20060102-1504")
			if ok, err := jobs.EnqueueOrdinaryDebugChat(ctx, next, time.Now(), 5*time.Minute); err != nil || !ok {
				t.Fatalf("enqueue next: %v %v", ok, err)
			}
			if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, next, joined, next.WindowEnd, nil, 5*time.Minute); err != nil {
				t.Fatal(err)
			}
			if rows, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(rows) != 0 {
				t.Fatalf("next overtook active prior: %v %v", rows, err)
			}
			delivery := NewAbeeDailyOrdinaryRecurringDeliveryRepository(db, job.AppID, job.ChatID, "qc-daily", until, 5*time.Minute).(*abeeDailyQueuedDeliveryRepository)
			if err := delivery.StageDraft(ctx, job, draft, time.Now().Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
			expiredDelivery := *delivery
			expiredDelivery.debugUntil = time.Now().Add(-time.Minute)
			if c, err := expiredDelivery.ClaimDraft(ctx); err != nil || c != nil {
				t.Fatalf("expired publication claimed: %v %v", c, err)
			}
			claim, err := delivery.ClaimDraft(ctx)
			if err != nil || claim == nil {
				t.Fatalf("claim draft %v", err)
			}
			if rows, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(rows) != 1 || rows[0].DebugRunID != next.DebugRunID {
				t.Fatalf("prepared prior blocked next: %v %v", rows, err)
			}
			frozen, err := delivery.FreezeDraft(ctx, *claim, `{"final":true}`, []byte(`[]`), time.Now(), "")
			if err != nil || frozen == nil {
				t.Fatalf("freeze %v", err)
			}
			if rows, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(rows) != 0 {
				t.Fatalf("already claimed next window was duplicated: %v %v", rows, err)
			}
			if err := expiredDelivery.MarkSent(ctx, job.ID, "om_recurring"); err != nil {
				t.Fatal(err)
			}
			if created, err := jobs.EnqueueOrdinaryDebugChat(ctx, job, time.Now(), 5*time.Minute); err != nil || created {
				t.Fatalf("replay duplicated sent window: %v %v", created, err)
			}
			var replayState struct {
				Status       string
				AttemptCount int
			}
			if err := db.Raw(`SELECT status,attempt_count FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&replayState).Error; err != nil || replayState.Status != "SENT" || replayState.AttemptCount != 1 {
				t.Fatalf("replay reset existing sent state: %+v %v", replayState, err)
			}
			if state, err := jobs.LatestPublishedOrdinaryItems(ctx, next); err != nil || !strings.Contains(string(state), "drafted") {
				t.Fatalf("same-campaign published baseline missing: %s %v", state, err)
			}
			if _, present, err := jobs.LatestPublishedTodoStatuses(ctx, next); err != nil || !present {
				t.Fatalf("published task baseline lost: %v %v", present, err)
			}
			foreign := next
			foreign.MembershipGeneration++
			if state, err := jobs.LatestPublishedOrdinaryItems(ctx, foreign); err != nil || string(state) != "[]" {
				t.Fatalf("generation baseline leaked: %s %v", state, err)
			}
			expired := *jobs
			expired.ordinaryDebugUntil = time.Now().Add(-time.Minute)
			if rows, err := expired.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(rows) != 0 {
				t.Fatalf("expired claim continued: %v %v", rows, err)
			}
			if rows, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(rows) != 0 {
				t.Fatalf("already claimed next window was duplicated: %v %v", rows, err)
			}

		})
	}
}

func TestAbeeDailyOrdinaryRecurringFailureIsolationIntegration(t *testing.T) {
	for _, state := range []string{"RETRYABLE", "INCOMPLETE", "READY_TO_SEND", "SEND_UNKNOWN"} {
		t.Run(state, func(t *testing.T) {
			db, _, job, draft := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			joined := job.WindowStart.Add(-time.Hour)
			job.GroupScope = "unbound"
			job.RunKind = "debug"
			job.WindowEnd = job.WindowStart.Add(5 * time.Minute)
			job.DebugRunID = "qc-daily-" + job.WindowStart.Format("20060102-1504")
			job.MembershipGeneration = 1
			job.MembershipJoinedAt = &joined
			if err := db.Exec(`DELETE FROM lark_chat_bindings`).Error; err != nil {
				t.Fatal(err)
			}
			members := NewAbeeGroupMembershipRepository(db)
			if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, joined); err != nil {
				t.Fatal(err)
			}
			if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, time.Now().Add(-time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=?,run_kind='debug',debug_run_id=?,window_end=? WHERE id=?::uuid`, joined, job.DebugRunID, job.WindowEnd, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(time.Hour)
			jobs := NewAbeeDailyOrdinaryRecurringJobRepository(db, job.AppID, job.ChatID, "qc-daily", "08:30", until)
			next := job
			next.ID = uuid.NewString()
			next.WindowStart, next.WindowEnd = job.WindowEnd, job.WindowEnd.Add(5*time.Minute)
			next.DebugRunID = "qc-daily-" + next.WindowStart.Format("20060102-1504")
			if ok, err := jobs.EnqueueOrdinaryDebugChat(ctx, next, time.Now(), 5*time.Minute); err != nil || !ok {
				t.Fatalf("enqueue next: %v %v", ok, err)
			}
			if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, next, joined, next.WindowEnd, nil, 5*time.Minute); err != nil {
				t.Fatal(err)
			}
			_ = draft
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status=?,available_at=now()+interval '30 minutes',locked_until=NULL WHERE id=?::uuid`, state, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			got, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute)
			if err != nil || len(got) != 1 || got[0].DebugRunID != next.DebugRunID {
				t.Fatalf("%s prior blocked healthy ordinary window: %+v %v", state, got, err)
			}
			var original string
			db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&original)
			if original != state {
				t.Fatal("later claim reset failed/unknown prior", original)
			}
		})
	}
}
