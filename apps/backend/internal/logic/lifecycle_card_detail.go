package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func (l *LifecycleAPILogic) GetRequirementCard(requirementID, cardID string) (*types.LifecycleCardDetail, error) {
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := l.ensureScopedRequirementReadable(requirementID); err != nil {
		return nil, err
	}
	node, phase, err := l.findRequirementCardNode(requirementID, cardID)
	if err != nil {
		return nil, err
	}
	documents, err := l.loadRequirementNodeDocuments(requirementID, node)
	if err != nil {
		return nil, err
	}
	tasks, err := l.loadRequirementNodeTasks(requirementID, node.Id)
	if err != nil {
		return nil, err
	}
	role, err := l.loadRoleSummary(node.RoleId)
	if err != nil {
		return nil, err
	}
	assignee, err := l.loadUserSummary(nullStringValue(node.AssigneeUserId))
	if err != nil {
		return nil, err
	}
	if assignee == nil {
		assignee, err = l.loadRequirementRoleAssignee(requirementID, node.RoleId)
		if err != nil {
			return nil, err
		}
	}
	plannedStartAt := nullableTimeToUnixTimestamp(node.PlannedStartAt.Time, node.PlannedStartAt.Valid)
	plannedEndAt := nullableTimeToUnixTimestamp(node.PlannedEndAt.Time, node.PlannedEndAt.Valid)
	estimateDays, err := nullableDecimalStringToFloat64(node.EstimateDays)
	if err != nil {
		return nil, err
	}
	projectCtx, err := l.resolveRequirementProjectContext(extra.ProjectID)
	if err != nil {
		return nil, err
	}
	skills, err := l.loadSkillSummaries(row.TemplateId.String, node.NodeCode, node, projectCtx.SpaceID, l.currentUserID(), l.isSpaceOrSystemAdmin())
	if err != nil {
		return nil, err
	}
	nodeExtra := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtra); err != nil {
		return nil, err
	}
	schedules, err := l.buildCardSchedules(node, nodeExtra)
	if err != nil {
		return nil, err
	}
	memberProgress, err := l.buildMemberProgress(requirementID, node, role, schedules, tasks)
	if err != nil {
		return nil, err
	}
	taskManagedCompletion := isTaskManagedNodeCompletion(row, extra, node.NodeCode)
	if taskManagedCompletion {
		canRecomplete, err := l.canRecompleteManualFollowup(row, extra, node)
		if err != nil {
			return nil, err
		}
		taskManagedCompletion = !canRecomplete
	}
	detail := &types.LifecycleCardDetail{
		TaskManagedCompletion: taskManagedCompletion,

		DefaultTaskRules:   json.RawMessage(jsonOrNullRules(node.DefaultTaskRules.String)),
		ID:                 node.Id,
		RequirementID:      requirementID,
		RequirementNo:      row.RequirementNo,
		CardID:             node.NodeCode,
		Title:              node.Title,
		Description:        nullStringValue(node.Description),
		Series:             firstNonEmpty(nodeExtra.Series, cardSeries(node.NodeCode)),
		NodeType:           node.NodeType,
		Status:             node.Status,
		StatusText:         lifecycleCardStatusText(types.LifecycleCardStatus(node.Status)),
		SortOrder:          int(node.SortOrder),
		CanSkip:            node.CanSkip,
		SkipTaskGeneration: node.SkipTaskGeneration,
		PromptTemplate:     nullStringValue(node.PromptTemplate),
		InputContext:       parseJSONText(node.InputContext),
		OutputSummary:      parseJSONText(node.OutputSummary),
		Phase: types.LifecycleCardPhaseSummary{
			ID:              phase.Id,
			PhaseCode:       phase.PhaseCode,
			PhaseName:       phase.PhaseName,
			PhaseOrder:      int(phase.PhaseOrder),
			Status:          strings.ToLower(phase.Status),
			StatusText:      requirementPhaseStatusText(phase.Status),
			ProgressPercent: phase.ProgressPercent,
			Summary:         nullStringValue(phase.Summary),
		},
		Role:             role,
		Assignee:         assignee,
		Schedules:        schedules,
		PlannedStartAt:   plannedStartAt,
		PlannedEndAt:     plannedEndAt,
		EstimateDays:     estimateDays,
		Skills:           skills,
		Documents:        documents,
		Tasks:            tasks,
		MemberProgress:   memberProgress,
		StartedAt:        nullableTimeToUnixTimestamp(node.StartedAt.Time, node.StartedAt.Valid),
		CompletedAt:      nullableTimeToUnixTimestamp(node.CompletedAt.Time, node.CompletedAt.Valid),
		CreatedAt:        toUnixTimestamp(node.CreatedAt),
		UpdatedAt:        toUnixTimestamp(node.UpdatedAt),
		RollbackMarkType: nullStringValue(node.RollbackMarkType),
	}
	return detail, nil
}

