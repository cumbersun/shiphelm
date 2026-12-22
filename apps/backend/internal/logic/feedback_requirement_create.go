package logic

import (
	"context"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

type feedbackRequirementOperationKey struct{}
type feedbackRequirementOperation struct{ key, fingerprint string }

var ErrFeedbackRequirementOperationRequired = errors.New("feedback requirement creation requires a stable operation key and fingerprint")

func WithFeedbackRequirementOperation(ctx context.Context, key, fingerprint string) context.Context {
	return context.WithValue(ctx, feedbackRequirementOperationKey{}, feedbackRequirementOperation{key: key, fingerprint: fingerprint})
}

func (l *LifecycleAPILogic) createRequirementWithFeedback(req *types.LifecycleCreateRequirementRequest) (*types.LifecycleRequirement, error) {
	operation, ok := l.ctx.Value(feedbackRequirementOperationKey{}).(feedbackRequirementOperation)
	if !ok || operation.key == "" || operation.fingerprint == "" {
		return nil, ErrFeedbackRequirementOperationRequired
	}
	// Fail closed before starting the original creation or its external setup.
	if _, err := readAuthorizedFeedback(l.ctx, l.svcCtx, req.FeedbackID); err != nil {
		return nil, err
	}
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: req.FeedbackID, Key: operation.key, Fingerprint: operation.fingerprint, Action: "create_requirement", AppendRequirementLink: true},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			if err := authorizeFeedbackWrite(tx.ctx, tx.svcCtx, row); err != nil {
				return err
			}
			if err := tx.validateFeedbackRequirementBusinesses(row.SpaceID, req); err != nil {
				return err
			}
			project, err := tx.resolveRequirementProjectContext(req.ProjectID)
			if err != nil {
				return err
			}
			if strings.TrimSpace(req.SpaceID) != "" && strings.TrimSpace(req.SpaceID) != row.SpaceID {
				return ErrFeedbackAssociationScope
			}
			return validateFeedbackAssociationScope(row, "requirement", project.SpaceID)
		},
		func(tx *LifecycleAPILogic, r repo.FeedbackMutationReceipt) error {
			if _, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, r.FeedbackID); err != nil {
				return err
			}
			return tx.EnsureRequirementReadable(r.RequirementID)
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			copyRequest := *req
			// Keep every existing creation rule, participant/template/default,
			// work-item, outbox and after-commit hook in the shared transaction.
			scoped, err := tx.withFeedbackAssociationCreateScope(row)
			if err != nil {
				return feedbackMutationResult{}, err
			}
			created, err := scoped.createRequirementInTx(&copyRequest, false)
			result := feedbackMutationResult{Ticket: row, HTTPStatus: 201}
			if err != nil {
				return result, err
			}
			if err := validateFeedbackAssociationScope(row, "requirement", created.SpaceID); err != nil {
				return result, err
			}
			actor, _ := GetUserIDFromCtx(tx.ctx)
			link := &repo.FeedbackLinkRecord{FeedbackID: row.ID, RequirementID: &created.ID, Source: "created", CreatedBy: actor}
			if err := tx.svcCtx.FeedbackRepo.CreateLink(tx.ctx, link); err != nil {
				return result, err
			}
			result.RequirementID, result.LinkID = created.ID, link.ID
			result.Changes = []ActivityFieldChange{{Field: "links", Label: "关联需求", OldValue: nil, NewValue: created.ID}}
			return result, nil
		})
	if err != nil {
		return nil, err
	}
	// Replay only reads the existing requirement; it never recreates a deleted link.
	if err := l.EnsureRequirementReadable(receipt.RequirementID); err != nil {
		return nil, err
	}
	return l.buildRequirementFromID(receipt.RequirementID)
}

func (l *LifecycleAPILogic) validateFeedbackRequirementBusinesses(spaceID string, req *types.LifecycleCreateRequirementRequest) error {
	if err := validateRequirementCollaborationBusinessIDs(req.BusinessIDs, req.LeadBusinessID); err != nil {
		return feedbackFieldError("businessIds", err.Error())
	}
	for index, id := range append([]string{req.LeadBusinessID}, req.BusinessIDs...) {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		field := "leadBusinessId"
		if index > 0 {
			field = "businessIds"
		}
		if uuid.Validate(id) != nil {
			return feedbackFieldError(field, "请选择当前空间内的有效业务线")
		}
		var count int64
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business b").Joins("JOIN space_business sb ON sb.business_id=b.id AND sb.deleted_at IS NULL").Where("b.id=? AND b.deleted_at IS NULL AND UPPER(b.status)=? AND sb.space_id=?", id, "ACTIVE", spaceID).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return feedbackFieldError(field, "请选择当前空间内的有效业务线")
		}
	}
	return nil
}
