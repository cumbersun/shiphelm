package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (l *LifecycleAPILogic) CreateRequirementTask(requirementID, cardID string, req *types.LifecycleCreateRequirementTaskRequest) (*types.LifecycleTask, error) {
	var out *types.LifecycleTask
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.createRequirementTaskInTx(requirementID, cardID, req)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) createRequirementTaskInTx(requirementID, cardID string, req *types.LifecycleCreateRequirementTaskRequest) (*types.LifecycleTask, error) {
	if strings.TrimSpace(req.NodeID) == "" {
		return nil, fmt.Errorf("nodeId is required")
	}
	agentIDs := normalizeOrderedAgentIDs(req.AgentIDs)
	var (
		skillIDs []string
		err      error
	)
	if len(req.SkillIDs) == 0 {
		skillIDs = []string{}
	} else {
		skillIDs, err = normalizeOrderedSkillIDs(req.SkillIDs)
		if err != nil {
			return nil, err
		}
	}
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	// 已完成/已终止不允许再建任务。
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	if l.svcCtx.RequirementTasksModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	node, err := l.findRequirementNode(row.Id, cardID)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, fmt.Errorf("card not found")
	}
	if node.Id != strings.TrimSpace(req.NodeID) {
		return nil, fmt.Errorf("nodeId does not match card")
	}
	nodeExtraForAssignee := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtraForAssignee); err != nil {
		return nil, err
	}
	currentUserID := l.currentLifecycleMemberUserID()
	assigneeUserID := currentUserID
	if assigneeUserID == "" {
		return nil, ErrPermCardRun
	}
	// 权限校验：显式 workItemId 必须属于当前需求、节点和经办人；未传时再按节点反查。
	var executionWorkItem *model.WorkItems
	requestedWorkItemID := strings.TrimSpace(req.WorkItemID)
	if requestedWorkItemID != "" {
		if l.svcCtx.WorkItemsModel == nil {
			return nil, ErrPermCardRun
		}
		wi, wiErr := l.svcCtx.WorkItemsModel.FindOne(l.ctx, requestedWorkItemID)
		if wiErr != nil || validateWorkItemSkillContext(wi, row.Id, node.Id, assigneeUserID) != nil {
			return nil, ErrPermCardRun
		}
		executionWorkItem = wi
	} else if l.svcCtx.WorkItemsModel != nil {
		if wi, wiErr := l.svcCtx.WorkItemsModel.FindByNodeAndAssignee(l.ctx, node.Id, assigneeUserID); wiErr == nil && validateWorkItemSkillContext(wi, row.Id, node.Id, assigneeUserID) == nil {
			executionWorkItem = wi
		}
	}
	hasWorkItem := executionWorkItem != nil
	if !hasWorkItem && !scheduleContainsAssignee(nodeExtraForAssignee.Schedules, node, assigneeUserID) {
		return nil, ErrPermCardRun
	}
	if len(skillIDs) > 0 {
		spaceID, _ := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, row.Id)
		visibleSkillIDs, err := l.authorizedSkillIDsForWorkItem(spaceID, nullableStringOrEmpty(row.BusinessId), currentUserID, skillIDs...)
		if err != nil {
			return nil, err
		}
		if err := validateVisibleSkillIDs(skillIDs, visibleSkillIDs); err != nil {
			return nil, err
		}
	}
	primarySkillID := ""
	var primarySkill *model.Skills
	if len(skillIDs) > 0 {
		primarySkillID = skillIDs[0]
		primarySkill, err = l.resolveSkillRef(primarySkillID)
		if err != nil {
			return nil, err
		}
	}
	now := time.Now()
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = node.PromptTemplate.String
	}
	if strings.TrimSpace(prompt) == "" {
		if len(skillIDs) > 0 {
			prompt = fmt.Sprintf("run skills %s for card %s", strings.Join(skillIDs, ","), cardID)
		} else if len(agentIDs) > 0 {
			prompt = fmt.Sprintf("run agents %s for card %s", strings.Join(agentIDs, ","), cardID)
		} else {
			prompt = fmt.Sprintf("run task for card %s", cardID)
		}
	}
	triggerSource := strings.TrimSpace(req.TriggerSource)
	if triggerSource == "" {
		triggerSource = "USER"
	}
	taskID := uuid.New().String()
	nexusContext := lifecycleNexusContextForTask(taskID, row, node, primarySkill)
	inputPayloadText, err := buildLifecycleTaskInputPayload(skillIDs, agentIDs, nexusContext)
	if err != nil {
		return nil, err
	}
	taskExtraText, err := writeExtraBucket(nil, lifecycleTaskExtra{
		CardID:         cardID,
		AssigneeUserID: assigneeUserID,
		SkillIDs:       skillIDs,
		AgentIDs:       agentIDs,
		LaunchPlatform: strings.TrimSpace(req.LaunchPlatform),
		NexusContext:   nexusContext,
	})
	if err != nil {
		return nil, err
	}
	task := &model.RequirementTasks{
		Id:                taskID,
		TaskNo:            fmt.Sprintf("TASK-%s-%s", now.Format("20060102"), uuid.New().String()[:6]),
		RequirementId:     sql.NullString{String: row.Id, Valid: true},
		RequirementNodeId: sql.NullString{String: node.Id, Valid: true},
		TaskType:          "EXECUTE_SKILL",
		Prompt:            prompt,
		InputPayload:      inputPayloadText,
		ResultSummary:     "{}",
		GeneratedMaterial: "[]",
		Status:            "pending",
		TriggerSource:     triggerSource,
		CreatedAt:         now,
		UpdatedAt:         now,
		CreatedBy:         nullableStringFromRaw(extra.CreatorID),
		UpdatedBy:         nullableStringFromRaw(extra.CreatorID),
		Extra:             taskExtraText,
	}
	workItemID := ""
	if executionWorkItem != nil {
		workItemID = strings.TrimSpace(executionWorkItem.Id)
	}
	if workItemID != "" {
		task.WorkItemId = sql.NullString{String: workItemID, Valid: true}
	}
	if primarySkill != nil {
		node.SkillId = sql.NullString{String: primarySkill.Id, Valid: true}
	}
	if _, err := l.svcCtx.RequirementTasksModel.Insert(l.ctx, task); err != nil {
		return nil, err
	}
	if l.svcCtx.DefaultDB != nil && len(skillIDs) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("skills").
			Where("id IN ? AND deleted_at IS NULL", skillIDs).
			UpdateColumn("call_count", gorm.Expr("COALESCE(call_count, 0) + 1")).Error; err != nil {
			return nil, err
		}
		templateNodeID := l.findTemplateNodeID(row.TemplateId.String, node.NodeCode)
		if err := l.recordSkillUsageEvents(task.Id, currentUserID, templateNodeID, node.Id, workItemID, skillIDs); err != nil {
			return nil, err
		}
	}
	if l.svcCtx.DefaultDB != nil && len(agentIDs) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("agents").
			Where("id IN ? AND deleted_at IS NULL", agentIDs).
			UpdateColumn("call_count", gorm.Expr("COALESCE(call_count, 0) + 1")).Error; err != nil {
			return nil, err
		}
	}
	if err := l.setTaskAssignee(task.Id, assigneeUserID); err != nil {
		return nil, err
	}
	if err := l.markNodeMemberRunning(row.Id, node, assigneeUserID); err != nil {
		return nil, err
	}
	// 保存创建前的卡片状态（深拷贝）
	prevCreateCard := extra.Cards[cardID]

	// 修改卡片状态
	state := prevCreateCard
	state.Status = types.LifecycleCardStatusActive
	state.RunCompleted = false
	if primarySkillID != "" {
		state.SelectedSkillID = &primarySkillID
	}
	extra.Cards[cardID] = state
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = now
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	root, err := parseExtraBucket(node.Extra, &lifecycleNodeExtra{})
	if err != nil {
		return nil, err
	}
	nodeExtra := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtra); err != nil {
		return nil, err
	}
	var nextSelectedSkillID *string
	if primarySkillID != "" {
		nextSelectedSkillID = &primarySkillID
	} else {
		nextSelectedSkillID = nodeExtra.SelectedSkillID
	}
	nodeText, err := writeExtraBucket(root, lifecycleNodeExtra{CardID: cardID, Series: nodeExtra.Series, SelectedSkillID: nextSelectedSkillID, SkillIDs: nodeExtra.SkillIDs, SkillKeys: nodeExtra.SkillKeys, RunCompleted: false, Schedules: nodeExtra.Schedules})
	if err != nil {
		return nil, err
	}
	node.Extra = nodeText
	node.Status = string(types.LifecycleCardStatusActive)
	node.UpdatedAt = now
	ensureRequirementNodeLifecycleTimes(node, node.Status, now)
	if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
		return nil, err
	}
	// 节点激活后刷新可见节点
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id)
	out, err := l.buildTaskFromID(task.Id)
	if err != nil {
		return nil, err
	}
	scopeType, scopeID := "global", ""
	if row.ProjectId.Valid && strings.TrimSpace(row.ProjectId.String) != "" {
		scopeType = "project"
		scopeID = strings.TrimSpace(row.ProjectId.String)
	}
	l.publishLifecycleTaskWebhookEventWithScopeAfterCommitAsync(*out, "task.created", scopeType, scopeID)
	l.publishRequirementNodeWebhookEventAfterCommitAsync(row, node, "node.status_changed")
	l.publishRequirementWebhookEventByIDAfterCommitAsync(row.Id, "requirement.updated")
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		// 批量查询通知所需的全部用户，避免 N+1
		actorUID := ""
		if v, ok := run.ctx.Value(ctxkey.UserIDKey).(string); ok {
			actorUID = strings.TrimSpace(v)
		}
		var assigneeID string
		if node.AssigneeUserId.Valid {
			assigneeID = node.AssigneeUserId.String
		}
		nc := run.buildNotifyContext(actorUID, assigneeID, extra.Members)

		cardName := cardNotifyLabel(cardID, node)

		// 发送卡片格式通知（任务创建）
		// 任务是从无到有创建的，所以显示卡片的状态变化
		prevCardStatus := larknotify.FormatCardStatusPlain(string(prevCreateCard.Status))
		newCardStatus := larknotify.FormatCardStatusPlain(string(state.Status))

		larknotify.SendLifecyclePushAsync(run.ctx, run.svcCtx.ConfPtr(), larknotify.LifecyclePush{
			TemplateType:     "requirement_status",
			PostTitle:        "✅ 新任务已创建",
			CardTitle:        "✅ 新任务已创建",
			RequirementTitle: row.Title,
			RequirementNo:    row.RequirementNo,
			OperatorUserID:   nc.OperatorUserID,
			OperatorUsername: nc.OperatorUsername,
			NodeName:         fmt.Sprintf("卡片「%s」", cardName),
			PrevStatus:       prevCardStatus,
			NewStatus:        newCardStatus,
			AssigneeUserID:   nc.AssigneeUserID,
			AssigneeDisplay:  nc.AssigneeUsername,
			UpdateTime:       larknotify.FormatUpdateTime(now),
			FollowerUserIDs:  nc.FollowerUserIDs,
			RequirementID:    row.Id,
			DMTargets:        nc.DMTargets,
			DMClient:         run.svcCtx.LarkOpenAPIClient,
		}, run.svcCtx.UsersModel)
	})
	return out, nil
}
func buildLifecycleTaskInputPayload(skillIDs []string, agentIDs []string, nexusContext *types.TaskNexusContext) (string, error) {
	payload := map[string]any{
		"skillIds": append([]string(nil), skillIDs...),
		"agentIds": append([]string(nil), agentIDs...),
	}
	if nexusContext != nil && strings.TrimSpace(nexusContext.ExternalID) != "" {
		payload["nexus_context"] = nexusContext
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func lifecycleNexusContextForTask(taskID string, requirement *model.Requirements, node *model.RequirementNodes, skill *model.Skills) *types.TaskNexusContext {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	fallbackIDs := compactStrings([]string{lifecycleNodeID(node), requirementID(requirement)})
	queryHints := map[string]string{}
	if title := requirementTitle(requirement); title != "" {
		queryHints["requirementTitle"] = title
	}
	if nodeTitle := lifecycleNodeTitle(node); nodeTitle != "" {
		queryHints["nodeTitle"] = nodeTitle
	}
	if skill != nil {
		if skillKey := strings.TrimSpace(skill.SkillKey); skillKey != "" {
			queryHints["skillKey"] = skillKey
		}
	}
	return &types.TaskNexusContext{
		Provider:            "Codrive",
		ExternalID:          taskID,
		FallbackExternalIDs: fallbackIDs,
		Mode:                "standard",
		QueryHints:          queryHints,
	}
}

func lifecycleNodeID(node *model.RequirementNodes) string {
	if node == nil {
		return ""
	}
	return strings.TrimSpace(node.Id)
}

func lifecycleNodeTitle(node *model.RequirementNodes) string {
	if node == nil {
		return ""
	}
	return strings.TrimSpace(firstNonEmpty(node.Title, node.NodeCode))
}

func requirementID(requirement *model.Requirements) string {
	if requirement == nil {
		return ""
	}
	return strings.TrimSpace(requirement.Id)
}

func requirementTitle(requirement *model.Requirements) string {
	if requirement == nil {
		return ""
	}
	return strings.TrimSpace(requirement.Title)
}

func normalizeOrderedSkillIDs(skillIDs []string) ([]string, error) {
	result := make([]string, 0, len(skillIDs))
	seen := make(map[string]struct{}, len(skillIDs))
	for _, skillID := range skillIDs {
		skillID = strings.TrimSpace(skillID)
		if skillID == "" {
			return nil, fmt.Errorf("skillIds contains empty value")
		}
		if _, ok := seen[skillID]; ok {
			continue
		}
		seen[skillID] = struct{}{}
		result = append(result, skillID)
	}
	return result, nil
}

func validateVisibleSkillIDs(requested []string, visible map[string]bool) error {
	for _, skillID := range requested {
		if visible == nil || !visible[skillID] {
			return fmt.Errorf("skill %s is not available", skillID)
		}
	}
	return nil
}

type skillUsageEvent struct {
	ID                string
	TaskID            string
	UserID            string
	SkillID           string
	TemplateNodeID    string
	RequirementNodeID string
	WorkItemID        string
}

func buildSkillUsageEvents(taskID, userID, templateNodeID, requirementNodeID, workItemID string, skillIDs []string) []skillUsageEvent {
	if len(skillIDs) == 0 {
		return []skillUsageEvent{}
	}
	events := make([]skillUsageEvent, 0, len(skillIDs))
	for _, skillID := range skillIDs {
		events = append(events, skillUsageEvent{
			ID:                uuid.New().String(),
			TaskID:            taskID,
			UserID:            userID,
			SkillID:           skillID,
			TemplateNodeID:    templateNodeID,
			RequirementNodeID: requirementNodeID,
			WorkItemID:        workItemID,
		})
	}
	return events
}

func (l *LifecycleAPILogic) findTemplateNodeID(templateID, nodeCode string) string {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || strings.TrimSpace(templateID) == "" {
		return ""
	}
	var ids []string
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_nodes rtn").
		Select("rtn.id").
		Joins("JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL").
		Where("rtp.template_id = ? AND rtn.node_code = ? AND rtn.deleted_at IS NULL", templateID, nodeCode).
		Limit(1).
		Pluck("rtn.id", &ids).Error
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func (l *LifecycleAPILogic) recordSkillUsageEvents(taskID, userID, templateNodeID, requirementNodeID, workItemID string, skillIDs []string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	for _, event := range buildSkillUsageEvents(taskID, userID, templateNodeID, requirementNodeID, workItemID, skillIDs) {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(skillUsageEventInsertSQL,
			event.ID,
			event.TaskID,
			event.UserID,
			event.SkillID,
			event.TemplateNodeID,
			event.RequirementNodeID,
			event.WorkItemID,
		).Error; err != nil {
			return err
		}
	}
	return nil
}

const skillUsageEventInsertSQL = `
			INSERT INTO public.skill_usage_events (
				id, task_id, user_id, skill_id, template_node_id, requirement_node_id, work_item_id
			) VALUES (?, ?, ?, ?, NULLIF(?, '')::uuid, ?, NULLIF(?, '')::uuid)
			ON CONFLICT (task_id, skill_id) DO NOTHING`

func normalizeOrderedAgentIDs(agentIDs []string) []string {
	if len(agentIDs) == 0 {
		return nil
	}
	result := make([]string, 0, len(agentIDs))
	seen := make(map[string]struct{}, len(agentIDs))
	for _, agentID := range agentIDs {
		v := strings.TrimSpace(agentID)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		result = append(result, v)
	}
	return result
}

func compactStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
