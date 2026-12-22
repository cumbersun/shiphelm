package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeDailyRecurringDraftScopeUsesExactWindowAndDeadline(t *testing.T) {
	r := &abeeDailyQueuedDeliveryRepository{environment: "test", appID: "app", debugMode: true, debugRecurring: true, debugRunID: "qc-daily", debugUntil: time.Now().Add(time.Hour)}
	sql, args := r.draftScope("j")
	if !strings.Contains(sql, "to_char(j.window_start AT TIME ZONE") || !strings.Contains(sql, "now() < ?") || len(args) != 5 {
		t.Fatalf("recurring scope omitted canonical window or cutoff: %s %#v", sql, args)
	}
}

func TestAbeeDailyRecurringDraftIntegrationPreservesWindowAndFencesExpiry(t *testing.T) {
	db, _, job, draft := dailyTwoPhaseFixture(t)
	job.RunKind = "debug"
	job.WindowStart = job.LocalDate.Add(time.Hour)
	job.WindowEnd = job.WindowStart.Add(5 * time.Minute)
	job.DebugRunID = "qc-daily-" + job.WindowStart.Format("20060102-1504")
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=?,window_start=?,window_end=? WHERE id=?::uuid`, job.DebugRunID, job.WindowStart, job.WindowEnd, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	r := NewAbeeDailyQueuedRecurringDebugDeliveryRepository(db, job.AppID, "qc-daily", time.Now().Add(time.Hour)).(*abeeDailyQueuedDeliveryRepository)
	bad := job
	bad.DebugRunID += "-wrong"
	if err := r.StageDraft(context.Background(), bad, draft, time.Now().Add(-time.Minute)); err == nil {
		t.Fatal("foreign window was staged")
	}
	if err := r.StageDraft(context.Background(), job, draft, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	expired := *r
	expired.debugUntil = time.Now().Add(-time.Second)
	if got, err := expired.ClaimDraft(context.Background()); err != nil || got != nil {
		t.Fatalf("expired schedule claimed: %+v %v", got, err)
	}
	foreign := *r
	foreign.debugRunID = "qc-other"
	if got, err := foreign.ClaimDraft(context.Background()); err != nil || got != nil {
		t.Fatalf("foreign campaign claimed: %+v %v", got, err)
	}
	got, err := r.ClaimDraft(context.Background())
	if err != nil || got == nil || got.Job.DebugRunID != job.DebugRunID {
		t.Fatalf("valid recurring draft not claimed: %+v %v", got, err)
	}
	if duplicate, err := r.ClaimDraft(context.Background()); err != nil || duplicate != nil {
		t.Fatalf("duplicate claim: %+v %v", duplicate, err)
	}
}

func TestAbeeDailyRecurringTaskBaselineCrossesWindowsWithoutForeignCampaign(t *testing.T) {
	db, _, job, _ := dailyTwoPhaseFixture(t)
	job.RunKind = "debug"
	job.WindowStart = job.LocalDate.Add(time.Hour)
	job.WindowEnd = job.WindowStart.Add(5 * time.Minute)
	job.DebugRunID = "qc-daily-" + job.WindowStart.Format("20060102-1504")
	raw := `[{"item_id":"11111111-1111-4111-8111-111111111111","status":"todo"}]`
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=?,window_start=?,window_end=?,status='SENT',phase='DONE',locked_until=NULL,todo_status_snapshot=?::jsonb WHERE id=?::uuid`, job.DebugRunID, job.WindowStart, job.WindowEnd, raw, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	next := job
	next.WindowStart = job.WindowEnd
	next.WindowEnd = next.WindowStart.Add(5 * time.Minute)
	next.DebugRunID = "qc-daily-" + next.WindowStart.Format("20060102-1504")
	r := NewAbeeDailyTodoStatusSnapshotRepository(db)
	items, found, err := r.LatestPublishedTodoStatuses(context.Background(), next)
	if err != nil || !found || len(items) != 1 || items[0].Status != "todo" {
		t.Fatalf("published preceding window lost: %+v %t %v", items, found, err)
	}
	next.DebugRunID = "foreign-daily-" + next.WindowStart.Format("20060102-1504")
	if items, found, err = r.LatestPublishedTodoStatuses(context.Background(), next); err != nil || found || len(items) != 0 {
		t.Fatalf("foreign baseline leaked: %+v %t %v", items, found, err)
	}
}

