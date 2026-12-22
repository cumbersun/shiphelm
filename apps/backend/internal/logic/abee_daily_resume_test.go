package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"sync/atomic"
	"testing"
	"time"
)

func TestDailyRestartAfterDueResumesExistingRunWithoutEnqueue(t *testing.T) {
	start := time.Date(2026, 10, 21, 15, 22, 0, 0, abeeDailyZone)
	resume, err := abeeDailyDebugResumeMode(start.Add(25*time.Minute), "15:52", start.Add(40*time.Minute))
	if err != nil || !resume {
		t.Fatalf("past-due durable run cannot restart: resume=%t err=%v", resume, err)
	}
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: jobs, threads: &dailyProcessorThreadsFake{eligible: []string{"oc_bound"}}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound"}}}, debugRun: &AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "req6493-restart", WindowStart: start, WindowEnd: start.Add(25 * time.Minute)}, debugAllAuto: true, debugChatIDs: []string{"oc_bound"}, queuedDebug: true, debugResumeOnly: true}
	p.tick(context.Background(), start.Add(40*time.Minute))
	if len(jobs.enqueued) != 0 || len(jobs.claimedDebug) != 1 || jobs.claimedDebug[0] != "req6493-restart" {
		t.Fatalf("recovery must claim exact existing run, never enqueue: enqueued=%v claimed=%v", jobs.enqueued, jobs.claimedDebug)
	}
}

func TestDailyDebugResumeStillRejectsInvalidSchedule(t *testing.T) {
	end := time.Date(2026, 10, 21, 15, 47, 0, 0, abeeDailyZone)
	if _, err := abeeDailyDebugResumeMode(end, "15:46", end.Add(time.Hour)); err == nil {
		t.Fatal("delivery before window accepted")
	}
	resume, err := abeeDailyDebugResumeMode(end, "15:52", end.Add(-time.Minute))
	if err != nil || resume {
		t.Fatalf("future fresh window changed: %t %v", resume, err)
	}
}

type interruptedDailyJobs struct {
	dailyProcessorJobsFake
	liveContext bool
}

func (f *interruptedDailyJobs) ReleaseInterruptedClaim(ctx context.Context, j repo.AbeeDailySummaryJob) (bool, error) {
	f.liveContext = ctx.Err() == nil
	return f.dailyProcessorJobsFake.Finish(ctx, j, "RETRYABLE", time.Now(), "WORKER_INTERRUPTED")
}
func TestDailyInterruptedWorkerReleasesOnlyItsClaim(t *testing.T) {
	jobs := &interruptedDailyJobs{}
	p := &abeeDailySummaryProcessor{jobs: jobs}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.processClaimed(ctx, repo.AbeeDailySummaryJob{ID: "interrupted", AttemptCount: 1, Phase: "GENERATING"})
	if !jobs.liveContext || jobs.finishStatus != "RETRYABLE" || jobs.finishCode != "WORKER_INTERRUPTED" {
		t.Fatalf("interrupted claim left until long lease expiry: %+v", jobs)
	}
}

func (f *dailyProcessorJobsFake) ClaimDebugWindow(_ context.Context, scope repo.AbeeDailySummaryJob, chatIDs []string, _, _ int) ([]repo.AbeeDailySummaryJob, error) {
	if scope.Environment != "test" || scope.AppID != "app" || len(chatIDs) != 1 || chatIDs[0] != "oc_bound" || scope.WindowStart.IsZero() || scope.WindowEnd.IsZero() {
		return nil, fmt.Errorf("wrong recovery scope")
	}
	f.claimedDebug = append(f.claimedDebug, scope.DebugRunID)
	return nil, nil
}

type blockedDailyHistory struct{ abeeDailyHistoryFake }

