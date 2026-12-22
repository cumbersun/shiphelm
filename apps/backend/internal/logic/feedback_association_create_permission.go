package logic

import (
	"context"

	"gateai_aicp/apps/backend/internal/repo"
)

type feedbackAssociationCreateKey struct{}
type feedbackAssociationCreateGrant struct{ actorID, spaceID string }

// Only the feedback association transaction issues this grant after checking
// current link permission. It grants no role and cannot authorize another space.
func (l *LifecycleAPILogic) withFeedbackAssociationCreateScope(row *repo.FeedbackTicketRecord) (*LifecycleAPILogic, error) {
	if err := authorizeFeedbackWrite(l.ctx, l.svcCtx, row); err != nil {
		return nil, err
	}
	actor, _ := GetUserIDFromCtx(l.ctx)
	scoped := *l
	scoped.ctx = context.WithValue(l.ctx, feedbackAssociationCreateKey{}, feedbackAssociationCreateGrant{actorID: actor, spaceID: row.SpaceID})
	return &scoped, nil
}
