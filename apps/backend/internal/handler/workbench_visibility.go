package handler

import (
	"context"
	"errors"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type workbenchObjectIDs map[string][]string

func visibleWorkbenchActivityObjects(ctx context.Context, svcCtx *svc.ServiceContext, items []logic.ActivityMentionInboxItem) (map[string]bool, error) {
	return visibleWorkbenchActivityObjectsWithReader(ctx, svcCtx, items, &workbenchObjectReader{service: svcCtx})
}
func visibleWorkbenchActivityObjectsWithReader(ctx context.Context, svcCtx *svc.ServiceContext, items []logic.ActivityMentionInboxItem, reader *workbenchObjectReader) (map[string]bool, error) {
	idsByType := make(workbenchObjectIDs, 4)
	visible := make(map[string]bool, len(items))
	for _, item := range items {
		objectType := strings.TrimSpace(item.ObjectType)
		objectID := strings.TrimSpace(item.ObjectID)
		if objectID == "" {
			continue
		}
		key := activityMentionObjectKey(objectType, objectID)
		if _, exists := visible[key]; exists {
			continue
		}
		visible[key] = false
		idsByType[objectType] = append(idsByType[objectType], objectID)
	}

	batch, err := batchWorkbenchObjectVisibilityWithReader(ctx, svcCtx, idsByType, reader)
	if err != nil {
		return nil, err
	}
	for objectType, byID := range batch {
		for objectID, allowed := range byID {
			visible[activityMentionObjectKey(objectType, objectID)] = allowed
		}
	}
	return visible, nil
}

func visibleWorkbenchRequirementIDs(ctx context.Context, svcCtx *svc.ServiceContext, requirementIDs []string) (map[string]bool, error) {
	ids := uniqueWorkbenchIDs(requirementIDs)
	return batchWorkbenchRequirementVisibility(ctx, svcCtx, ids)
}

func batchWorkbenchObjectVisibility(ctx context.Context, svcCtx *svc.ServiceContext, idsByType workbenchObjectIDs) (map[string]map[string]bool, error) {
	return batchWorkbenchObjectVisibilityWithReader(ctx, svcCtx, idsByType, &workbenchObjectReader{service: svcCtx})
}
func batchWorkbenchObjectVisibilityWithReader(ctx context.Context, svcCtx *svc.ServiceContext, idsByType workbenchObjectIDs, reader *workbenchObjectReader) (map[string]map[string]bool, error) {
	result := map[string]map[string]bool{
		string(types.ActivityObjectTypeRequirement): {},
		string(types.ActivityObjectTypeTask):        {},
		string(types.ActivityObjectTypeProject):     {},
		string(types.ActivityObjectTypeBug):         {},
		string(types.ActivityObjectTypeFeedback):    {},
	}
	if svcCtx == nil {
		return nil, errors.New("service context not available")
	}
	feedbackIDs := uniqueWorkbenchIDs(idsByType[string(types.ActivityObjectTypeFeedback)])
	feedbacks, err := reader.loadFeedback(ctx, feedbackIDs)
	if err != nil {
		return nil, err
	}
	for _, row := range feedbacks {
		result[string(types.ActivityObjectTypeFeedback)][row.ID] = true
	}

	requirementIDs := uniqueWorkbenchIDs(idsByType[string(types.ActivityObjectTypeRequirement)])
	taskIDs := uniqueWorkbenchIDs(idsByType[string(types.ActivityObjectTypeTask)])
	projectIDs := uniqueWorkbenchIDs(idsByType[string(types.ActivityObjectTypeProject)])
	bugIDs := uniqueWorkbenchIDs(idsByType[string(types.ActivityObjectTypeBug)])

	tasksByID := make(map[string]*model.WorkItems, len(taskIDs))
	if len(taskIDs) > 0 {
		if svcCtx.WorkItemsModel == nil {
			return nil, errors.New("work items model not available")
		}
		rows, err := reader.loadTasks(ctx, taskIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row == nil {
				continue
			}
			tasksByID[row.Id] = row
			requirementIDs = append(requirementIDs, row.RequirementId)
		}
	}

	bugsByID := make(map[string]*model.Bugs, len(bugIDs))
	if len(bugIDs) > 0 {
		if svcCtx.BugsModel == nil {
			return nil, errors.New("bugs model not available")
		}
		rows, err := reader.loadBugs(ctx, bugIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row == nil {
				continue
			}
			bugsByID[row.Id] = row
			if row.RequirementId.Valid {
				requirementIDs = append(requirementIDs, row.RequirementId.String)
			}
		}
	}

	requirementVisibility, err := batchWorkbenchRequirementVisibilityWithReader(ctx, svcCtx, uniqueWorkbenchIDs(requirementIDs), reader)
	if err != nil {
		return nil, err
	}
	for _, id := range uniqueWorkbenchIDs(idsByType[string(types.ActivityObjectTypeRequirement)]) {
		result[string(types.ActivityObjectTypeRequirement)][id] = requirementVisibility[id]
	}

	userID, _ := logic.GetUserIDFromCtx(ctx)
	admin := logic.IsAdminFromCtx(ctx)
	for _, id := range taskIDs {
		row := tasksByID[id]
		allowed := false
		if row != nil {
			allowed = admin || (userID != "" && ((row.AssigneeUserId.Valid && strings.TrimSpace(row.AssigneeUserId.String) == userID) || (row.CreatedBy.Valid && strings.TrimSpace(row.CreatedBy.String) == userID)))
			if !allowed {
				allowed = requirementVisibility[strings.TrimSpace(row.RequirementId)]
			}
		}
		result[string(types.ActivityObjectTypeTask)][id] = allowed
	}

	projectsByID := make(map[string]*model.Projects, len(projectIDs))
	if len(projectIDs) > 0 {
		if svcCtx.ProjectsModel == nil {
			return nil, errors.New("projects model not available")
		}
		rows, err := reader.loadProjects(ctx, projectIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row != nil {
				projectsByID[row.Id] = row
			}
		}
	}

	scope, scoped := ctxkey.GetListScope(ctx)
	businessScope := workbenchIDSet(scope.BusinessIDs)
	spaceScope := workbenchIDSet(scope.SpaceIDs)
	bugAllowed := make(map[string]bool, len(bugIDs))
	bugBusinessCandidates := make([]string, 0, len(bugIDs))
	for _, id := range bugIDs {
		row := bugsByID[id]
		if row == nil {
			continue
		}
		allowed := admin
		if !allowed && row.RequirementId.Valid {
			allowed = requirementVisibility[strings.TrimSpace(row.RequirementId.String)]
		}
		if !allowed && scoped && len(businessScope) > 0 {
			allowed = businessScope[strings.TrimSpace(row.PrimaryBusinessId)]
			if !allowed {
				bugBusinessCandidates = append(bugBusinessCandidates, id)
			}
		}
		bugAllowed[id] = allowed
	}
	if len(bugBusinessCandidates) > 0 && svcCtx.BugBusinessModel != nil {
		bugBusinessIDs, findErr := svcCtx.BugBusinessModel.BatchFindBusinessIDs(ctx, bugBusinessCandidates)
		if findErr != nil {
			return nil, findErr
		}
		for id, businessIDs := range bugBusinessIDs {
			for _, businessID := range businessIDs {
				if businessScope[strings.TrimSpace(businessID)] {
					bugAllowed[id] = true
					break
				}
			}
		}
	}

	projectSpaceCandidates := make([]string, 0, len(projectIDs)+len(bugIDs))
	if scoped && len(spaceScope) > 0 {
		for _, id := range projectIDs {
			row := projectsByID[id]
			if row != nil && !admin && !(userID != "" && row.OwnerUserId.Valid && strings.TrimSpace(row.OwnerUserId.String) == userID) {
				projectSpaceCandidates = append(projectSpaceCandidates, id)
			}
		}
		for id, row := range bugsByID {
			if row != nil && !bugAllowed[id] && row.ProjectId.Valid {
				projectSpaceCandidates = append(projectSpaceCandidates, row.ProjectId.String)
			}
		}
	}
	projectSpaces, err := reader.loadProjectSpaces(ctx, uniqueWorkbenchIDs(projectSpaceCandidates))
	if err != nil {
		return nil, err
	}

	projectMembers := map[string]bool{}
	if (!scoped || len(spaceScope) == 0) && userID != "" {
		memberCandidates := make([]string, 0, len(projectIDs))
		for _, id := range projectIDs {
			row := projectsByID[id]
			if row != nil && !admin && !(row.OwnerUserId.Valid && strings.TrimSpace(row.OwnerUserId.String) == userID) {
				memberCandidates = append(memberCandidates, id)
			}
		}
		projectMembers, err = batchWorkbenchProjectParticipation(ctx, svcCtx, memberCandidates, userID)
		if err != nil {
			return nil, err
		}
	}
	for _, id := range projectIDs {
		row := projectsByID[id]
		allowed := false
		if row != nil {
			allowed = admin || (userID != "" && row.OwnerUserId.Valid && strings.TrimSpace(row.OwnerUserId.String) == userID)
			if !allowed && scoped && len(spaceScope) > 0 {
				allowed = spaceScope[projectSpaces[id]]
			} else if !allowed {
				allowed = projectMembers[id]
			}
		}
		result[string(types.ActivityObjectTypeProject)][id] = allowed
	}

	bugParticipationCandidates := make([]string, 0, len(bugIDs))
	for _, id := range bugIDs {
		row := bugsByID[id]
		allowed := bugAllowed[id]
		if row != nil {
			if !allowed && scoped && len(spaceScope) > 0 && row.ProjectId.Valid {
				allowed = spaceScope[projectSpaces[strings.TrimSpace(row.ProjectId.String)]]
			}
			if !allowed {
				bugParticipationCandidates = append(bugParticipationCandidates, id)
			}
		}
		result[string(types.ActivityObjectTypeBug)][id] = allowed
	}
	bugParticipants, err := batchWorkbenchBugParticipation(ctx, svcCtx, bugParticipationCandidates, userID)
	if err != nil {
		return nil, err
	}
	for id := range bugParticipants {
		result[string(types.ActivityObjectTypeBug)][id] = true
	}

	return result, nil
}

func batchWorkbenchRequirementVisibility(ctx context.Context, svcCtx *svc.ServiceContext, requirementIDs []string) (map[string]bool, error) {
	return batchWorkbenchRequirementVisibilityWithReader(ctx, svcCtx, requirementIDs, &workbenchObjectReader{service: svcCtx})
}
func batchWorkbenchRequirementVisibilityWithReader(ctx context.Context, svcCtx *svc.ServiceContext, requirementIDs []string, reader *workbenchObjectReader) (map[string]bool, error) {
	ids := uniqueWorkbenchIDs(requirementIDs)
	visible := make(map[string]bool, len(ids))
	for _, id := range ids {
		visible[id] = false
	}
	if len(ids) == 0 {
		return visible, nil
	}
	if svcCtx == nil || svcCtx.RequirementsModel == nil {
		return nil, errors.New("requirements model not available")
	}
	rows, err := reader.loadRequirements(ctx, ids)
	if err != nil {
		return nil, err
	}
	rowsByID := make(map[string]*model.Requirements, len(rows))
	for _, row := range rows {
		if row != nil {
			rowsByID[row.Id] = row
		}
	}
	// System admins bypass scope injection in the permission middleware. As with
	// tasks/projects/Bugs, authorize their live objects without requiring personal
	// participation. Missing/deleted requirements remain denied by the row lookup.
	if logic.IsAdminFromCtx(ctx) {
		for id := range rowsByID {
			visible[id] = true
		}
		return visible, nil
	}

	scope, scoped := ctxkey.GetListScope(ctx)
	businessScope := workbenchIDSet(scope.BusinessIDs)
	spaceScope := workbenchIDSet(scope.SpaceIDs)
	if scoped && (len(businessScope) > 0 || len(spaceScope) > 0) {
		for id, row := range rowsByID {
			visible[id] = (row.BusinessId.Valid && businessScope[strings.TrimSpace(row.BusinessId.String)]) || (row.LeadBusinessId.Valid && businessScope[strings.TrimSpace(row.LeadBusinessId.String)])
		}
		if len(businessScope) > 0 && svcCtx.BusinessLinkRepo != nil {
			links, linkErr := svcCtx.BusinessLinkRepo.BatchGetRequirementBusinessIDs(ctx, ids)
			if linkErr == nil {
				for id, businessIDs := range links {
					for _, businessID := range businessIDs {
						if businessScope[strings.TrimSpace(businessID)] {
							visible[id] = true
							break
						}
					}
				}
			}
		}
		if len(spaceScope) > 0 {
			spaces, spaceErr := svcCtx.RequirementsModel.GetSpaceIDsByRequirementIDs(ctx, ids)
			if spaceErr == nil {
				for id, spaceID := range spaces {
					if spaceScope[strings.TrimSpace(spaceID)] {
						visible[id] = true
					}
				}
			}
		}
	}

	remaining := make([]string, 0, len(rowsByID))
	for id := range rowsByID {
		if !visible[id] {
			remaining = append(remaining, id)
		}
	}
	sort.Strings(remaining)
	participants, err := batchWorkbenchRequirementParticipation(ctx, svcCtx, remaining)
	if err != nil {
		return nil, err
	}
	for id := range participants {
		visible[id] = true
	}
	return visible, nil
}

func batchWorkbenchRequirementParticipation(ctx context.Context, svcCtx *svc.ServiceContext, requirementIDs []string) (map[string]bool, error) {
	visible := map[string]bool{}
	ids := uniqueWorkbenchIDs(requirementIDs)
	if len(ids) == 0 || svcCtx == nil || svcCtx.DefaultDB == nil {
		return visible, nil
	}
	userID, err := logic.GetUserIDFromCtx(ctx)
	if err != nil || strings.TrimSpace(userID) == "" {
		return visible, nil
	}
	var workItemRequirementIDs []string
	err = svcCtx.DefaultDB.WithContext(ctx).Table("work_items").
		Distinct("requirement_id").
		Where("requirement_id IN ? AND assignee_user_id = ? AND deleted_at IS NULL", ids, userID).
		Pluck("requirement_id", &workItemRequirementIDs).Error
	if err != nil {
		return nil, err
	}
	for _, id := range workItemRequirementIDs {
		visible[strings.TrimSpace(id)] = true
	}
	var memberRequirementIDs []string
	err = svcCtx.DefaultDB.WithContext(ctx).Table("requirement_node_members AS rnm").
		Distinct("rn.requirement_id").
		Joins("JOIN requirement_nodes AS rn ON rn.id = rnm.requirement_node_id AND rn.deleted_at IS NULL").
		Where("rn.requirement_id IN ? AND rnm.user_id = ? AND rnm.deleted_at IS NULL", ids, userID).
		Pluck("rn.requirement_id", &memberRequirementIDs).Error
	if err != nil {
		return nil, err
	}
	for _, id := range memberRequirementIDs {
		visible[strings.TrimSpace(id)] = true
	}
	return visible, nil
}

func batchWorkbenchProjectSpaces(ctx context.Context, svcCtx *svc.ServiceContext, projectIDs []string) (map[string]string, error) {
	result := map[string]string{}
	ids := uniqueWorkbenchIDs(projectIDs)
	if len(ids) == 0 {
		return result, nil
	}
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return nil, errors.New("database not available")
	}
	type projectSpaceRow struct {
		ID      string `gorm:"column:id"`
		SpaceID string `gorm:"column:space_id"`
	}
	var rows []projectSpaceRow
	err := svcCtx.DefaultDB.WithContext(ctx).Table("projects").Select("id, space_id").Where("id IN ? AND deleted_at IS NULL", ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = strings.TrimSpace(row.SpaceID)
	}
	return result, nil
}

