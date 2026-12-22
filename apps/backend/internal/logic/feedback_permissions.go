package logic

import (
	"context"
	"errors"
	"slices"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	queryfeedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrFeedbackAuthenticationRequired = errors.New("feedback requires authentication")
	ErrFeedbackReadDenied             = errors.New("permission_denied: 您没有权限查看此反馈单")
	ErrFeedbackResourceRequired       = errors.New("feedback resourceId is required")
)

// Feedback reads use the same authenticated space scope as Query Platform.
// Only a middleware-authenticated system admin may resolve a missing scope
// from storage. Explicit scopes and request parameters never widen access.
func feedbackAuthorizedSpaceIDs(ctx context.Context, service *svc.ServiceContext) ([]string, error) {
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil || strings.TrimSpace(userID) == "" {
		return nil, ErrFeedbackAuthenticationRequired
	}
	permission, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return nil, ErrFeedbackReadDenied
	}
	if _, exists := permission["authorized_space_ids"]; !exists && IsSystemAdminFromCtx(ctx) {
		// RoleValidator skips the scope validator for system administrators.
		// Resolve real spaces instead of trusting a caller-provided space ID.
		if service == nil || service.BusinessScopeRepo == nil {
			return nil, ErrFeedbackReadDenied
		}
		return service.BusinessScopeRepo.GetAllSpaceIDs(ctx)
	}
	ids, ok := permission["authorized_space_ids"].([]string)
	if !ok {
		return nil, ErrFeedbackReadDenied
	}
	return ids, nil
}

type feedbackReadScope struct {
	spaceIDs          []string
	memberBusinessIDs []string
	managedSpaceIDs   []string
	userID            string
	isSystemAdmin     bool
}

func getFeedbackReadScope(ctx context.Context, service *svc.ServiceContext) (feedbackReadScope, error) {
	spaceIDs, err := feedbackAuthorizedSpaceIDs(ctx, service)
	if err != nil {
		return feedbackReadScope{}, err
	}
	userID, _ := GetUserIDFromCtx(ctx)
	permission, _ := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	// authorized_business_ids includes every business in default spaces.
	// Only explicit membership may grant access to that business's tickets.
	memberBusinessIDs, _ := permission["owner_authorized_business_ids"].([]string)
	managedSpaceIDs, _ := permission["managed_space_ids"].([]string)
	normalizedSpaces := make([]string, 0, len(spaceIDs))
	for _, id := range spaceIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(normalizedSpaces, id) {
			normalizedSpaces = append(normalizedSpaces, id)
		}
	}
	return feedbackReadScope{
		spaceIDs: normalizedSpaces, memberBusinessIDs: memberBusinessIDs, managedSpaceIDs: managedSpaceIDs,
		userID: userID, isSystemAdmin: IsSystemAdminFromCtx(ctx),
	}, nil
}

// where expects feedback_tickets to be aliased as f. Requested spaces may
// only narrow the authenticated space scope, including for participants.
func (scope feedbackReadScope) where(requestedSpaces []string) (string, []any) {
	var allowed []string
	for _, id := range scope.spaceIDs {
		if len(requestedSpaces) == 0 || slices.Contains(requestedSpaces, id) {
			allowed = append(allowed, id)
		}
	}
	if len(allowed) == 0 {
		return "1 = 0", nil
	}
	const spaceCondition = "f.space_id::text = ANY(?)"
	args := []any{pq.Array(allowed)}
	if scope.isSystemAdmin {
		return spaceCondition, args
	}
	return spaceCondition + " AND (f.space_id::text = ANY(?) OR f.business_id::text = ANY(?) OR f.created_by = ? OR " +
			queryfeedback.CurrentUserParticipantExpression + ")",
		append(args, pq.Array(scope.managedSpaceIDs), pq.Array(scope.memberBusinessIDs), scope.userID, scope.userID)
}

func readAuthorizedFeedback(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*repo.FeedbackTicketRecord, error) {
	scope, err := getFeedbackReadScope(ctx, svcCtx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, ErrFeedbackResourceRequired
	}
	if len(scope.spaceIDs) == 0 {
		return nil, ErrFeedbackReadDenied
	}
	if svcCtx == nil || svcCtx.FeedbackRepo == nil {
		return nil, errors.New("feedback repository unavailable")
	}
	ticket, err := svcCtx.FeedbackRepo.FindOne(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrFeedbackReadDenied
	}
	if err != nil {
		return nil, err
	}
	if ticket == nil || ticket.DeletedAt != nil || ticket.ID != id || ticket.SpaceID == "" || !slices.Contains(scope.spaceIDs, ticket.SpaceID) {
		return nil, ErrFeedbackReadDenied
	}
	if scope.isSystemAdmin || slices.Contains(scope.managedSpaceIDs, ticket.SpaceID) ||
		(ticket.BusinessID != nil && slices.Contains(scope.memberBusinessIDs, *ticket.BusinessID)) ||
		ticket.CreatedBy == scope.userID {
		return ticket, nil
	}
	participants, err := svcCtx.FeedbackRepo.Participants(ctx, ticket.ID)
	if err != nil {
		return nil, err
	}
	for _, participant := range participants {
		if participant.UserID == scope.userID && participant.DeletedAt == nil {
			return ticket, nil
		}
	}
	return nil, ErrFeedbackReadDenied
}
