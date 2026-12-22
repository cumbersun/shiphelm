package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type FeedbackDeleteRequest struct {
	ExpectedVersion *int64 `json:"expectedVersion"`
}
type FeedbackDeleteResponse struct {
	ID          string `json:"id"`
	Deleted     bool   `json:"deleted"`
	OperationID string `json:"operationId"`
}

func DeleteFeedback(ctx context.Context, service *svc.ServiceContext, id, key, fingerprint string, request FeedbackDeleteRequest) (*FeedbackDeleteResponse, error) {
	if id == "" || request.ExpectedVersion == nil || *request.ExpectedVersion < 1 {
		return nil, ErrFeedbackActionRequest
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: id, Key: key, Fingerprint: fingerprint, Action: "delete", ExpectedVersion: request.ExpectedVersion},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			return authorizeFeedbackLifecycleAction(tx.ctx, tx.svcCtx, row)
		},
		func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
			var row repo.FeedbackTicketRecord
			if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Where("id=?", receipt.FeedbackID).Take(&row).Error; err != nil {
				return err
			}
			return authorizeFeedbackLifecycleAction(tx.ctx, tx.svcCtx, &row)
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			actor, _ := GetUserIDFromCtx(tx.ctx)
			changes, err := applyFeedbackLifecycle(row, "delete", actor, time.Now().UTC())
			if err != nil {
				return feedbackMutationResult{}, err
			}
			if err := (repo.FeedbackNotificationDeliveryRepository{DB: tx.svcCtx.DefaultDB}).Invalidate(tx.ctx, id); err != nil {
				return feedbackMutationResult{}, err
			}
			return feedbackMutationResult{Ticket: row, Changes: changes}, nil
		})
	if err != nil {
		return nil, err
	}
	return &FeedbackDeleteResponse{ID: receipt.FeedbackID, Deleted: true, OperationID: receipt.OperationID}, nil
}
