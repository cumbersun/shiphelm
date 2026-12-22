package logic

import (
	"context"
	"errors"
	"time"
)

// Replay closed windows from the bounded campaign start after a restart.
// Enqueue is idempotent in PostgreSQL: existing jobs (including sent/unknown)
// are never reset. A per-tick budget bounds history/inventory traffic while
// preparation and publication continue in their independent consumers.
func (p *abeeDailySummaryProcessor) scheduleRecurringWindows(ctx context.Context, now time.Time, prefix, chatName string, enqueue func(AbeeDailyDebugRun) error) error {
	if p.debugCampaignStart.IsZero() || !now.Before(p.debugStopAt) {
		return nil
	}
	if p.debugScheduleCursor.IsZero() {
		p.debugScheduleCursor = p.debugCampaignStart
	}

	interval := p.debugInterval
	if interval == 0 {
		interval = 5 * time.Minute
	}
	// Publish recent changes without waiting for a long restart replay. The
	// historical cursor still advances only after successful enqueue, so an
	// unavailable old window remains recoverable and does not hide newer work.
	var priorityErr error
	latestEnd := now
	if latestEnd.After(p.debugCampaignEnd) {
		latestEnd = p.debugCampaignEnd
	}
	previousInterval := p.debugPreviousInterval
	if previousInterval == 0 {
		previousInterval = 5 * time.Minute
	}
	latestSize := interval
	anchor := p.debugCampaignStart
	if !p.debugCadenceStart.IsZero() {
		if latestEnd.Before(p.debugCadenceStart.Add(interval)) {
			if latestEnd.After(p.debugCadenceStart) {
				latestEnd = p.debugCadenceStart
			}
			latestSize = previousInterval
		} else {
			anchor = p.debugCadenceStart
		}
	}
	if latestEnd.After(anchor) {
		latestEnd = anchor.Add(latestEnd.Sub(anchor) / latestSize * latestSize)
		latestStart := latestEnd.Add(-latestSize)
		if latestStart.After(p.debugScheduleCursor) {
			run, err := BuildRecurringAbeeDailyDebugRun(latestEnd, p.environment, chatName, prefix, latestSize, latestSize)
			if err != nil {
				priorityErr = err
			} else {
				priorityErr = enqueue(run)
			}
		}
	}
	for n := 0; n < 6; n++ {
		if err := ctx.Err(); err != nil {
			return errors.Join(priorityErr, err)
		}
		size := interval
		if !p.debugCadenceStart.IsZero() && p.debugScheduleCursor.Before(p.debugCadenceStart) {
			size = previousInterval
		}
		end := p.debugScheduleCursor.Add(size)
		if end.After(p.debugCampaignEnd) || end.After(now) {
			break
		}
		run, err := BuildRecurringAbeeDailyDebugRun(end, p.environment, chatName, prefix, size, size)
		if err != nil {
			return errors.Join(priorityErr, err)
		}
		if err = enqueue(run); err != nil {
			return errors.Join(priorityErr, err)
		}
		p.debugScheduleCursor = run.WindowEnd
	}

	return priorityErr
}
