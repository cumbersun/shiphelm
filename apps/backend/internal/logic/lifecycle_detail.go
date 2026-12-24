package logic

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gateai_aicp/apps/backend/internal/types"
)

func (l *LifecycleAPILogic) buildRequirementFromDB(row *model.Requirements) (*types.LifecycleRequirement, error) {
	members, err := l.loadRequirementMembersFromDB(row.Id)
	if err != nil {
		return nil, err
	}

	cards, _, reviewResult, err := l.loadRequirementPhaseBundleFromDB(row.Id, row.TemplateId.String)
	if err != nil {
		return nil, err
	}

	creatorID, creatorName, creatorAvatarURL, actualProposer, err := l.resolveRequirementPeople(row)
	if err != nil {
		return nil, err
	}
	extra := lifecycleRequirementExtra{}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil, err
	}

	projectID := ""
	if row.ProjectId.Valid {
		projectID = row.ProjectId.String
	}
	project, err := l.resolveRequirementProjectContext(projectID)
	if err != nil {
		return nil, err
	}
	var expectedGoLive *string
	if row.ExpectedReleaseAt.Valid {
		expectedGoLive = nullableTimeToDateString(row.ExpectedReleaseAt.Time, row.ExpectedReleaseAt.Valid)
	}
	parentBusinessID, parentBusinessName, err := l.resolveRequirementParentBusinessDisplay(row)
	if err != nil {
		return nil, err
	}
	businessID := nullableStringOrEmpty(row.BusinessId)
	leadBusinessID := nullableStringOrEmpty(row.LeadBusinessId)
	// 协作以显式关联为准；允许发起方参与，但不能将发起字段自动补成协作。
	var businessIDs []string
	if l.svcCtx.BusinessLinkRepo != nil {
		businessIDs, _ = l.svcCtx.BusinessLinkRepo.GetRequirementBusinessIDs(l.ctx, row.Id)
	}
	businessIDs = normalizeRequirementCollaborationBusinessIDs(businessIDs, leadBusinessID)
	// 旧结果先组装完。配置指向 requirement_business_line 时再替换这三项。
	businessID, leadBusinessID, businessIDs, err = l.overlayRequirementBusinessLines(row.Id, businessID, leadBusinessID, businessIDs)
	if err != nil {
		return nil, err
	}

	// 读取关联需求
	relatedRequirements := l.loadRelatedRequirements(row.Id)

	enabledRoleKeys := l.loadEnabledRoleKeysFromExtra(row)
	effectiveStatuses, err := loadEffectiveRequirementStatuses(l.ctx, l.svcCtx, []string{row.Id})
	if err != nil {
		return nil, err
	}

	return &types.LifecycleRequirement{
		ID:                           row.Id,
		Title:                        row.Title,
		Description:                  row.Description,
		ProjectID:                    projectID,
		SpaceID:                      project.SpaceID,
		SpaceName:                    project.SpaceName,
		BusinessID:                   businessID,
		LeadBusinessID:               leadBusinessID,
		BusinessIDs:                  businessIDs,
		BusinessName:                 l.resolveRequirementBusinessName(businessID, project),
		ParentBusinessID:             parentBusinessID,
		ParentBusinessName:           parentBusinessName,
		ProjectName:                  project.ProjectName,
		Priority:                     row.Priority,
		InfoReviewRequirementType:    nullableStringOrNil(row.InfoReviewRequirementType),
		InfoReviewComplexity:         nullableStringOrNil(row.InfoReviewComplexity),
		InfoReviewClientTypes:        append([]string{}, row.InfoReviewClientTypes...),
		InfoReviewSites:              append([]string{}, row.InfoReviewSites...),
		ReviewResult:                 reviewResult,
		OwnerUserID:                  nullableStringOrEmpty(row.PmUserId),
		CreatorID:                    creatorID,
		CreatorName:                  creatorName,
		CreatorAvatarURL:             creatorAvatarURL,
		ActualProposer:               actualProposer,
		FunctionalModule:             extra.FunctionalModule,
		RegionalInfo:                 extra.RegionalInfo,
		DevelopmentFlow:              extra.developmentFlowFor(row).control(cards),
		TemplateID:                   nullableStringOrEmpty(row.TemplateId),
		TemplateName:                 nullableStringOrEmpty(row.TemplateNameSnapshot),
		ClientTypes:                  append([]string{}, row.InfoReviewClientTypes...),
		Complexity:                   nullableStringOrEmpty(row.InfoReviewComplexity),
		RequirementType:              nullableStringOrEmpty(row.InfoReviewRequirementType),
		ExpectedGoLive:               expectedGoLive,
		ReleasedDate:                 nullableTimeToDateString(row.ReleasedDate.Time, row.ReleasedDate.Valid),
		ReleasedAt:                   nullableTimeToUnixTimestamp(row.ReleasedAt.Time, row.ReleasedAt.Valid),
		FeExpectedReleaseDate:        nullableTimeToDateString(row.FeExpectedReleaseDate.Time, row.FeExpectedReleaseDate.Valid),
		AppExpectedReleaseDate:       nullableTimeToDateString(row.AppExpectedReleaseDate.Time, row.AppExpectedReleaseDate.Valid),
		ServerExpectedReleaseDate:    nullableTimeToDateString(row.ServerExpectedReleaseDate.Time, row.ServerExpectedReleaseDate.Valid),
		CompletedAt:                  nullableTimeToUnixTimestamp(row.CompletedAt.Time, row.CompletedAt.Valid),
		TerminatedAt:                 nullableTimeToUnixTimestamp(row.TerminatedAt.Time, row.TerminatedAt.Valid),
		Members:                      members,
		EnabledRoleKeys:              enabledRoleKeys,
		Status:                       requirementStatusToLifecycle(row.Status),
		StatusText:                   effectiveStatuses[row.Id],
		CurrentVisibleNodeStatusText: effectiveStatuses[row.Id],
		CurrentVisibleNodeId:         nullableStringOrEmpty(row.CurrentVisibleNodeId),
		CurrentVisibleNodeCode:       l.resolveCurrentVisibleNodeCode(row.CurrentVisibleNodeId),
		CurrentPhaseCode:             row.CurrentPhaseCode,
		Summary:                      row.Summary.String,
		Cards:                        cards,
		UpdatedAt:                    toUnixTimestamp(row.UpdatedAt),
		Version:                      row.UpdatedAt.UTC().Format(time.RFC3339Nano),
		CreatedAt:                    toUnixTimestamp(row.CreatedAt),
		RequirementNo:                row.RequirementNo,
		IterationID:                  nullableStringOrNil(row.IterationId),
		RequiresTranslation:          row.RequiresTranslation,
		SecurityAcceptanceInfo:       extra.SecurityAcceptanceInfo,
		RelatedRequirements:          relatedRequirements,
		Tags:                         l.loadRequirementTags(row.Id),
	}, nil
}