func (f *blockedDailyHistory) ListChats(ctx context.Context) ([]larkopenapi.ChatSummary, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type budgetDailyHistory struct {
	abeeDailyHistoryFake
	remaining time.Duration
}

func (f *budgetDailyHistory) ListChats(ctx context.Context) ([]larkopenapi.ChatSummary, error) {
	if deadline, ok := ctx.Deadline(); ok {
		f.remaining = time.Until(deadline)
	}
	return nil, nil
}

func TestDailyRecurringAttemptBudgetIsIndependentOfCollectionCadence(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		budget, cadence, parent time.Duration
		want                    time.Duration
	}{
		{"longer processing", 3 * time.Second, time.Second, time.Minute, 3 * time.Second},
		{"shorter processing", time.Second, 3 * time.Second, time.Minute, time.Second},
		{"default budget", 0, time.Second, time.Hour, 10 * time.Minute},
		{"parent still bounds work", 3 * time.Second, time.Second, 100 * time.Millisecond, 100 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			history := &budgetDailyHistory{}
			p := &abeeDailySummaryProcessor{jobs: &dailyProcessorJobsFake{}, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: history, groupTimeout: tc.budget, debugInterval: tc.cadence}
			ctx, cancel := context.WithTimeout(context.Background(), tc.parent)
			defer cancel()
			start := time.Now().Add(-time.Hour)
			p.processClaimed(ctx, repo.AbeeDailySummaryJob{ID: "separate-budget", Environment: "test", AppID: "app", ChatID: "oc_bound", RunKind: "daily", WindowStart: start, WindowEnd: start.Add(10 * time.Minute), AttemptCount: 1})
			if history.remaining > tc.want || history.remaining < tc.want-50*time.Millisecond {
				t.Fatalf("collection cadence overrode processing/parent budget: got=%s want=%s", history.remaining, tc.want)
			}
		})
	}
}
func TestDailyRecurringHungCollectionReleasesAttemptForLaterWindows(t *testing.T) {
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{jobs: jobs, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: 10 * time.Millisecond, debugInterval: 10 * time.Millisecond}
	start := time.Now().Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: "bounded", Environment: "test", AppID: "app", ChatID: "oc_bound", RunKind: "daily", WindowStart: start, WindowEnd: start.Add(10 * time.Minute), AttemptCount: 1}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { p.processClaimed(ctx, j); close(done) }()
	select {
	case <-done:
	case <-time.After(150 * time.Millisecond):
		cancel()
		<-done
		t.Fatal("one stuck collection retained the worker beyond its configured attempt budget")
	}
	if jobs.finishStatus != "RETRYABLE" || jobs.finishCode != "PROCESSING_ERROR" {
		t.Fatalf("timed out attempt lost its persistent retry: %+v", jobs)
	}
}

func TestDailyFormalHungCollectionHasBoundedAttempt(t *testing.T) {
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{jobs: jobs, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: 10 * time.Millisecond}
	start := time.Now().Add(-time.Hour)
	j := repo.AbeeDailySummaryJob{ID: "formal-bounded", Environment: "test", AppID: "app", ChatID: "oc_bound", RunKind: "daily", WindowStart: start, WindowEnd: start.Add(time.Hour), AttemptCount: 1}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { p.processClaimed(ctx, j); close(done) }()
	select {
	case <-done:
	case <-time.After(150 * time.Millisecond):
		cancel()
		<-done
		t.Fatal("formal generation held worker without bounded timeout")
	}
	if jobs.finishStatus != "RETRYABLE" {
		t.Fatalf("lost durable retry: %+v", jobs)
	}
}

type interruptedOrdinaryStore struct {
	ordinaryDailyJobStore
	released bool
}

func (s *interruptedOrdinaryStore) SetPhase(ctx context.Context, _ repo.AbeeDailySummaryJob, _ string) (bool, error) {
	return false, ctx.Err()
}
func (s *interruptedOrdinaryStore) ReleaseInterruptedClaim(ctx context.Context, j repo.AbeeDailySummaryJob) (bool, error) {
	s.released = ctx.Err() == nil && j.ID == "ordinary-interrupted"
	return s.released, nil
}
func TestDailyOrdinaryWrapperForwardsInterruptedClaimRelease(t *testing.T) {
	inner := &interruptedOrdinaryStore{}
	outer := ordinaryDailyDBStore{ordinaryDailyJobStore: inner}
	err := releaseInterruptedDailyClaim(context.Background(), outer, repo.AbeeDailySummaryJob{ID: "ordinary-interrupted"})
	if err != nil || !inner.released {
		t.Fatalf("ordinary interrupted claim stranded behind wrapper: released=%v err=%v", inner.released, err)
	}
}

