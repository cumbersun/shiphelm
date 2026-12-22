package repo

import (
	"context"
	"testing"
	"time"
)

// The claim snapshot precedes SetPhase. Releasing a failed attempt must retain
// the last persisted stage, rather than restoring that stale snapshot's stage.
func TestAbeeDailyTwoPhaseIntegrationFinishKeepsPersistedFailureStage(t *testing.T) {
	for _, status := range []string{"RETRYABLE", "INCOMPLETE"} {
		for _, phase := range []string{"VERIFYING", "GENERATING"} {
			t.Run(status+"/"+phase, func(t *testing.T) {
				db, _, job, _ := dailyTwoPhaseFixture(t)
				job.Phase = "COLLECTING"
				store := &abeeDailySummaryJobRepository{db: db}
				if ok, err := store.SetPhase(context.Background(), job, phase); err != nil || !ok {
					t.Fatalf("set stage: %v %v", ok, err)
				}
				if ok, err := store.Finish(context.Background(), job, status, time.Now().Add(time.Minute), "PROCESSING_ERROR"); err != nil || !ok {
					t.Fatalf("release: %v %v", ok, err)
				}
				var current AbeeDailySummaryJob
				if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&current).Error; err != nil {
					t.Fatal(err)
				}
				if current.Status != status || current.Phase != phase || current.AttemptCount != job.AttemptCount {
					t.Fatalf("failure stage replaced by stale claim: status=%s phase=%s attempt=%d; want %s/%s/%d", current.Status, current.Phase, current.AttemptCount, status, phase, job.AttemptCount)
				}
				dailyTwoPhaseNoIntent(t, db)
			})
		}
	}
}

func TestAbeeDailyTwoPhaseIntegrationFinishStageStillFencesTerminalAndStaleClaims(t *testing.T) {
	db, _, job, _ := dailyTwoPhaseFixture(t)
	store := &abeeDailySummaryJobRepository{db: db}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET attempt_count=4,phase='GENERATING' WHERE id=?::uuid`, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Finish(context.Background(), job, "RETRYABLE", time.Now().Add(time.Minute), "PROCESSING_ERROR"); err != nil || ok {
		t.Fatalf("stale claim released successor: %v %v", ok, err)
	}
	job.AttemptCount, job.Phase = 4, "COLLECTING"
	if ok, err := store.Finish(context.Background(), job, "RETRYABLE", time.Now().Add(time.Minute), "PROCESSING_ERROR"); err != nil || !ok {
		t.Fatalf("final release: %v %v", ok, err)
	}
	var current AbeeDailySummaryJob
	if err := db.Raw(`SELECT * FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&current).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status != "FAILED_FINAL" || current.Phase != "DONE" || current.LockedUntil != nil {
		t.Fatalf("terminal state changed: status=%s phase=%s locked=%v", current.Status, current.Phase, current.LockedUntil != nil)
	}
	dailyTwoPhaseNoIntent(t, db)
}
