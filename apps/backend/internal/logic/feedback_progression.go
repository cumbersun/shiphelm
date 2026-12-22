package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type feedbackCompensationError struct{ reason string }

func (e *feedbackCompensationError) Error() string { return e.reason }

// Submission rejects repairable associations definitively; the worker retains
// compensation errors so it can pause and await a corrected dependency set.
func feedbackSubmissionDependencyError(err error) error {
	var invalid *feedbackCompensationError
	if errors.As(err, &invalid) {
		return &FeedbackFieldValidationError{Fields: map[string]string{"links": invalid.Error()}}
	}
	return err
}

func feedbackDependenciesComplete(row *repo.FeedbackTicketRecord, targets []repo.FeedbackDependency) (bool, error) {
	if len(targets) == 0 {
		return false, &feedbackCompensationError{"关联项为空，请补充关联后重新提交"}
	}
	kind, done := "requirement", "DONE"
	if row.FeedbackType == "issue" {
		kind, done = "bug", "closed"
	}
	complete := true
	for _, target := range targets {
		if target.Kind != kind || target.SpaceID != row.SpaceID || target.Deleted || target.Missing || strings.HasPrefix(strings.ToUpper(target.Number), "FIX-") {
			return false, &feedbackCompensationError{fmt.Sprintf("关联项 %s 已缺失、删除、类型或空间不匹配，请修复关联后重新提交", target.ID)}
		}
		switch strings.ToLower(target.Status) {
		case "terminated", "cancelled", "canceled", "merged":
			return false, &feedbackCompensationError{fmt.Sprintf("关联项 %s 已取消、终止或合并，请修复关联后重新提交", target.ID)}
		case "":
			return false, fmt.Errorf("关联项 %s 状态同步不完整", target.ID)
		}
		complete = complete && target.Status == done
	}
	return complete, nil
}

func feedbackProgressionEligible(row *repo.FeedbackTicketRecord, generation int64) bool {
	return row != nil && row.TerminatedAt == nil && row.DeletedAt == nil && row.ProcessingSubmitted && row.ProcessingGeneration == generation && row.Stage == "processing" && !row.IsSuspended &&
		(row.CurrentStep == "suggestion_evaluation" || row.CurrentStep == "issue_evaluation" || row.CurrentStep == "issue_processing") && feedbackAssessmentNeedsLinks(row)
}
func feedbackProgressionRequest(row *repo.FeedbackTicketRecord) (FeedbackActionRequest, error) {
	var fields FeedbackActionFields
	var data map[string]json.RawMessage
	if err := json.Unmarshal(row.NodeData, &data); err != nil {
		return FeedbackActionRequest{}, err
	}
	if row.FeedbackType == "suggestion" {
		fields.SuggestionEvaluation = &types.FeedbackSuggestionEvaluation{}
		if err := json.Unmarshal(data["suggestionEvaluation"], fields.SuggestionEvaluation); err != nil {
			return FeedbackActionRequest{}, err
		}
	} else {
		fields.IssueEvaluation = &types.FeedbackIssueEvaluation{}
		if err := json.Unmarshal(data["issueEvaluation"], fields.IssueEvaluation); err != nil {
			return FeedbackActionRequest{}, err
		}
		return FeedbackActionRequest{Action: "submit_issue_evaluation", Fields: fields, previouslySubmitted: row.ProcessingSubmitted}, nil
	}
	return FeedbackActionRequest{Action: "submit_processing", Fields: fields, previouslySubmitted: row.ProcessingSubmitted}, nil
}

// The source revision covers the complete active association set, including
// deleted/missing targets. Re-reading current state makes late callbacks safe.
func feedbackDependencyRevision(targets []repo.FeedbackDependency) string {
	return repo.FeedbackDependencyRevision(targets)
}
func feedbackProgressionKey(id string, generation int64) string {
	return fmt.Sprintf("feedback:%s:%d:pending_confirmation", id, generation)
}
func feedbackProgressionBackoff(attempt int) time.Duration {
	if attempt > 6 {
		attempt = 6
	}
	return time.Duration(1<<attempt) * 5 * time.Second
}

type feedbackSystemSnapshotKey struct{}