type lifecycleRequirementDetailOptions struct {
	includeMembers bool
}

// resolveCurrentVisibleNodeCode 把 requirements.current_visible_node_id 翻译成
// 前端路由/选中态使用的 nodeCode（与 req.cards 的 key 一致）。
// 解析失败或节点已被软删时返回空串。
func (l *LifecycleAPILogic) resolveCurrentVisibleNodeCode(visibleNodeID sql.NullString) string {
	if !visibleNodeID.Valid || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return ""
	}
	id := strings.TrimSpace(visibleNodeID.String)
	if id == "" {
		return ""
	}
	var code string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`SELECT node_code FROM requirement_nodes WHERE id = ?::uuid AND deleted_at IS NULL`, id).
		Scan(&code).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(code)
}

// loadEnabledRoleKeysFromExtra 从 requirements.extra 中读取 enabledRoleKeys
func (l *LifecycleAPILogic) loadEnabledRoleKeysFromExtra(row *model.Requirements) []string {
	if l.svcCtx.RequirementsModel == nil {
		return nil
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil
	}
	return extra.EnabledRoleKeys
}

func (l *LifecycleAPILogic) buildRequirementDetailFromDB(row *model.Requirements) (*types.LifecycleRequirement, error) {
	return l.buildRequirementDetailFromDBWithOptions(row, lifecycleRequirementDetailOptions{includeMembers: true})
}

