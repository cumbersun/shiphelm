package repo

import (
	"context"
	"testing"
	"time"
)

func TestFormalReplayGenerationRetainsHistoryAndStopsAfterOneFailure(t *testing.T) {
	db, _, j, _ := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	if err := db.Exec(`CREATE TABLE lark_abee_daily_thread_coverage(environment text,app_id text,chat_id text,covered_from timestamptz,covered_until timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_abee_daily_thread_coverage VALUES ('prod',?,?,?,?)`, j.AppID, j.ChatID, j.WindowStart, j.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET environment='prod',status='RETRYABLE',attempt_count=4,available_at=now(),locked_until=NULL,last_error_code=? WHERE id=?`, dailyReplayGeneration, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	r := &abeeDailySummaryJobRepository{db: db, testEnvironment: "prod", testAppID: j.AppID}
	for _, n := range []int{5, 6} {
		jobs, err := r.Claim(ctx, 1, 300)
		if err != nil || len(jobs) != 1 || jobs[0].AttemptCount != n {
			t.Fatalf("claim %d jobs=%v err=%v", n, len(jobs), err)
		}
		if n == 5 {
			if ok, err := r.ReleaseInterruptedClaim(ctx, jobs[0]); err != nil || !ok {
				t.Fatalf("release %v %v", ok, err)
			}
		} else if ok, err := r.Finish(ctx, jobs[0], "RETRYABLE", time.Now(), "PROCESSING_ERROR"); err != nil || !ok {
			t.Fatalf("finish %v %v", ok, err)
		}
	}
	var row AbeeDailySummaryJob
	if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?`, j.ID).Scan(&row).Error; err != nil || row.Status != "FAILED_FINAL" || row.AttemptCount != 6 || row.InterruptionCount != 1 {
		t.Fatalf("final status=%s attempts=%d interruptions=%d err=%v", row.Status, row.AttemptCount, row.InterruptionCount, err)
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestFormalReplayPreparationRequiresCorrectStageAndStopsAfterOneFailure(t *testing.T) {
	for _, marker := range []string{dailyReplayPrepare, dailyReplayGeneration, "TEST_REPAIR_GRANTED", "DELIVERY_PRECHECK_FAILED"} {
		t.Run(marker, func(t *testing.T) {
			db, r, j, d := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			if err := r.StageDraft(ctx, j, d, time.Now().Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
			r.environment = "prod"
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET environment='prod',delivery_attempt_count=4,last_error_code=? WHERE id=?`, marker, j.ID).Error; err != nil {
				t.Fatal(err)
			}
			claim, err := r.ClaimDraft(ctx)
			if err != nil || (claim != nil) != (marker == dailyReplayPrepare) {
				t.Fatalf("claim=%v err=%v", claim != nil, err)
			}
			if claim != nil {
				if claim.Attempt != 5 {
					t.Fatal(claim.Attempt)
				}
				if err := r.RetryDraft(ctx, *claim, "DELIVERY_PRECHECK_FAILED"); err != nil {
					t.Fatal(err)
				}
			}
			var state string
			if err := db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?`, j.ID).Scan(&state).Error; err != nil || state != "FAILED_FINAL" {
				t.Fatalf("state=%s err=%v", state, err)
			}
			dailyTwoPhaseNoIntent(t, db)
		})
	}
}
