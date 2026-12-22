package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

type TerminateAndCreateLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewTerminateAndCreateLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TerminateAndCreateLogic {
	return &TerminateAndCreateLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// TerminateAndCreate 终止旧需求并创建关联新需求
func (l *TerminateAndCreateLogic) TerminateAndCreate(oldRequirementID, terminateReason string) (string, string, *types.LifecycleRequirement, error) {
	apiLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	var oldID string
	var newID string
	var newReq *types.LifecycleRequirement
	if err := apiLogic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		txLogic := &TerminateAndCreateLogic{ctx: tx.ctx, svcCtx: tx.svcCtx}
		var err error
		oldID, newID, newReq, err = txLogic.terminateAndCreateInTx(tx, oldRequirementID, terminateReason)
		return err
	}); err != nil {
		return "", "", nil, err
	}
	return oldID, newID, newReq, nil
}

func (l *TerminateAndCreateLogic) terminateAndCreateInTx(apiLogic *LifecycleAPILogic, oldRequirementID, terminateReason string) (string, string, *types.LifecycleRequirement, error) {
	if terminateReason == "" {
		return "", "", nil, fmt.Errorf("terminate_reason_required")
	}
	if utf8.RuneCountInString(terminateReason) > 500 {
		return "", "", nil, fmt.Errorf("terminate_reason_required")
	}

	if apiLogic == nil {
		apiLogic = NewLifecycleAPILogic(l.ctx, l.svcCtx)
	}
	// 加载旧需求
	oldRow, oldExtra, err := apiLogic.loadRequirementRow(oldRequirementID)
	if err != nil {
		return "", "", nil, err
	}

	// 与普通终止/重启使用同一权限边界。
	if err := apiLogic.ensureRequirementLifecyclePermission(oldRow); err != nil {
		if err == ErrPermRequirementTerminate {
			err = ErrPermTerminateCreate
		}
		return "", "", nil, err
	}

	if isRegionalRequirement(oldRow) {
		return "", "", nil, ErrRegionalReplacementDraftRequired
	}

	// 校验旧需求状态（非 DONE/TERMINATED）
	if oldRow.Status == "DONE" || oldRow.Status == "TERMINATED" {
		return "", "", nil, fmt.Errorf("requirement_already_terminated")
	}
	// 复制显式协作关系；Webhook 的范围集合包含发起方，不能用作协作写入源。
	oldBusinessIDs := []string{}
	if l.svcCtx.BusinessLinkRepo != nil {
		oldBusinessIDs, err = l.svcCtx.BusinessLinkRepo.GetRequirementBusinessIDs(l.ctx, oldRow.Id)
		if err != nil {
			return "", "", nil, fmt.Errorf("load requirement_business links: %w", err)
		}
	}
	oldBusinessIDs = normalizeRequirementCollaborationBusinessIDs(oldBusinessIDs, nullableStringOrEmpty(oldRow.LeadBusinessId))
	// 新关联需求属于本次操作人；列表的 created_by 与详情创建人保持一致。
	creatorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", "", nil, err
	}
	creatorName := ""
	if l.svcCtx.UsersModel != nil {
		if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, creatorID); err == nil && user != nil {
			creatorName = user.Username
		}
	}
	projectID := strings.TrimSpace(oldExtra.ProjectID)
	if projectID == "" && oldRow.ProjectId.Valid {
		projectID = strings.TrimSpace(oldRow.ProjectId.String)
	}
	if projectID != "" {
		// Replacement creates a new association; reject before cloning or terminating history.
		if err := apiLogic.validateRequirementProjectAssignment("", strings.TrimSpace(oldRow.ProjectId.String)); err != nil {
			return "", "", nil, err
		}
		project, err := apiLogic.resolveRequirementProjectContext(projectID)
		if err != nil {
			return "", "", nil, err
		}
		if strings.TrimSpace(project.ProjectID) != "" {
			if err := apiLogic.ensureNexusIntegrationForProject(project); err != nil {
				return "", "", nil, fmt.Errorf("initialize nexus integration: %w", err)
			}
		}
	}

	// 获取旧需求的 phase 和节点配置（在 clonePhaseBundle 中使用）

	// 创建新需求、终止旧需求和 webhook outbox 由外层共享事务提交。

	// 1. 创建新需求
	newID := uuid.New().String()
	newPhaseBundle, err := l.clonePhaseBundle(oldRequirementID, newID)
	if err != nil {
		return "", "", nil, err
	}

	newRow := &model.Requirements{
		Id:                   newID,
		ProjectId:            oldRow.ProjectId,
		PmUserId:             oldRow.PmUserId,
		ProposerUserId:       oldRow.ProposerUserId,
		Title:                oldRow.Title,
		Description:          oldRow.Description,
		Priority:             oldRow.Priority,
		Status:               "ACTIVE",
		CurrentPhaseCode:     "START",
		TemplateId:           oldRow.TemplateId,
		TemplateNameSnapshot: oldRow.TemplateNameSnapshot,
		BusinessId:           oldRow.BusinessId,
		LeadBusinessId:       oldRow.LeadBusinessId,
		IsUrgent:             oldRow.IsUrgent,
		RequiresTranslation:  oldRow.RequiresTranslation,
		RequirementType:      oldRow.RequirementType,
		SourceType:           oldRow.SourceType,
		Summary:              oldRow.Summary,
		ParentRequirementId:  sql.NullString{String: oldRequirementID, Valid: true},
		ProposedAt:           sql.NullTime{Time: time.Now(), Valid: true},
		CreatedBy:            nullableStringFromRaw(creatorID),
		UpdatedBy:            nullableStringFromRaw(creatorID),
	}

	newExtra := lifecycleRequirementExtra{
		RegionalInfo:       oldExtra.RegionalInfo,
		ProjectID:          oldExtra.ProjectID,
		BusinessIDs:        append([]string(nil), oldBusinessIDs...),
		ParentBusinessID:   oldExtra.ParentBusinessID,
		ParentBusinessName: oldExtra.ParentBusinessName,
		Members:            oldExtra.Members,
		EnabledRoleKeys:    oldExtra.EnabledRoleKeys,
		Cards:              make(map[string]types.LifecycleCardState),
		CreatorID:          creatorID,
		CreatorName:        creatorName,
	}
	if newExtra.RegionalInfo != nil {
		newRow.InfoReviewSites = append([]string(nil), oldRow.InfoReviewSites...)
	}
	if len(newExtra.EnabledRoleKeys) == 0 {
		newExtra.EnabledRoleKeys = extractRoleKeysFromMembers(newExtra.Members)
	}

	// 重置卡片状态；模板中不生成任务的节点与普通创建路径一样直接完成。
	for cardID := range oldExtra.Cards {
		newExtra.Cards[cardID] = types.LifecycleCardState{
			Status:     types.LifecycleCardStatusPending,
			StatusText: "待开始",
		}
	}
	for _, phase := range newPhaseBundle {
		for _, node := range phase.Nodes {
			if node.SkipTaskGeneration {
				newExtra.Cards[node.NodeCode] = types.LifecycleCardState{
					Status:       types.LifecycleCardStatusDone,
					StatusText:   lifecycleCardStatusText(types.LifecycleCardStatusDone),
					RunCompleted: true,
				}
			}
		}
	}

	normalizedExtra := normalizeLifecycleRequirementExtra(newExtra, false)
	extraText, err := writeExtraBucket(nil, normalizedExtra)
	if err != nil {
		return "", "", nil, err
	}
	newRow.Extra = extraText
	newRow.CurrentPhaseCode = apiLogic.currentPhaseCodeForRequirement(newRow, normalizedExtra.Cards)

	// 插入新需求行
	if _, err := l.svcCtx.RequirementsModel.Insert(l.ctx, newRow); err != nil {
		return "", "", nil, err
	}
	if l.svcCtx.BusinessLinkRepo != nil {
		if err := l.svcCtx.BusinessLinkRepo.ReplaceRequirementBusinesses(l.ctx, newID, oldBusinessIDs); err != nil {
			return "", "", nil, fmt.Errorf("copy requirement_business links: %w", err)
		}
	}
	// 旧表已经决定发起、主导和协作。再用当前事务把这三个角色镜像到新表。
	if apiLogic.svcCtx != nil && apiLogic.svcCtx.DefaultDB != nil {
		if err := apiLogic.replaceRequirementBusinessLines(newID, nullableStringOrEmpty(newRow.BusinessId), nullableStringOrEmpty(newRow.LeadBusinessId), oldBusinessIDs); err != nil {
			return "", "", nil, err
		}
	}

	pmFromSync, err := apiLogic.syncRequirementParticipants(newID, normalizedExtra.Members, normalizedExtra.CreatorID)
	if err != nil {
		return "", "", nil, err
	}
	if pmFromSync != "" && (!newRow.PmUserId.Valid || strings.TrimSpace(newRow.PmUserId.String) == "") {
		newRow.PmUserId = sql.NullString{String: pmFromSync, Valid: true}
		if err := l.svcCtx.RequirementsModel.Update(l.ctx, newRow); err != nil {
			return "", "", nil, err
		}
	}

	// 插入新需求的 phase 和节点
	if err := l.insertPhaseBundle(newID, newPhaseBundle); err != nil {
		return "", "", nil, err
	}
	apiLogic.alignNodesWithEnabledRolesOnCreate(newRow, normalizedExtra.EnabledRoleKeys)
	if _, err := apiLogic.autoCreateWorkItems(newID, normalizedExtra.Members); err != nil {
		return "", "", nil, fmt.Errorf("create replacement requirement tasks: %w", err)
	}
	// This path is also a requirement-creation entry. Reuse the source
	// requirement's product template identity and create the same two
	// system-managed review work items as the regular creation API.
	template, err := apiLogic.loadRequirementTemplateForRow(oldRow)
	if err != nil {
		return "", "", nil, err
	}
	if template != nil {
		if err := apiLogic.ensureRequirementReviewWorkItemsInTx(newID, normalizedExtra.CreatorID, template); err != nil {
			return "", "", nil, err
		}
	}
	if err := apiLogic.triggerInitialRequirementReviewInTx(newID, normalizedExtra.CreatorID); err != nil {
		return "", "", nil, err
	}
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, newID)

	// 2. 终止旧需求
	oldRow.Status = "TERMINATED"
	oldRow.TerminatedAt = sql.NullTime{Time: time.Now(), Valid: true}
	oldRow.TerminateReason = sql.NullString{String: terminateReason, Valid: true}
	oldRow.UpdatedAt = time.Now()

	if err := l.svcCtx.RequirementsModel.Update(l.ctx, oldRow); err != nil {
		return "", "", nil, err
	}
	if err := apiLogic.supersedeRequirementReviewsAfterCommit(oldRequirementID); err != nil {
		return "", "", nil, err
	}
	if err := enqueueRequirementTerminatedActivityEvent(l.ctx, l.svcCtx, oldRow); err != nil {
		return "", "", nil, err
	}
	if err := enqueueRequirementCreatedActivityEvent(l.ctx, l.svcCtx, newRow); err != nil {
		return "", "", nil, err
	}
	if err := enqueueRequirementRelationLinkedEvents(l.ctx, l.svcCtx, oldRequirementID, oldRow.Title, newID, newRow.Title); err != nil {
		return "", "", nil, err
	}
	oldSnapshot, err := apiLogic.buildRequirementFromID(oldRequirementID)
	if err == nil && oldSnapshot != nil {
		apiLogic.publishRequirementWebhookEventAfterCommitAsync(*oldSnapshot, "requirement.status_changed")
	}
	apiLogic.publishRequirementRelationWebhookEventAfterCommitAsync(newRow, oldRow, "replaces", "active")

	// 3. 构建新需求的返回对象
	newReq, err := apiLogic.buildRequirementFromID(newID)
	if err != nil {
		// 如果构建失败，不影响已执行的操作
		newReq = &types.LifecycleRequirement{
			ID:                  newID,
			Title:               newRow.Title,
			Status:              types.LifecycleRequirementStatus(newRow.Status),
			CreatorID:           creatorID,
			CreatorName:         creatorName,
			BusinessID:          nullableStringOrEmpty(newRow.BusinessId),
			BusinessIDs:         append([]string(nil), oldBusinessIDs...),
			RequiresTranslation: newRow.RequiresTranslation,
		}
	}
	apiLogic.publishRequirementWebhookEventAfterCommitAsync(*newReq, "requirement.created")
	createdNodes, _ := apiLogic.loadRequirementNodesForWebhook(newID)
	apiLogic.publishRequirementNodesWebhookEventsAfterCommitAsync(newRow, createdNodes, "node.created")

	return oldRequirementID, newID, newReq, nil
}

