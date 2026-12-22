package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	"sort"
	"time"
)

// Called under the dedicated retry lease. Retry only creates candidates for
// recorded failed sources; all readable messages remain review context.
func runAbeeTodoResourceRetry(ctx context.Context, index *repo.AbeeTodoThreadRepository,
	membership abeeTodoMembershipReader, binding abeeTodoBindingReader, reader abeeTodoHistorySourceReader,
	runs abeeTodoRunStore, items abeeTodoReviewedSubmissionStore, extractor, reviewer abeeTodoAgentAsker,
	input AbeeTodoAgentRunInput, chats []string, maxAttempts int, groupTimeout ...time.Duration) {
	timeout := 8 * time.Minute
	if len(groupTimeout) > 0 {
		timeout = groupTimeout[0]
	}
	if err := index.QueueLateMessageCoordinates(ctx, input.Environment, input.AppID, input.RunKind, input.DebugRunID, chats, input.MembershipMaxAge); err != nil {
		logx.Errorf("[abee-todo] late source discovery failed: %v", err)
	}
	claim, err := index.ClaimResourceRetry(ctx, input.Environment, input.AppID, input.RunKind, input.DebugRunID, chats, maxAttempts)
	if err != nil {
		logx.Errorf("[abee-todo] resource retry claim failed: %v", err)
		return
	}
	if claim == nil {
		return
	}
	input.ExpectedRunID = claim.ContinuationRunID
	groupCtx, cancelGroup := newAbeeTodoGroupContext(ctx, timeout)
	stillFailed, processErr := runAbeeTodoResourceClaim(groupCtx, index, *claim, func(claimCtx context.Context) (map[string]string, error) {
		return processAbeeTodoResourceRetry(claimCtx, *claim, membership, binding, reader, index, runs, items, extractor, reviewer, input)
	})
	cancelGroup()
	persistCtx, stopPersist := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stopPersist()
	if finishErr := index.FinishResourceRetry(persistCtx, *claim, stillFailed, processErr == nil); finishErr != nil {
		logx.Errorf("[abee-todo] resource retry finish failed: %v", finishErr)
	}
	if processErr != nil {
		logx.Errorf("[abee-todo] resource retry failed: id=%s error=%v", claim.ID, processErr)
	}
}

// A missing historical target must not serialize unrelated resource recovery.
func processAbeeTodoResourceRetry(ctx context.Context, claim repo.AbeeTodoResourceRetry,
	membership abeeTodoMembershipReader, binding abeeTodoBindingReader, reader abeeTodoHistorySourceReader,
	index abeeTodoThreadIndex, runs abeeTodoRunStore, items abeeTodoReviewedSubmissionStore,
	extractor, reviewer abeeTodoAgentAsker, input AbeeTodoAgentRunInput) (map[string]string, error) {
	ctx = withAbeeTodoExpertBudget(ctx, input.ExpertCallsPerRun)
	var failures map[string]string
	if err := json.Unmarshal(claim.FailedSources, &failures); err != nil {
		return nil, err
	}
	parts := abeeTodoResourceRetryParts(failures)
	out := map[string]string{}
	checkpointPending := false
	for _, part := range parts {
		next := claim
		next.FailedSources, _ = json.Marshal(part)
		pending, err := processAbeeTodoResourceRetryPart(ctx, next, membership, binding, reader, index, runs, items, extractor, reviewer, input)
		if err != nil {
			checkpointPending = checkpointPending || errors.Is(err, errAbeeTodoReviewCheckpointPending)
			logx.Errorf("[abee-todo] isolated resource retry failed: id=%s error=%v", claim.ID, err)
			for id, code := range part {
				out[id] = code
			}
		}
		for id, code := range pending {
			out[id] = code
		}
	}
	// Each failed part remains durable while completed independent parts clear.
	if checkpointPending {
		return out, errAbeeTodoReviewCheckpointPending
	}
	return out, nil
}

