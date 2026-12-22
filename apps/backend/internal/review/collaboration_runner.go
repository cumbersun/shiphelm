package review

import (
	"context"
	"strings"
	"time"
)

func ShouldEnqueueCollaborationAssessment(qualityStatus string, hasMarkdownFinal bool) bool {
	return qualityStatus == QualityPassed && hasMarkdownFinal
}

func ProcessCollaborationAssessment(ctx context.Context, job CollaborationJobInput, deps CollaborationAssessmentDeps) (*CollaborationAssessmentUnit, error) {
	if deps.Store == nil || deps.Current == nil || deps.Generate == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration assessment runtime is unavailable", true)
	}
	current, err := deps.Current(ctx, job.SourceWorkItemID)
	if err != nil {
		return nil, err
	}
	if !current.QualityPassed {
		return nil, NewError(409, "COLLABORATION_QUALITY_NOT_PASSED", "quality review has not passed", false)
	}
	if !collaborationSnapshotsMatch(current.Snapshot, job.Snapshot) {
		return nil, NewError(409, "COLLABORATION_VERSION_STALE", "PRD FINAL snapshot has changed", false)
	}

	unit, err := deps.Store.EnsureUnit(ctx, CollaborationAssessmentUnit{
		RequirementID:    job.RequirementID,
		SourceWorkItemID: job.SourceWorkItemID,
		ReviewWorkItemID: job.ReviewWorkItemID,
		Status:           CollaborationWaitingAI,
	})
	if err != nil {
		return nil, err
	}
	unit, err = deps.Store.StartCycle(ctx, unit.UnitID, job.Snapshot.CompletionVersion, job.Snapshot)
	if err != nil {
		return nil, err
	}

	messageID := strings.TrimSpace(job.AttemptMessageID)
	if messageID == "" {
		messageID, err = NewMessageID()
		if err != nil {
			return nil, err
		}
	}
	if existing, lookupErr := deps.Store.GetRoundByAttemptMessageID(ctx, messageID); lookupErr != nil {
		return nil, lookupErr
	} else if existing != nil {
		return reconcileExistingRound(ctx, deps.Store, unit, existing)
	}
	if unit.Status == CollaborationPendingConfirmation && collaborationSnapshotsMatch(unit.SourceArtifact, job.Snapshot) {
		markCollaborationRetry(unit)
		return unit, nil
	}

	traceID := strings.TrimSpace(job.TraceID)
	if traceID == "" {
		traceID, err = NewTraceID()
		if err != nil {
			return nil, err
		}
	}
	attempt := CollaborationAttempt{
		AttemptNo: len(unit.Attempts) + 1,
		CycleID:   unit.CycleID,
		Status:    AttemptRunning,
		MessageID: messageID,
		TraceID:   traceID,
		StartedAt: time.Now().UTC(),
	}
	if err := deps.Store.AppendAttempt(ctx, unit.UnitID, unit.CycleID, attempt); err != nil {
		return nil, err
	}

	execution, genErr := deps.Generate(ctx, CollaborationExecutionInput{
		RequirementID: job.RequirementID,
		WorkItemID:    job.ReviewWorkItemID,
		UnitID:        unit.UnitID,
		CycleID:       unit.CycleID,
		AttemptNo:     attempt.AttemptNo,
		Snapshot:      job.Snapshot,
		TraceID:       traceID,
		MessageID:     messageID,
	})
	if genErr != nil {
		failure := collaborationFailureFrom(genErr)
		return deps.Store.CompleteAttempt(ctx, unit.UnitID, unit.CycleID, messageID, failureThreadID(genErr), nil, failure)
	}
	if execution == nil {
		return deps.Store.CompleteAttempt(ctx, unit.UnitID, unit.CycleID, messageID, "", nil, &CollaborationAttemptError{
			Code: "AI_RESPONSE_INVALID", Message: "empty collaboration result", Retryable: true,
		})
	}
	return deps.Store.CompleteAttempt(ctx, unit.UnitID, unit.CycleID, messageID, execution.ThreadID, &execution.Result, nil)
}

func reconcileExistingRound(ctx context.Context, store CollaborationAssessmentStore, unit *CollaborationAssessmentUnit, round *CollaborationAssessmentRound) (*CollaborationAssessmentUnit, error) {
	if unit == nil || round == nil {
		return unit, nil
	}
	if unit.CurrentRoundID == round.RoundID && unit.Status == CollaborationPendingConfirmation {
		markCollaborationRetry(unit)
		return unit, nil
	}
	return store.CompleteAttempt(ctx, unit.UnitID, round.CycleID, round.AttemptMessageID, round.ThreadID, &round.AIResult, nil)
}

func collaborationSnapshotsMatch(current, job CollaborationSourceSnapshot) bool {
	return strings.TrimSpace(current.ArtifactID) == strings.TrimSpace(job.ArtifactID) &&
		strings.TrimSpace(current.Checksum) == strings.TrimSpace(job.Checksum) &&
		strings.TrimSpace(current.ContentHash) == strings.TrimSpace(job.ContentHash) &&
		strings.TrimSpace(current.CompletionVersion) == strings.TrimSpace(job.CompletionVersion)
}

func collaborationFailureFrom(err error) *CollaborationAttemptError {
	retryable := true
	code, message := "AI_PROVIDER_ERROR", err.Error()
	if typed, ok := err.(*LimenExecutionError); ok {
		if typed.Code != "" {
			code = typed.Code
		}
		if typed.Message != "" {
			message = typed.Message
		}
	}
	return &CollaborationAttemptError{Code: code, Message: message, Retryable: retryable}
}

func failureThreadID(err error) string {
	if typed, ok := err.(*LimenExecutionError); ok {
		return typed.ThreadID
	}
	return ""
}

func markCollaborationRetry(unit *CollaborationAssessmentUnit) {
	if unit == nil {
		return
	}
	unit.CanRetry = unit.Status == CollaborationFailed && (unit.Error == nil || unit.Error.Retryable)
}