func TestDailyOrdinaryCancelledProcessorReleasesThroughWrapper(t *testing.T) {
	inner := &interruptedOrdinaryStore{}
	p := &abeeDailySummaryProcessor{jobs: ordinaryDailyDBStore{ordinaryDailyJobStore: inner}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.processClaimed(ctx, repo.AbeeDailySummaryJob{ID: "ordinary-interrupted", AttemptCount: 1, Phase: "GENERATING"})
	if !inner.released {
		t.Fatal("ordinary cancellation did not durably release claim")
	}
}

type renewalCancellationJobs struct {
	interruptedDailyJobs
	entered    chan struct{}
	renew      func(context.Context) (bool, error)
	finishLive bool
}

func (f *renewalCancellationJobs) ExtendLease(ctx context.Context, _ repo.AbeeDailySummaryJob, _ int) (bool, error) {
	close(f.entered)
	return f.renew(ctx)
}
func (f *renewalCancellationJobs) Finish(ctx context.Context, j repo.AbeeDailySummaryJob, status string, at time.Time, code string) (bool, error) {
	f.finishLive = ctx.Err() == nil
	return f.dailyProcessorJobsFake.Finish(ctx, j, status, at, code)
}

func TestDailyInFlightRenewalCancellationReleasesClaim(t *testing.T) {
	for _, mode := range []string{"deadline-error", "deadline-false", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			jobs := &renewalCancellationJobs{entered: make(chan struct{})}
			jobs.renew = func(ctx context.Context) (bool, error) {
				<-ctx.Done()
				if mode == "deadline-false" {
					return false, nil
				}
				return false, ctx.Err()
			}
			p := &abeeDailySummaryProcessor{jobs: jobs, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: 100 * time.Millisecond}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan struct{})
			go func() {
				p.processClaimedWithHeartbeat(ctx, repo.AbeeDailySummaryJob{ID: "renewal-cancelled", Environment: "test", AppID: "app", ChatID: "oc_bound", WindowStart: time.Now().Add(-time.Hour), WindowEnd: time.Now().Add(-time.Minute), AttemptCount: 1}, time.Millisecond)
				close(done)
			}()
			select {
			case <-jobs.entered:
			case <-time.After(time.Second):
				t.Fatal("renewal not entered")
			}
			if mode == "shutdown" {
				cancel()
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("cancelled renewal stranded worker")
			}
			if mode == "shutdown" {
				if !jobs.liveContext || jobs.finishCode != "WORKER_INTERRUPTED" {
					t.Fatalf("shutdown claim stranded: %+v", jobs)
				}
			} else if !jobs.finishLive || jobs.finishStatus != "RETRYABLE" || jobs.finishCode != "PROCESSING_ERROR" {
				t.Fatalf("deadline renewal cancellation lost persistent retry: %+v", jobs)
			}
		})
	}
}

func TestDailyRealLeaseLossNeverFinishesStaleClaim(t *testing.T) {
	jobs := &renewalCancellationJobs{entered: make(chan struct{}), renew: func(context.Context) (bool, error) { return false, nil }}
	p := &abeeDailySummaryProcessor{jobs: jobs, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: time.Second}
	p.processClaimedWithHeartbeat(context.Background(), repo.AbeeDailySummaryJob{ID: "lost", Environment: "test", AppID: "app", ChatID: "oc_bound", WindowStart: time.Now().Add(-time.Hour), WindowEnd: time.Now().Add(-time.Minute), AttemptCount: 1}, time.Millisecond)
	if jobs.finishStatus != "" || jobs.liveContext {
		t.Fatalf("stale ownership modified job: %+v", jobs)
	}
}

func TestDailyRenewalDeadlineBatchReleasesOtherChatsAndFollowingWindows(t *testing.T) {
	for _, concurrency := range []int{10, 20, 30} {
		for _, hung := range []int{1, 5, concurrency} {
			t.Run(fmt.Sprintf("c%d-hung%d", concurrency, hung), func(t *testing.T) {
				start := time.Now().Add(-time.Hour)
				var jobs []repo.AbeeDailySummaryJob
				for i := 0; i < concurrency; i++ {
					for w := 0; w < 2; w++ {
						jobs = append(jobs, repo.AbeeDailySummaryJob{ID: fmt.Sprintf("%d/%d", i, w), ChatID: fmt.Sprintf("oc_%d", i), Environment: "test", AppID: "app", RunKind: "daily", WindowStart: start.Add(time.Duration(w) * time.Minute), WindowEnd: start.Add(time.Duration(w+1) * time.Minute), AttemptCount: 1})
					}
				}
				var retried, healthy atomic.Int32
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				runAbeeDailyClaimedBatchLimited(ctx, jobs, concurrency, func(ctx context.Context, j repo.AbeeDailySummaryJob) {
					var group, window int
					fmt.Sscanf(j.ID, "%d/%d", &group, &window)
					if group < hung && window == 0 {
						state := &renewalCancellationJobs{entered: make(chan struct{}), renew: func(ctx context.Context) (bool, error) { <-ctx.Done(); return false, ctx.Err() }}
						p := &abeeDailySummaryProcessor{jobs: state, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &blockedDailyHistory{}, groupTimeout: 100 * time.Millisecond}
						p.processClaimedWithHeartbeat(ctx, j, time.Millisecond)
						if state.finishLive && state.finishStatus == "RETRYABLE" && state.finishCode == "PROCESSING_ERROR" {
							retried.Add(1)
						}
					} else {
						state := &dailyProcessorJobsFake{}
						p := &abeeDailySummaryProcessor{jobs: state, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}}, groupTimeout: time.Second}
						p.processClaimed(ctx, j)
						if state.noChangeReason == "NO_MESSAGES" {
							healthy.Add(1)
						}
					}
				})
				if ctx.Err() != nil || int(retried.Load()) != hung || int(healthy.Load()) != 2*concurrency-hung {
					t.Fatalf("branch/window stranded: retry=%d healthy=%d err=%v", retried.Load(), healthy.Load(), ctx.Err())
				}
			})
		}
	}
}