// Split one durable claim into independently processed parts. Sources held
// back by an isolated multimodal inference failure form their own part, so the
// attachment owners never drag healthy text-only sources back into the
// multimodal run (their explicit families are still re-joined on collection).
func abeeTodoResourceRetryParts(failures map[string]string) []map[string]string {
	ordinary := map[string]string{}
	resourceInference := map[string]string{}
	var lookups []string
	var revisions []string
	for id, code := range failures {
		if code == "TASK_CONTEXT_LOOKUP_REQUIRED" {
			lookups = append(lookups, id)
		} else if code == "SOURCE_CHANGED_AFTER_WINDOW" {
			revisions = append(revisions, id)
		} else if abeeTodoIsResourceInferenceFailure(code) {
			resourceInference[id] = code
		} else {
			ordinary[id] = code
		}
	}
	sort.Strings(lookups)
	sort.Strings(revisions)
	parts := []map[string]string{}
	if len(ordinary) > 0 {
		parts = append(parts, ordinary)
	}
	if len(resourceInference) > 0 {
		parts = append(parts, resourceInference)
	}
	for _, id := range lookups {
		parts = append(parts, map[string]string{id: "TASK_CONTEXT_LOOKUP_REQUIRED"})
	}
	for _, id := range revisions {
		parts = append(parts, map[string]string{id: "SOURCE_CHANGED_AFTER_WINDOW"})
	}
	return parts
}