func (l *LifecycleAPILogic) buildCardSchedules(node *model.RequirementNodes, extra lifecycleNodeExtra) ([]types.LifecycleCardSchedule, error) {
	if node == nil {
		return []types.LifecycleCardSchedule{}, nil
	}
	if len(extra.Schedules) == 0 {
		legacy, err := l.buildLegacyCardSchedule(node)
		if err != nil {
			return nil, err
		}
		if legacy == nil {
			return []types.LifecycleCardSchedule{}, nil
		}
		return []types.LifecycleCardSchedule{*legacy}, nil
	}
	resp := make([]types.LifecycleCardSchedule, 0, len(extra.Schedules))
	for _, item := range extra.Schedules {
		entry, err := l.buildCardScheduleItem(item)
		if err != nil {
			return nil, err
		}
		resp = append(resp, entry)
	}
	return resp, nil
}

func (l *LifecycleAPILogic) buildLegacyCardSchedule(node *model.RequirementNodes) (*types.LifecycleCardSchedule, error) {
	if node == nil {
		return nil, nil
	}
	if !node.AssigneeUserId.Valid && !node.PlannedStartAt.Valid && !node.PlannedEndAt.Valid && !node.EstimateDays.Valid {
		return nil, nil
	}
	var assignee *types.LifecycleUserSummary
	var err error
	if node.AssigneeUserId.Valid {
		assignee, err = l.loadUserSummary(node.AssigneeUserId.String)
		if err != nil {
			return nil, err
		}
	}
	estimateDays, err := nullableDecimalStringToFloat64(node.EstimateDays)
	if err != nil {
		return nil, err
	}
	return &types.LifecycleCardSchedule{
		AssigneeUserID: nullStringValue(node.AssigneeUserId),
		Assignee:       assignee,
		PlannedStartAt: nullableTimeToUnixTimestamp(node.PlannedStartAt.Time, node.PlannedStartAt.Valid),
		PlannedEndAt:   nullableTimeToUnixTimestamp(node.PlannedEndAt.Time, node.PlannedEndAt.Valid),
		EstimateDays:   estimateDays,
	}, nil
}

func (l *LifecycleAPILogic) buildCardScheduleItem(item lifecycleNodeSchedule) (types.LifecycleCardSchedule, error) {
	var assignee *types.LifecycleUserSummary
	var err error
	assigneeUserID := strings.TrimSpace(item.AssigneeUserID)
	if assigneeUserID != "" {
		assignee, err = l.loadUserSummary(assigneeUserID)
		if err != nil {
			return types.LifecycleCardSchedule{}, err
		}
	}
	return types.LifecycleCardSchedule{
		AssigneeUserID: assigneeUserID,
		Assignee:       assignee,
		PlannedStartAt: parseRFC3339ToUnixTimestamp(item.PlannedStartAt),
		PlannedEndAt:   parseRFC3339ToUnixTimestamp(item.PlannedEndAt),
		EstimateDays:   item.EstimateDays,
	}, nil
}

func (l *LifecycleAPILogic) findRequirementCardNode(requirementID, cardID string) (*model.RequirementNodes, *model.RequirementPhases, error) {
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil, nil, fmt.Errorf("database not configured")
	}
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, nil, err
	}
	bundles := make([]requirementPhaseNodes, 0, len(phases))
	for _, phase := range phases {
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return nil, nil, err
		}
		bundles = append(bundles, requirementPhaseNodes{phase: phase, nodes: nodes})
	}
	if node, phase := selectRequirementCardNode(bundles, cardID); node != nil {
		return node, phase, nil
	}
	return nil, nil, fmt.Errorf("card not found")
}

