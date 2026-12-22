package logic

import (
	"context"
	"errors"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// Workbench feedback mentions only include tickets currently visible to the user.
// The caller supplies IDs from the personal inbox.
func FeedbackMentionTargets(ctx context.Context, service *svc.ServiceContext, ids []string) ([]repo.FeedbackTicketRecord, error) {
	rows := []repo.FeedbackTicketRecord{}
	if len(ids) == 0 {
		return rows, nil
	}
	scope, err := getFeedbackReadScope(ctx, service)
	if errors.Is(err, ErrFeedbackAuthenticationRequired) || errors.Is(err, ErrFeedbackReadDenied) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	if len(scope.spaceIDs) == 0 {
		return rows, nil
	}
	if service == nil || service.DefaultDB == nil {
		return nil, errors.New("feedback database unavailable")
	}
	condition, args := scope.where(nil)
	query := service.DefaultDB.WithContext(ctx).Table("feedback_tickets AS f").
		Select("f.id, f.feedback_no, f.title, f.space_id").Where("f.deleted_at IS NULL").Where("f.id IN ?", ids).Where(condition, args...)
	if excluded := service.Conf().WorkbenchExcludedSpaceIDs(); len(excluded) > 0 {
		query = query.Where("f.space_id NOT IN ?", excluded)
	}
	return rows, query.Find(&rows).Error
}