func TestAbeeDailyRecurringGenerationWaitsForPreviousPublication(t *testing.T) {
	db, _, old, _ := dailyTwoPhaseFixture(t)
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_threads.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	old.RunKind = "debug"
	old.WindowStart = old.LocalDate.Add(time.Hour)
	old.WindowEnd = old.WindowStart.Add(5 * time.Minute)
	old.DebugRunID = "qc-daily-" + old.WindowStart.Format("20060102-1504")
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=?,window_start=?,window_end=?,status='PENDING',attempt_count=0,locked_until=NULL WHERE id=?::uuid`, old.DebugRunID, old.WindowStart, old.WindowEnd, old.ID).Error; err != nil {
		t.Fatal(err)
	}
	next := old
	next.WindowStart = old.WindowEnd
	next.WindowEnd = next.WindowStart.Add(5 * time.Minute)
	next.DebugRunID = "qc-daily-" + next.WindowStart.Format("20060102-1504")
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?,?,?,?,'debug',?,?,?,'PENDING')`, next.Environment, next.AppID, next.ChatID, next.LocalDate.Format(time.DateOnly), next.DebugRunID, next.WindowStart, next.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?,?,'oc_other',?,'debug',?,?,?,'PENDING')`, old.Environment, old.AppID, old.LocalDate.Format(time.DateOnly), old.DebugRunID, old.WindowStart, old.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	seedRecurringClaimCoverage(t, db, old)
	r := NewAbeeDailySummaryJobRepositoryForChat(db, old.Environment, old.AppID, "").(*abeeDailySummaryJobRepository)
	got, err := r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 4, 120)
	if err != nil || len(got) != 2 {
		t.Fatalf("independent groups not concurrent: %+v %v", got, err)
	}
	for _, j := range got {
		if j.ChatID == old.ChatID && j.ID != old.ID {
			t.Fatalf("later same-group window overtook publication: %+v", got)
		}
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='READY_TO_SEND',phase='GENERATING',locked_until=NULL WHERE id=?::uuid`, old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got, err = r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 4, 120); err != nil || len(got) != 1 || got[0].DebugRunID != next.DebugRunID {
		t.Fatalf("prepared prior blocked next window: %+v %v", got, err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='SENT',phase='DONE' WHERE id=?::uuid`, old.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got, err = r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 4, 120); err != nil || len(got) != 0 {
		t.Fatalf("already claimed next window was duplicated: %+v %v", got, err)
	}
}

func TestAbeeDailyRecurringFailureIsolationIntegration(t *testing.T) {
	for _, state := range []string{"RETRYABLE", "INCOMPLETE", "READY_TO_SEND", "SEND_UNKNOWN"} {
		t.Run(state, func(t *testing.T) {
			db, _, old, _ := dailyTwoPhaseFixture(t)
			migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_threads.sql")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(string(migration)).Error; err != nil {
				t.Fatal(err)
			}
			old.RunKind = "debug"
			old.WindowStart = old.LocalDate.Add(time.Hour)
			old.WindowEnd = old.WindowStart.Add(5 * time.Minute)
			old.DebugRunID = "qc-daily-" + old.WindowStart.Format("20060102-1504")
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=?,window_start=?,window_end=?,status='PENDING',attempt_count=0,locked_until=NULL WHERE id=?::uuid`, old.DebugRunID, old.WindowStart, old.WindowEnd, old.ID).Error; err != nil {
				t.Fatal(err)
			}
			next := old
			next.WindowStart = old.WindowEnd
			next.WindowEnd = next.WindowStart.Add(5 * time.Minute)
			next.DebugRunID = "qc-daily-" + next.WindowStart.Format("20060102-1504")
			if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?,?,?,?,'debug',?,?,?,'PENDING')`, next.Environment, next.AppID, next.ChatID, next.LocalDate.Format(time.DateOnly), next.DebugRunID, next.WindowStart, next.WindowEnd).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,status) VALUES (?,?,'oc_other',?,'debug',?,?,?,'PENDING')`, old.Environment, old.AppID, old.LocalDate.Format(time.DateOnly), old.DebugRunID, old.WindowStart, old.WindowEnd).Error; err != nil {
				t.Fatal(err)
			}
			seedRecurringClaimCoverage(t, db, old)
			r := NewAbeeDailySummaryJobRepositoryForChat(db, old.Environment, old.AppID, "").(*abeeDailySummaryJobRepository)
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status=?,available_at=now()+interval '30 minutes',locked_until=NULL WHERE id=?::uuid`, state, old.ID).Error; err != nil {
				t.Fatal(err)
			}
			got, err := r.ClaimRecurringDebugPrefix(context.Background(), "qc-daily", 4, 120)
			found := false
			for _, j := range got {
				if j.ChatID == next.ChatID && j.DebugRunID == next.DebugRunID {
					found = true
				}
			}
			if err != nil || !found {
				t.Fatalf("%s earlier window blocked healthy next: %+v %v", state, got, err)
			}
			var original string
			db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, old.ID).Scan(&original)
			if original != state {
				t.Fatal("isolating later window reset prior state", original)
			}
		})
	}
}

func TestAbeeDailyRecurringConfirmedReceiptUsesCanonicalWindow(t *testing.T) {
	for _, width := range []time.Duration{5 * time.Minute, 10 * time.Minute} {
		t.Run(width.String(), func(t *testing.T) {
			db, _, job, draft := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			job.RunKind = "debug"
			job.WindowStart = job.LocalDate.Add(time.Hour)
			job.WindowEnd = job.WindowStart.Add(width)
			job.DebugRunID = "qc-daily-" + job.WindowStart.Format("20060102-1504")
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=?,window_start=?,window_end=? WHERE id=?::uuid`, job.DebugRunID, job.WindowStart, job.WindowEnd, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			r := NewAbeeDailyQueuedRecurringDebugDeliveryRepository(db, job.AppID, "qc-daily", time.Now().Add(time.Hour)).(*abeeDailyQueuedDeliveryRepository)
			claim := dailyTwoPhaseClaim(t, r, job, draft)
			if _, err := r.FreezeDraft(ctx, *claim, `{"final":true}`, []byte(`[]`), time.Now(), ""); err != nil {
				t.Fatal(err)
			}
			foreign := *r
			foreign.debugRunID = "foreign-daily"
			if err := foreign.MarkSent(ctx, job.ID, "om_wrong"); err == nil {
				t.Fatal("foreign campaign confirmed receipt")
			}
			// Persist confirmed receipts even after publication cutoff, without another send.
			expired := *r
			expired.debugUntil = time.Now().Add(-time.Hour)
			if err := expired.MarkSent(ctx, job.ID, "om_confirmed"); err != nil {
				t.Fatalf("canonical recurring receipt lost: %v", err)
			}
			var count int64
			if err := db.Raw(`SELECT count(*) FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid AND j.status='SENT' AND i.status='SENT' AND i.message_id='om_confirmed'`, job.ID).Scan(&count).Error; err != nil || count != 1 {
				t.Fatalf("receipt not committed atomically: %d %v", count, err)
			}
		})
	}
}