func (l *LifecycleAPILogic) buildRequirementDetailFromDBWithOptions(row *model.Requirements, options lifecycleRequirementDetailOptions) (*types.LifecycleRequirement, error) {
	members := []types.LifecycleProjectRoleGroup{}
	if options.includeMembers {
		var err error
		members, err = l.loadRequirementMembersFromDB(row.Id)
		if err != nil {
			return nil, err
		}
	}

	cards, phases, reviewResult, err := l.loadRequirementPhaseBundleFromDB(row.Id, row.TemplateId.String)
	if err != nil {
		return nil, err
	}

	creatorID, creatorName, creatorAvatarURL, actualProposer, err := l.resolveRequirementPeople(row)
	if err != nil {
		return nil, err
	}

	// free-text actualProposer stored in extra takes precedence over the DB-resolved username
	extraForProposer := lifecycleRequirementExtra{}
	if _, parseErr := parseExtraBucket(row.Extra, &extraForProposer); parseErr == nil && extraForProposer.ActualProposer != nil {
		actualProposer = extraForProposer.ActualProposer
	}

	projectID := ""
	if row.ProjectId.Valid {
		projectID = row.ProjectId.String
	}
	project, err := l.resolveRequirementProjectContext(projectID)
	if err != nil {
		return nil, err
	}
	var expectedGoLive *string
	if row.ExpectedReleaseAt.Valid {
		expectedGoLive = nullableTimeToDateString(row.ExpectedReleaseAt.Time, row.ExpectedReleaseAt.Valid)
	}
	parentBusinessID, parentBusinessName, err := l.resolveRequirementParentBusinessDisplay(row)
	if err != nil {
		return nil, err
	}
	businessID := nullableStringOrEmpty(row.BusinessId)
	leadBusinessID := nullableStringOrEmpty(row.LeadBusinessId)
	// 与保存回包保持一致：显式配置的发起方可协作，空集合保持为空。
	var businessIDs []string
	if l.svcCtx.BusinessLinkRepo != nil {
		businessIDs, _ = l.svcCtx.BusinessLinkRepo.GetRequirementBusinessIDs(l.ctx, row.Id)
	}
	businessIDs = normalizeRequirementCollaborationBusinessIDs(businessIDs, leadBusinessID)
	// 旧结果先组装完。配置指向 requirement_business_line 时再替换这三项。
	businessID, leadBusinessID, businessIDs, err = l.overlayRequirementBusinessLines(row.Id, businessID, leadBusinessID, businessIDs)
	if err != nil {
		return nil, err
	}

	relatedRequirements := l.loadRelatedRequirements(row.Id)
	enabledRoleKeys := l.loadEnabledRoleKeysFromExtra(row)
	effectiveStatuses, err := loadEffectiveRequirementStatuses(l.ctx, l.svcCtx, []string{row.Id})
	if err != nil {
		return nil, err
	}
	if _, ok := effectiveStatuses[row.Id]; !ok {
		effectiveStatuses[row.Id] = resolveCurrentNodeText(row, phases)
	}
	var regionalFlow map[string]types.RegionalFlowControl
	var regionalCurrentNode, regionalCurrentNodeID string
	developmentFlow := extraForProposer.developmentFlowFor(row).control(cards)
	if isRegionalRequirement(row) && l.svcCtx.DefaultDB != nil {
		nodes, err := loadRegionalFlowNodes(l, row.Id)
		if err != nil {
			return nil, err
		}
		regionalFlow, regionalCurrentNode = regionalFlowControlsFor(nodes, row.Status)
		regionalCurrentNodeID = nullableStringOrEmpty(row.CurrentVisibleNodeId)
	}
	visibleNodeCode, visibleNodeID := regionalCurrentNode, regionalCurrentNodeID
	if developmentFlow != nil {
		visibleNodeCode = l.resolveCurrentVisibleNodeCode(row.CurrentVisibleNodeId)
		visibleNodeID = nullableStringOrEmpty(row.CurrentVisibleNodeId)
	}

	return &types.LifecycleRequirement{
		ID:                           row.Id,
		Title:                        row.Title,
		Description:                  row.Description,
		ProjectID:                    projectID,
		SpaceID:                      project.SpaceID,
		SpaceName:                    project.SpaceName,
		BusinessID:                   businessID,
		LeadBusinessID:               leadBusinessID,
		BusinessIDs:                  businessIDs,
		BusinessName:                 l.resolveRequirementBusinessName(businessID, project),
		ParentBusinessID:             parentBusinessID,
		ParentBusinessName:           parentBusinessName,
		ProjectName:                  project.ProjectName,
		Priority:                     row.Priority,
		InfoReviewRequirementType:    nullableStringOrNil(row.InfoReviewRequirementType),
		InfoReviewComplexity:         nullableStringOrNil(row.InfoReviewComplexity),
		InfoReviewClientTypes:        append([]string{}, row.InfoReviewClientTypes...),
		InfoReviewSites:              append([]string{}, row.InfoReviewSites...),
		ReviewResult:                 reviewResult,
		OwnerUserID:                  nullableStringOrEmpty(row.PmUserId),
		CreatorID:                    creatorID,
		CreatorName:                  creatorName,
		CreatorAvatarURL:             creatorAvatarURL,
		ProposerUserID:               nullableStringOrEmpty(row.ProposerUserId),
		ActualProposer:               actualProposer,
		FunctionalModule:             extraForProposer.FunctionalModule,
		RegionalInfo:                 extraForProposer.RegionalInfo,
		RegionalFlow:                 regionalFlow,
		DevelopmentFlow:              developmentFlow,
		RegionalCurrentNodeCode:      regionalCurrentNode,
		CurrentVisibleNodeCode:       visibleNodeCode,
		CurrentVisibleNodeId:         visibleNodeID,
		ClientTypes:                  append([]string{}, row.InfoReviewClientTypes...),
		Complexity:                   nullableStringOrEmpty(row.InfoReviewComplexity),
		RequirementType:              nullableStringOrEmpty(row.InfoReviewRequirementType),
		ProposedAt:                   nullableTimeToUnixTimestamp(row.ProposedAt.Time, row.ProposedAt.Valid),
		ExpectedGoLive:               expectedGoLive,
		ReleasedDate:                 nullableTimeToDateString(row.ReleasedDate.Time, row.ReleasedDate.Valid),
		ReleasedAt:                   nullableTimeToUnixTimestamp(row.ReleasedAt.Time, row.ReleasedAt.Valid),
		FeExpectedReleaseDate:        nullableTimeToDateString(row.FeExpectedReleaseDate.Time, row.FeExpectedReleaseDate.Valid),
		AppExpectedReleaseDate:       nullableTimeToDateString(row.AppExpectedReleaseDate.Time, row.AppExpectedReleaseDate.Valid),
		ServerExpectedReleaseDate:    nullableTimeToDateString(row.ServerExpectedReleaseDate.Time, row.ServerExpectedReleaseDate.Valid),
		TemplateID:                   nullableStringOrEmpty(row.TemplateId),
		TemplateName:                 nullableStringOrEmpty(row.TemplateNameSnapshot),
		CompletedAt:                  nullableTimeToUnixTimestamp(row.CompletedAt.Time, row.CompletedAt.Valid),
		TerminatedAt:                 nullableTimeToUnixTimestamp(row.TerminatedAt.Time, row.TerminatedAt.Valid),
		Members:                      members,
		EnabledRoleKeys:              enabledRoleKeys,
		Status:                       requirementStatusToLifecycle(row.Status),
		CurrentPhaseCode:             row.CurrentPhaseCode,
		Summary:                      row.Summary.String,
		Cards:                        cards,
		Phases:                       phases,
		StatusText:                   effectiveStatuses[row.Id],
		CurrentVisibleNodeStatusText: effectiveStatuses[row.Id],
		UpdatedAt:                    toUnixTimestamp(row.UpdatedAt),
		Version:                      row.UpdatedAt.UTC().Format(time.RFC3339Nano),
		CreatedAt:                    toUnixTimestamp(row.CreatedAt),
		RequirementNo:                row.RequirementNo,
		ParentRequirementId:          nullableStringOrNil(row.ParentRequirementId),
		TerminateReason:              nullableStringOrNil(row.TerminateReason),
		IterationID:                  nullableStringOrNil(row.IterationId),
		RequiresTranslation:          row.RequiresTranslation,
		SecurityAcceptanceInfo:       extraForProposer.SecurityAcceptanceInfo,
		RelatedRequirements:          relatedRequirements,
		Tags:                         l.loadRequirementTags(row.Id),
	}, nil
}

func (l *LifecycleAPILogic) buildRequirementFromID(requirementID string) (*types.LifecycleRequirement, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("requirement not found")
		}
		return nil, err
	}

	return l.buildRequirementFromDB(row)
}

func (l *LifecycleAPILogic) buildRequirementDetailFromID(requirementID string) (*types.LifecycleRequirement, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("requirement not found")
		}
		return nil, err
	}

	return l.buildRequirementDetailFromDB(row)
}

