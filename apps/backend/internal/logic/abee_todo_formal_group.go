package logic

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrAbeeTodoWindowDeferred = errors.New("Abee TODO window requires follow-up evidence")

type abeeTodoHistorySourceReader interface {
	AbeeDailyHistoryReader
	abeeTodoSourceReader
}

// RunAbeeTodoFormalGroup handles at most one completed window for one joined
// group. The durable progress cursor and matching review receipt determine
// whether a retry does work. The caller must run this under the app-scoped DB
// lease; this function does not make a cross-process scheduling claim itself.
func RunAbeeTodoFormalGroup(ctx context.Context, chatID string,
	membership abeeTodoMembershipReader, binding abeeTodoBindingReader,
	reader abeeTodoHistorySourceReader, index abeeTodoThreadIndex,
	progress abeeTodoWindowProgress, runs abeeTodoRunStore,
	items abeeTodoReviewedSubmissionStore, extractor, reviewer abeeTodoAgentAsker,
	input AbeeTodoAgentRunInput, now func() time.Time) (AbeeTodoProcessResult, bool, error) {
	if now == nil || membership == nil || binding == nil || reader == nil || index == nil || progress == nil ||
		input.RunKind != "daily" || input.MembershipMaxAge <= 0 {
		return AbeeTodoProcessResult{}, false, fmt.Errorf("Abee TODO formal group requires complete daily readers and scope")
	}
	if !input.BatchTestEnd.IsZero() && input.BatchSchedule != nil && !now().Before(input.BatchSchedule.SendAfter(input.BatchTestEnd).Add(time.Hour)) {
		return AbeeTodoProcessResult{}, false, nil
	}
	status, err := membership.Status(ctx, input.Environment, input.AppID, chatID, now(), input.MembershipMaxAge)
	if err != nil {
		return AbeeTodoProcessResult{}, false, fmt.Errorf("read Abee TODO formal group membership: %w", err)
	}
	baseline, err := AbeeTodoFormalBaseline(status, now())
	if err != nil {
		return AbeeTodoProcessResult{}, false, err
	}
	group, err := LoadAbeeTodoGroupContext(ctx, membership, binding, input.Environment, input.AppID, chatID, now(), input.MembershipMaxAge)
	if err != nil {
		return AbeeTodoProcessResult{}, false, err
	}
	if group.MembershipGeneration != status.Generation {
		return AbeeTodoProcessResult{}, false, fmt.Errorf("Abee TODO group rejoined during formal scheduling")
	}
	if !input.BatchTestStart.IsZero() && baseline.Before(input.BatchTestStart) {
		baseline = input.BatchTestStart
	}
	cursor, err := progress.Cursor(ctx, input.Environment, input.AppID, chatID, group.MembershipGeneration, baseline)
	if err != nil {
		return AbeeTodoProcessResult{}, false, err
	}
	clock := now()
	if !input.BatchTestEnd.IsZero() && clock.After(input.BatchTestEnd) {
		clock = input.BatchTestEnd
	}
	if cursor.After(clock) {
		return AbeeTodoProcessResult{}, false, nil
	}
	var schedules []AbeeTodoBatchSchedule
	if input.BatchSchedule != nil {
		schedules = append(schedules, *input.BatchSchedule)
	}
	start, end, ready, err := NextAbeeTodoFormalWindow(cursor, clock, schedules...)
	if err != nil || !ready {
		return AbeeTodoProcessResult{}, false, err
	}
	// Collection progress and thread coverage are separate: a resumed test or
	// schedule may start after the last indexed interval. Read that gap without
	// presenting its messages as new task candidates.
	coverageBaseline := baseline
	if existing, ok := index.(interface {
		CoverageBaseline(context.Context, string, string, string, int, time.Time) (time.Time, error)
	}); ok {
		coverageBaseline, err = existing.CoverageBaseline(ctx, input.Environment, input.AppID, chatID, group.MembershipGeneration, baseline)
		if err != nil {
			return AbeeTodoProcessResult{}, false, err
		}
	}
	recalledSources, _ := items.(abeeTodoRecalledSourceReader)
	collection := AbeeTodoIndexedWindowInput{Window: AbeeTodoWindowCollectionInput{
		Environment: input.Environment, AppID: input.AppID, Group: group,
		RunKind: input.RunKind, DebugRunID: input.DebugRunID, RetrySourceIDs: input.RetrySourceIDs,
		WindowStart: start, WindowEnd: end, MembershipMaxAge: input.MembershipMaxAge,
		ResourceLookup: input.ResourceLookup, RecalledSources: recalledSources,
	}, Baseline: coverageBaseline}
	if coverageBaseline.Before(start) {
		covered, e := index.CoverageReady(ctx, input.Environment, input.AppID, chatID, group.MembershipGeneration, coverageBaseline, start)
		if e != nil {
			return AbeeTodoProcessResult{}, false, e
		}
		if !covered {
			if _, e = BackfillAbeeTodoThreads(ctx, reader, membership, index, collection, 1, now); e != nil {
				return AbeeTodoProcessResult{}, false, e
			}
		}
	}
	evidence, err := CollectAbeeTodoIndexedWindowEvidence(ctx, reader, membership, index, collection, now)
	if err != nil {
		return AbeeTodoProcessResult{}, false, err
	}
	input.ReviewFailures, _ = index.(abeeTodoResourceFailureRecorder)
	result, err := ProcessAbeeTodoFormalWindow(ctx, progress, membership, reader, runs, items,
		extractor, reviewer, evidence, input, baseline, now)
	if err != nil {
		return result, false, err
	}
	if result.Disposition == "deferred" {
		return result, false, ErrAbeeTodoWindowDeferred
	}
	return result, result.Disposition == "submitted" || result.Disposition == "already_submitted" || result.Disposition == "no_todo", nil
}
