package logic

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type FeedbackDraftRequest struct {
	FeedbackSource  *string                     `json:"feedbackSource,omitempty"`
	ClearLinks      bool                        `json:"clearLinks,omitempty"`
	ExpectedVersion *int64                      `json:"expectedVersion"`
	Title           *string                     `json:"title,omitempty"`
	Description     *string                     `json:"description,omitempty"`
	UserInfo        *types.FeedbackUserInfo     `json:"userInfo,omitempty"`
	BusinessID      *string                     `json:"businessId,omitempty"`
	Attributes      *types.FeedbackAttributes   `json:"attributes,omitempty"`
	NodeData        json.RawMessage             `json:"nodeData,omitempty"`
	Participants    *[]FeedbackParticipantInput `json:"participants,omitempty"`
}

// Saving is separate from submission: it cannot alter state, formal result
// pointers or QC history. Only the current type-specific module may be saved.
func applyFeedbackDraft(row *repo.FeedbackTicketRecord, request FeedbackDraftRequest) error {
	if row == nil || (request.FeedbackSource == nil && request.Title == nil && request.Description == nil && request.UserInfo == nil && request.BusinessID == nil && request.Attributes == nil && len(request.NodeData) == 0 && request.Participants == nil) {
		return ErrFeedbackActionRequest
	}
	if row.IsSuspended || row.Stage == "closed" || row.TerminatedAt != nil || row.DeletedAt != nil {
		return ErrFeedbackInvalidAction
	}
	if request.Attributes != nil {
		var old types.FeedbackAttributes
		if err := decodeFeedbackStored(row.Attributes, &old); err != nil {
			return err
		}
		if err := validateFeedbackAttributeChoices(*request.Attributes, &old); err != nil {
			return err
		}
	}
	copy := *row
	if request.FeedbackSource != nil {
		if err := validateFeedbackSource(row.FeedbackType, request.FeedbackSource, false); err != nil {
			return err
		}
		copy.FeedbackSource = request.FeedbackSource
	}
	if request.Title != nil {
		value := strings.TrimSpace(*request.Title)
		if value == "" || utf8.RuneCountInString(value) > 300 {
			return ErrFeedbackActionRequest
		}
		copy.Title = value
	}
	if request.Description != nil {
		copy.Description = *request.Description
	}
	if request.UserInfo != nil {
		// Treat user information as a field patch, preserving omitted keys.
		var old map[string]json.RawMessage
		if err := decodeFeedbackStored(copy.UserInfo, &old); err != nil {
			return err
		}
		if old == nil {
			old = map[string]json.RawMessage{}
		}
		encoded, _ := json.Marshal(request.UserInfo)
		var patch map[string]json.RawMessage
		json.Unmarshal(encoded, &patch)
		for key, value := range patch {
			old[key] = value
		}
		encoded, err := json.Marshal(old)
		if err != nil {
			return err
		}
		copy.UserInfo = repo.JSONBytes(encoded)
	}
	if len(request.NodeData) > 0 {
		if row.IsSuspended || row.Stage == "closed" {
			return ErrFeedbackInvalidAction
		}
		module, err := feedbackCurrentModule(row)
		if err != nil || module == "" {
			return ErrFeedbackInvalidAction
		}
		var modules map[string]json.RawMessage
		if err := decodeFeedbackStored(request.NodeData, &modules); err != nil || len(modules) != 1 || len(modules[module]) == 0 || string(modules[module]) == "null" {
			return ErrFeedbackActionRequest
		}
		var value any
		switch module {
		case "suggestionEvaluation":
			value = &types.FeedbackSuggestionEvaluation{}
		case "issueEvaluation":
			value = &types.FeedbackIssueEvaluation{}
		case "issueProcessing":
			value = &types.FeedbackIssueProcessing{}
		case "confirmation":
			value = &types.FeedbackIssueConfirmation{}
		case "review":
			if row.FeedbackType == "suggestion" {
				value = &types.FeedbackSuggestionReview{}
			} else {
				value = &types.FeedbackIssueReview{}
			}
		default:
			return ErrFeedbackInvalidAction
		}
		if err := decodeFeedbackStored(modules[module], value); err != nil {
			return ErrFeedbackActionRequest
		}
		if err := validateFeedbackReviewChoices(value); err != nil {
			return err
		}
		// Assessment changes clear fields that no longer apply. Association cleanup
		// is confirmed and committed in the same transaction by the caller.
		if confirm, ok := value.(*types.FeedbackIssueConfirmation); ok && confirm.Passed != nil {
			// A draft cannot claim the node has passed.
			return ErrFeedbackActionRequest
		}
		if _, err := mergeFeedbackModule(&copy, module, value); err != nil {
			return err
		}
	}
	*row = copy
	return nil
}