// PostgreSQL is the status source for both Web and internal/MCP writers. A
// persisted subscription observes its revisions even if a notification callback
// is lost or Mongo/Lark is unavailable. No untrusted callback can set a stage.
func StartFeedbackProgressionWorker(ctx context.Context, service *svc.ServiceContext) {
	if service == nil || service.DefaultDB == nil || service.FeedbackRepo == nil || service.ActivityOutboxRepo == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			dispatchFeedbackProgression(ctx, service)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
func dispatchFeedbackProgression(ctx context.Context, service *svc.ServiceContext) {
	queue := repo.NewFeedbackProgressionRepository(service.DefaultDB)
	if err := queue.EnsureLinkedSubscriptions(ctx, 100); err != nil {
		logx.WithContext(ctx).Errorf("[feedback-progression] subscribe linked feedback: %v", err)
		return
	}
	jobs, err := queue.Due(ctx, 50)
	if err != nil {
		logx.WithContext(ctx).Errorf("[feedback-progression] read queue: %v", err)
		return
	}
	for _, job := range jobs {
		attemptCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := processFeedbackProgression(attemptCtx, service, job)
		cancel()
		if err != nil {
			logx.WithContext(ctx).Errorf("[feedback-progression] request_id=%s feedback=%s generation=%d: %v", job.ID, job.FeedbackID, job.ProcessingGeneration, err)
			// Separate transaction: failure of any transition side effect rolled back
			// its snapshot/stage/outbox. Only the retry diagnostic is committed here.
			retryErr := NewLifecycleAPILogic(ctx, service).withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
				q := repo.NewFeedbackProgressionRepository(tx.svcCtx.DefaultDB)
				current, e := q.Lock(ctx, job.ID)
				if e != nil {
					return e
				}
				if current.Status == "obsolete" || !current.UpdatedAt.Equal(job.UpdatedAt) {
					return nil
				}
				// Observation can retry while preserving a blocked/completed gate.
				if current.Status != "blocked" && current.Status != "done" {
					current.Status = "retry"
				}
				current.LastError, current.RequestID = err.Error(), job.ID
				current.RetryCount++
				current.NextRetryAt = time.Now().UTC().Add(feedbackProgressionBackoff(current.RetryCount - 1))
				return q.Save(ctx, current)
			})
			if retryErr != nil {
				logx.WithContext(ctx).Errorf("[feedback-progression] persist retry request_id=%s: %v", job.ID, retryErr)
			}
		}
	}
}
func processFeedbackProgression(ctx context.Context, service *svc.ServiceContext, selected repo.FeedbackProgressionJob) error {
	return NewLifecycleAPILogic(ctx, service).withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		// Same lock order as manual mutations: feedback -> queue -> targets.
		row, err := tx.svcCtx.FeedbackRepo.Lock(ctx, selected.FeedbackID)
		if err != nil {
			return err
		}
		queue := repo.NewFeedbackProgressionRepository(tx.svcCtx.DefaultDB)
		job, err := queue.Lock(ctx, selected.ID)
		if err != nil {
			return err
		}
		if job.NextRetryAt.After(time.Now().UTC()) {
			return nil
		}
		if row.DeletedAt != nil || row.TerminatedAt != nil || row.ProcessingGeneration != job.ProcessingGeneration {
			job.Status = "obsolete"
			return queue.Save(ctx, job)
		}
		// Old producers obsolete current jobs outside processing. Restore only
		// the current generation for observation; the advance gate below still applies.
		if job.Status == "obsolete" {
			job.Status = "waiting"
		}
		targets, err := queue.Dependencies(ctx, row, true)
		if err != nil {
			return err
		}
		revision := feedbackDependencyRevision(targets)
		if job.LastRevision != revision {
			// First observation establishes a baseline, not a fictitious state change.
			if job.LastRevision != "" && job.LastState != repo.FeedbackDependencyState(targets) {
				covered, err := feedbackDependencyNoticesCovered(ctx, tx.svcCtx.DefaultDB, row, targets, job.UpdatedAt)
				if err != nil {
					return err
				}
				if !covered {
					if err := tx.writeFeedbackProgressionEvent(row, job, targets, revision, "linked_status_changed", nil, ""); err != nil {
						return err
					}
				}
			}
			job.LastRevision = revision
			job.LastState = repo.FeedbackDependencyState(targets)
		}
		gateBlocked := job.Status == "blocked"
		if !gateBlocked && job.Status != "done" {
			job.Status, job.LastError = "waiting", ""
		}
		job.RequestID = job.ID
		job.NextRetryAt = time.Now().UTC().Add(5 * time.Second)
		if gateBlocked || job.Status == "done" || !feedbackProgressionEligible(row, job.ProcessingGeneration) {
			return queue.Save(ctx, job)
		}
		request, err := feedbackProgressionRequest(row)
		if err != nil {
			return err
		}
		before := *row
		// Validate the same visible fields as a manual submit; do not mutate the
		// locked row until the dependency gate also succeeds.
		candidate := *row
		module, data, err := applyFeedbackWorkflow(&candidate, request)
		if err != nil {
			return err
		}
		complete, err := feedbackDependenciesComplete(row, targets)
		var compensation *feedbackCompensationError
		if errors.As(err, &compensation) {
			job.Status, job.LastError = "blocked", err.Error()
			if e := tx.writeFeedbackProgressionEvent(row, job, targets, revision, "progression_blocked", nil, job.LastError); e != nil {
				return e
			}
			return queue.Save(ctx, job)
		}
		if err != nil {
			return err
		}
		if !complete {
			return queue.Save(ctx, job)
		}
		*row = candidate
		operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(feedbackProgressionKey(row.ID, row.ProcessingGeneration))).String()
		submitter := row.UpdatedBy
		if job.SubmittedBy != nil {
			submitter = *job.SubmittedBy
		}
		tx.ctx = context.WithValue(tx.ctx, ctxkey.UserIDKey, submitter) // form authorship, not the system event actor
		tx.ctx = context.WithValue(tx.ctx, ctxkey.ActivityOperationIDKey, operationID)
		tx.ctx = context.WithValue(tx.ctx, feedbackSystemSnapshotKey{}, targets)
		changes := []ActivityFieldChange{{Field: "stage", Label: "状态", OldValue: before.Stage, NewValue: row.Stage}, {Field: "currentStep", Label: "当前步骤", OldValue: before.CurrentStep, NewValue: row.CurrentStep}}
		result, err := recordFeedbackSubmission(tx, &before, row, "auto_advance", module, data, feedbackMutationResult{Ticket: row, Changes: changes})
		if err != nil {
			return err
		}
		if err := tx.svcCtx.FeedbackRepo.Save(tx.ctx, row, before.Version); err != nil {
			return err
		}
		if err := tx.writeFeedbackProgressionEvent(row, job, targets, revision, "auto_advance", changes, result.SubmissionID); err != nil {
			return err
		}
		job.Status = "done"
		return queue.Save(ctx, job)
	})
}
func (l *LifecycleAPILogic) writeFeedbackProgressionEvent(row *repo.FeedbackTicketRecord, job *repo.FeedbackProgressionJob, targets []repo.FeedbackDependency, revision, action string, changes []ActivityFieldChange, detail string) error {
	people, err := l.svcCtx.FeedbackRepo.Participants(l.ctx, row.ID)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("feedback:%s:%d:codrive-state:%s:%s", row.ID, job.ProcessingGeneration, revision, action)
	if action == "auto_advance" {
		key = feedbackProgressionKey(row.ID, job.ProcessingGeneration)
	}
	operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
	return WriteOutboxInTransaction(l.ctx, l.svcCtx.ActivityOutboxRepo, l.svcCtx.DefaultDB, CreateActivityEventCommand{
		ObjectType: "feedback", ObjectID: row.ID, EventType: "feedback_" + action, ActionType: action,
		Actor: ActivityEventActorInput{Type: activityActorSystem, SystemKey: "feedback_progression"}, Source: "system", OperationID: operationID, DedupeKey: key,
		FeedbackNotification: feedbackNotificationForAction(row, action, "", people),
		Detail:               &ActivityEventDetailInput{Changes: changes, DetailTarget: map[string]any{"feedbackId": row.ID, "processing_generation": job.ProcessingGeneration, "trigger": "automatic", "source": "codrive-state", "sourceEventId": revision, "progressionKey": feedbackProgressionKey(row.ID, job.ProcessingGeneration), "request_id": job.ID, "detail": detail, "dependencies": targets, "handlers": feedbackHandlerIDs(row, people)}},
	})
}
func feedbackHandlerIDs(row *repo.FeedbackTicketRecord, people []repo.FeedbackParticipantRecord) []string {
	if row.CurrentStep == "acceptance" && row.CreatedBy != "" {
		return []string{row.CreatedBy}
	}
	ids := []string{}
	for _, p := range people {
		if strings.EqualFold(p.RoleCode, feedbackNodeRole(row)) {
			ids = append(ids, p.UserID)
		}
	}
	return ids
}

// SQL/network diagnostics stay in the queue; the page uses request_id for support.
func feedbackProgressionPublicError(job repo.FeedbackProgressionJob) string {
	if job.Status == "blocked" {
		return job.LastError
	}
	if job.LastError != "" {
		return "自动推进暂未完成，系统将重试；如持续失败，请提供追踪编号排查"
	}
	return ""
}
