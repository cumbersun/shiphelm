package logic

import (
	"database/sql"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gateai_aicp/apps/backend/internal/types"
)

type lifecycleRequirementBatchData struct {
	effectiveStatuses          map[string]string
	participantsByRequirement  map[string][]*model.RequirementParticipants
	phasesByRequirement        map[string][]*model.RequirementPhases
	nodesByPhase               map[string][]*model.RequirementNodes
	memberUserIDsByNode        map[string][]string
	usersByID                  map[string]*model.Users
	rolesByID                  map[string]*model.Roles
	projectsByID               map[string]lifecycleRequirementProjectContext
	businessIDsByRequirement   map[string][]string // 关联表查询结果
	businessLinesByRequirement map[string]model.RequirementBusinessLines
	businessNameByID           map[string]string            // 批量加载的业务线名称
	statusTextByTemplate       map[string]map[string]string // templateID -> nodeCode -> statusText
	tagsByRequirement          map[string][]types.Tag
}

func (l *LifecycleAPILogic) loadRequirementBatchData(rows []*model.Requirements) (*lifecycleRequirementBatchData, error) {
	data := &lifecycleRequirementBatchData{
		participantsByRequirement: map[string][]*model.RequirementParticipants{},
		phasesByRequirement:       map[string][]*model.RequirementPhases{},
		nodesByPhase:              map[string][]*model.RequirementNodes{},
		memberUserIDsByNode:       map[string][]string{},
		usersByID:                 map[string]*model.Users{},
		rolesByID:                 map[string]*model.Roles{},
		projectsByID:              map[string]lifecycleRequirementProjectContext{},
	}
	if len(rows) == 0 {
		return data, nil
	}
	requirementIDs := make([]string, 0, len(rows))
	userIDs := make(map[string]struct{})
	projectIDs := make(map[string]struct{})
	for _, row := range rows {
		if row == nil {
			continue
		}
		requirementIDs = append(requirementIDs, row.Id)
		if row.CreatedBy.Valid {
			userIDs[row.CreatedBy.String] = struct{}{}
		}
		if row.PmUserId.Valid {
			userIDs[row.PmUserId.String] = struct{}{}
		}
		if row.ProposerUserId.Valid {
			userIDs[row.ProposerUserId.String] = struct{}{}
		}
		if row.ProjectId.Valid {
			projectIDs[row.ProjectId.String] = struct{}{}
		}
	}
	if l.svcCtx.RequirementParticipantsModel != nil {
		participantRows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirements(l.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range participantRows {
			if row == nil {
				continue
			}
			data.participantsByRequirement[row.RequirementId] = append(data.participantsByRequirement[row.RequirementId], row)
			userIDs[row.UserId] = struct{}{}
			if row.RoleId != "" {
				if _, ok := data.rolesByID[row.RoleId]; !ok {
					data.rolesByID[row.RoleId] = nil
				}
			}
		}
	}
	phaseIDs := make([]string, 0)
	if l.svcCtx.RequirementPhasesModel != nil {
		phaseRows, err := l.svcCtx.RequirementPhasesModel.FindByRequirements(l.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		for _, phase := range phaseRows {
			if phase == nil {
				continue
			}
			data.phasesByRequirement[phase.RequirementId] = append(data.phasesByRequirement[phase.RequirementId], phase)
			phaseIDs = append(phaseIDs, phase.Id)
		}
	}
	if l.svcCtx.RequirementNodesModel != nil && len(phaseIDs) > 0 {
		nodeRows, err := l.svcCtx.RequirementNodesModel.FindByPhases(l.ctx, phaseIDs)
		if err != nil {
			return nil, err
		}
		nodeIDs := make([]string, 0, len(nodeRows))
		for _, node := range nodeRows {
			if node == nil {
				continue
			}
			nodeIDs = append(nodeIDs, node.Id)
			data.nodesByPhase[node.RequirementPhaseId] = append(data.nodesByPhase[node.RequirementPhaseId], node)
			if node.AssigneeUserId.Valid {
				userIDs[node.AssigneeUserId.String] = struct{}{}
			}
			if node.RoleId != "" {
				if _, ok := data.rolesByID[node.RoleId]; !ok {
					data.rolesByID[node.RoleId] = nil
				}
			}
		}
		if len(nodeIDs) > 0 {
			type nodeMemberRow struct {
				NodeID string `gorm:"column:requirement_node_id"`
				UserID string `gorm:"column:user_id"`
			}
			var memberRows []nodeMemberRow
			if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
				Table("requirement_node_members").
				Select("requirement_node_id, user_id").
				Where("requirement_node_id IN ? AND deleted_at IS NULL", nodeIDs).
				Scan(&memberRows).Error; err != nil {
				return nil, err
			}
			for _, row := range memberRows {
				if strings.TrimSpace(row.NodeID) == "" || strings.TrimSpace(row.UserID) == "" {
					continue
				}
				data.memberUserIDsByNode[row.NodeID] = append(data.memberUserIDsByNode[row.NodeID], row.UserID)
				userIDs[row.UserID] = struct{}{}
			}
		}
	}
	if l.svcCtx.UsersModel != nil {
		userIDList := mapKeys(userIDs)
		userRows, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, userIDList)
		if err != nil {
			return nil, err
		}
		for _, user := range userRows {
			if user != nil {
				data.usersByID[user.Id] = user
			}
		}
	}
	if l.svcCtx.RolesModel != nil {
		roleIDList := make([]string, 0, len(data.rolesByID))
		for roleID := range data.rolesByID {
			roleIDList = append(roleIDList, roleID)
		}
		roleRows, err := l.svcCtx.RolesModel.FindByIDs(l.ctx, roleIDList)
		if err != nil {
			return nil, err
		}
		for _, role := range roleRows {
			if role != nil {
				data.rolesByID[role.Id] = role
			}
		}
	}
	// 批量加载项目上下文（一次 BatchGet 替代逐个项目串行查询，消除 N+1）
	projectIDsList := mapKeys(projectIDs)
	if l.svcCtx.ProjectRepo != nil && len(projectIDsList) > 0 {
		projectRecords, err := l.svcCtx.ProjectRepo.BatchGet(l.ctx, projectIDsList)
		if err != nil {
			return nil, err
		}
		loadedIDs := make(map[string]struct{})
		for _, pr := range projectRecords {
			ctx := lifecycleRequirementProjectContext{
				ProjectID: pr.ID,
				// T37：占位判定全靠它，漏了会让列表页的置空整条失效（审查时抓到过一次）。
				ProjectKey:         pr.ProjectKey,
				ProjectName:        pr.Name,
				ProjectDescription: pr.Description,
				SpaceID:            pr.SpaceID,
				SpaceName:          pr.SpaceName,
				BusinessID:         pr.BusinessID,
				BusinessName:       pr.BusinessName,
				LeadBusinessID:     pr.LeadBusinessID,
			}
			data.projectsByID[ctx.ProjectID] = ctx
			loadedIDs[pr.ID] = struct{}{}
		}
		// 对 BatchGet 未返回的项目（可能已被软删），用 GORM 直查补全
		if l.svcCtx.DefaultDB != nil {
			missingIDs := make([]string, 0, len(projectIDsList)-len(loadedIDs))
			for _, pid := range projectIDsList {
				if _, ok := loadedIDs[pid]; !ok {
					missingIDs = append(missingIDs, pid)
				}
			}
			if len(missingIDs) > 0 {
				type projectBasicRow struct {
					ID             string `gorm:"column:id"`
					ProjectKey     string `gorm:"column:project_key"`
					Name           string `gorm:"column:name"`
					Description    string `gorm:"column:description"`
					SpaceID        string `gorm:"column:space_id"`
					BusinessID     string `gorm:"column:business_id"`
					LeadBusinessID string `gorm:"column:lead_business_id"`
				}
				var missingRows []projectBasicRow
				if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
					Table("projects").
					Select("id, project_key, name, description, space_id, business_id, lead_business_id").
					Where("id IN ? AND deleted_at IS NULL", missingIDs).
					Scan(&missingRows).Error; err == nil {
					for _, mr := range missingRows {
						if strings.TrimSpace(mr.ID) == "" {
							continue
						}
						data.projectsByID[mr.ID] = lifecycleRequirementProjectContext{
							ProjectID:          mr.ID,
							ProjectKey:         mr.ProjectKey,
							ProjectName:        mr.Name,
							ProjectDescription: mr.Description,
							SpaceID:            mr.SpaceID,
							BusinessID:         mr.BusinessID,
							LeadBusinessID:     mr.LeadBusinessID,
						}
					}
				}
			}
		}
	} else {
		// 降级：无 ProjectRepo 时沿用原有单条查询逻辑
		for _, projectID := range projectIDsList {
			project, err := l.resolveRequirementProjectContext(projectID)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(project.ProjectID) == "" {
				continue
			}
			data.projectsByID[project.ProjectID] = project
		}
	}
	// 批量加载需求业务线关联
	if l.svcCtx.BusinessLinkRepo != nil && len(requirementIDs) > 0 {
		businessMap, err := l.svcCtx.BusinessLinkRepo.BatchGetRequirementBusinessIDs(l.ctx, requirementIDs)
		if err == nil {
			data.businessIDsByRequirement = businessMap
		}
	}
	// 列表先按旧关联表装好，配置指向新表时再批量取出角色行，供逐条在内存里替换。
	if l.readsRequirementBusinessFromNewTable() && len(requirementIDs) > 0 {
		lines, err := model.LoadRequirementBusinessLinesByRequirementIDs(l.ctx, l.svcCtx.DefaultDB, requirementIDs)
		if err != nil {
			return nil, err
		}
		data.businessLinesByRequirement = lines
	}
	if l.svcCtx.RequirementTagRepo != nil && len(requirementIDs) > 0 {
		tagMap, err := l.svcCtx.RequirementTagRepo.ListByRequirementIDs(l.ctx, requirementIDs)
		if err == nil {
			data.tagsByRequirement = make(map[string][]types.Tag, len(tagMap))
			for reqID, rows := range tagMap {
				data.tagsByRequirement[reqID] = tagsOrEmpty(rows)
			}
		}
	}
	// 批量加载业务线名称（消除 resolveRequirementBusinessName 的 N+1）
	businessIDSet := make(map[string]struct{})
	for _, row := range rows {
		if row != nil && row.BusinessId.Valid {
			businessIDSet[row.BusinessId.String] = struct{}{}
		}
	}
	// 去重：从 project context 中也收集 business ID
	for _, proj := range data.projectsByID {
		if strings.TrimSpace(proj.BusinessID) != "" {
			businessIDSet[proj.BusinessID] = struct{}{}
		}
	}
	if len(businessIDSet) > 0 && l.svcCtx.DefaultDB != nil {
		bizIDs := make([]string, 0, len(businessIDSet))
		for id := range businessIDSet {
			bizIDs = append(bizIDs, id)
		}
		data.businessNameByID = make(map[string]string)
		type bizNameRow struct {
			ID   string `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		var bizRows []bizNameRow
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("business").
			Select("id, name").
			Where("id IN ? AND deleted_at IS NULL", bizIDs).
			Scan(&bizRows).Error; err == nil {
			for _, r := range bizRows {
				if strings.TrimSpace(r.ID) != "" {
					data.businessNameByID[r.ID] = r.Name
				}
			}
		}
	}
	// 与筛选/分组共用动态状态表达式；无需再读取旧的模板状态映射。
	var err error
	data.effectiveStatuses, err = loadEffectiveRequirementStatuses(l.ctx, l.svcCtx, requirementIDs)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// loadTemplateStatusTextMapForRequirements 批量加载需求关联模板的 nodeCode -> statusText 映射。
func (l *LifecycleAPILogic) loadTemplateStatusTextMapForRequirements(rows []*model.Requirements) map[string]map[string]string {
	if l.svcCtx.DefaultDB == nil {
		return map[string]map[string]string{}
	}
	templateIDs := make([]string, 0)
	templateIDSet := make(map[string]struct{})
	for _, row := range rows {
		if row == nil || !row.TemplateId.Valid {
			continue
		}
		tid := row.TemplateId.String
		if _, ok := templateIDSet[tid]; !ok {
			templateIDSet[tid] = struct{}{}
			templateIDs = append(templateIDs, tid)
		}
	}
	if len(templateIDs) == 0 {
		return map[string]map[string]string{}
	}

	type statusTextRow struct {
		NodeCode   string         `db:"node_code"`
		StatusText sql.NullString `db:"status_text"`
		TemplateID string         `db:"template_id"`
	}
	var resultRows []statusTextRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT rtn.node_code, rtn.status_text, rtp.template_id
		FROM requirement_template_nodes rtn
		JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL
		WHERE rtp.template_id IN ? AND rtn.deleted_at IS NULL
	`, templateIDs).Scan(&resultRows).Error
	if err != nil {
		return map[string]map[string]string{}
	}

	result := make(map[string]map[string]string)
	for _, r := range resultRows {
		if _, ok := result[r.TemplateID]; !ok {
			result[r.TemplateID] = make(map[string]string)
		}
		if r.StatusText.Valid {
			result[r.TemplateID][r.NodeCode] = requirementstatus.DisplayNodeTitle(r.StatusText.String)
		}
	}
	return result
}

func (l *LifecycleAPILogic) buildRequirementListItem(row *model.Requirements, batch *lifecycleRequirementBatchData) (*types.LifecycleRequirement, error) {
	if row == nil {
		return nil, nil
	}
	members := buildRequirementMembersFromBatch(row, batch)
	if len(members) == 0 {
		members = membersFromExtra(row.Extra)
	}
	var templateStatusText map[string]string
	if row.TemplateId.Valid && batch.statusTextByTemplate != nil {
		templateStatusText = batch.statusTextByTemplate[row.TemplateId.String]
	}
	cards := map[string]types.LifecycleCardState{}
	for _, phase := range batch.phasesByRequirement[row.Id] {
		if phase == nil {
			continue
		}
		for _, node := range batch.nodesByPhase[phase.Id] {
			if node == nil {
				continue
			}
			card, err := requirementNodeToLifecycleCard(node, phase, batch.memberUserIDsByNode[node.Id], templateStatusText)
			if err != nil {
				return nil, err
			}
			cards[node.NodeCode] = card
		}
	}
	creatorID, creatorName, creatorAvatarURL, actualProposer := batchResolveRequirementPeople(row, batch.usersByID)
	projectID := ""
	if row.ProjectId.Valid {
		projectID = row.ProjectId.String
	}
	project := batch.projectsByID[projectID]
	var expectedGoLive *string
	if row.ExpectedReleaseAt.Valid {
		expectedGoLive = nullableTimeToDateString(row.ExpectedReleaseAt.Time, row.ExpectedReleaseAt.Valid)
	}
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil, err
	}
	extra = normalizeLifecycleRequirementExtra(extra, isRegionalRequirement(row))
	businessID := nullableStringOrEmpty(row.BusinessId)
	leadBusinessID := nullableStringOrEmpty(row.LeadBusinessId)
	// 只读取显式协作关联，与详情和保存回包使用相同规则。
	var businessIDs []string
	if batch.businessIDsByRequirement != nil {
		businessIDs = batch.businessIDsByRequirement[row.Id]
	}
	businessIDs = normalizeRequirementCollaborationBusinessIDs(businessIDs, leadBusinessID)
	// 配置指向新表时，用批量读出的角色行替换。没有行则三条都空，不再回退旧关联表。
	if l.readsRequirementBusinessFromNewTable() {
		lines := batch.businessLinesByRequirement[row.Id]
		businessID = lines.BusinessID
		leadBusinessID = lines.LeadBusinessID
		businessIDs = lines.BusinessIDs
		if businessIDs == nil {
			businessIDs = []string{}
		}
	}
	// 解析当前可见节点状态文本和排序字段
	var currentVisibleNodeStatusText, currentNodeTitle string
	var currentNodePhaseOrder int64
	var currentNodeSortOrder int64
	if row.CurrentVisibleNodeId.Valid && batch.statusTextByTemplate != nil {
		templateID := ""
		if row.TemplateId.Valid {
			templateID = row.TemplateId.String
		}
		statusTextMap := batch.statusTextByTemplate[templateID]
		visibleNodeID := row.CurrentVisibleNodeId.String
		// 从 batch 节点数据中找到对应 node
		for _, phase := range batch.phasesByRequirement[row.Id] {
			if phase == nil {
				continue
			}
			for _, node := range batch.nodesByPhase[phase.Id] {
				if node != nil && node.Id == visibleNodeID {
					currentVisibleNodeStatusText = statusTextMap[node.NodeCode]
					currentNodeTitle = requirementstatus.DisplayNodeTitle(node.Title)
					currentNodePhaseOrder = phase.PhaseOrder
					currentNodeSortOrder = node.SortOrder
					break
				}
			}
			if currentVisibleNodeStatusText != "" {
				break
			}
		}
	}
	currentVisibleNodeStatusText = requirementstatus.Normalize(currentVisibleNodeStatusText)
	if status, ok := batch.effectiveStatuses[row.Id]; ok {
		currentVisibleNodeStatusText = status
	}
	if row.Status == "DONE" {
		currentVisibleNodeStatusText = "已完成"
	} else if row.Status == "TERMINATED" {
		currentVisibleNodeStatusText = "已终止"
	}
	return &types.LifecycleRequirement{
		ID:             row.Id,
		Title:          row.Title,
		Description:    row.Description,
		ProjectID:      projectID,
		SpaceID:        project.SpaceID,
		SpaceName:      project.SpaceName,
		BusinessID:     businessID,
		LeadBusinessID: leadBusinessID,
		BusinessIDs:    businessIDs,
		// T37：占位归属在界面上显示为空（ID 照常返回，补全归属时前端要用）。
		// 判定按 project_key，不按配置 ID——理由见 requirement_placeholder.go 文件头。
		BusinessName:                 placeholderAwareBusinessName(project.ProjectKey, resolveBusinessNameFromBatch(businessID, project, batch.businessNameByID)),
		ParentBusinessID:             extra.ParentBusinessID,
		ParentBusinessName:           strings.TrimSpace(extra.ParentBusinessName),
		ProjectName:                  placeholderAwareProjectName(project.ProjectKey, project.ProjectName),
		Priority:                     row.Priority,
		OwnerUserID:                  nullableStringOrEmpty(row.PmUserId),
		CreatorID:                    creatorID,
		CreatorName:                  creatorName,
		CreatorAvatarURL:             creatorAvatarURL,
		ActualProposer:               actualProposer,
		FunctionalModule:             extra.FunctionalModule,
		TemplateID:                   nullableStringOrEmpty(row.TemplateId),
		TemplateName:                 nullableStringOrEmpty(row.TemplateNameSnapshot),
		InfoReviewSites:              append([]string{}, row.InfoReviewSites...),
		RegionalInfo:                 extra.RegionalInfo,
		CurrentNodeTitle:             currentNodeTitle,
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
		StartedAt:                    nullableTimeToUnixTimestamp(row.StartedAt.Time, row.StartedAt.Valid),
		CompletedAt:                  nullableTimeToUnixTimestamp(row.CompletedAt.Time, row.CompletedAt.Valid),
		TerminatedAt:                 nullableTimeToUnixTimestamp(row.TerminatedAt.Time, row.TerminatedAt.Valid),
		Members:                      members,
		Status:                       requirementStatusToLifecycle(row.Status),
		CurrentPhaseCode:             row.CurrentPhaseCode,
		CurrentVisibleNodeStatusText: currentVisibleNodeStatusText,
		StatusText:                   currentVisibleNodeStatusText,
		CurrentNodePhaseOrder:        currentNodePhaseOrder,
		CurrentNodeSortOrder:         currentNodeSortOrder,
		Cards:                        cards,
		UpdatedAt:                    toUnixTimestamp(row.UpdatedAt),
		CreatedAt:                    toUnixTimestamp(row.CreatedAt),
		RequirementNo:                row.RequirementNo,
		IterationID:                  nullableStringOrNil(row.IterationId),
		Summary:                      row.Summary.String,
		RequiresTranslation:          row.RequiresTranslation,
		Tags:                         requirementTagsFromBatch(row.Id, batch),
	}, nil
}

func buildRequirementMembersFromBatch(row *model.Requirements, batch *lifecycleRequirementBatchData) []types.LifecycleProjectRoleGroup {
	if row == nil || batch == nil {
		return []types.LifecycleProjectRoleGroup{}
	}
	type roleGroupData struct {
		role       *model.Roles
		memberType string
		users      []struct {
			participant *model.RequirementParticipants
			user        *model.Users
		}
	}
	roleGroups := make(map[string]*roleGroupData)
	for _, participant := range batch.participantsByRequirement[row.Id] {
		if participant == nil {
			continue
		}
		role := batch.rolesByID[participant.RoleId]
		user := batch.usersByID[participant.UserId]
		if role == nil || user == nil {
			continue
		}
		memberType := normalizeRequirementMemberType(participant.MemberType)
		groupKey := role.RoleKey + "|" + memberType
		if _, exists := roleGroups[groupKey]; !exists {
			roleGroups[groupKey] = &roleGroupData{role: role, memberType: memberType, users: []struct {
				participant *model.RequirementParticipants
				user        *model.Users
			}{}}
		}
		roleGroups[groupKey].users = append(roleGroups[groupKey].users, struct {
			participant *model.RequirementParticipants
			user        *model.Users
		}{
			participant: participant,
			user:        user,
		})
	}
	members := make([]types.LifecycleProjectRoleGroup, 0, len(roleGroups))
	roleSortOrders := make(map[string]int64, len(roleGroups))
	for _, group := range roleGroups {
		users := make([]types.LifecycleProjectRoleUser, 0, len(group.users))
		for _, ud := range group.users {
			dept := ""
			if ud.user.Department.Valid {
				dept = ud.user.Department.String
			}
			users = append(users, types.LifecycleProjectRoleUser{
				ID:         ud.participant.Id,
				UserID:     ud.user.Id,
				UserKey:    ud.user.UserKey,
				Username:   ud.user.Username,
				AvatarURL:  nullableStringOrEmpty(ud.user.AvatarURL),
				Department: dept,
				IsPrimary:  ud.participant.IsPrimary,
				JoinedAt:   toUnixTimestamp(ud.participant.CreatedAt),
			})
		}
		roleSortOrders[group.role.RoleKey] = group.role.SortOrder
		members = append(members, types.LifecycleProjectRoleGroup{
			RoleID:     group.role.Id,
			RoleKey:    group.role.RoleKey,
			RoleName:   group.role.Name,
			MemberType: group.memberType,
			Users:      users,
		})
	}
	sortLifecycleProjectRoleGroups(members, roleSortOrders)
	return members
}

// membersFromExtra 从已加载的 row.Extra 中解析 members，替代 per-row FindOne 回表。
func membersFromExtra(extraStr string) []types.LifecycleProjectRoleGroup {
	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(extraStr, &extra); err != nil {
		return nil
	}
	extra = normalizeLifecycleRequirementExtra(extra, false)
	if len(extra.Members) == 0 {
		return nil
	}
	result := make([]types.LifecycleProjectRoleGroup, 0, len(extra.Members))
	for _, m := range extra.Members {
		result = append(result, types.LifecycleProjectRoleGroup{
			RoleKey:    m.RoleKey,
			MemberType: normalizeRequirementMemberType(m.MemberType),
			Users:      []types.LifecycleProjectRoleUser{},
		})
	}
	return result
}

func batchResolveRequirementPeople(row *model.Requirements, usersByID map[string]*model.Users) (string, string, string, *string) {
	creatorID := ""
	creatorName := ""
	creatorAvatarURL := ""
	actualProposer := (*string)(nil)
	if row.CreatedBy.Valid {
		if user := usersByID[row.CreatedBy.String]; user != nil {
			creatorID = user.Id
			creatorName = user.Username
			if user.AvatarURL.Valid {
				creatorAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	} else if row.PmUserId.Valid {
		if user := usersByID[row.PmUserId.String]; user != nil {
			creatorID = user.Id
			creatorName = user.Username
			if user.AvatarURL.Valid {
				creatorAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	}
	if row.ProposerUserId.Valid {
		if user := usersByID[row.ProposerUserId.String]; user != nil {
			proposer := user.Username
			actualProposer = &proposer
		}
	}
	return creatorID, creatorName, creatorAvatarURL, actualProposer
}

func mapKeys(input map[string]struct{}) []string {
	if len(input) == 0 {
		return []string{}
	}
	result := make([]string, 0, len(input))
	for key := range input {
		result = append(result, key)
	}
	return result
}

// resolveBusinessNameFromBatch 从批量缓存中解析业务线名称，避免逐条查 DB。
func resolveBusinessNameFromBatch(businessID string, project lifecycleRequirementProjectContext, businessNameByID map[string]string) string {
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return ""
	}
	if businessID == strings.TrimSpace(project.BusinessID) {
		return strings.TrimSpace(project.BusinessName)
	}
	if name, ok := businessNameByID[businessID]; ok {
		return name
	}
	return ""
}

func requirementTagsFromBatch(requirementID string, batch *lifecycleRequirementBatchData) []types.Tag {
	if batch == nil || batch.tagsByRequirement == nil {
		return []types.Tag{}
	}
	if tags, ok := batch.tagsByRequirement[requirementID]; ok && tags != nil {
		return tags
	}
	return []types.Tag{}
}
