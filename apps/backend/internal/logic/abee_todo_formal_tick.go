package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type abeeTodoJoinedSnapshotReader interface {
	JoinedChats(context.Context, string, string, time.Time, time.Duration) ([]string, bool, error)
}

type AbeeTodoFormalTickResult struct {
	EligibleGroups  int
	ProcessedGroups int
	FailedGroups    int
}

// RunAbeeTodoFormalTick dispatches at most one window per group from a single
// fresh, complete membership snapshot. A failed group cannot suppress another
// group's work or be reported as an empty successful window. The caller owns
// the app-scoped lease for this entire tick.
func RunAbeeTodoFormalTick(ctx context.Context, membership abeeTodoJoinedSnapshotReader,
	environment, appID string, now time.Time, maxAge time.Duration, concurrency int,
	process func(context.Context, string) (bool, error), groupTimeout ...time.Duration) (AbeeTodoFormalTickResult, error) {
	if membership == nil || process == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		now.IsZero() || maxAge <= 0 || concurrency < 1 || concurrency > 64 {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("Abee TODO formal tick requires scoped snapshot, clock and bounded workers")
	}
	ids, fresh, err := membership.JoinedChats(ctx, environment, appID, now, maxAge)
	if err != nil {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("read Abee TODO joined groups: %w", err)
	}
	if !fresh {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("Abee TODO joined-group snapshot is stale")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !strings.HasPrefix(id, "oc_") || len(id) <= len("oc_") || id != strings.TrimSpace(id) || seen[id] {
			return AbeeTodoFormalTickResult{}, fmt.Errorf("Abee TODO joined-group snapshot has invalid or duplicate chat")
		}
		seen[id] = true
	}
	return runAbeeTodoGroupBatch(ctx, ids, concurrency, process, groupTimeout...)
}

// A batch is bounded at the group boundary: each unique group has at most one
// active window and one failure does not cancel the remaining group jobs.
func runAbeeTodoGroupBatch(ctx context.Context, ids []string, concurrency int, process func(context.Context, string) (bool, error), groupTimeout ...time.Duration) (AbeeTodoFormalTickResult, error) {
	if concurrency < 1 || concurrency > 64 || process == nil {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("invalid TODO group batch")
	}
	timeout := 8 * time.Minute
	if len(groupTimeout) > 1 {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("one group timeout required")
	}
	if len(groupTimeout) == 1 {
		timeout = groupTimeout[0]
	}
	if timeout <= 0 {
		return AbeeTodoFormalTickResult{}, fmt.Errorf("positive group timeout required")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return AbeeTodoFormalTickResult{}, fmt.Errorf("group batch requires unique nonempty groups")
		}
		seen[id] = true
	}
	result := AbeeTodoFormalTickResult{EligibleGroups: len(ids)}
	if len(ids) == 0 {
		return result, nil
	}
	jobs := make(chan string)
	type outcome struct {
		id        string
		processed bool
		err       error
	}
	outcomes := make(chan outcome, len(ids))
	var workers sync.WaitGroup
	for i := 0; i < concurrency && i < len(ids); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for id := range jobs {
				if ctx.Err() != nil {
					return
				}
				groupCtx, cancel := newAbeeTodoGroupContext(ctx, timeout)
				processed, err := process(groupCtx, id)
				if err == nil && groupCtx.Err() != nil {
					err = groupCtx.Err()
					processed = false
				}
				cancel()
				outcomes <- outcome{id: id, processed: processed, err: err}
			}
		}()
	}
dispatch:
	for _, id := range ids {
		select {
		case <-ctx.Done():
			break dispatch
		case jobs <- id:
		}
	}
	close(jobs)
	workers.Wait()
	close(outcomes)
	var failures []error
	for item := range outcomes {
		if item.err != nil {
			result.FailedGroups++
			failures = append(failures, fmt.Errorf("Abee TODO group %s: %w", item.id, item.err))
		} else if item.processed {
			result.ProcessedGroups++
		}
	}
	if ctx.Err() != nil {
		failures = append(failures, ctx.Err())
	}
	return result, errors.Join(failures...)
}