func SaveFeedbackDraft(ctx context.Context, service *svc.ServiceContext, id, key, fingerprint string, request FeedbackDraftRequest) (*FeedbackActionResponse, error) {
	if request.ExpectedVersion == nil || *request.ExpectedVersion < 1 {
		return nil, ErrFeedbackActionRequest
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: id, Key: key, Fingerprint: fingerprint, Action: "save", ExpectedVersion: request.ExpectedVersion},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			if request.Participants != nil {
				if err := authorizeFeedbackParticipantEdit(tx.ctx, tx.svcCtx, row); err != nil {
					return err
				}
			}
			if len(request.NodeData) > 0 {
				return authorizeFeedbackNodeAction(tx.ctx, tx.svcCtx, row, "save")
			}
			return authorizeFeedbackWrite(tx.ctx, tx.svcCtx, row)
		},
		func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
			_, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, receipt.FeedbackID)
			return err
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			result := feedbackMutationResult{Ticket: row}
			before := *row
			if err := applyFeedbackDraft(row, request); err != nil {
				return result, err
			}
			if request.FeedbackSource != nil {
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "feedbackSource", Label: "反馈来源", OldValue: before.FeedbackSource, NewValue: row.FeedbackSource})
			}
			if err := tx.reconcileFeedbackAssessmentLinks(&before, row, request.ClearLinks); err != nil {
				return result, err
			}
			if request.BusinessID != nil || request.Attributes != nil {
				attributes := types.FeedbackAttributes{}
				if err := decodeFeedbackStored(row.Attributes, &attributes); err != nil {
					return result, err
				}
				if request.Attributes != nil {
					attributes = *request.Attributes
				}
				business := row.BusinessID
				if request.BusinessID != nil {
					business = request.BusinessID
				}
				if business == nil {
					return result, ErrFeedbackActionRequest
				}
				if err := tx.validateFeedbackAttributes(row.SpaceID, *business, attributes); err != nil {
					return result, err
				}
				if err := tx.normalizeFeedbackBusinessModule(row.SpaceID, *business, &attributes); err != nil {
					return result, err
				}
				encoded, _ := json.Marshal(attributes)
				row.BusinessID, row.Attributes = business, repo.JSONBytes(encoded)
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "attributes", Label: "属性", OldValue: before.Attributes, NewValue: row.Attributes})
			}
			if request.Title != nil && before.Title != row.Title {
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "title", Label: "名称", OldValue: before.Title, NewValue: row.Title})
			}
			if request.Description != nil && before.Description != row.Description {
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "description", Label: "描述", OldValue: before.Description, NewValue: row.Description})
			}
			if request.UserInfo != nil {
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "userInfo", Label: "用户信息", OldValue: before.UserInfo, NewValue: row.UserInfo})
			}
			if len(request.NodeData) > 0 {
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "nodeData", Label: "节点草稿", OldValue: before.NodeData, NewValue: row.NodeData})
			}
			if request.Participants != nil {
				before, after, err := tx.replaceFeedbackParticipants(row, *request.Participants)
				if err != nil {
					return result, err
				}
				result.Changes = append(result.Changes, ActivityFieldChange{Field: "participants", Label: "参与人", OldValue: before, NewValue: after})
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
