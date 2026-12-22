package repo

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type AbeeTodoRollingCadence struct {
	Start              time.Time
	Interval           time.Duration
	PreviousInterval   time.Duration
	MembershipBaseline time.Time
}

// CompletedRollingWindows resumes the original QC collection pass without
// recomputing evidence against a newer conversation context. Source edits and
// unread resources retain their independent persistent reconciliation workers.
// Only an exact campaign, generation and expert contract may reuse a receipt.
// Retry-only and reduced evidence receipts cover a subset of the window, even
// when ready/no_todo. They cannot complete collection of its other sources.
func (r *AbeeTodoRunRepository) CompletedRollingWindows(ctx context.Context, environment, app, chat string, generation int, campaign, contract string, start, end time.Time, cadence ...AbeeTodoRollingCadence) ([]time.Time, error) {
	if r == nil || r.db == nil || environment != "test" || app == "" || app != strings.TrimSpace(app) || chat == "" || chat != strings.TrimSpace(chat) || generation < 1 || campaign == "" || campaign != strings.TrimSpace(campaign) || !abeeTodoDigestPattern.MatchString(contract) || start.IsZero() || !end.After(start) || end.Sub(start) > 120*time.Hour {
		return nil, fmt.Errorf("rolling receipts require exact bounded test campaign")
	}
	change := AbeeTodoRollingCadence{Start: start, Interval: 5 * time.Minute}
	if len(cadence) > 1 {
		return nil, fmt.Errorf("rolling receipts require one cadence")
	}
	if len(cadence) == 1 {
		change = cadence[0]
	}
	if change.PreviousInterval == 0 {
		change.PreviousInterval = 5 * time.Minute
	}
	if change.PreviousInterval != 5*time.Minute && change.PreviousInterval != 10*time.Minute {
		return nil, fmt.Errorf("invalid previous rolling cadence")
	}
	if !ValidAbeeQCCollectionWindow(change.Interval) || change.Start.Before(start) || !change.Start.Before(end) || change.Start.Sub(start)%change.PreviousInterval != 0 {
		return nil, fmt.Errorf("rolling receipts require valid bounded cadence")
	}
	var rows []struct {
		Start time.Time `gorm:"column:window_start"`
		End   time.Time `gorm:"column:window_end"`
	}
	err := r.db.WithContext(ctx).Raw(`SELECT DISTINCT window_start, window_end FROM lark_abee_group_todo_runs
WHERE environment=? AND app_id=? AND chat_id=? AND membership_generation=?
 AND run_kind='debug' AND debug_run_id=? AND contract_digest=?
 AND coalesce(source_edit_message_id,'')='' AND window_start>=? AND window_end<=?
 AND coalesce(resource_partition->'retry_source_handles','[]'::jsonb)='[]'::jsonb
 AND coalesce(resource_partition->'read_only_source_handles','[]'::jsonb)='[]'::jsonb
 AND reviewed_at IS NOT NULL
 AND review_digest IS NOT NULL AND (review_disposition='no_todo' OR
 (review_disposition='ready' AND submitted_at IS NOT NULL)) ORDER BY window_start`, environment, app, chat, generation, campaign, contract, start.UTC(), end.UTC()).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load rolling receipts: %w", err)
	}
	out := make([]time.Time, 0, len(rows))
	for _, r := range rows {
		if !change.MembershipBaseline.IsZero() && r.Start.Before(change.MembershipBaseline) {
			continue
		}
		anchor, interval := start, change.PreviousInterval
		if !r.Start.Before(change.Start) {
			anchor, interval = change.Start, change.Interval
		}
		canonicalStart := r.Start
		if !change.MembershipBaseline.IsZero() && r.Start.Equal(change.MembershipBaseline) && r.Start.Sub(anchor)%interval != 0 {
			canonicalStart = anchor.Add((r.Start.Sub(anchor) / interval) * interval)
		}
		if canonicalStart.Before(start) || canonicalStart.Sub(anchor)%interval != 0 || !r.End.Equal(canonicalStart.Add(interval)) {
			continue
		}
		if canonicalStart.Before(change.Start) && r.End.After(change.Start) {
			continue
		}
		out = append(out, canonicalStart)
	}
	return out, nil
}