type requirementPhaseNodes struct {
	phase *model.RequirementPhases
	nodes []*model.RequirementNodes
}

// selectRequirementCardNode resolves stable node IDs before the legacy node-code
// alias. Node codes are unique only inside a phase, so a one-pass mixed lookup
// can silently select a different phase's node.
func selectRequirementCardNode(bundles []requirementPhaseNodes, identifier string) (*model.RequirementNodes, *model.RequirementPhases) {
	identifier = strings.TrimSpace(identifier)
	for _, bundle := range bundles {
		for _, node := range bundle.nodes {
			if node != nil && strings.TrimSpace(node.Id) == identifier {
				return node, bundle.phase
			}
		}
	}
	for _, bundle := range bundles {
		for _, node := range bundle.nodes {
			if node != nil && strings.EqualFold(strings.TrimSpace(node.NodeCode), identifier) {
				return node, bundle.phase
			}
		}
	}
	return nil, nil
}

func (l *LifecycleAPILogic) loadRequirementNodeDocuments(requirementID string, node *model.RequirementNodes) ([]types.LifecycleDocumentOutput, error) {
	if node == nil {
		return []types.LifecycleDocumentOutput{}, nil
	}
	var docs []types.LifecycleDocumentOutput
	if l.svcCtx.RequirementAssetsModel != nil {
		count, err := l.svcCtx.RequirementAssetsModel.Count(l.ctx, model.RequirementAssetsFilter{
			RequirementID: requirementID,
		})
		if err != nil {
			return nil, err
		}
		if count > 0 {
			assets, err := l.svcCtx.RequirementAssetsModel.FindList(l.ctx, model.RequirementAssetsFilter{
				RequirementID: requirementID,
			}, 0, int(count))
			if err != nil {
				return nil, err
			}
			filtered := make([]*model.RequirementAssets, 0, len(assets))
			for _, asset := range assets {
				if asset == nil {
					continue
				}
				if asset.RequirementNodeId.Valid && asset.RequirementNodeId.String == node.Id {
					filtered = append(filtered, asset)
					continue
				}
				if requirementAssetCardID(asset, map[string]*model.RequirementNodes{node.Id: node}) == node.NodeCode {
					filtered = append(filtered, asset)
				}
			}
			if len(filtered) > 0 {
				grouped, err := buildRequirementDocumentCardFiles(filtered, map[string]*model.RequirementNodes{
					node.Id: node,
				}, func(documentID string) (*model.Documents, error) {
					if strings.TrimSpace(documentID) == "" || l.svcCtx.DocumentsModel == nil {
						return nil, nil
					}
					doc, err := l.svcCtx.DocumentsModel.FindOne(l.ctx, documentID)
					if err == model.ErrNotFound {
						return nil, nil
					}
					return doc, err
				})
				if err != nil {
					return nil, err
				}
				if assetDocs, ok := grouped[node.NodeCode]; ok {
					if err := l.fillRequirementDocumentOwnership(filtered, node, assetDocs); err != nil {
						return nil, err
					}
					docs = append(docs, assetDocs...)
				}
			}
		}
	}
	if l.svcCtx.TaskArtifactRepo != nil {
		records, err := l.svcCtx.TaskArtifactRepo.ListByNode(l.ctx, node.Id)
		if err != nil {
			return nil, err
		}
		artifactDocs, err := l.artifactRecordsToLifecycleDocuments(records, node)
		if err != nil {
			return nil, err
		}
		docs = append(docs, artifactDocs...)
	}
	if docs == nil {
		return []types.LifecycleDocumentOutput{}, nil
	}
	return sortedLifecycleDocumentOutputs(docs), nil
}

type requirementAssetOwnership struct {
	AssetID        string
	DocumentID     string
	OwnerRoleID    string
	ProducerUserID string
}

