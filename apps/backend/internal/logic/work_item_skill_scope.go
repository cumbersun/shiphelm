package logic

import (
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
)

func exactWorkItemGrantScope(spaceID, businessID string) ([]string, []string) {
	return sanitizeUUIDQueryList([]string{spaceID}), sanitizeUUIDQueryList([]string{businessID})
}

func validateWorkItemSkillContext(workItem *model.WorkItems, requirementID, nodeID, userID string) error {
	if workItem == nil || workItem.DeletedAt.Valid || strings.EqualFold(strings.TrimSpace(workItem.WorkItemType), "bug") || strings.EqualFold(strings.TrimSpace(workItem.WorkItemType), "review") {
		return errSkillNotFound
	}
	if requirementID = strings.TrimSpace(requirementID); requirementID != "" && strings.TrimSpace(workItem.RequirementId) != requirementID {
		return errSkillNotFound
	}
	if nodeID = strings.TrimSpace(nodeID); nodeID != "" && strings.TrimSpace(workItem.RequirementNodeId) != nodeID {
		return errSkillNotFound
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || !workItem.AssigneeUserId.Valid || strings.TrimSpace(workItem.AssigneeUserId.String) != userID {
		return errSkillNotFound
	}
	return nil
}

func (l *LifecycleAPILogic) workItemSkillScope(workItem *model.WorkItems) (string, string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil || workItem == nil {
		return "", "", fmt.Errorf("database not configured")
	}
	requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, strings.TrimSpace(workItem.RequirementId))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return "", "", errSkillNotFound
		}
		return "", "", err
	}
	if requirement == nil || requirement.DeletedAt.Valid {
		return "", "", errSkillNotFound
	}
	spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, requirement.Id)
	if err != nil {
		return "", "", err
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return "", "", errSkillNotFound
	}
	return spaceID, nullableStringOrEmpty(requirement.BusinessId), nil
}

func (l *LifecycleAPILogic) resolveFavoriteWorkItemScope(workItemID, userID string) (string, string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.WorkItemsModel == nil {
		return "", "", fmt.Errorf("database not configured")
	}
	workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, strings.TrimSpace(workItemID))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return "", "", errSkillNotFound
		}
		return "", "", err
	}
	if err := validateWorkItemSkillContext(workItem, "", "", userID); err != nil {
		return "", "", err
	}
	return l.workItemSkillScope(workItem)
}

func (l *LifecycleAPILogic) authorizedSkillIDsForWorkItem(spaceID, businessID, userID string, targetSkillIDs ...string) (map[string]bool, error) {
	requestedSkillCount := len(targetSkillIDs)
	targetSkillIDs = sanitizeUUIDQueryList(targetSkillIDs)
	if requestedSkillCount > 0 && len(targetSkillIDs) == 0 {
		return map[string]bool{}, nil
	}

	result := make(map[string]bool)
	publicIDs, err := l.authorizedSkillsByVisibility(targetSkillIDs, userID, true, "s.visibility = 'PUBLIC'")
	if err != nil {
		return nil, err
	}
	for id := range publicIDs {
		result[id] = true
	}

	privateCreatorIDs, err := l.authorizedSkillsByVisibility(targetSkillIDs, userID, true,
		"s.visibility = 'PRIVATE' AND s.created_by = ?")
	if err != nil {
		return nil, err
	}
	for id := range privateCreatorIDs {
		result[id] = true
	}

	if l.svcCtx == nil || l.svcCtx.SkillGrantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	spaceIDs, businessIDs := exactWorkItemGrantScope(spaceID, businessID)
	grantedSkillIDs, err := l.svcCtx.SkillGrantsModel.FindGrantedSkillIDs(l.ctx, spaceIDs, businessIDs, strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	for _, id := range grantedSkillIDs {
		if len(targetSkillIDs) == 0 || containsInTargetList(id, targetSkillIDs) {
			result[id] = true
		}
	}

	creatorGrantIDs, err := l.authorizedSkillsByVisibility(targetSkillIDs, userID, true,
		"s.visibility = 'USERS_GRANTS' AND s.created_by = ?")
	if err != nil {
		return nil, err
	}
	for id := range creatorGrantIDs {
		result[id] = true
	}
	return result, nil
}