func batchWorkbenchProjectParticipation(ctx context.Context, svcCtx *svc.ServiceContext, projectIDs []string, userID string) (map[string]bool, error) {
	result := map[string]bool{}
	ids := uniqueWorkbenchIDs(projectIDs)
	if len(ids) == 0 || strings.TrimSpace(userID) == "" || svcCtx == nil || svcCtx.DefaultDB == nil {
		return result, nil
	}
	var visibleIDs []string
	err := svcCtx.DefaultDB.WithContext(ctx).Table("project_members").Distinct("project_id").Where("project_id IN ? AND user_id = ? AND deleted_at IS NULL", ids, userID).Pluck("project_id", &visibleIDs).Error
	if err != nil {
		return nil, err
	}
	for _, id := range visibleIDs {
		result[strings.TrimSpace(id)] = true
	}
	return result, nil
}

func batchWorkbenchBugParticipation(ctx context.Context, svcCtx *svc.ServiceContext, bugIDs []string, userID string) (map[string]bool, error) {
	result := map[string]bool{}
	ids := uniqueWorkbenchIDs(bugIDs)
	if len(ids) == 0 || strings.TrimSpace(userID) == "" || svcCtx == nil || svcCtx.DefaultDB == nil {
		return result, nil
	}
	var visibleIDs []string
	err := svcCtx.DefaultDB.WithContext(ctx).Table("bugs AS b").
		Distinct("b.id").
		Joins("LEFT JOIN bug_work_items bwi ON bwi.bug_id = b.id").
		Joins("LEFT JOIN work_items wi ON wi.id = bwi.work_item_id AND wi.deleted_at IS NULL").
		Where("b.id IN ? AND b.deleted_at IS NULL", ids).
		Where("b.assignee_user_id::text = ? OR b.discoverer_id::text = ? OR b.created_by::text = ? OR wi.assignee_user_id = ?", userID, userID, userID, userID).
		Pluck("b.id", &visibleIDs).Error
	if err != nil {
		return nil, err
	}
	for _, id := range visibleIDs {
		result[strings.TrimSpace(id)] = true
	}
	return result, nil
}

func uniqueWorkbenchIDs(ids []string) []string {
	result := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func workbenchIDSet(ids []string) map[string]bool {
	result := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			result[id] = true
		}
	}
	return result
}