func (l *LifecycleAPILogic) buildTaskFromID(taskID string) (*types.LifecycleTask, error) {
	if l.svcCtx.RequirementTasksModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	row, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, taskID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("task not found")
		}
		return nil, err
	}

	mapped, err := taskToLifecycle(row)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(mapped.AssigneeUserID) == "" {
		mapped.AssigneeUserID = l.fallbackTaskAssigneeFromNode(row.RequirementNodeId.String)
	}

	return &mapped, nil
}

func (l *LifecycleAPILogic) fallbackTaskAssigneeFromNode(nodeID string) string {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil {
		return ""
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, nodeID)
	if err != nil || node == nil {
		return ""
	}
	nodeExtra := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtra); err == nil {
		for _, schedule := range nodeExtra.Schedules {
			if assigneeUserID := strings.TrimSpace(schedule.AssigneeUserID); assigneeUserID != "" {
				return assigneeUserID
			}
		}
	}
	if node.AssigneeUserId.Valid {
		return strings.TrimSpace(node.AssigneeUserId.String)
	}
	return ""
}

func (l *LifecycleAPILogic) resolveRequirementParentBusinessDisplay(row *model.Requirements) (*int64, string, error) {
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil, "", err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	if extra.ParentBusinessID != nil || strings.TrimSpace(extra.ParentBusinessName) != "" {
		return extra.ParentBusinessID, strings.TrimSpace(extra.ParentBusinessName), nil
	}
	if !row.BusinessId.Valid || l.svcCtx.ParentBusinessInfoModel == nil {
		return nil, "", nil
	}
	parentBusiness, err := l.svcCtx.ParentBusinessInfoModel.FindOneByBusinessId(l.ctx, strings.TrimSpace(row.BusinessId.String))
	if err == model.ErrNotFound {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	parentBusinessID := parentBusiness.Id
	return &parentBusinessID, strings.TrimSpace(parentBusiness.BusinessName), nil
}

func (l *LifecycleAPILogic) resolveRequirementPeople(row *model.Requirements) (string, string, string, *string, error) {
	creatorID := ""
	creatorName := ""
	creatorAvatarURL := ""
	actualProposer := (*string)(nil)

	resolveUser := func(userID string) (*model.Users, error) {
		if l.svcCtx.UsersModel == nil || strings.TrimSpace(userID) == "" {
			return nil, nil
		}

		user, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
		if err == model.ErrNotFound {
			return nil, nil
		}

		return user, err
	}

	if row.CreatedBy.Valid {
		user, err := resolveUser(row.CreatedBy.String)
		if err != nil {
			return "", "", "", nil, err
		}
		if user != nil {
			creatorID = user.Id
			creatorName = user.Username
			if user.AvatarURL.Valid {
				creatorAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	} else if row.PmUserId.Valid {
		user, err := resolveUser(row.PmUserId.String)
		if err != nil {
			return "", "", "", nil, err
		}
		if user != nil {
			if creatorID == "" {
				creatorID = user.Id
			}
			if creatorName == "" {
				creatorName = user.Username
			}
			if creatorAvatarURL == "" && user.AvatarURL.Valid {
				creatorAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	}

	if row.ProposerUserId.Valid {
		user, err := resolveUser(row.ProposerUserId.String)
		if err != nil {
			return "", "", "", nil, err
		}
		if user != nil {
			proposer := user.Username
			actualProposer = &proposer
		}
	}

	return creatorID, creatorName, creatorAvatarURL, actualProposer, nil
}

func (l *LifecycleAPILogic) loadRequirementMembersFromDB(requirementID string) ([]types.LifecycleProjectRoleGroup, error) {
	emptyMembers := []types.LifecycleProjectRoleGroup{}
	if l.svcCtx.RequirementParticipantsModel == nil || l.svcCtx.UsersModel == nil || l.svcCtx.RolesModel == nil {
		return l.loadRequirementMembersFromExtra(requirementID, emptyMembers)
	}

	rows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return emptyMembers, err
	}
	if len(rows) == 0 {
		return l.loadRequirementMembersFromExtra(requirementID, emptyMembers)
	}

	result, err := l.groupRequirementParticipantRows(rows)
	if err != nil {
		return emptyMembers, err
	}
	if len(result) == 0 {
		return l.loadRequirementMembersFromExtra(requirementID, emptyMembers)
	}

	// 合并 extra 中的空角色（users 为空的角色不会出现在 participants 表中）
	result = l.mergeEmptyRolesFromExtra(requirementID, result)

	return result, nil
}

// mergeEmptyRolesFromExtra 合并 extra 中的角色到 DB 结果中
// - 如果 DB 中某角色 users 为空，但 extra 中有 users，用 extra 的覆盖
// - 如果 DB 中没有该角色，从 extra 补充
func (l *LifecycleAPILogic) mergeEmptyRolesFromExtra(requirementID string, existing []types.LifecycleProjectRoleGroup) []types.LifecycleProjectRoleGroup {
	if l.svcCtx.RequirementsModel == nil {
		return existing
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		return existing
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return existing
	}

	// 构建 extra members 映射: roleKey -> users
	extraMemberMap := make(map[string][]string)
	for _, m := range extra.Members {
		rk := strings.ToUpper(strings.TrimSpace(m.RoleKey))
		if rk == "" {
			continue
		}
		users := make([]string, 0, len(m.Users))
		for _, u := range m.Users {
			u = strings.TrimSpace(u)
			if u != "" {
				users = append(users, u)
			}
		}
		extraMemberMap[rk] = users
	}

	// 用 extra 中的 users 覆盖 DB 中为空的角色的 users
	for i, g := range existing {
		rk := strings.ToUpper(strings.TrimSpace(g.RoleKey))
		if rk == "" {
			continue
		}
		if len(g.Users) == 0 && len(extraMemberMap[rk]) > 0 {
			existing[i].Users = make([]types.LifecycleProjectRoleUser, 0, len(extraMemberMap[rk]))
			for _, uid := range extraMemberMap[rk] {
				existing[i].Users = append(existing[i].Users, types.LifecycleProjectRoleUser{
					UserID: uid,
				})
			}
		}
		delete(extraMemberMap, rk)
	}

	// 补充 DB 中没有的角色
	for rk, users := range extraMemberMap {
		existing = append(existing, types.LifecycleProjectRoleGroup{
			RoleKey: rk,
			Users:   make([]types.LifecycleProjectRoleUser, 0, len(users)),
		})
	}

	return existing
}

func (l *LifecycleAPILogic) loadRequirementMembersFromExtra(requirementID string, fallback []types.LifecycleProjectRoleGroup) ([]types.LifecycleProjectRoleGroup, error) {
	if l.svcCtx.RequirementsModel == nil {
		return fallback, nil
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err == model.ErrNotFound {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return fallback, err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	if len(extra.Members) == 0 {
		return fallback, nil
	}
	// Convert CreateLifecycleProjectMemberRoleGroup to LifecycleProjectRoleGroup
	result := make([]types.LifecycleProjectRoleGroup, 0, len(extra.Members))
	for _, m := range extra.Members {
		result = append(result, types.LifecycleProjectRoleGroup{
			RoleKey:    m.RoleKey,
			MemberType: normalizeRequirementMemberType(m.MemberType),
			Users:      []types.LifecycleProjectRoleUser{},
		})
	}
	return result, nil
}

func (l *LifecycleAPILogic) loadRequirementParticipantsFromDB(requirementID string) (types.LifecycleRoleParticipants, error) {
	participants := types.LifecycleRoleParticipants{
		PM:  []string{},
		PD:  []string{},
		UI:  []string{},
		DEV: []string{},
		QC:  []string{},
	}
	if l.svcCtx.RequirementParticipantsModel == nil || l.svcCtx.UsersModel == nil || l.svcCtx.RolesModel == nil {
		return l.loadRequirementParticipantsFromExtra(requirementID, participants)
	}

	rows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return participants, err
	}
	if len(rows) == 0 {
		return l.loadRequirementParticipantsFromExtra(requirementID, participants)
	}

	users := make(map[string]*model.Users)
	roles := make(map[string]*model.Roles)

	for _, row := range rows {
		if row == nil {
			continue
		}
		if normalizeRequirementMemberType(row.MemberType) == "WATCHER" {
			continue
		}
		role, ok := roles[row.RoleId]
		if !ok {
			role, err = l.svcCtx.RolesModel.FindOne(l.ctx, row.RoleId)
			if err == model.ErrNotFound {
				continue
			}
			if err != nil {
				return participants, err
			}
			roles[row.RoleId] = role
		}

		group := participantGroupFromRoleKey(role.RoleKey)
		if group == "" {
			continue
		}

		user, ok := users[row.UserId]
		if !ok {
			user, err = l.svcCtx.UsersModel.FindOne(l.ctx, row.UserId)
			if err == model.ErrNotFound {
				continue
			}
			if err != nil {
				return participants, err
			}
			users[row.UserId] = user
		}

		participants = appendParticipantName(participants, group, user.Username)
	}
	if lifecycleParticipantsEmpty(participants) {
		return l.loadRequirementParticipantsFromExtra(requirementID, participants)
	}

	return participants, nil
}

func (l *LifecycleAPILogic) loadRequirementParticipantsFromExtra(requirementID string, fallback types.LifecycleRoleParticipants) (types.LifecycleRoleParticipants, error) {
	if l.svcCtx.RequirementsModel == nil {
		return fallback, nil
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err == model.ErrNotFound {
		return fallback, nil
	}
	if err != nil {
		return fallback, err
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return fallback, err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	// Convert members to participants for backward compatibility
	participants := types.LifecycleRoleParticipants{
		PM:  []string{},
		PD:  []string{},
		UI:  []string{},
		DEV: []string{},
		QC:  []string{},
	}
	for _, roleGroup := range extra.Members {
		roleKey := strings.ToUpper(strings.TrimSpace(roleGroup.RoleKey))
		switch roleKey {
		case "PM":
			participants.PM = roleGroup.Users
		case "PD":
			participants.PD = roleGroup.Users
		case "UI":
			participants.UI = roleGroup.Users
		case "DEV":
			participants.DEV = roleGroup.Users
		case "QC":
			participants.QC = roleGroup.Users
		}
	}
	if lifecycleParticipantsEmpty(participants) {
		return fallback, nil
	}
	return participants, nil
}

func lifecycleParticipantsEmpty(participants types.LifecycleRoleParticipants) bool {
	return len(participants.PM) == 0 &&
		len(participants.PD) == 0 &&
		len(participants.UI) == 0 &&
		len(participants.DEV) == 0 &&
		len(participants.QC) == 0
}

func appendParticipantName(participants types.LifecycleRoleParticipants, group, username string) types.LifecycleRoleParticipants {
	appendUnique := func(target []string) []string {
		for _, item := range target {
			if item == username {
				return target
			}
		}
		return append(target, username)
	}

	switch group {
	case "PM":
		participants.PM = appendUnique(participants.PM)
	case "PD":
		participants.PD = appendUnique(participants.PD)
	case "UI":
		participants.UI = appendUnique(participants.UI)
	case "DEV":
		participants.DEV = appendUnique(participants.DEV)
	case "QC":
		participants.QC = appendUnique(participants.QC)
	}

	return participants
}

func participantGroupFromRoleKey(roleKey string) string {
	switch strings.ToUpper(strings.TrimSpace(roleKey)) {
	case "PM", "PD", "UI", "QC":
		return strings.ToUpper(strings.TrimSpace(roleKey))
	case "BE", "FE", "WBE", "DEV":
		return "DEV"
	default:
		return ""
	}
}

// loadTemplateNodeStatusTextMap 加载模板节点 nodeCode -> statusText 映射
func (l *LifecycleAPILogic) loadTemplateNodeStatusTextMap(templateID string) map[string]string {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" || l.svcCtx.DefaultDB == nil {
		return nil
	}
	type statusTextRow struct {
		NodeCode   string         `db:"node_code"`
		StatusText sql.NullString `db:"status_text"`
	}
	var rows []statusTextRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_nodes rtn").
		Select("rtn.node_code, coalesce(to_jsonb(rtn) ->> 'status_text', '') as status_text").
		Where("rtn.template_phase_id IN (SELECT id FROM requirement_template_phases WHERE template_id = ? AND deleted_at IS NULL) AND rtn.deleted_at IS NULL", templateID).
		Find(&rows).Error
	if err != nil {
		return nil
	}
	result := make(map[string]string)
	for _, row := range rows {
		if row.StatusText.Valid {
			result[row.NodeCode] = requirementstatus.DisplayNodeTitle(row.StatusText.String)
		}
	}
	return result
}

func (l *LifecycleAPILogic) loadRequirementPhaseBundleFromDB(requirementID, templateID string) (map[string]types.LifecycleCardState, []types.LifecyclePhase, string, error) {
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return map[string]types.LifecycleCardState{}, nil, "unreviewed", nil
	}

	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, nil, "", err
	}

	// 构建 nodeCode -> roles 映射
	nodeRolesMap := make(map[string][]types.CardRole)
	if l.svcCtx.RolesModel != nil {
		allNodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, requirementID)
		if err == nil {
			roleCache := make(map[string]*model.Roles)
			for _, node := range allNodes {
				if node == nil {
					continue
				}
				for _, roleID := range requirementNodeRoleIDs([]*model.RequirementNodes{node}) {
					role, ok := roleCache[roleID]
					if !ok {
						role, err = l.svcCtx.RolesModel.FindOne(l.ctx, roleID)
						if err != nil {
							continue
						}
						roleCache[roleID] = role
					}
					nodeRolesMap[node.NodeCode] = append(nodeRolesMap[node.NodeCode], types.CardRole{
						RoleID:   role.Id,
						RoleKey:  role.RoleKey,
						RoleName: role.Name,
					})
				}
			}
		}
	}

	// 从模板加载 nodeCode -> statusText 映射
	templateStatusText := l.loadTemplateNodeStatusTextMap(templateID)
	var workItems []*model.WorkItems
	ruleAssigneesByNode := make(map[string][]string)
	if l.svcCtx.WorkItemsModel != nil {
		workItems, err = l.svcCtx.WorkItemsModel.FindByRequirementIDs(l.ctx, []string{requirementID})
		if err != nil {
			return nil, nil, "", err
		}
		for _, item := range workItems {
			if item == nil || item.WorkItemType != "requirement" || !item.SourceTaskRuleKey.Valid || !item.AssigneeUserId.Valid {
				continue
			}
			nodeID := strings.TrimSpace(item.RequirementNodeId)
			userID := strings.TrimSpace(item.AssigneeUserId.String)
			if nodeID != "" && userID != "" {
				ruleAssigneesByNode[nodeID] = append(ruleAssigneesByNode[nodeID], userID)
			}
		}
	}

	// 与 Agent/MCP 链路共用同一份可见性判定（logic/requirement_flow_visibility.go）。
	// 这里只**打标**不过滤：页面要不要显示由前端按 Visible 决定，后端贸然删卡片会破坏
	// 现有的回滚与灰度手段。Agent 那条链路则是直接过滤——模型没有"先看到再忽略"的能力。
	activeRoleKeys := loadRequirementActiveRoleKeys(l.ctx, l.svcCtx.DefaultDB, requirementID)

	cards := make(map[string]types.LifecycleCardState)
	phaseList := make([]types.LifecyclePhase, 0, len(phases))
	// T34：phases 由 FindByRequirement 按 phase_order asc 返回，所以单趟遍历就能定位
	// "第一个未完成的阶段"——它之前的都算 done，它自己算 active，它之后的都算 pending。
	sawUnfinishedPhase := false
	for _, phase := range phases {
		if phase == nil {
			continue
		}
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return nil, nil, "", err
		}

		phaseCards := make([]types.LifecyclePhaseCard, 0, len(nodes))

		for _, node := range nodes {
			if node == nil {
				continue
			}

			card, err := requirementNodeToLifecycleCard(node, phase, ruleAssigneesByNode[node.Id], templateStatusText)
			if err != nil {
				return nil, nil, "", err
			}
			cards[node.NodeCode] = card
			phaseCard := lifecyclePhaseCardFromState(node.NodeCode, card)
			phaseCard.Roles = nodeRolesMap[node.NodeCode]
			// activeRoleKeys 为 nil 表示算不出来（没配角色或查询失败），此时一律可见，
			// 与过滤前的老行为保持一致，避免把页面整条流程藏空。
			phaseCard.Visible = activeRoleKeys == nil ||
				ShouldShowRequirementFlowCard(phaseCard, activeRoleKeys, nil)
			phaseCards = append(phaseCards, phaseCard)
		}

		// T34：requirement_phases.status 是只在建需求时写一次的死字段（全仓没有任何运行时
		// UPDATE，phase_order=1 永久 ACTIVE、其余永久 PENDING），却被当作真值决定要不要点亮
		// 当前阶段的卡片，导致阶段二以后的卡永远不自动激活。这里按卡片实际状态现算阶段状态，
		// 只影响读路径的展示字段——不写库、不碰 current_phase_code、不动流转链路。
		derivedStatus := derivePhaseStatus(phaseCards, &sawUnfinishedPhase)

		phaseList = append(phaseList, requirementPhaseToLifecycle(phase, phaseCards, derivedStatus))
	}

	return cards, phaseList, resolveRequirementReviewResult(requirementID, phaseList, workItems), nil
}

func lifecyclePhaseCardFromState(cardID string, state types.LifecycleCardState) types.LifecyclePhaseCard {
	cardID = firstNonEmpty(strings.TrimSpace(cardID), strings.TrimSpace(state.CardID), strings.TrimSpace(state.NodeCode))
	nodeCode := firstNonEmpty(strings.TrimSpace(state.NodeCode), cardID)
	nodeID := strings.TrimSpace(state.NodeID)
	requirementNodeID := strings.TrimSpace(state.RequirementNodeID)
	if nodeID == "" {
		nodeID = requirementNodeID
	}
	if requirementNodeID == "" {
		requirementNodeID = nodeID
	}
	return types.LifecyclePhaseCard{
		CardID:             cardID,
		NodeCode:           nodeCode,
		NodeID:             nodeID,
		RequirementNodeID:  requirementNodeID,
		Status:             state.Status,
		StatusText:         state.StatusText,
		TemplateStatusText: state.TemplateStatusText,
		Title:              state.Title,
		Description:        state.Description,
		Series:             state.Series,
		PhaseCode:          state.PhaseCode,
		PhaseName:          state.PhaseName,
		SortOrder:          state.SortOrder,
		CanSkip:            state.CanSkip,
		SkipTaskGeneration: state.SkipTaskGeneration,
		SelectedSkillID:    state.SelectedSkillID,
		RunCompleted:       state.RunCompleted,
		RollbackMarkType:   state.RollbackMarkType,
	}
}

// derivePhaseStatus 按卡片实际状态推导阶段状态（T34）：卡片全部 done/skipped 视为该阶段
// 已完成；否则第一个未完成的阶段是 active，其后的阶段一律 pending。
// sawUnfinished 由调用方跨阶段传递，必须按 phase_order 升序依次调用。
// 没有卡片的阶段按 done 处理——空阶段挡不住后续阶段，否则整条流程会卡在它上面。
func derivePhaseStatus(cards []types.LifecyclePhaseCard, sawUnfinished *bool) string {
	statuses := make([]string, 0, len(cards))
	for _, card := range cards {
		statuses = append(statuses, string(card.Status))
	}
	return derivePhaseStatusFromCardStatuses(statuses, sawUnfinished)
}

// derivePhaseStatusFromCardStatuses 是 derivePhaseStatus 的裸状态版本，供不持有
// LifecyclePhaseCard 的调用方复用（如 agent/MCP 直连快路径的 AgentCardSummary）。
// 两条链路必须共用这一份规则，否则又会出现 T34 那种"修了前端没修 agent"的口径分裂。
func derivePhaseStatusFromCardStatuses(cardStatuses []string, sawUnfinished *bool) string {
	finished := true
	for _, status := range cardStatuses {
		switch types.LifecycleCardStatus(strings.ToLower(strings.TrimSpace(status))) {
		case types.LifecycleCardStatusDone, types.LifecycleCardStatusSkipped, types.LifecycleCardStatusTerminated:
		default:
			finished = false
		}
	}
	// 取值沿用 requirement_phases.status 列既有的大写口径（DONE/ACTIVE/PENDING），
	// requirementPhaseStatusText 按大写匹配，调用方再 ToLower 写进响应的 status 字段。
	if finished {
		return "DONE"
	}
	if !*sawUnfinished {
		*sawUnfinished = true
		return "ACTIVE"
	}
	return "PENDING"
}

func requirementPhaseToLifecycle(phase *model.RequirementPhases, cards []types.LifecyclePhaseCard, derivedStatus string) types.LifecyclePhase {
	item := types.LifecyclePhase{
		ID:              phase.Id,
		PhaseCode:       phase.PhaseCode,
		PhaseName:       phase.PhaseName,
		PhaseOrder:      int(phase.PhaseOrder),
		Status:          strings.ToLower(derivedStatus),
		StatusText:      requirementPhaseStatusText(derivedStatus),
		ProgressPercent: phase.ProgressPercent,
		Cards:           cards,
	}
	if phase.StartedAt.Valid {
		item.StartedAt = nullableTimeToUnixTimestamp(phase.StartedAt.Time, phase.StartedAt.Valid)
	}
	if phase.CompletedAt.Valid {
		item.CompletedAt = nullableTimeToUnixTimestamp(phase.CompletedAt.Time, phase.CompletedAt.Valid)
	}
	if phase.Summary.Valid {
		item.Summary = phase.Summary.String
	}

	return item
}

func requirementPhaseStatusText(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "DONE":
		return "已完成"
	case "ACTIVE":
		return "进行中"
	case "TERMINATED":
		return "已终止"
	default:
		return "待开始"
	}
}

func requirementNodeToLifecycleCard(node *model.RequirementNodes, phase *model.RequirementPhases, nodeMemberUserIDs []string, templateStatusText map[string]string) (types.LifecycleCardState, error) {
	nodeExtra := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtra); err != nil {
		return types.LifecycleCardState{}, err
	}

	status := requirementNodeStatusToLifecycle(node.Status)
	selectedSkillID := nodeExtra.SelectedSkillID
	if node.SkillId.Valid {
		skillID := node.SkillId.String
		selectedSkillID = &skillID
	}

	runCompleted := nodeExtra.RunCompleted
	if !runCompleted && (status == types.LifecycleCardStatusDone || status == types.LifecycleCardStatusSkipped) {
		runCompleted = true
	}

	participantSet := make(map[string]struct{})
	for _, userID := range nodeMemberUserIDs {
		userID = strings.TrimSpace(userID)
		if userID != "" {
			participantSet[userID] = struct{}{}
		}
	}
	for _, schedule := range nodeExtra.Schedules {
		userID := strings.TrimSpace(schedule.AssigneeUserID)
		if userID != "" {
			participantSet[userID] = struct{}{}
		}
	}
	assigneeUserID := ""
	if node.AssigneeUserId.Valid {
		assigneeUserID = strings.TrimSpace(node.AssigneeUserId.String)
		if assigneeUserID != "" {
			participantSet[assigneeUserID] = struct{}{}
		}
	}
	participantUserIDs := make([]string, 0, len(participantSet))
	for userID := range participantSet {
		participantUserIDs = append(participantUserIDs, userID)
	}

	statusText := lifecycleCardStatusText(status)
	cardID := firstNonEmpty(strings.TrimSpace(node.NodeCode), strings.TrimSpace(nodeExtra.CardID))
	nodeCode := firstNonEmpty(strings.TrimSpace(node.NodeCode), cardID)
	nodeID := strings.TrimSpace(node.Id)

	return types.LifecycleCardState{
		CardID:             cardID,
		NodeCode:           nodeCode,
		NodeID:             nodeID,
		RequirementNodeID:  nodeID,
		Status:             status,
		StatusText:         statusText,
		TemplateStatusText: requirementstatus.DisplayNodeTitle(templateStatusText[node.NodeCode]),
		Title:              requirementstatus.DisplayNodeTitle(node.Title),
		Description:        nullStringValue(node.Description),
		Series:             firstNonEmpty(nodeExtra.Series, cardSeriesFromCode(node.NodeCode)),
		PhaseCode:          phase.PhaseCode,
		PhaseName:          phase.PhaseName,
		SortOrder:          int(node.SortOrder),
		CanSkip:            node.CanSkip,
		SkipTaskGeneration: node.SkipTaskGeneration,
		SelectedSkillID:    selectedSkillID,
		RunCompleted:       runCompleted,
		RollbackMarkType:   nullStringValue(node.RollbackMarkType),
		AssigneeUserID:     assigneeUserID,
		PlannedStartAt:     nullableTimeToUnixTimestamp(node.PlannedStartAt.Time, node.PlannedStartAt.Valid),
		PlannedEndAt:       nullableTimeToUnixTimestamp(node.PlannedEndAt.Time, node.PlannedEndAt.Valid),
		StartedAt:          nullableTimeToUnixTimestamp(node.StartedAt.Time, node.StartedAt.Valid),
		ParticipantUserIDs: participantUserIDs,
	}, nil
}

