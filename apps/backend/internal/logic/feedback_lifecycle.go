package logic

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func feedbackHandlingDuration(row *repo.FeedbackTicketRecord, now time.Time) (int64, bool) {
	end, running := now, true
	if row.TerminatedAt != nil {
		end, running = *row.TerminatedAt, false
	} else if row.ClosedAt != nil {
		end, running = *row.ClosedAt, false
	} else if row.Stage == "closed" {
		// Legacy closed rows may lack closed_at. Freeze at their last known
		// update instead of making a terminal ticket keep accumulating time.
		end, running = row.UpdatedAt, false
		if end.IsZero() {
			end = row.CreatedAt
		}
	}
	ms := end.Sub(row.CreatedAt).Milliseconds() - row.TerminatedDurationMS
	if ms < 0 {
		ms = 0
	}
	return ms, running && row.DeletedAt == nil
}

func feedbackRollbackTarget(row *repo.FeedbackTicketRecord) (string, string, error) {
	if row == nil || row.IsSuspended || row.TerminatedAt != nil || row.DeletedAt != nil {
		return "", "", ErrFeedbackInvalidAction
	}
	switch row.Stage {
	case "processing":
		return "pending_acceptance", "acceptance", nil
	case "pending_confirmation":
		if row.FeedbackType == "suggestion" {
			return "processing", "suggestion_evaluation", nil
		}
		return "processing", "issue_evaluation", nil
	case "pending_review":
		return "pending_confirmation", "ts_confirmation", nil
	}
	return "", "", ErrFeedbackInvalidAction
}

func feedbackLifecycleCodes(row *repo.FeedbackTicketRecord) []string {
	if row == nil || row.DeletedAt != nil || row.Stage == "closed" {
		return nil
	}
	if row.TerminatedAt != nil {
		return []string{"restart"}
	}
	codes := []string{"terminate"}
	if _, _, err := feedbackRollbackTarget(row); err == nil {
		codes = append(codes, "rollback_node")
	}
	return codes
}

func authorizeFeedbackLifecycleAction(ctx context.Context, service *svc.ServiceContext, row *repo.FeedbackTicketRecord) error {
	if row == nil {
		return ErrFeedbackReadDenied
	}
	scope, err := getFeedbackReadScope(ctx, service)
	if err != nil {
		return err
	}
	if !slices.Contains(scope.spaceIDs, row.SpaceID) {
		return ErrFeedbackReadDenied
	}
	if scope.isSystemAdmin || slices.Contains(scope.managedSpaceIDs, row.SpaceID) {
		return nil
	}
	people, err := service.FeedbackRepo.Participants(ctx, row.ID)
	if err != nil {
		return err
	}
	for _, person := range people {
		if person.DeletedAt == nil && person.UserID == scope.userID {
			return nil
		}
	}
	return ErrFeedbackActionDenied
}

func applyFeedbackLifecycle(row *repo.FeedbackTicketRecord, action, actor string, now time.Time) ([]ActivityFieldChange, error) {
	if row == nil || row.DeletedAt != nil {
		return nil, ErrFeedbackInvalidAction
	}
	copy := *row
	changes := []ActivityFieldChange{}
	switch action {
	case "terminate":
		if row.Stage == "closed" || row.TerminatedAt != nil {
			return nil, ErrFeedbackInvalidAction
		}
		copy.TerminatedAt = &now
		changes = append(changes, ActivityFieldChange{Field: "isTerminated", Label: "终止状态", OldValue: false, NewValue: true})
	case "restart":
		if row.Stage == "closed" || row.TerminatedAt == nil {
			return nil, ErrFeedbackInvalidAction
		}
		interval := now.Sub(*row.TerminatedAt).Milliseconds()
		if interval > 0 {
			copy.TerminatedDurationMS += interval
		}
		copy.TerminatedAt = nil
		changes = append(changes, ActivityFieldChange{Field: "isTerminated", Label: "终止状态", OldValue: true, NewValue: false})
	case "delete":
		copy.DeletedAt, copy.DeletedBy = &now, &actor
		copy.ProcessingSubmitted = false
		changes = append(changes, ActivityFieldChange{Field: "deletedAt", Label: "删除时间", OldValue: nil, NewValue: now})
	case "rollback_node":
		stage, step, err := feedbackRollbackTarget(row)
		if err != nil {
			return nil, err
		}
		modules := []string{"suggestionEvaluation", "issueEvaluation", "issueProcessing", "confirmation", "review"}
		if stage == "pending_confirmation" {
			modules = []string{"confirmation", "review"}
		}
		if err := invalidateFeedbackResults(&copy, modules...); err != nil {
			return nil, err
		}
		copy.Stage, copy.CurrentStep = stage, step
		copy.NodeAttempt++
		copy.ProcessingSubmitted = false
		changes = append(changes, ActivityFieldChange{Field: "stage", Label: "状态", OldValue: row.Stage, NewValue: stage}, ActivityFieldChange{Field: "currentStep", Label: "当前步骤", OldValue: row.CurrentStep, NewValue: step})
	default:
		return nil, ErrFeedbackActionRequest
	}
	copy.ProcessingGeneration++
	*row = copy
	return changes, nil
}

// Preserve an existing draft; only reconstruct a missing target draft from its immutable formal snapshot.
func (l *LifecycleAPILogic) restoreFeedbackRollbackDraft(row *repo.FeedbackTicketRecord) error {
	_, step, err := feedbackRollbackTarget(row)
	if err != nil {
		return err
	}
	module := map[string]string{"suggestion_evaluation": "suggestionEvaluation", "issue_evaluation": "issueEvaluation", "ts_confirmation": "confirmation"}[step]
	if module == "" {
		return nil
	}
	var drafts map[string]json.RawMessage
	if err := decodeFeedbackStored(row.NodeData, &drafts); err != nil {
		return err
	}
	if raw := drafts[module]; len(raw) > 0 && string(raw) != "null" && string(raw) != "{}" {
		return nil
	}
	var validity map[string]types.FeedbackResultValidity
	if err := decodeFeedbackStored(row.NodeResultValidity, &validity); err != nil {
		return err
	}
	pointer := validity[module]
	if pointer.SubmissionID == "" {
		return nil
	}
	rows, err := l.svcCtx.FeedbackRepo.SubmissionsByIDs(l.ctx, row.ID, []string{pointer.SubmissionID})
	if err != nil {
		return err
	}
	for _, submission := range rows {
		if submission.ID != pointer.SubmissionID || submission.FeedbackID != row.ID || submission.ModuleKey != module {
			continue
		}
		var snapshot struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(submission.Snapshot, &snapshot); err != nil {
			return err
		}
		if drafts == nil {
			drafts = map[string]json.RawMessage{}
		}
		drafts[module] = snapshot.Data
		raw, err := json.Marshal(drafts)
		if err != nil {
			return err
		}
		row.NodeData = repo.JSONBytes(raw)
	}
	return nil
}