func processAbeeTodoResourceRetryPart(ctx context.Context, claim repo.AbeeTodoResourceRetry,
	membership abeeTodoMembershipReader, binding abeeTodoBindingReader, reader abeeTodoHistorySourceReader,
	index abeeTodoThreadIndex, runs abeeTodoRunStore, items abeeTodoReviewedSubmissionStore,
	extractor, reviewer abeeTodoAgentAsker, input AbeeTodoAgentRunInput) (map[string]string, error) {
	now := time.Now
	status, err := membership.Status(ctx, input.Environment, input.AppID, claim.ChatID, now(), input.MembershipMaxAge)
	if err != nil {
		return nil, err
	}
	baseline, err := AbeeTodoFormalBaseline(status, now())
	if err != nil || status.Generation != claim.MembershipGeneration || baseline.After(claim.WindowStart) {
		return nil, fmt.Errorf("retry no longer matches witnessed membership")
	}
	group, err := LoadAbeeTodoGroupContext(ctx, membership, binding, input.Environment, input.AppID, claim.ChatID, now(), input.MembershipMaxAge)
	if err != nil {
		return nil, err
	}
	if input.ExpectedRunID == "" {
		if evidence, handled, err := collectAbeeTodoUnsubmittedRevision(ctx, claim, reader, index, items, membership, group, input, now); handled || err != nil {
			if err != nil {
				return nil, err
			}
			// The original claim owns every attempt. A revised evidence window
			// must not allocate another retry row or another campaign's budget.
			input.ReviewFailures = abeeTodoReadOnlyResourceFailures{}
			result, err := ProcessAbeeTodoEvidence(ctx, membership, reader, runs, items, extractor, reviewer, evidence, input, now)
			pending := map[string]string{}
			for _, id := range claim.SourceIDs() {
				if code := result.ResourceFailures[id]; code != "" {
					pending[id] = code
				}
			}
			if err == nil && result.Disposition == "deferred" {
				err = ErrAbeeTodoWindowDeferred
			}
			if err != nil && len(pending) == 0 {
				for _, id := range claim.SourceIDs() {
					pending[id] = "SOURCE_CHANGED_AFTER_WINDOW"
				}
			}
			return pending, err
		}
	}
	var handedOff map[string]string
	if receipts, ok := items.(abeeTodoRetryEditReceipts); ok {
		handedOff = abeeTodoSupersededRetrySources(ctx, claim, reader, receipts)
	}
	if len(handedOff) > 0 {
		var active map[string]string
		if err := json.Unmarshal(claim.FailedSources, &active); err != nil {
			return nil, err
		}
		for id := range handedOff {
			delete(active, id)
		}
		if len(active) == 0 {
			return handedOff, nil
		}
		claim.FailedSources, _ = json.Marshal(active)
	}
	mergeHandoff := func(failures map[string]string) map[string]string {
		out := map[string]string{}
		for id, code := range failures {
			out[id] = code
		}
		for id, code := range handedOff {
			out[id] = code
		}
		return out
	}
	recalled, _ := items.(abeeTodoRecalledSourceReader)
	input.ReviewFailures, _ = index.(abeeTodoResourceFailureRecorder)
	var contextMessages []larkopenapi.ChatMessage
	var directory []abeeTodoTaskDirectoryEntry
	lookupComplete, lookupTruncated := false, false
	var failed map[string]string
	if err := json.Unmarshal(claim.FailedSources, &failed); err != nil {
		return nil, err
	}
	for _, code := range failed {
		if code == "TASK_CONTEXT_LOOKUP_REQUIRED" {
			store, ok := items.(abeeTodoRecentTaskSourceReader)
			if !ok {
				return nil, fmt.Errorf("existing Task lookup store unavailable")
			}
			contextMessages, directory, err = discoverAbeeTodoTaskContext(ctx, store, runs, reader, extractor, claim, input.TaskContextMaxSources)
			if err != nil {
				return nil, err
			}
			lookupComplete = true
			break
		}
	}
	evidence, err := CollectAbeeTodoIndexedWindowEvidence(ctx, reader, membership, index, AbeeTodoIndexedWindowInput{Baseline: baseline, Window: AbeeTodoWindowCollectionInput{TaskContextDirectory: directory, TaskContextMessages: contextMessages, TaskContextLookupComplete: lookupComplete, TaskContextLookupTruncated: lookupTruncated, Environment: input.Environment, AppID: input.AppID, Group: group, RunKind: input.RunKind, DebugRunID: input.DebugRunID, RetrySourceIDs: claim.SourceIDs(), RetryAttempt: claim.AttemptCount, WindowStart: claim.WindowStart, WindowEnd: claim.WindowEnd, MembershipMaxAge: input.MembershipMaxAge, ResourceLookup: input.ResourceLookup, RecalledSources: recalled}}, now)
	if err != nil {
		return nil, err
	}
	if lookupComplete && evidence.TaskContextLookupTruncated {
		return nil, fmt.Errorf("existing Task selected source material could not be fully read")
	}
	recovered := false
	wanted := map[string]bool{}
	for _, id := range claim.SourceIDs() {
		wanted[id] = true
	}
	for _, source := range evidence.Sources {
		if wanted[source.Handle] {
			recovered = true
		}
	}
	if !recovered {
		return mergeHandoff(evidence.UnavailableSources), nil
	}
	result, err := ProcessAbeeTodoEvidence(ctx, membership, reader, runs, items, extractor, reviewer, evidence, input, now)
	if err == nil && result.Disposition == "deferred" {
		err = ErrAbeeTodoWindowDeferred
	}
	if lookupComplete && err != nil {
		if result.ResourceFailures == nil {
			result.ResourceFailures = map[string]string{}
		}
		for _, id := range claim.SourceIDs() {
			if result.ResourceFailures[id] != repo.AbeeTodoAwaitingClarification {
				result.ResourceFailures[id] = "TASK_CONTEXT_LOOKUP_REQUIRED"
			}
		}
	}
	return mergeHandoff(result.ResourceFailures), err
}