func marshalExtra(extra lifecycleRequirementExtra) (string, error) {
	data, err := json.Marshal(extra)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (l *TerminateAndCreateLogic) clonePhaseBundle(requirementID, newRequirementID string) ([]lifecyclePhaseWithNodes, error) {
	allPhases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}

	phaseIDs := make([]string, len(allPhases))
	for i, p := range allPhases {
		phaseIDs[i] = p.Id
	}

	allNodes, err := l.svcCtx.RequirementNodesModel.FindByPhases(l.ctx, phaseIDs)
	if err != nil {
		return nil, err
	}

	// 构建 phase -> nodes 映射
	phaseNodeMap := make(map[string][]*model.RequirementNodes)
	for _, node := range allNodes {
		phaseNodeMap[node.RequirementPhaseId] = append(phaseNodeMap[node.RequirementPhaseId], node)
	}

	var bundle []lifecyclePhaseWithNodes
	for _, phase := range allPhases {
		bundle = append(bundle, lifecyclePhaseWithNodes{
			Phase: phase,
			Nodes: phaseNodeMap[phase.Id],
		})
	}
	return bundle, nil
}

func (l *TerminateAndCreateLogic) insertPhaseBundle(requirementID string, bundle []lifecyclePhaseWithNodes) error {
	now := time.Now()
	for _, item := range bundle {
		newPhaseID := uuid.New().String()

		// 插入 phase
		newPhase := &model.RequirementPhases{
			Id:              newPhaseID,
			RequirementId:   requirementID,
			PhaseCode:       item.Phase.PhaseCode,
			PhaseName:       item.Phase.PhaseName,
			PhaseOrder:      item.Phase.PhaseOrder,
			Status:          "PENDING",
			ProgressPercent: 0,
			Extra:           "{}",
		}
		if item.Phase.PhaseOrder == 1 {
			newPhase.Status = "ACTIVE"
		}
		if _, err := l.svcCtx.RequirementPhasesModel.Insert(l.ctx, newPhase); err != nil {
			return err
		}

		// 插入节点：无需生成任务的模板节点在创建时直接完成。
		for _, node := range item.Nodes {
			extra := node.Extra
			if extra == "" {
				extra = "{}"
			}
			inputContext := node.InputContext
			if inputContext == "" {
				inputContext = "{}"
			}
			outputSummary := node.OutputSummary
			if outputSummary == "" {
				outputSummary = "{}"
			}
			newNode := &model.RequirementNodes{
				Id:                 uuid.New().String(),
				RequirementId:      requirementID,
				RequirementPhaseId: newPhaseID,
				RoleId:             node.RoleId,
				AssigneeUserId:     node.AssigneeUserId,
				SkillId:            node.SkillId,
				NodeCode:           node.NodeCode,
				Title:              node.Title,
				Description:        node.Description,
				NodeType:           node.NodeType,
				Status:             "pending",
				SortOrder:          node.SortOrder,
				CanSkip:            node.CanSkip,
				SkipTaskGeneration: node.SkipTaskGeneration,
				DefaultTaskRules:   node.DefaultTaskRules,
				PromptTemplate:     node.PromptTemplate,
				InputContext:       inputContext,
				OutputSummary:      outputSummary,
				PlannedStartAt:     node.PlannedStartAt,
				PlannedEndAt:       node.PlannedEndAt,
				EstimateDays:       node.EstimateDays,
				Extra:              extra,
				RollbackMarkType:   sql.NullString{},
				CreatedAt:          now,
				UpdatedAt:          now,
			}
			if node.SkipTaskGeneration {
				newNode.Status = string(types.LifecycleCardStatusDone)
				ensureRequirementNodeLifecycleTimes(newNode, newNode.Status, now)
			}
			if _, err := l.svcCtx.RequirementNodesModel.Insert(l.ctx, newNode); err != nil {
				return err
			}
		}
	}
	return nil
}

type lifecyclePhaseWithNodes struct {
	Phase *model.RequirementPhases
	Nodes []*model.RequirementNodes
}
