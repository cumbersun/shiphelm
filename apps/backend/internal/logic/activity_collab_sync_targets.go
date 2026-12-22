package logic

import (
	"errors"
	"fmt"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

func (l *ActivityLogic) activityCollabSyncTargets(objectType, objectID string, readOnly bool) *types.ActivityCollabSyncTargets {
	if readOnly || !l.canReadActivityCollabDelivery(objectType, objectID) {
		return nil
	}

	groups, err := l.lookupActivityCollabSyncGroups(objectType, objectID)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("load activity collaboration groups: object_type=%s error_type=%T", objectType, err)
		return &types.ActivityCollabSyncTargets{State: "unavailable", Groups: []types.ActivityCollabSyncGroup{}}
	}
	state := "unbound"
	if len(groups) != 0 {
		state = "bound"
	}
	return &types.ActivityCollabSyncTargets{State: state, Groups: groups}
}

func (l *ActivityLogic) canReadActivityCollabDelivery(objectType, objectID string) bool {
	if !l.svcCtx.Conf().LarkChat.CommentSyncEnabled || l.currentUserID() == "" {
		return false
	}
	switch types.ActivityObjectType(objectType) {
	case types.ActivityObjectTypeFeedback:
		// Callers have already checked the ticket visibility.
		return true
	case types.ActivityObjectTypeProject, types.ActivityObjectTypeRequirement:
		return l.checkActivityCollabObjectRead(objectType, objectID) == nil
	default:
		return false
	}
}

// Keep the public permission error generic and retain the cause for worker diagnostics.
type activityCollabAccessDenial string

func (activityCollabAccessDenial) Error() string { return ErrActivityForbidden.Error() }
func (activityCollabAccessDenial) Unwrap() error { return ErrActivityForbidden }

func (l *ActivityLogic) checkActivityCollabObjectRead(objectType, objectID string) error {
	if _, hasScope := ctxkey.GetListScope(l.ctx); !hasScope && !IsAdminFromCtx(l.ctx) {
		return activityCollabAccessDenial("scope_missing")
	}
	if types.ActivityObjectType(objectType) == types.ActivityObjectTypeRequirement {
		err := NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(objectID)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, ErrRequirementNotFound):
			return activityCollabAccessDenial("requirement_not_found")
		case errors.Is(err, ErrAgentRequirementPermissionDenied):
			return activityCollabAccessDenial("requirement_access_denied")
		default:
			return activityCollabAccessDenial("requirement_lookup_failed")
		}
	}
	if l.svcCtx.ProjectRepo == nil {
		return activityCollabAccessDenial("project_repository_unavailable")
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, objectID)
	if err != nil {
		return activityCollabAccessDenial("project_lookup_failed")
	}
	if !callerMayReadSpace(l.ctx, project.SpaceID) {
		return activityCollabAccessDenial("project_space_access_denied")
	}
	return nil
}

func (l *ActivityLogic) lookupActivityCollabSyncGroups(objectType, objectID string) ([]types.ActivityCollabSyncGroup, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("collaboration group database not configured")
	}
	groups := []types.ActivityCollabSyncGroup{}
	if types.ActivityObjectType(objectType) == types.ActivityObjectTypeFeedback {
		rows, err := (repo.FeedbackChatBindingRepository{DB: l.svcCtx.DefaultDB}).List(l.ctx, objectID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			groups = append(groups, types.ActivityCollabSyncGroup{ChatID: row.ChatID, Name: row.ChatName})
		}
		return groups, nil
	}
	binding, err := NewLarkChatLogic(l.ctx, l.svcCtx).findBinding(objectType, objectID)
	if err != nil {
		return nil, err
	}
	if binding != nil {
		groups = append(groups, types.ActivityCollabSyncGroup{ChatID: binding.ChatID, Name: binding.ChatName})
	}
	return groups, nil
}