// Retry scheduling has its own bounded lease so a slow retry does not hold up
// fresh windows. Durable submissions and claim revisions fence both workers.
func startAbeeTodoResourceRetryWorker(ctx context.Context, s *svc.ServiceContext,
	membership interface {
		abeeTodoMembershipReader
		abeeTodoJoinedSnapshotReader
	}, binding abeeTodoBindingReader,
	reader abeeTodoHistorySourceReader, index *repo.AbeeTodoThreadRepository, runs abeeTodoRunStore,
	items abeeTodoReviewedSubmissionStore, extractor, reviewer abeeTodoAgentAsker, resources larkabee.LarkResourceLookup, maxAge time.Duration) {
	conf := s.Config.LarkAbee
	env, app := webhookEnvironment(s), conf.AppID
	lease := larkAbeeDBLeaseStore{db: s.DefaultDB, name: "resource-" + abeeTodoFormalLeaseName(env, app)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(runCtx context.Context) error {
		for runCtx.Err() == nil {
			ids, fresh, err := membership.JoinedChats(runCtx, env, app, time.Now(), maxAge)
			input := AbeeTodoAgentRunInput{ExpertCallsPerRun: conf.TodoExpertCallsPerRun, ReviewMaxSources: conf.TodoReviewMaxSources, ReviewConcurrency: conf.TodoReviewConcurrency, TaskContextMaxSources: conf.TodoTaskContextMaxSources, Environment: env, AppID: app, RunKind: "daily", ContractDigest: conf.TodoContractDigest, MembershipMaxAge: maxAge, ResourceLookup: resources, ObjectVerifier: newAbeeTodoObjectVerifier(s)}
			if !conf.TodoDebugEnabled {
				schedule, scheduleErr := ResolveAbeeTodoBatchSchedule(conf)
				start, end, boundsErr := abeeTodoBatchTestBounds(env, conf)
				if scheduleErr != nil || boundsErr != nil {
					return errors.Join(scheduleErr, boundsErr)
				}
				if !end.IsZero() && !time.Now().Before(schedule.SendAfter(end).Add(time.Hour)) {
					return nil
				}
				input.BatchSchedule = &schedule
				input.BatchTestStart = start
				input.BatchTestEnd = end
			}
			if err == nil && fresh && conf.TodoDebugEnabled {
				if conf.TodoDebugRollingEnabled {
					campaign, scopeErr := buildAbeeTodoRollingCampaign(env, conf, ids)
					err = scopeErr
					if err == nil {
						if !time.Now().Before(campaign.dispatchEnd) {
							return nil
						}
						ids = campaign.chats
						input.RunKind = "debug"
						input.DebugRunID = campaign.id
						input.DebugCreateDelay = campaign.createDelay()
					}
				} else {
					run, scopeErr := BuildAbeeTodoDebugRun(env, conf, chatSummariesForAbeeTodoRetry(ids))
					err = scopeErr
					if err == nil {
						if !time.Now().Before(run.CreateAfter) {
							return nil
						}
						ids = run.ChatIDs
						input.RunKind = "debug"
						input.DebugRunID = run.RunID
						input.DebugCreateAfter = run.CreateAfter
					}
				}
			}
			if err == nil && fresh {
				groupTimeout, _ := abeeTodoGroupTimeout(conf)
				runAbeeTodoResourceRetry(runCtx, index, membership, binding, reader, runs, items, extractor, reviewer, input, ids, conf.TodoResourceRetryMaxAttempts, groupTimeout)
			}
			if !sleepOrDone(runCtx, time.Minute) {
				return nil
			}
		}
		return nil
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
func chatSummariesForAbeeTodoRetry(ids []string) []larkopenapi.ChatSummary {
	var out []larkopenapi.ChatSummary
	for _, id := range ids {
		out = append(out, larkopenapi.ChatSummary{ChatID: id})
	}
	return out
}

// The global worker lease and the row fence are both required. Renewal failure
// cancels this execution before source freshness or durable submission can pass.
func runAbeeTodoResourceClaim(ctx context.Context, index *repo.AbeeTodoThreadRepository, claim repo.AbeeTodoResourceRetry, process func(context.Context) (map[string]string, error)) (map[string]string, error) {
	if err := index.RenewResourceRetryClaim(ctx, claim); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := index.RenewResourceRetryClaim(ctx, claim); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	pending, err := process(ctx)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	cancel()
	<-done
	return pending, err
}
