package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/logx"
)

type AbeeTodoAgentRunInput struct {
	BatchSchedule  *AbeeTodoBatchSchedule
	BatchTestStart time.Time
	BatchTestEnd   time.Time
	// ExpectedRunID is only supplied by an audited test continuation; changed evidence must stop before model work.
	ExpectedRunID         string
	ExpertCallsPerRun     int
	ReviewMaxSources      int
	ReviewConcurrency     int
	TaskContextMaxSources int
	// Explicit per-source URL approvals for controlled test follow-ups only.
	ReferenceFollowups  map[string][]string
	ReviewFailures      abeeTodoResourceFailureRecorder
	RetrySourceIDs      []string
	Environment         string
	AppID               string
	RunKind             string
	DebugRunID          string
	SourceEditMessageID string
	DebugCreateDelay    time.Duration
	DebugCreateAfter    time.Time
	ContractDigest      string
	MembershipMaxAge    time.Duration
	ResourceLookup      larkabee.LarkResourceLookup
	ObjectVerifier      abeeTodoObjectVerifierFunc
}

type abeeTodoRunStore interface {
	ReserveInferenceAttempt(context.Context, string, string, string, string) (bool, error)
	Freeze(context.Context, repo.AbeeTodoRun) (string, error)
	LoadReviewState(context.Context, string, string, string, string) (repo.AbeeTodoRunReviewState, error)
	RecordReview(context.Context, string, string, string, string, string, string) (time.Time, error)
}

