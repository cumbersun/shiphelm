package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

var ErrFeedbackActionDenied = errors.New("permission_denied: 您没有权限操作当前反馈节点")
var ErrFeedbackActionRequest = errors.New("invalid feedback action request")

type FeedbackActionFields struct {
	AcceptorUserIDs      *[]string                           `json:"acceptorUserIds,omitempty"`
	NextFollowUpAt       *string                             `json:"nextFollowUpAt,omitempty"`
	Confirmation         *types.FeedbackIssueConfirmation    `json:"confirmation,omitempty"`
	SuggestionEvaluation *types.FeedbackSuggestionEvaluation `json:"suggestionEvaluation,omitempty"`
	IssueEvaluation      *types.FeedbackIssueEvaluation      `json:"issueEvaluation,omitempty"`
	IssueProcessing      *types.FeedbackIssueProcessing      `json:"issueProcessing,omitempty"`
	Review               json.RawMessage                     `json:"review,omitempty"`
	SuspendReason        *string                             `json:"suspendReason,omitempty"`
}
type FeedbackActionRequest struct {
	previouslySubmitted bool
	Action              string               `json:"action"`
	ExpectedVersion     *int64               `json:"expectedVersion"`
	Fields              FeedbackActionFields `json:"fields,omitempty"`
}
type FeedbackActionResponse struct {
	OperationID string `json:"operationId"`
	Detail      any    `json:"detail"`
}

func authorizeFeedbackDemoAction(ctx context.Context, service *svc.ServiceContext, row *repo.FeedbackTicketRecord) error {
	spaces, err := feedbackAuthorizedSpaceIDs(ctx, service)
	if err != nil {
		return err
	}
	if row == nil {
		return ErrFeedbackReadDenied
	}
	readable := false
	for _, space := range spaces {
		readable = readable || strings.TrimSpace(space) == row.SpaceID
	}
	if !readable {
		return ErrFeedbackReadDenied
	}
	if service != nil && service.Conf().FeedbackDemo.Enabled {
		for _, space := range service.Conf().FeedbackDemo.SpaceIDs {
			if strings.TrimSpace(space) == row.SpaceID {
				return nil
			}
		}
	}
	return ErrFeedbackActionDenied
}

func canReturnIssueProcessing(row *repo.FeedbackTicketRecord) bool {
	return row != nil && row.FeedbackType == "issue" && row.Stage == "pending_confirmation" && row.CurrentStep == "ts_confirmation" && !row.IsSuspended
}

