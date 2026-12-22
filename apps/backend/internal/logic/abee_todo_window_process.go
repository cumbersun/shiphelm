package logic

import (
	"context"
	"fmt"
	"time"
)

type abeeTodoWindowProgress interface {
	Cursor(context.Context, string, string, string, int, time.Time) (time.Time, error)
	Advance(context.Context, string, string, string, int, time.Time, time.Time, string) error
}

// ProcessAbeeTodoFormalWindow joins the recognition receipt to its durable
// progress cursor. The caller must supply the first eligible baseline from a
// verified membership generation; a later restart cannot move that baseline.
// Collection is deliberately separate so incomplete source coverage never
// enters this terminal path.
func ProcessAbeeTodoFormalWindow(ctx context.Context, progress abeeTodoWindowProgress,
	membership abeeTodoMembershipReader, sources abeeTodoSourceReader, runs abeeTodoRunStore,
	items abeeTodoReviewedSubmissionStore, extractor, reviewer abeeTodoAgentAsker,
	evidence AbeeTodoEvidence, input AbeeTodoAgentRunInput, baseline time.Time,
	now func() time.Time) (AbeeTodoProcessResult, error) {
	if progress == nil || now == nil || input.RunKind != "daily" || baseline.IsZero() {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO formal processing requires progress, daily scope and baseline")
	}
	start, err := time.Parse(time.RFC3339, evidence.WindowStart)
	if err != nil {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO progress has invalid window start: %w", err)
	}
	end, err := time.Parse(time.RFC3339, evidence.WindowEnd)
	if err != nil || baseline.After(start) {
		// A baseline later than this window would silently skip earlier sources.
		if err == nil {
			err = fmt.Errorf("baseline follows window start")
		}
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO progress has invalid window end or baseline: %w", err)
	}
	cursor, err := progress.Cursor(ctx, input.Environment, input.AppID, evidence.ChatID, evidence.MembershipGeneration, baseline)
	if err != nil {
		return AbeeTodoProcessResult{}, err
	}
	var schedules []AbeeTodoBatchSchedule
	if input.BatchSchedule != nil {
		schedules = append(schedules, *input.BatchSchedule)
	}
	plannedStart, plannedEnd, ready, err := NextAbeeTodoFormalWindow(cursor, now(), schedules...)
	if err != nil || !ready || !plannedStart.Equal(start) || !plannedEnd.Equal(end) {
		return AbeeTodoProcessResult{}, fmt.Errorf("Abee TODO evidence is not the next complete formal window")
	}
	result, err := ProcessAbeeTodoEvidence(ctx, membership, sources, runs, items, extractor, reviewer, evidence, input, now)
	if err != nil {
		return result, err
	}
	if result.Disposition != "submitted" && result.Disposition != "already_submitted" && result.Disposition != "no_todo" {
		return result, nil
	}
	if err := progress.Advance(ctx, input.Environment, input.AppID, evidence.ChatID, evidence.MembershipGeneration, start, end, result.RunID); err != nil {
		return result, err
	}
	return result, nil
}