// RunAbeeTodoReviewedWindow freezes a canonical evidence identity before any
// model call. A ready review is not recorded here: its receipt must commit in
// the same transaction as accepted items. Previously submitted runs skip both
// experts on replay. Deferred and no_todo outcomes have no task side effect.
func RunAbeeTodoReviewedWindow(ctx context.Context, membership abeeTodoMembershipReader, sources abeeTodoSourceReader, store abeeTodoRunStore,
	extractor, reviewer abeeTodoAgentAsker, evidence AbeeTodoEvidence, input AbeeTodoAgentRunInput,
	now func() time.Time) (AbeeTodoReview, string, error) {
	if len(input.ReferenceFollowups) > 0 && (input.Environment != "test" || input.RunKind != "debug" || input.DebugRunID == "" || input.SourceEditMessageID != "") {
		return AbeeTodoReview{}, "", fmt.Errorf("reference follow-ups require an explicit controlled test run")
	}
	if store == nil || now == nil {
		return AbeeTodoReview{}, "", fmt.Errorf("Abee TODO reviewed run requires store and clock")
	}
	if input.SourceEditMessageID != "" && (len(evidence.Sources) != 1 || evidence.Sources[0].Handle != input.SourceEditMessageID || evidence.Sources[0].UpperMessageID != "") {
		return AbeeTodoReview{}, "", fmt.Errorf("source edit review requires its single original source")
	}
	start, err := time.Parse(time.RFC3339, evidence.WindowStart)
	if err != nil {
		return AbeeTodoReview{}, "", fmt.Errorf("Abee TODO run has invalid window start: %w", err)
	}
	end, err := time.Parse(time.RFC3339, evidence.WindowEnd)
	if err != nil {
		return AbeeTodoReview{}, "", fmt.Errorf("Abee TODO run has invalid window end: %w", err)
	}
	if !start.Before(end) || now().Before(end) {
		return AbeeTodoReview{}, "", fmt.Errorf("Abee TODO run requires a completed evidence window")
	}
	digest, err := evidence.Digest()
	if err != nil {
		return AbeeTodoReview{}, "", err
	}
	runID, err := store.Freeze(ctx, repo.AbeeTodoRun{
		Environment: input.Environment, AppID: input.AppID, ChatID: evidence.ChatID,
		MembershipGeneration: evidence.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID,
		SourceEditMessageID: input.SourceEditMessageID, ResourcePartition: abeeTodoResourcePartitionJSON(evidence),
		WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: input.ContractDigest,
	})
	if err != nil {
		return AbeeTodoReview{}, "", err
	}
	if input.ExpectedRunID != "" && (input.Environment != "test" || input.RunKind != "debug" || input.DebugRunID == "" || runID != input.ExpectedRunID) {
		return AbeeTodoReview{}, runID, fmt.Errorf("test continuation no longer reproduces original partial run")
	}
	state, err := store.LoadReviewState(ctx, runID, input.Environment, input.AppID, digest)
	if err != nil {
		return AbeeTodoReview{}, runID, err
	}
	switch state.Disposition {
	case "ready":
		if state.SubmittedAt == nil || state.ReviewedAt.IsZero() || state.Digest == "" {
			return AbeeTodoReview{}, runID, fmt.Errorf("Abee TODO ready run has no atomic submission receipt")
		}
		return AbeeTodoReview{Ready: true, ResultDigest: state.Digest, RecognizedAt: state.ReviewedAt, AlreadyReviewed: true, AlreadySubmitted: true}, runID, nil
	case "no_todo", "deferred":
		if state.SubmittedAt != nil || state.ReviewedAt.IsZero() || state.Digest == "" {
			return AbeeTodoReview{}, runID, fmt.Errorf("Abee TODO terminal review state is inconsistent")
		}
		var pending map[string]string
		if state.SourceFailures != "" {
			if err := json.Unmarshal([]byte(state.SourceFailures), &pending); err != nil {
				return AbeeTodoReview{}, runID, err
			}
		}
		return AbeeTodoReview{PendingSources: pending, Ready: state.Disposition == "no_todo", ResultDigest: state.Digest, RecognizedAt: state.ReviewedAt, AlreadyReviewed: true}, runID, nil
	case "":
		if state.SubmittedAt != nil || state.Digest != "" {
			return AbeeTodoReview{}, runID, fmt.Errorf("Abee TODO unreviewed run has partial receipt")
		}
	default:
		return AbeeTodoReview{}, runID, fmt.Errorf("Abee TODO run has unknown review disposition")
	}
	if evidence.isolationEnabled && len(evidence.Sources) == 0 {
		at, err := store.RecordReview(ctx, runID, input.Environment, input.AppID, digest, digest, "no_todo")
		return AbeeTodoReview{Ready: true, ResultDigest: digest, RecognizedAt: at}, runID, err
	}
	if sources == nil || extractor == nil || reviewer == nil || membership == nil || input.MembershipMaxAge <= 0 {
		return AbeeTodoReview{}, runID, fmt.Errorf("Abee TODO new inference requires source reader, group status and both experts")
	}
	if err := RequireAbeeTodoGroupGeneration(ctx, membership, input.Environment, input.AppID, evidence, now(), input.MembershipMaxAge); err != nil {
		return AbeeTodoReview{}, runID, err
	}
	extractJob, err := scopeAbeeTodoAgent(extractor, input.Environment, input.AppID, runID)
	if err != nil {
		return AbeeTodoReview{}, runID, err
	}
	reviewJob, err := scopeAbeeTodoAgent(reviewer, input.Environment, input.AppID, runID)
	if err != nil {
		return AbeeTodoReview{}, runID, err
	}
	reserved, reserveErr := store.ReserveInferenceAttempt(ctx, runID, input.Environment, input.AppID, digest)
	if reserveErr != nil {
		return AbeeTodoReview{}, runID, reserveErr
	}
	var review AbeeTodoReview
	if !reserved {
		// The immutable attempt limit stops model work, but must also produce
		// a durable failure receipt so the scheduler can advance other windows.
		if !evidence.isolationEnabled {
			return AbeeTodoReview{}, runID, fmt.Errorf("TODO frozen evidence inference budget exhausted")
		}
		review, err = abeeTodoFailedInference(evidence, repo.AbeeTodoInferenceBudgetExhausted, "", fmt.Errorf("TODO frozen evidence inference budget exhausted"))
		logx.Errorf("[abee-todo] inference exhausted: run=%s sources=%d code=%s", runID, len(evidence.Sources), repo.AbeeTodoInferenceBudgetExhausted)
	} else {
		var checkpoint abeeTodoExtractionCheckpoint
		if cache, ok := store.(abeeTodoCheckpointRepository); ok {
			checkpoint = abeeTodoRunCheckpoint{store: cache, id: runID, env: input.Environment, app: input.AppID, digest: digest}
		}
		if input.ExpertCallsPerRun < 0 || input.ExpertCallsPerRun > 64 || input.ReviewMaxSources < 0 || input.ReviewMaxSources > 100 || input.ReviewConcurrency < 0 || input.ReviewConcurrency > 4 {
			return AbeeTodoReview{}, runID, fmt.Errorf("invalid TODO review pack limits")
		}
		agentCtx := context.WithValue(ctx, abeeTodoReviewLimitsKey{}, abeeTodoReviewLimits{Sources: input.ReviewMaxSources, Concurrency: input.ReviewConcurrency})
		agentCtx = context.WithValue(agentCtx, abeeTodoExpertCallLimitKey{}, input.ExpertCallsPerRun)
		review, err = RunAbeeTodoAgents(agentCtx, extractJob, reviewJob, evidence, checkpoint)
	}
	if err != nil {
		return AbeeTodoReview{}, runID, err
	}
	if err := RequireAbeeTodoSourceFreshness(ctx, sources, evidence); err != nil {
		return review, runID, err
	}
	if err := RequireAbeeTodoResourceFreshness(ctx, evidence); err != nil {
		return AbeeTodoReview{}, runID, err
	}
	if err := RequireAbeeTodoGroupGeneration(ctx, membership, input.Environment, input.AppID, evidence, now(), input.MembershipMaxAge); err != nil {
		return AbeeTodoReview{}, runID, err
	}
	disposition := "deferred"
	if review.Ready {
		disposition = "no_todo"
		if len(review.Accepted) > 0 || len(review.ApprovedTaskUpdates) > 0 {
			disposition = "ready"
		}
	}
	if disposition == "ready" {
		if len(evidence.RetrySourceHandles) > 0 {
			allowed := map[string]bool{}
			for _, id := range evidence.RetrySourceHandles {
				allowed[id] = true
			}
			accepted := review.Accepted[:0]
			for _, candidate := range review.Accepted {
				if allowed[candidate.SourceHandle] {
					accepted = append(accepted, candidate)
				}
			}
			review.Accepted = accepted
		}
		review, err = verifyAbeeTodoObjectsWithFollowups(ctx, input.ObjectVerifier, evidence, review, now, input.ReferenceFollowups)
		if err != nil {
			return AbeeTodoReview{}, runID, err
		}
		for _, dropped := range review.dropped {
			logx.Infof("[abee-todo] candidate dropped: run=%s reason=%s", runID, dropped.Reason)
		}
		if len(review.Accepted) == 0 && len(review.ApprovedTaskUpdates) == 0 && len(review.PendingSources) == 0 {
			reviewedAt, err := store.RecordReview(ctx, runID, input.Environment, input.AppID, digest, review.ResultDigest, "no_todo")
			if err != nil {
				return AbeeTodoReview{}, runID, err
			}
			review.RecognizedAt = reviewedAt
			return review, runID, nil
		}
		if !review.Ready {
			disposition = "deferred"
		} else {
			review.RecognizedAt = now().UTC().Truncate(time.Microsecond)
			if !evidence.isolationEnabled {
				return review, runID, nil
			}
			for review.Ready {
				if _, planErr := PlanAbeeTodoReviewedRun(evidence, review, input); planErr == nil {
					return review, runID, nil
				} else {
					var scoped *abeeTodoSourceContractError
					if !errors.As(planErr, &scoped) || evidence.parts[scoped.SourceHandle] == nil {
						return AbeeTodoReview{}, runID, planErr
					}
					before := len(review.Accepted) + len(review.ApprovedTaskUpdates)
					review = isolateAbeeTodoPlanFailure(evidence, review, scoped)
					logx.Errorf("[abee-todo] plan quarantined: run=%s source=%s code=%s remaining=%d", runID, scoped.SourceHandle, scoped.Code, len(review.Accepted)+len(review.ApprovedTaskUpdates))
					if len(review.Accepted)+len(review.ApprovedTaskUpdates) >= before {
						return AbeeTodoReview{}, runID, fmt.Errorf("plan quarantine made no bounded progress")
					}
				}
			}
			disposition = "deferred"
		}
	}
	if !review.Ready && evidence.isolationEnabled && len(review.PendingSources) > 0 {
		if writer, ok := store.(interface {
			RecordDeferredSources(context.Context, string, string, string, map[string]string) error
		}); ok {
			if err := writer.RecordDeferredSources(ctx, runID, input.Environment, input.AppID, review.PendingSources); err != nil {
				return AbeeTodoReview{}, runID, err
			}
		}
	}
	reviewedAt, err := store.RecordReview(ctx, runID, input.Environment, input.AppID, digest, review.ResultDigest, disposition)
	if err != nil {
		return AbeeTodoReview{}, runID, err
	}
	review.RecognizedAt = reviewedAt
	return review, runID, nil
}