func ExecuteFeedbackAction(ctx context.Context, service *svc.ServiceContext, id, key, fingerprint string, request FeedbackActionRequest) (*FeedbackActionResponse, error) {
	if _, err := feedbackAuthorizedSpaceIDs(ctx, service); err != nil {
		return nil, err
	}
	if id == "" || request.ExpectedVersion == nil || *request.ExpectedVersion < 1 {
		return nil, ErrFeedbackActionRequest
	}
	if err := validateFeedbackActionShape(request); err != nil {
		return nil, err
	}
	switch request.Action {
	case "return_processing":
		if request.Fields.Confirmation != nil && request.Fields.Confirmation.Passed != nil && *request.Fields.Confirmation.Passed {
			return nil, ErrFeedbackActionRequest
		}
	case "accept", "resume":
		if request.Fields.Confirmation != nil {
			return nil, ErrFeedbackActionRequest
		}
	case "submit_issue_evaluation", "submit_processing", "confirm_pass", "return_confirmation", "suspend", "close", "terminate", "restart", "rollback_node":
	default:
		return nil, ErrFeedbackActionRequest
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: id, Key: key, Fingerprint: fingerprint, Action: request.Action, ExpectedVersion: request.ExpectedVersion},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			if request.Action == "terminate" || request.Action == "restart" || request.Action == "rollback_node" {
				return authorizeFeedbackLifecycleAction(tx.ctx, tx.svcCtx, row)
			}
			return authorizeFeedbackNodeAction(tx.ctx, tx.svcCtx, row, request.Action)
		},
		func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
			_, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, receipt.FeedbackID)
			return err
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			if request.Action == "terminate" || request.Action == "restart" || request.Action == "rollback_node" {
				if request.Action == "rollback_node" {
					if err := tx.restoreFeedbackRollbackDraft(row); err != nil {
						return feedbackMutationResult{}, err
					}
				}
				changes, err := applyFeedbackLifecycle(row, request.Action, row.UpdatedBy, time.Now().UTC())
				return feedbackMutationResult{Ticket: row, Changes: changes}, err
			}
			if request.Action != "accept" && request.Action != "resume" && !(request.Action == "return_processing" && row.FeedbackType == "issue") {
				return executeFeedbackWorkflow(tx, row, request)
			}
			switch request.Action {
			case "accept":
				if !canAcceptFeedback(row) {
					return feedbackMutationResult{}, ErrFeedbackInvalidAction
				}
				changes, err := tx.prepareFeedbackAcceptance(row, request.Fields.AcceptorUserIDs)
				if err != nil {
					return feedbackMutationResult{}, err
				}
				oldStage, oldStep := row.Stage, row.CurrentStep
				if err := acceptFeedback(row); err != nil {
					return feedbackMutationResult{}, err
				}
				return feedbackMutationResult{Ticket: row, Changes: append(changes, []ActivityFieldChange{
					{Field: "stage", Label: "状态", OldValue: oldStage, NewValue: row.Stage},
					{Field: "currentStep", Label: "当前步骤", OldValue: oldStep, NewValue: row.CurrentStep},
				}...)}, nil
			case "resume":
				oldReason := row.SuspendReason
				if err := resumeFeedback(row); err != nil {
					return feedbackMutationResult{}, err
				}
				return feedbackMutationResult{Ticket: row, Changes: []ActivityFieldChange{
					{Field: "isSuspended", Label: "挂起状态", OldValue: true, NewValue: false},
					{Field: "suspendReason", Label: "挂起原因", OldValue: oldReason, NewValue: nil},
				}}, nil
			}
			if !canReturnIssueProcessing(row) {
				return feedbackMutationResult{}, ErrFeedbackInvalidAction
			}
			if err := validateFeedbackConfirmation("issue", "return_processing", request.Fields.Confirmation); err != nil {
				return feedbackMutationResult{}, err
			}
			before := *row
			attempt, oldStep := row.NodeAttempt, row.CurrentStep
			if err := returnIssueToProcessing(row); err != nil {
				return feedbackMutationResult{}, err
			}
			result := feedbackMutationResult{Ticket: row, Changes: []ActivityFieldChange{
				{Field: "stage", Label: "状态", OldValue: "pending_confirmation", NewValue: row.Stage},
				{Field: "currentStep", Label: "当前步骤", OldValue: oldStep, NewValue: row.CurrentStep},
			}}
			if confirmation := request.Fields.Confirmation; confirmation != nil && (confirmation.Comment != nil || confirmation.Passed != nil) {
				var drafts types.FeedbackIssueNodeData
				if err := decodeFeedbackStored(row.NodeData, &drafts); err != nil {
					return result, err
				}
				if drafts.Confirmation == nil {
					drafts.Confirmation = &types.FeedbackIssueConfirmation{}
				}
				if confirmation.Comment != nil {
					drafts.Confirmation.Comment = confirmation.Comment
				}
				drafts.Confirmation.Completed = confirmation.Completed
				passed := false
				drafts.Confirmation.Passed = &passed
				data, err := json.Marshal(drafts)
				if err != nil {
					return result, err
				}
				row.NodeData = repo.JSONBytes(data)
				attachmentIDs := []string{}
				attachments, err := tx.svcCtx.FeedbackRepo.Attachments(tx.ctx, row.ID)
				if err != nil {
					return result, err
				}
				for _, attachment := range attachments {
					if attachment.ModuleKey == "confirmation" {
						attachmentIDs = append(attachmentIDs, attachment.ID)
					}
				}
				snapshot, err := tx.feedbackSubmissionSnapshot(&before, drafts.Confirmation, attachmentIDs)
				if err != nil {
					return result, err
				}
				actor, err := GetUserIDFromCtx(tx.ctx)
				if err != nil {
					return result, err
				}
				submission := &repo.FeedbackSubmissionRecord{FeedbackID: row.ID, ModuleKey: "confirmation", Action: request.Action, SubmittedBy: actor, CycleNo: row.CycleNo, NodeAttempt: attempt, SubmittedVersion: row.Version + 1, OperationID: activityOperationID(tx.ctx), Snapshot: repo.JSONBytes(snapshot)}
				if err := tx.svcCtx.FeedbackRepo.CreateSubmission(tx.ctx, submission); err != nil {
					return result, err
				}
				var validity map[string]types.FeedbackResultValidity
				if err := decodeFeedbackStored(row.NodeResultValidity, &validity); err != nil {
					return result, err
				}
				validity["confirmation"] = types.FeedbackResultValidity{SubmissionID: submission.ID, SubmittedVersion: submission.SubmittedVersion, CycleNo: submission.CycleNo, NodeAttempt: submission.NodeAttempt, Valid: false}
				encoded, err := json.Marshal(validity)
				if err != nil {
					return result, err
				}
				row.NodeResultValidity = repo.JSONBytes(encoded)
				result.SubmissionID = submission.ID
			}
			return result, nil
		})
	if err != nil {
		return nil, err
	}
	detail, err := GetFeedbackDetail(ctx, service, receipt.FeedbackID)
	if err != nil {
		return nil, err
	}
	return &FeedbackActionResponse{OperationID: receipt.OperationID, Detail: detail}, nil
}
