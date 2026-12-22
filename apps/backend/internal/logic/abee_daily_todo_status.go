package logic

import (
	"context"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/logx"
)

const abeeDailyTodoStatusMaxItems = 1000

type abeeDailyTodoStatusSupport struct {
	candidates         abeeTodoStatusCandidatesReader
	getter             abeeTodoTaskGetter
	snapshots          repo.AbeeDailyTodoStatusSnapshotRepository
	checkConcurrency   int
	readMaxSeconds     int
	debugRunID         string
	ordinaryCandidates func(int) abeeTodoStatusCandidatesReader
}

type abeeDailyTodoStatusChange struct {
	current  []AbeeTodoStatusFact
	changed  []AbeeTodoStatusFact
	snapshot []byte
}

func (s *abeeDailyTodoStatusSupport) prepare(ctx context.Context, job repo.AbeeDailySummaryJob) (abeeDailyTodoStatusChange, error) {
	return s.prepareForSources(ctx, job, nil)
}

func dailyTaskCheckBudget(configured int) (time.Duration, error) {
	if configured == 0 {
		configured = 8
	}
	if configured < 1 || configured > 10 {
		return 0, fmt.Errorf("DailySummaryTaskCheckMaxSeconds must be 1..10 or zero")
	}
	return time.Duration(configured) * time.Second, nil
}

func (s *abeeDailyTodoStatusSupport) prepareForSources(ctx context.Context, job repo.AbeeDailySummaryJob, sources []repo.AbeeDailyBodySource) (abeeDailyTodoStatusChange, error) {
	if s == nil || (s.candidates == nil && s.ordinaryCandidates == nil) || s.getter == nil || s.snapshots == nil {
		return abeeDailyTodoStatusChange{}, fmt.Errorf("Abee daily TODO status dependencies are unavailable")
	}
	debugRunID := ""
	checkedAt := time.Now()
	recognitionCutoff := job.WindowEnd
	if job.RunKind == "debug" {
		debugRunID = strings.TrimSpace(s.debugRunID)
		mapped := job.DebugRunID == debugRunID
		if !mapped && debugRunID != "" {
			window, err := BuildRecurringAbeeDailyDebugRun(job.WindowEnd, job.Environment, "auto_requirement_chats", debugRunID+"-daily", job.WindowEnd.Sub(job.WindowStart), job.WindowEnd.Sub(job.WindowStart))
			mapped = err == nil && job.DebugRunID == window.RunID && job.WindowStart.Equal(window.WindowStart) && job.WindowEnd.Equal(window.WindowEnd)
		}
		if job.Environment != "test" || debugRunID == "" || !mapped {
			return abeeDailyTodoStatusChange{}, fmt.Errorf("Abee daily TODO status debug run requires exact test mapping")
		}
		// Debug recognition runs after collection closes. Its exact campaign
		// mapping isolates candidates; use the publication check time so the
		// same window's newly reviewed tasks can reach the final card.
		recognitionCutoff = checkedAt
	}
	previous, _, err := s.snapshots.LatestPublishedTodoStatuses(ctx, job)
	if err != nil {
		return abeeDailyTodoStatusChange{}, err
	}
	candidates := s.candidates
	if job.GroupScope == "unbound" {
		if job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil {
			return abeeDailyTodoStatusChange{}, fmt.Errorf("ordinary TODO status requires exact join generation")
		}
		if s.ordinaryCandidates == nil {
			return abeeDailyTodoStatusChange{}, fmt.Errorf("ordinary TODO status generation reader unavailable")
		}
		candidates = s.ordinaryCandidates(job.MembershipGeneration)
	}
	concurrency := s.checkConcurrency
	if concurrency == 0 {
		concurrency = 4
	}
	budget, err := dailyTaskCheckBudget(s.readMaxSeconds)
	if err != nil {
		return abeeDailyTodoStatusChange{}, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if available := remaining * 4 / 5; available < budget {
			budget = available
		}
	}
	readCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	priority := make(map[string]bool, len(sources))
	for _, source := range sources {
		priority[source.MessageID] = true
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(job.ID + "/" + job.ChatID + "/" + job.WindowEnd.UTC().Format(time.RFC3339Nano)))
	offset := int(h.Sum64() % abeeDailyTodoStatusMaxItems)
	current, err := collectAbeeTodoStatusFactsWithReadContext(ctx, readCtx, candidates, s.getter, AbeeTodoStatusScope{
		Environment: job.Environment, AppID: job.AppID, ChatID: job.ChatID, RunKind: job.RunKind,
		DebugRunID: debugRunID, WindowEnd: recognitionCutoff,
	}, checkedAt, abeeDailyTodoStatusMaxItems, concurrency, offset, priority)
	if err != nil {
		return abeeDailyTodoStatusChange{}, err
	}
	unverified, readFailures := 0, 0
	const maxReadFailureDetails = 8
	for _, fact := range current {
		if fact.Status == "unverified" {
			unverified++
			if fact.ReadFailureClass != "" {
				if readFailures < maxReadFailureDetails {
					logx.Errorf("[abee-daily-summary] task read unverified: job_id=%s item_id=%s failure_class=%s api_code=%d", job.ID, fact.ItemID, fact.ReadFailureClass, fact.ReadFailureCode)
				}
				readFailures++
			}
		}
	}
	omitted := readFailures - maxReadFailureDetails
	if omitted < 0 {
		omitted = 0
	}
	logx.Infof("[abee-daily-summary] task status checks: job_id=%s total=%d unverified=%d concurrency=%d read_failures=%d detail_omitted=%d", job.ID, len(current), unverified, concurrency, readFailures, omitted)
	changed, snapshot, err := DiffAbeeTodoStatusFacts(current, previous)
	if err != nil {
		return abeeDailyTodoStatusChange{}, err
	}
	return abeeDailyTodoStatusChange{current: current, changed: changed, snapshot: snapshot}, nil
}

func (s *abeeDailyTodoStatusSupport) stage(ctx context.Context, job repo.AbeeDailySummaryJob, change abeeDailyTodoStatusChange) error {
	if s == nil || s.snapshots == nil || len(change.snapshot) == 0 {
		return fmt.Errorf("Abee daily TODO status snapshot is unavailable")
	}
	return s.snapshots.StageTodoStatusSnapshot(ctx, job, change.snapshot)
}