func (l *LifecycleAPILogic) fillRequirementDocumentOwnership(assets []*model.RequirementAssets, node *model.RequirementNodes, docs []types.LifecycleDocumentOutput) error {
	if len(assets) == 0 || len(docs) == 0 || l.svcCtx.DefaultDB == nil {
		return nil
	}
	currentUserID := strings.TrimSpace(l.resolveActorUserID(""))
	nodeAssigneeUserID := ""
	if node != nil && node.AssigneeUserId.Valid {
		nodeAssigneeUserID = strings.TrimSpace(node.AssigneeUserId.String)
	}
	assetIDs := make([]string, 0, len(assets))
	for _, asset := range assets {
		if asset == nil || strings.TrimSpace(asset.Id) == "" {
			continue
		}
		assetIDs = append(assetIDs, asset.Id)
	}
	if len(assetIDs) == 0 {
		return nil
	}
	var rows []requirementAssetOwnership
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
select
    ra.id::text as asset_id,
    coalesce(ra.document_id::text, '') as document_id,
    coalesce(ra.owner_role_id::text, rn.role_id::text, '') as owner_role_id,
    coalesce(ra.producer_user_id::text, rt.assignee_user_id::text, '') as producer_user_id
from public.requirement_assets ra
left join public.requirement_tasks rt on rt.id = ra.requirement_task_id and rt.deleted_at is null
left join public.requirement_nodes rn on rn.id = ra.requirement_node_id and rn.deleted_at is null
where ra.deleted_at is null and ra.id in ?`, assetIDs).Scan(&rows).Error; err != nil {
		return err
	}
	ownershipByAssetID := make(map[string]requirementAssetOwnership, len(rows))
	ownershipByDocumentID := make(map[string]requirementAssetOwnership, len(rows))
	for _, row := range rows {
		assetID := strings.TrimSpace(row.AssetID)
		if assetID != "" {
			ownershipByAssetID[assetID] = row
		}
		documentID := strings.TrimSpace(row.DocumentID)
		if documentID == "" {
			continue
		}
		ownershipByDocumentID[documentID] = row
	}
	for index := range docs {
		assetID := strings.TrimSpace(docs[index].ID)
		ownership, ok := ownershipByAssetID[assetID]
		if !ok {
			documentID := strings.TrimSpace(docs[index].DocumentID)
			ownership, ok = ownershipByDocumentID[documentID]
			if !ok {
				continue
			}
		}
		ownerRole, err := l.loadRoleSummary(ownership.OwnerRoleID)
		if err != nil {
			return err
		}
		producer, err := l.loadUserSummary(ownership.ProducerUserID)
		if err != nil {
			return err
		}
		docs[index].OwnerRole = ownerRole
		docs[index].Producer = producer
		docs[index].CanCurrentUserEditTitle = canEditRequirementDocumentTitle(currentUserID, nodeAssigneeUserID, ownership.ProducerUserID)
	}
	return nil
}

func canEditRequirementDocumentTitle(currentUserID, nodeAssigneeUserID, producerUserID string) bool {
	currentUserID = strings.TrimSpace(currentUserID)
	if currentUserID == "" {
		return false
	}
	if strings.TrimSpace(nodeAssigneeUserID) == currentUserID {
		return true
	}
	return strings.TrimSpace(producerUserID) == currentUserID
}

func (l *LifecycleAPILogic) loadRequirementNodeTasks(requirementID, nodeID string) ([]types.LifecycleTask, error) {
	if l.svcCtx.RequirementTasksModel == nil {
		return []types.LifecycleTask{}, nil
	}
	count, err := l.svcCtx.RequirementTasksModel.Count(l.ctx, model.RequirementTasksFilter{
		RequirementID:     requirementID,
		RequirementNodeID: nodeID,
	})
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return []types.LifecycleTask{}, nil
	}
	rows, err := l.svcCtx.RequirementTasksModel.FindList(l.ctx, model.RequirementTasksFilter{
		RequirementID:     requirementID,
		RequirementNodeID: nodeID,
	}, 0, int(count))
	if err != nil {
		return nil, err
	}
	resp := make([]types.LifecycleTask, 0, len(rows))
	for _, row := range rows {
		mapped, err := taskToLifecycle(row)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(mapped.AssigneeUserID) == "" {
			mapped.AssigneeUserID = l.fallbackTaskAssigneeFromNode(row.RequirementNodeId.String)
		}
		resp = append(resp, mapped)
	}
	return resp, nil
}

func (l *LifecycleAPILogic) loadRoleSummary(roleID string) (*types.LifecycleRoleSummary, error) {
	roleID = strings.TrimSpace(roleID)
	if roleID == "" || l.svcCtx.RolesModel == nil {
		return nil, nil
	}
	row, err := l.svcCtx.RolesModel.FindOne(l.ctx, roleID)
	if err == model.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &types.LifecycleRoleSummary{ID: row.Id, Key: row.RoleKey, Name: row.Name}, nil
}

func (l *LifecycleAPILogic) loadUserSummary(userID string) (*types.LifecycleUserSummary, error) {
	if strings.TrimSpace(userID) == "" || l.svcCtx.UsersModel == nil {
		return nil, nil
	}
	row, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err == model.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	avatarURL := ""
	if row.AvatarURL.Valid {
		avatarURL = strings.TrimSpace(row.AvatarURL.String)
	}
	return &types.LifecycleUserSummary{ID: row.Id, UserKey: row.UserKey, Username: row.Username, AvatarURL: avatarURL}, nil
}

func (l *LifecycleAPILogic) loadRequirementRoleAssignee(requirementID, roleID string) (*types.LifecycleUserSummary, error) {
	if strings.TrimSpace(requirementID) == "" || strings.TrimSpace(roleID) == "" {
		return nil, nil
	}
	if l.svcCtx.RequirementParticipantsModel == nil || l.svcCtx.UsersModel == nil {
		return nil, nil
	}
	rows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	candidates := make([]*model.RequirementParticipants, 0)
	for _, row := range rows {
		if row == nil || row.RoleId != roleID {
			continue
		}
		candidates = append(candidates, row)
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].IsPrimary != candidates[j].IsPrimary {
			return candidates[i].IsPrimary
		}
		if candidates[i].SortOrder != candidates[j].SortOrder {
			return candidates[i].SortOrder < candidates[j].SortOrder
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	return l.loadUserSummary(candidates[0].UserId)
}

func (l *LifecycleAPILogic) loadSkillSummary(skillID string) (*types.LifecycleSkillSummary, error) {
	if strings.TrimSpace(skillID) == "" || l.svcCtx.SkillsModel == nil {
		return nil, nil
	}
	row, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err == model.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	displayName := row.DisplayName.String
	if displayName == "" {
		displayName = row.Name
	}
	return &types.LifecycleSkillSummary{
		ID:                          row.Id,
		SkillKey:                    row.SkillKey,
		Name:                        row.Name,
		DisplayName:                 displayName,
		Category:                    row.Category.String,
		Description:                 row.Description.String,
		Version:                     row.Version,
		Status:                      row.Status,
		InputSchema:                 row.InputSchema,
		OutputSchema:                row.OutputSchema,
		DefaultPromptTemplate:       row.DefaultPromptTemplate.String,
		TimeoutSeconds:              row.TimeoutSeconds,
		ApplicableAudienceScenarios: row.ApplicableAudienceScenarios.String,
		UsageFlow:                   row.UsageFlow.String,
	}, nil
}

func (l *LifecycleAPILogic) loadSkillSummaries(templateID, nodeCode string, node *model.RequirementNodes, spaceID, userID string, isAdmin bool) ([]types.LifecycleSkillSummary, error) {
	if node == nil || l.svcCtx.SkillsModel == nil {
		return []types.LifecycleSkillSummary{}, nil
	}

	// 实时查询模板节点关联的 skillIDs
	skillIDs, err := l.loadTemplateNodeSkillIDs(templateID, nodeCode)
	if err != nil {
		return nil, err
	}
	if len(skillIDs) == 0 {
		// 向后兼容：如果模板中没有关联 skill，尝试从存量快照读取
		nodeExtra := lifecycleNodeExtra{}
		if _, err := parseExtraBucket(node.Extra, &nodeExtra); err != nil {
			return nil, err
		}
		if len(nodeExtra.SkillIDs) > 0 || len(nodeExtra.SkillKeys) > 0 {
			return l.loadSkillSummariesLegacy(nodeExtra, node)
		}
		return []types.LifecycleSkillSummary{}, nil
	}

	return l.loadSkillSummariesWithAuth(skillIDs, spaceID, userID, isAdmin)
}

// loadTemplateNodeSkillIDs 实时查询模板节点关联的 skillIDs
func (l *LifecycleAPILogic) loadTemplateNodeSkillIDs(templateID, nodeCode string) ([]string, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, nil
	}
	templateID = strings.TrimSpace(templateID)
	nodeCode = strings.TrimSpace(nodeCode)
	if templateID == "" || nodeCode == "" {
		return nil, nil
	}

	var ids []string
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_node_skills rtns").
		Select("rtns.skill_id").
		Joins("JOIN requirement_template_nodes rtn ON rtn.id = rtns.template_node_id AND rtn.deleted_at IS NULL").
		Joins("JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL").
		Where("rtp.template_id = ? AND rtn.node_code = ? AND rtns.deleted_at IS NULL", templateID, nodeCode).
		Order("rtns.sort_order ASC").
		Pluck("rtns.skill_id", &ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (l *LifecycleAPILogic) loadSkillSummariesWithAuth(skillIDs []string, spaceID, userID string, isAdmin bool) ([]types.LifecycleSkillSummary, error) {
	authorizedIDs, err := l.authorizedSkillIDs(spaceID, userID, isAdmin, true, skillIDs...)
	if err != nil {
		return nil, err
	}
	if authorizedIDs == nil {
		// 管理员：返回全部
		authorizedIDs = make(map[string]bool)
		for _, id := range skillIDs {
			authorizedIDs[id] = true
		}
	}

	seen := make(map[string]struct{})
	result := make([]types.LifecycleSkillSummary, 0, len(skillIDs))
	for _, skillID := range skillIDs {
		if _, ok := seen[skillID]; ok {
			continue
		}
		if !authorizedIDs[skillID] {
			continue
		}
		skill, err := l.loadSkillSummary(skillID)
		if err != nil {
			return nil, err
		}
		if skill == nil {
			continue
		}
		seen[skillID] = struct{}{}
		result = append(result, *skill)
	}
	return result, nil
}

func (l *LifecycleAPILogic) loadSkillSummariesLegacy(nodeExtra lifecycleNodeExtra, node *model.RequirementNodes) ([]types.LifecycleSkillSummary, error) {
	seen := make(map[string]struct{})
	result := make([]types.LifecycleSkillSummary, 0)
	appendByID := func(skillID string) error {
		skillID = strings.TrimSpace(skillID)
		if skillID == "" {
			return nil
		}
		if _, ok := seen[skillID]; ok {
			return nil
		}
		skill, err := l.loadSkillSummary(skillID)
		if err != nil {
			return err
		}
		if skill == nil {
			return nil
		}
		seen[skillID] = struct{}{}
		result = append(result, *skill)
		return nil
	}
	appendByKey := func(skillKey string) error {
		skillKey = strings.TrimSpace(skillKey)
		if skillKey == "" {
			return nil
		}
		skillRow, err := l.resolveSkillRef(skillKey)
		if err != nil {
			return err
		}
		if skillRow == nil {
			return nil
		}
		return appendByID(skillRow.Id)
	}
	for _, skillID := range nodeExtra.SkillIDs {
		if err := appendByID(skillID); err != nil {
			return nil, err
		}
	}
	for _, skillKey := range nodeExtra.SkillKeys {
		if err := appendByKey(skillKey); err != nil {
			return nil, err
		}
	}
	if err := appendByID(nullStringValue(node.SkillId)); err != nil {
		return nil, err
	}
	return result, nil
}

func parseJSONText(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		return parsed
	}
	return raw
}

func cardSeries(cardID string) string {
	if cardID == "" {
		return ""
	}
	return strings.ToUpper(cardID[:1])
}

func nullStringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}
