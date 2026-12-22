package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

type FeedbackBugCreateRequest struct {
	Bug             types.CreateBugReq `json:"bug"`
	ExpectedVersion *int64             `json:"expectedVersion"`
}

type FeedbackBugCreateResponse struct {
	OperationID string         `json:"operationId"`
	Bug         *types.BugData `json:"bug"`
	LinkID      string         `json:"linkId"`
	Detail      any            `json:"detail"`
}

func CreateFeedbackBug(ctx context.Context, service *svc.ServiceContext, id, key, fingerprint string, request FeedbackBugCreateRequest) (*FeedbackBugCreateResponse, error) {
	if request.ExpectedVersion == nil || *request.ExpectedVersion < 1 {
		return nil, ErrFeedbackActionRequest
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: id, Key: key, Fingerprint: fingerprint, Action: "create_bug", ExpectedVersion: request.ExpectedVersion},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			if err := authorizeFeedbackWrite(tx.ctx, tx.svcCtx, row); err != nil {
				return err
			}
			return tx.validateFeedbackBugCreate(row, request.Bug)
		},
		func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
			if _, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, receipt.FeedbackID); err != nil {
				return err
			}
			return tx.EnsureBugReadable(receipt.BugID)
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			result := feedbackMutationResult{Ticket: row, HTTPStatus: 201}
			scoped, err := tx.withFeedbackAssociationCreateScope(row)
			if err != nil {
				return result, err
			}
			original := NewBugLogic(scoped.ctx, tx.svcCtx)
			original.afterCommit, original.strictRelatedReads, original.strictRelatedWrites = tx.afterCommit, true, true
			copyRequest := request.Bug
			copyRequest.SpaceId = row.SpaceID
			// Reuse original fields, work items, hooks and post-commit notification.
			created, err := original.Create(&copyRequest, true, false)
			if err != nil {
				return result, err
			}
			if err := tx.validateFeedbackAssociationTarget(row, "bug", created.Id, feedbackLinkCandidate); err != nil {
				return result, err
			}
			actor, _ := GetUserIDFromCtx(tx.ctx)
			link := &repo.FeedbackLinkRecord{FeedbackID: row.ID, BugID: &created.Id, Source: "created", CreatedBy: actor}
			if err := tx.svcCtx.FeedbackRepo.CreateLink(tx.ctx, link); err != nil {
				return result, err
			}
			result.BugID, result.LinkID = created.Id, link.ID
			result.Changes = []ActivityFieldChange{{Field: "links", Label: "关联 Bug", NewValue: created.Id}}
			return result, nil
		})
	if err != nil {
		return nil, err
	}
	if err := l.EnsureBugReadable(receipt.BugID); err != nil {
		return nil, err
	}
	bug, err := NewBugLogic(ctx, service).Get(receipt.BugID)
	if err != nil {
		return nil, err
	}
	detail, err := GetFeedbackDetail(ctx, service, receipt.FeedbackID)
	if err != nil {
		return nil, err
	}
	return &FeedbackBugCreateResponse{OperationID: receipt.OperationID, Bug: bug, LinkID: receipt.LinkID, Detail: detail}, nil
}

func (l *LifecycleAPILogic) validateFeedbackBugCreate(row *repo.FeedbackTicketRecord, request types.CreateBugReq) error {
	if row.FeedbackType != "issue" || (request.SpaceId != "" && request.SpaceId != row.SpaceID) || (ctxkey.GetCallerSpaceID(l.ctx) != "" && ctxkey.GetCallerSpaceID(l.ctx) != row.SpaceID) {
		return ErrFeedbackAssociationScope
	}
	if request.Title == "" || request.Severity == "" || request.BugType == "" || len(request.ClientType) == 0 || request.DiscoveryMethod == "" || request.DiscoveryPhase == "" || len(request.AssigneeUserIds) == 0 {
		return ErrFeedbackActionRequest
	}
	for _, uid := range request.AssigneeUserIds {
		if uuid.Validate(uid) != nil {
			return ErrFeedbackActionRequest
		}
		var count int64
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").Where("id=? AND deleted_at IS NULL AND LOWER(status)='active'", uid).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return ErrFeedbackActionRequest
		}
	}
	for index, id := range append([]string{request.PrimaryBusinessId}, request.CollaborationBusinessIds...) {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if uuid.Validate(id) != nil {
			return ErrFeedbackActionRequest
		}
		var count int64
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business b").Joins("JOIN space_business sb ON sb.business_id=b.id AND sb.deleted_at IS NULL").Where("b.id=? AND b.deleted_at IS NULL AND UPPER(b.status)='ACTIVE' AND sb.space_id=?", id, row.SpaceID).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			field := "primaryBusinessId"
			if index > 0 {
				field = "collaborationBusinessIds"
			}
			return feedbackFieldError(field, "请选择当前空间内的有效业务线")
		}
	}
	if id := strings.TrimSpace(request.ProjectId); id != "" {
		if uuid.Validate(id) != nil {
			return ErrFeedbackActionRequest
		}
		var count int64
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects").Where("id=? AND space_id=? AND deleted_at IS NULL", id, row.SpaceID).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return ErrFeedbackAssociationScope
		}
		if err := l.EnsureProjectReadable(id); err != nil {
			return err
		}
	}
	if id := strings.TrimSpace(request.RequirementId); id != "" {
		if uuid.Validate(id) != nil {
			return ErrFeedbackActionRequest
		}
		space, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, id)
		if err != nil {
			return err
		}
		if space != row.SpaceID {
			return ErrFeedbackAssociationScope
		}
		if err := l.EnsureRequirementReadable(id); err != nil {
			return err
		}
	}
	return nil
}