// resolveCurrentNodeText 通过 current_visible_node_id 定位对应卡片，返回状态文本。
func resolveCurrentNodeText(row *model.Requirements, phases []types.LifecyclePhase) string {
	if !row.CurrentVisibleNodeId.Valid {
		return ""
	}
	targetNodeID := row.CurrentVisibleNodeId.String
	for i := range phases {
		for j := range phases[i].Cards {
			card := &phases[i].Cards[j]
			if card.RequirementNodeID == targetNodeID || card.NodeID == targetNodeID {
				if card.TemplateStatusText != "" {
					return card.TemplateStatusText
				}
				if card.Title != "" {
					return card.Title
				}
				return card.CardID
			}
		}
	}
	return ""
}

func requirementNodeStatusToLifecycle(status string) types.LifecycleCardStatus {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case string(types.LifecycleCardStatusActive):
		return types.LifecycleCardStatusActive
	case string(types.LifecycleCardStatusDone):
		return types.LifecycleCardStatusDone
	case string(types.LifecycleCardStatusSkipped):
		return types.LifecycleCardStatusSkipped
	case string(types.LifecycleCardStatusTerminated):
		return types.LifecycleCardStatusTerminated
	default:
		return types.LifecycleCardStatusPending
	}
}

func cardSeriesFromCode(code string) string {
	var builder strings.Builder
	for _, char := range code {
		if unicode.IsDigit(char) {
			break
		}
		builder.WriteRune(unicode.ToUpper(char))
	}

	return builder.String()
}

