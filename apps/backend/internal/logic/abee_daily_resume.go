package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"time"
)

// abeeDailyDebugResumeMode separates new future windows from durable recovery.
func abeeDailyDebugResumeMode(end time.Time, clock string, now time.Time) (bool, error) {
	due, err := abeeDailyDeliveryTime(end, clock)
	if err != nil || !due.After(end) {
		return false, fmt.Errorf("one-shot debug delivery must be after its window ")
	}
	return !due.After(now), nil
}

func releaseInterruptedDailyClaim(ctx context.Context, jobs repo.AbeeDailySummaryJobRepository, job repo.AbeeDailySummaryJob) error {
	store, ok := jobs.(interface {
		ReleaseInterruptedClaim(context.Context, repo.AbeeDailySummaryJob) (bool, error)
	})
	if !ok {
		return fmt.Errorf("interrupted claim repository unavailable")
	}
	_, err := store.ReleaseInterruptedClaim(ctx, job)
	return err
}