// loadRelatedRequirements 读取与指定需求关联的需求 ID+Title。
func (l *LifecycleAPILogic) loadRelatedRequirements(requirementID string) []types.RelatedRequirementItem {
	if l.svcCtx.RequirementRelationsModel == nil || l.svcCtx.RequirementsModel == nil {
		return nil
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	relatedIDs, err := l.svcCtx.RequirementRelationsModel.FindRelatedIDs(l.ctx, requirementID)
	if err != nil || len(relatedIDs) == 0 {
		return nil
	}
	result := make([]types.RelatedRequirementItem, 0, len(relatedIDs))
	for _, id := range relatedIDs {
		row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, id)
		if err != nil {
			continue
		}
		result = append(result, types.RelatedRequirementItem{
			ID:            row.Id,
			Title:         row.Title,
			RequirementNo: row.RequirementNo,
		})
	}
	return result
}

// expandRequirementsWithConnectedComponents 从种子需求 ID 出发，递归查找连通分量内的需求，
// 合并到返回列表中。用于列表/搜索 API 扩展权限可见范围。
func (l *LifecycleAPILogic) expandRequirementsWithConnectedComponents(rows []*model.Requirements) []*model.Requirements {
	if l.svcCtx.RequirementRelationsModel == nil || l.svcCtx.RequirementsModel == nil {
		return rows
	}
	if len(rows) == 0 {
		return rows
	}
	// 收集种子 ID
	seedIDs := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		if r != nil {
			seedIDs = append(seedIDs, r.Id)
			seen[r.Id] = struct{}{}
		}
	}
	if len(seedIDs) == 0 {
		return rows
	}
	// 递归查找连通分量（深度限制为 3）
	connectedIDs, err := l.svcCtx.RequirementRelationsModel.FindConnectedComponentIDs(l.ctx, seedIDs, 3)
	if err != nil {
		return rows
	}
	// 找出尚未在 rows 中的需求 ID
	var extraIDs []string
	for _, id := range connectedIDs {
		if _, ok := seen[id]; !ok {
			extraIDs = append(extraIDs, id)
		}
	}
	if len(extraIDs) == 0 {
		return rows
	}
	// 查询额外需求并合并
	extraRows, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, extraIDs)
	if err != nil {
		return rows
	}
	return append(rows, extraRows...)
}
