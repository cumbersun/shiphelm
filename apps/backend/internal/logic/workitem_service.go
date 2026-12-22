package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// WorkItemService 工作项服务
type WorkItemService struct {
	ctx                   context.Context
	svcCtx                *svc.ServiceContext
	afterCommit           *[]func(*LifecycleAPILogic)
	webhookInTransaction  bool
	enforceMutationGuards bool
	// Type switches only close nodes after migrating their entire task set.
	completionOnly bool
}

var (
	ErrWorkItemMutationForbidden      = fmt.Errorf("您没有权限修改此工作项，仅超级管理员、空间管理员或工作项负责人可操作")
	ErrWorkItemMutationConflict       = fmt.Errorf("工作项已被其他操作更新，请刷新后重试")
	ErrWorkItemMutationInvalidVersion = fmt.Errorf("工作项版本格式无效")
	ErrWorkItemWorkflowCompletion     = fmt.Errorf("请在 Workflow 中确认最后一步")
	ErrWorkItemWorkflowReopen         = fmt.Errorf("请在 Workflow 中重新处理节点后再修改任务状态")
	ErrWorkItemFollowupNotCurrent     = fmt.Errorf("请先完成进行中节点之前的流程")
	ErrWorkItemFollowupForbidden      = fmt.Errorf("仅任务经办人或系统管理员可完成「执行跟进」")
	ErrWorkItemFollowupUnassigned     = fmt.Errorf("未分配负责人")
	ErrWorkItemRequirementCompleted   = fmt.Errorf("需求已完成，不允许修改已完成的任务状态")
	ErrWorkItemRequirementNotFound    = fmt.Errorf("requirement not found")
	// 与 work_items.title VARCHAR(255) 对齐，按字符计（中文与 ASCII 同等）。
	ErrWorkItemTitleTooLong = fmt.Errorf("标题不能超过 255 个字符")
)

const workItemTitleMaxRunes = 255

// workItemListCache holds request-scoped preloaded data for list enrichment.
// It is used only to reduce repetitive SQL in List while preserving behavior.
type workItemListCache struct {
	requirementsByID map[string]*model.Requirements
	nodesByID        map[string]*model.RequirementNodes
	rolesByID        map[string]*model.Roles
	usersByID        map[string]*model.Users

	artifactsByWorkItemID map[string][]*model.TaskArtifact

	phasesByID             map[string]*model.RequirementPhases
	phasesByRequirementID  map[string][]*model.RequirementPhases
	phasesByRequirementSet map[string]bool

	nodesByPhaseID  map[string][]*model.RequirementNodes
	nodesByPhaseSet map[string]bool
}

func NewWorkItemService(ctx context.Context, svcCtx *svc.ServiceContext) *WorkItemService {
	return &WorkItemService{
		ctx:    bindActivityOperation(ctx),
		svcCtx: svcCtx,
	}
}

// insertWorkItemWithCreatedWebhookEvent is the shared insert path for
// secondary WorkItem creators (for example bug and migration flows). It
// commits the source row and work_item.created outbox record together.
func insertWorkItemWithCreatedWebhookEvent(ctx context.Context, svcCtx *svc.ServiceContext, wi *model.WorkItems, webhookCtx workItemWebhookContext) error {
	if svcCtx == nil || wi == nil {
		return fmt.Errorf("work item transaction is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = bindActivityOperation(ctx)
	if wi.CreatedAt.IsZero() {
		wi.CreatedAt = time.Now()
	}
	if wi.UpdatedAt.IsZero() {
		wi.UpdatedAt = wi.CreatedAt
	}
	lifecycle := NewLifecycleAPILogic(ctx, svcCtx)
	return lifecycle.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if tx == nil || tx.svcCtx == nil || tx.svcCtx.WorkItemsModel == nil {
			return fmt.Errorf("work item transaction is not configured")
		}
		if _, err := tx.svcCtx.WorkItemsModel.Insert(tx.ctx, wi); err != nil {
			return err
		}
		if err := publishWorkItemWebhookEvent(tx.ctx, tx.svcCtx, wi, webhookCtx); err != nil {
			return fmt.Errorf("failed to queue work_item.created for %s: %w", wi.Id, err)
		}
		return nil
	})
}

// validateUserID 校验 user_id 是否为合法 UUID 且存在于 users 表
func (s *WorkItemService) validateUserID(input string) error {
	input = strings.TrimSpace(input)
	if input == "" {
		return fmt.Errorf("user_id is empty")
	}
	if _, err := uuid.Parse(input); err != nil {
		return fmt.Errorf("user_id is not a valid UUID: %s", input)
	}
	if s.svcCtx.UsersModel == nil {
		return fmt.Errorf("users model not available")
	}
	if _, err := s.svcCtx.UsersModel.FindOne(s.ctx, input); err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("user not found: %s", input)
		}
		return err
	}
	return nil
}

func (s *WorkItemService) errIfOwningRequirementNotMutable(requirementID string, regionalCheck ...func(*model.Requirements) error) error {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" || s == nil || s.svcCtx == nil || s.svcCtx.RequirementsModel == nil {
		return nil
	}
	row, err := s.svcCtx.RequirementsModel.FindOne(s.ctx, requirementID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return fmt.Errorf("requirement not found")
		}
		return err
	}
	if row == nil || row.DeletedAt.Valid {
		return fmt.Errorf("requirement not found")
	}
	if len(regionalCheck) > 0 && isRegionalRequirement(row) && s.svcCtx.DefaultDB != nil {
		row, err = findRequirementForUpdate(s.ctx, s.svcCtx, requirementID)
		if err != nil {
			return err
		}
		if err := errIfRequirementNotMutable(row.Status); err != nil {
			return err
		}
		return regionalCheck[0](row)
	}
	return errIfRequirementNotMutable(row.Status)
}

// Serialize ordinary task mutations with template switches before changing any
// work-item rows. Always acquire requirement -> work item -> node in that order.
func (s *WorkItemService) lockRequirementForTaskMutation(requirementID, itemType string) error {
	if itemType == "bug" || s.svcCtx.DefaultDB == nil || (s.afterCommit == nil && !s.webhookInTransaction) {
		return nil
	}
	id, err := uuid.Parse(requirementID)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`SELECT id FROM requirements WHERE id = ? AND deleted_at IS NULL FOR UPDATE`, requirementID).Error
}

// Create 创建工作项
func (s *WorkItemService) Create(req *types.CreateWorkItemRequest) (*types.WorkItemResponse, error) {
	if s == nil || s.svcCtx == nil {
		return nil, fmt.Errorf("work item service is not configured")
	}
	var wi *model.WorkItems
	var roleID string
	lifecycle := NewLifecycleAPILogic(s.ctx, s.svcCtx)
	if err := lifecycle.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if tx == nil || tx.svcCtx == nil {
			return fmt.Errorf("work item transaction is not configured")
		}
		transactionService := NewWorkItemService(tx.ctx, tx.svcCtx)
		transactionService.webhookInTransaction = true
		var err error
		wi, roleID, err = transactionService.createRow(req, true)
		return err
	}); err != nil {
		return nil, err
	}
	return s.toResponse(wi, roleID, req.RequirementId)
}

// createRow runs the canonical WorkItemService create mutation and returns the
// transaction-bound row so Agent callers can extend existing JSON fields before commit.
// requireAssignee=false 跳过"必须选经办人"校验，供 Agent/MCP 自动化建单场景使用（与
// BugLogic.Create 同一次拍板，2026-08-14）——人工前端表单调用处固定传 true，行为不变。
func (s *WorkItemService) createRow(req *types.CreateWorkItemRequest, requireAssignee bool) (*model.WorkItems, string, error) {
	if strings.EqualFold(strings.TrimSpace(req.WorkItemType), review.WorkItemTypeReview) {
		return nil, "", fmt.Errorf("review work items are system-managed and cannot be created manually")
	}
	// bug 类型 work_item 不关联需求节点，跳过校验
	if req.WorkItemType != "bug" {
		if req.RequirementId == "" || req.RequirementNodeId == "" {
			return nil, "", fmt.Errorf("requirement_id and requirement_node_id are required")
		}
	}
	if requireAssignee && req.AssigneeUserId == "" {
		return nil, "", fmt.Errorf("assignee_user_id is required")
	}
	if err := validateWorkItemTitle(req.Title); err != nil {
		return nil, "", err
	}
	if err := s.lockRequirementForTaskMutation(req.RequirementId, req.WorkItemType); err != nil {
		return nil, "", err
	}
	if err := s.errIfOwningRequirementNotMutable(req.RequirementId, func(row *model.Requirements) error {
		node, err := s.validateRegionalTaskNode(row, req.RequirementNodeId, req.Status != "" && req.Status != "pending")
		if err != nil {
			return err
		}
		if node.Status == "done" {
			return fmt.Errorf("%w：已完成节点不能新增任务", ErrRegionalTaskRule)
		}
		if regionalSingleDateNode(node.NodeCode) {
			if req.EstimateDays != nil {
				return fmt.Errorf("%w: 此节点不估时", ErrRegionalTaskRule)
			}
			if req.PlannedStartAt != "" && req.PlannedEndAt != "" && !sameRegionalScheduleDay(req.PlannedStartAt, req.PlannedEndAt) {
				return fmt.Errorf("%w: 此节点只支持单日排期", ErrRegionalTaskRule)
			}
			if req.PlannedStartAt == "" {
				req.PlannedStartAt = req.PlannedEndAt
			}
			if req.PlannedEndAt == "" {
				req.PlannedEndAt = req.PlannedStartAt
			}
		}
		return nil
	}); err != nil {
		return nil, "", err
	}

	// 校验 assignee_user_id 是否为合法 UUID 且存在于 users 表（未提供时跳过，建成未分配状态）
	if req.AssigneeUserId != "" {
		if err := s.validateUserID(req.AssigneeUserId); err != nil {
			return nil, "", fmt.Errorf("invalid assignee_user_id: %w", err)
		}
	}

	roleID := ""
	nodeTitle := ""
	var creationNode *model.RequirementNodes
	if req.WorkItemType != "bug" {
		node, nodeErr := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, req.RequirementNodeId)
		if nodeErr != nil || node == nil || node.DeletedAt.Valid {
			return nil, "", fmt.Errorf("requirement node not found")
		}
		roleID = node.RoleId
		nodeTitle = node.Title
		creationNode = node
	}

	now := time.Now()
	wi := &model.WorkItems{
		Id:                uuid.New().String(),
		RequirementId:     req.RequirementId,
		RequirementNodeId: req.RequirementNodeId,
		WorkItemType:      req.WorkItemType,
		Title:             req.Title,
		Description:       req.Description,
		AssigneeUserId:    sql.NullString{String: req.AssigneeUserId, Valid: req.AssigneeUserId != ""},
		Status:            req.Status,
		Extra:             "{}",
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	// 默认值
	if wi.WorkItemType == "" {
		wi.WorkItemType = "requirement"
	}
	if err := applyManualWorkItemType(wi, creationNode); err != nil {
		return nil, "", err
	}
	workflowRule := templaterules.Rule{}
	if wi.WorkItemType == "requirement" {
		var err error
		workflowRule, err = manualTaskWorkflowRule(creationNode)
		if err != nil {
			return nil, "", err
		}
		if workflowRule.WorkflowPublicationID != "" {
			if strings.EqualFold(strings.TrimSpace(wi.Status), "completed") {
				return nil, "", fmt.Errorf("带 Workflow 的任务需要先完成流程，不能直接创建为已完成")
			}
			metadata, err := json.Marshal(map[string]string{manualWorkflowRuleKey: workflowRule.RuleKey})
			if err != nil {
				return nil, "", err
			}
			wi.Extra = string(metadata)
		}
	}
	if err := applyWorkItemReviewResultPatch(wi, &types.PatchWorkItemRequest{ReviewResult: req.ReviewResult}); err != nil {
		return nil, "", err
	}
	if wi.Status == "" {
		wi.Status = "pending"
	}
	if strings.EqualFold(wi.Status, "in_progress") {
		wi.StartedAt = sql.NullTime{Time: now, Valid: true}
	} else if strings.EqualFold(wi.Status, "completed") {
		wi.StartedAt = sql.NullTime{Time: now, Valid: true}
		wi.CompletedAt = sql.NullTime{Time: now, Valid: true}
	}

	if req.PlannedStartAt != "" {
		if t, err := types.ParseTimeISO(req.PlannedStartAt); err == nil && !t.IsZero() {
			wi.PlannedStartAt = sql.NullTime{Time: t, Valid: true}
		}
	}
	if req.PlannedEndAt != "" {
		if t, err := types.ParseTimeISO(req.PlannedEndAt); err == nil && !t.IsZero() {
			wi.PlannedEndAt = sql.NullTime{Time: t, Valid: true}
		}
	}
	if req.EstimateDays != nil {
		wi.EstimateDays = sql.NullString{String: fmt.Sprintf("%.1f", *req.EstimateDays), Valid: true}
	}
	if err := applyWorkItemReleaseTagOnCreate(s.ctx, s.svcCtx, wi, nodeTitle, req); err != nil {
		return nil, "", err
	}

	_, err := s.svcCtx.WorkItemsModel.Insert(s.ctx, wi)
	if err != nil {
		return nil, "", fmt.Errorf("failed to create work item: %w", err)
	}
	if err := NewLifecycleAPILogic(s.ctx, s.svcCtx).associateTaskWorkflow(wi.Id, workflowRule); err != nil {
		return nil, "", err
	}
	qualityReviewItem, err := s.ensureQualityReviewWorkItemForSourceInTx(wi)
	if err != nil {
		return nil, "", err
	}
	if qualityReviewItem != nil && strings.EqualFold(wi.Status, "completed") {
		sourceID := wi.Id
		actorID := s.getCurrentUserID()
		run := func(committed *LifecycleAPILogic) {
			if committed != nil {
				TriggerQualityReviewSourceAfterCommit(committed.svcCtx, sourceID, actorID, "")
			}
		}
		if s.afterCommit != nil {
			*s.afterCommit = append(*s.afterCommit, run)
		} else {
			run(NewLifecycleAPILogic(s.ctx, s.svcCtx))
		}
	}
	if err := s.publishWorkItemWebhookEvent(wi, s.workItemWebhookContext("work_item.created", wi)); err != nil {
		return nil, "", fmt.Errorf("failed to queue work_item.created webhook event: %w", err)
	}
	publishWorkItemWebhookEventAsync(s.ctx, s.svcCtx, wi, s.workItemWebhookContext("work_item.created", wi))
	if err := enqueueWorkItemCreatedActivityEvent(s.ctx, s.svcCtx, wi); err != nil {
		return nil, "", fmt.Errorf("failed to queue task_created activity event: %w", err)
	}
	if err := s.enqueueTaskProgressPatch(wi, []string{"STATUS"}); err != nil {
		return nil, "", fmt.Errorf("failed to queue initial TaskProgress calculation: %w", err)
	}

	// 线2：任务创建 → 同步需求成员（3→4）
	if req.RequirementId != "" {
		if err := syncMembersFromTasksDirect(s.svcCtx, s.ctx, req.RequirementId); err != nil {
			return nil, "", err
		}
		s.syncRequirementReleasedDate(wi)
	}
	return wi, roleID, nil
}

// Get 获取工作项详情
func (s *WorkItemService) Get(id string) (*types.WorkItemResponse, error) {
	wi, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		return nil, err
	}

	roleID := ""
	if wi.WorkItemType != "bug" && wi.RequirementNodeId != "" {
		node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
		if err == nil {
			roleID = node.RoleId
		}
	}

	return s.toResponse(wi, roleID, wi.RequirementId)
}

// List 工作项列表
func (s *WorkItemService) List(req *types.ListWorkItemsRequest) (*types.ListWorkItemsResponse, error) {
	if req.RequirementId != "" && s.svcCtx.RequirementsModel != nil {
		parent, err := s.svcCtx.RequirementsModel.FindOne(s.ctx, req.RequirementId)
		if model.IsNotFound(err) || (err == nil && (parent == nil || parent.DeletedAt.Valid)) {
			return nil, ErrWorkItemRequirementNotFound
		}
		if err != nil {
			return nil, err
		}
	}
	filter := model.WorkItemsFilter{
		RequirementID:     req.RequirementId,
		RequirementNodeID: req.RequirementNodeId,
		WorkItemType:      req.WorkItemType,
		AssigneeUserID:    req.AssigneeUserId,
		Status:            req.Status,
		Title:             req.Title,
		SortBy:            req.SortBy,
		SortOrder:         req.SortOrder,
	}

	// 通过 bug_id 解析关联的 work_item ID 列表
	if req.BugId != "" && s.svcCtx.BugWorkItemsModel != nil {
		wiIDs, err := s.svcCtx.BugWorkItemsModel.FindWorkItemIDs(s.ctx, req.BugId)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve bug work items: %w", err)
		}
		if len(wiIDs) == 0 {
			// bug 下没有 work_item，直接返回空
			return &types.ListWorkItemsResponse{Items: []*types.WorkItemListItem{}, Total: 0, Offset: req.Offset, Limit: req.Limit}, nil
		}
		filter.WorkItemIds = wiIDs
	}

	if req.Mine {
		userID := s.getCurrentUserID()
		if userID == "" {
			return nil, fmt.Errorf("user not authenticated")
		}
		filter.AssigneeUserID = userID

		// 过滤掉节点角色不在需求成员角色中的工作项（仅 mine=true 且未指定节点时生效）
		if req.RequirementNodeId == "" && s.svcCtx.RequirementsModel != nil && s.svcCtx.RolesModel != nil {
			// 确定要解析的需求ID：如果指定了 requirementId 就用它，否则需要查所有关联需求
			reqID := req.RequirementId
			if reqID != "" {
				roleIDs := resolveRequirementMemberRoleIDs(s.ctx, s.svcCtx, reqID)
				if len(roleIDs) > 0 {
					filter.ValidNodeRoleIDs = roleIDs
				}
			}
		}
	}

	offset := req.Offset
	limit := req.Limit
	if limit <= 0 || limit > 500 {
		limit = 20
	}

	items, err := s.svcCtx.WorkItemsModel.FindList(s.ctx, filter, offset, limit)
	if err != nil {
		return nil, err
	}

	total, err := s.svcCtx.WorkItemsModel.Count(s.ctx, filter)
	if err != nil {
		return nil, err
	}

	listCache, cacheErr := s.buildWorkItemListCache(items)
	if cacheErr != nil {
		// Keep original behavior when preloading fails: continue with per-item queries.
		logx.WithContext(s.ctx).Errorf("build work-item list cache failed: %v", cacheErr)
	}

	result := make([]*types.WorkItemListItem, 0, len(items))
	for _, wi := range items {
		item, err := s.toListItem(wi, listCache)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}

	return &types.ListWorkItemsResponse{
		Items:  result,
		Total:  total,
		Offset: offset,
		Limit:  limit,
	}, nil
}

// Patch 更新工作项
func (s *WorkItemService) Patch(id string, req *types.PatchWorkItemRequest) (*types.WorkItemResponse, error) {
	if s == nil || s.svcCtx == nil {
		return nil, fmt.Errorf("work item service is not configured")
	}
	var wi *model.WorkItems
	lifecycle := NewLifecycleAPILogic(s.ctx, s.svcCtx)
	if err := lifecycle.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if tx == nil || tx.svcCtx == nil {
			return fmt.Errorf("work item transaction is not configured")
		}
		transactionService := NewWorkItemService(tx.ctx, tx.svcCtx)
		transactionService.afterCommit = tx.afterCommit
		transactionService.webhookInTransaction = true
		transactionService.enforceMutationGuards = true
		directQuickTest, err := transactionService.prepareQuickAcceptanceWorkflowCompletion(id, req)
		if err != nil {
			return err
		}
		wi, err = transactionService.patchRow(id, req)
		if err == nil && directQuickTest {
			err = transactionService.closeQuickAcceptanceWorkflowInstances(id)
		}
		return err
	}); err != nil {
		return nil, err
	}
	roleID := ""
	if wi.WorkItemType != "bug" && wi.RequirementNodeId != "" {
		node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
		if err == nil {
			roleID = node.RoleId
		}
	}
	return s.toResponse(wi, roleID, wi.RequirementId)
}

func canPatchUnfinishedTaskStatus(wi *model.WorkItems, req *types.PatchWorkItemRequest) bool {
	if wi.WorkItemType == review.WorkItemTypeReview || wi.WorkItemType == "bug" ||
		(wi.Status != "pending" && wi.Status != "in_progress") || req.Status == nil ||
		req.Title != nil || req.Description != nil || req.AssigneeUserId != nil || req.EstimateDays.Set ||
		req.PlannedStartAt.Set || req.PlannedEndAt.Set || req.ReleaseTag.Set || req.ReviewResult.Set {
		return false
	}
	switch *req.Status {
	case "pending", "in_progress", "completed":
		return true
	default:
		return false
	}
}

// patchRow runs the canonical WorkItemService patch mutation and returns the
// transaction-bound row for Agent JSON merging and audit result generation.
func (s *WorkItemService) patchRow(id string, req *types.PatchWorkItemRequest) (*model.WorkItems, error) {
	if err := s.lockWorkItemRequirement(id); err != nil {
		return nil, err
	}
	var bugBefore *taskprogress.BugSnapshot
	if req.AssigneeUserId != nil {
		var err error
		bugBefore, err = s.captureBugProgress(id)
		if err != nil {
			return nil, err
		}
	}
	wi, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		return nil, err
	}
	if wi.DeletedAt.Valid {
		return nil, fmt.Errorf("work item not found")
	}
	sourceRequirementID := wi.RequirementId
	if parsed, parseErr := uuid.Parse(sourceRequirementID); s.svcCtx.DefaultDB != nil && parseErr == nil && parsed != uuid.Nil {
		wi, err = s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(strings.TrimSpace(wi.RequirementId), strings.TrimSpace(sourceRequirementID)) {
			return nil, ErrWorkItemMutationConflict
		}
		if wi.DeletedAt.Valid {
			return nil, fmt.Errorf("work item not found")
		}
	}
	if isManualFollowupTask(wi) {
		row, err := findRequirementForUpdate(s.ctx, s.svcCtx, wi.RequirementId)
		if err != nil {
			return nil, err
		}
		wi, err = s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
		if err != nil {
			return nil, err
		}
		if wi.DeletedAt.Valid {
			return nil, fmt.Errorf("执行跟进已随研发流程恢复而收起")
		}
		if req.AssigneeUserId != nil && *req.AssigneeUserId != nullableString(wi.AssigneeUserId) {
			return nil, fmt.Errorf("执行跟进任务由需求的首位 PD 负责，请在参与人中调整")
		}
		if req.Status != nil && *req.Status == "completed" && wi.Status != "completed" {
			if !wi.AssigneeUserId.Valid {
				return nil, ErrWorkItemFollowupUnassigned
			}
			if s.getCurrentUserID() != wi.AssigneeUserId.String && !IsSystemAdminFromCtx(s.ctx) {
				return nil, ErrWorkItemFollowupForbidden
			}
			if row.CurrentVisibleNodeId.String != wi.RequirementNodeId {
				return nil, ErrWorkItemFollowupNotCurrent
			}
		}
	}
	finishingCompletedRequirementTask := false
	regionalTask := false
	if err := s.errIfOwningRequirementNotMutable(wi.RequirementId, func(row *model.Requirements) error {
		if wi.WorkItemType == "bug" {
			return nil
		}
		regionalTask = true
		if req.Status != nil || req.Title != nil || req.AssigneeUserId != nil || req.PlannedStartAt.Set || req.PlannedEndAt.Set || req.EstimateDays.Set {
			refreshed, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, wi.Id)
			if err != nil {
				return err
			}
			if refreshed.RequirementId != wi.RequirementId || refreshed.RequirementNodeId != wi.RequirementNodeId {
				return ErrWorkItemMutationConflict
			}
			wi = refreshed
		}
		cancellingCompletion := req.Status != nil && wi.Status == "completed" && (*req.Status == "pending" || *req.Status == "in_progress")
		advancing := req.Status != nil && strings.TrimSpace(*req.Status) != wi.Status && !cancellingCompletion
		node, err := s.validateRegionalTaskNode(row, wi.RequirementNodeId, advancing)
		if err != nil {
			return err
		}
		if cancellingCompletion && (!row.CurrentVisibleNodeId.Valid || row.CurrentVisibleNodeId.String != node.Id) {
			if err := s.validateRegionalTaskReopen(row, node); err != nil {
				return err
			}
		}
		if regionalSingleDateNode(node.NodeCode) {
			if err := normalizeRegionalTaskSchedule(req); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		if !errors.Is(err, ErrRequirementCompleted) || !canPatchUnfinishedTaskStatus(wi, req) {
			return nil, err
		}
		finishingCompletedRequirementTask = true
	}
	if s.enforceMutationGuards {
		// 禁止打开，否则非管理员无法更新work-item
		//if err := validateWorkItemMutationPermission(IsAdminFromCtx(s.ctx), strings.TrimSpace(s.getCurrentUserID()), wi); err != nil {
		//	return nil, err
		//}
		if req.ExpectedUpdatedAt != nil {
			if err := validateExpectedWorkItemVersion(wi.UpdatedAt, *req.ExpectedUpdatedAt); err != nil {
				return nil, err
			}
		}
	}
	if wi.WorkItemType == review.WorkItemTypeReview && reviewWorkItemHasRestrictedPatch(req) {
		return nil, fmt.Errorf("review work items are system-managed; this field cannot be changed")
	}
	if wi.WorkItemType == review.WorkItemTypeReview && req.AssigneeUserId != nil {
		if meta := workItemReviewView(wi); meta != nil && meta.ReviewType == review.TypeRequirementQuality {
			return nil, fmt.Errorf("quality review assignee is synchronized from its source work item")
		}
	}
	if req.Status != nil {
		if err := s.checkWorkflowTaskStatusChange(wi, *req.Status); err != nil {
			return nil, err
		}
	}
	before := *wi
	prevStatus := strings.TrimSpace(wi.Status)
	if req.Title != nil {
		if err := validateWorkItemTitle(*req.Title); err != nil {
			return nil, err
		}
		wi.Title = *req.Title
	}
	if req.Description != nil {
		wi.Description = *req.Description
	}
	if req.Status != nil {
		if strings.EqualFold(strings.TrimSpace(*req.Status), "completed") && !strings.EqualFold(prevStatus, "completed") {
			if err := ensureAcceptanceWorkItemCanComplete(s.ctx, s.svcCtx, wi.Id); err != nil {
				return nil, err
			}
		}
		// 需求已完成时，不允许将已完成的任务改为其他状态
		if strings.EqualFold(strings.TrimSpace(wi.Status), "completed") && !strings.EqualFold(strings.TrimSpace(*req.Status), "completed") {
			if s.svcCtx.DefaultDB != nil {
				var reqStatus string
				err := s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`
					SELECT status FROM requirements WHERE id = (SELECT requirement_id::uuid FROM work_items WHERE id = $1)
				`, id).Scan(&reqStatus).Error
				if err == nil && strings.EqualFold(strings.TrimSpace(reqStatus), "DONE") {
					return nil, ErrWorkItemRequirementCompleted
				}
			}
		}
		wi.Status = *req.Status
		// 自动设置时间戳
		now := time.Now()
		switch *req.Status {
		case "in_progress":
			if !wi.StartedAt.Valid {
				wi.StartedAt = sql.NullTime{Time: now, Valid: true}
			}
			wi.CompletedAt = sql.NullTime{Valid: false}
		case "completed":
			if !strings.EqualFold(prevStatus, "completed") {
				wi.CompletedAt = sql.NullTime{Time: now, Valid: true}
			}
		default:
			wi.CompletedAt = sql.NullTime{Valid: false}
		}
	}
	if err := s.applySecurityAcceptanceCompletion(wi, req); err != nil {
		return nil, err
	}
	if req.AssigneeUserId != nil {
		if err := s.validateUserID(*req.AssigneeUserId); err != nil {
			return nil, fmt.Errorf("invalid assignee_user_id: %w", err)
		}
		wi.AssigneeUserId = sql.NullString{String: *req.AssigneeUserId, Valid: *req.AssigneeUserId != ""}
	}
	if req.PlannedStartAt.Set {
		if req.PlannedStartAt.Null || req.PlannedStartAt.Value == "" {
			wi.PlannedStartAt = sql.NullTime{Valid: false}
		} else if t, err := types.ParseTimeISO(req.PlannedStartAt.Value); err == nil {
			wi.PlannedStartAt = sql.NullTime{Time: t, Valid: true}
		} else {
			return nil, fmt.Errorf("invalid planned_start_at format: %s", req.PlannedStartAt.Value)
		}
	}
	if req.PlannedEndAt.Set {
		if req.PlannedEndAt.Null || req.PlannedEndAt.Value == "" {
			wi.PlannedEndAt = sql.NullTime{Valid: false}
		} else if t, err := types.ParseTimeISO(req.PlannedEndAt.Value); err == nil {
			wi.PlannedEndAt = sql.NullTime{Time: t, Valid: true}
		} else {
			return nil, fmt.Errorf("invalid planned_end_at format: %s", req.PlannedEndAt.Value)
		}
	}
	if req.EstimateDays.Set {
		if req.EstimateDays.Null {
			wi.EstimateDays = sql.NullString{}
		} else {
			wi.EstimateDays = sql.NullString{String: fmt.Sprintf("%.1f", req.EstimateDays.Value), Valid: true}
		}
	}
	if err := applyWorkItemReleaseTagPatch(wi, req); err != nil {
		return nil, err
	}
	if err := applyWorkItemReviewResultPatch(wi, req); err != nil {
		return nil, err
	}
	if shouldRefreshReleaseTagFromAssignee(req, "") {
		nodeTitle := ""
		if wi.WorkItemType != "bug" && wi.RequirementNodeId != "" && s.svcCtx.RequirementNodesModel != nil {
			node, nodeErr := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
			if nodeErr != nil || node == nil {
				logx.WithContext(s.ctx).Infof("refreshWorkItemReleaseTagFromAssignee: load node %s: %v", wi.RequirementNodeId, nodeErr)
			} else {
				nodeTitle = node.Title
			}
		}
		assigneeID := ""
		if req.AssigneeUserId != nil {
			assigneeID = strings.TrimSpace(*req.AssigneeUserId)
		}
		refreshWorkItemReleaseTagFromAssignee(s.ctx, s.svcCtx, wi, nodeTitle, assigneeID)
	}

	wi.UpdatedAt = time.Now()
	if currentUserID := strings.TrimSpace(s.getCurrentUserID()); currentUserID != "" {
		wi.UpdatedBy = sql.NullString{String: currentUserID, Valid: true}
	}

	if s.enforceMutationGuards && req.ExpectedUpdatedAt != nil && s.svcCtx.DefaultDB != nil {
		expected, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(*req.ExpectedUpdatedAt))
		result := s.svcCtx.DefaultDB.WithContext(s.ctx).Table("work_items").
			Where("id = ? AND updated_at = ? AND deleted_at IS NULL", wi.Id, expected).
			Updates(map[string]any{
				"title": wi.Title, "description": wi.Description, "assignee_user_id": wi.AssigneeUserId,
				"status": wi.Status, "release_tag": wi.ReleaseTag, "review_result": wi.ReviewResult, "planned_start_at": wi.PlannedStartAt, "planned_end_at": wi.PlannedEndAt,
				"estimate_days": wi.EstimateDays, "started_at": wi.StartedAt, "completed_at": wi.CompletedAt,
				"extra": wi.Extra, "updated_at": wi.UpdatedAt, "updated_by": wi.UpdatedBy,
			})
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected == 0 {
			return nil, ErrWorkItemMutationConflict
		}
	} else {
		err = s.svcCtx.WorkItemsModel.UpdateRuntimeFields(s.ctx, wi)
		if err != nil {
			return nil, err
		}
	}
	// 补完已完成需求中的遗留任务，只更新任务，不重开节点或触发新一轮审查。
	if !finishingCompletedRequirementTask && wi.WorkItemType != review.WorkItemTypeReview {
		_, becameCompleted, leftCompleted, err := s.syncQualityReviewSourceStateInTx(wi, prevStatus)
		if err != nil {
			return nil, err
		}
		if becameCompleted || leftCompleted {
			sourceID := wi.Id
			actorID := s.getCurrentUserID()
			run := func(committed *LifecycleAPILogic) {
				if committed == nil {
					return
				}
				if becameCompleted {
					TriggerQualityReviewSourceAfterCommit(committed.svcCtx, sourceID, actorID, "")
				} else {
					InvalidateQualityReviewSourceAfterCommit(committed.svcCtx, sourceID)
				}
			}
			if s.afterCommit != nil {
				*s.afterCommit = append(*s.afterCommit, run)
			} else {
				run(NewLifecycleAPILogic(s.ctx, s.svcCtx))
			}
		}
	}
	if req.Status != nil && !finishingCompletedRequirementTask {
		if err := s.syncNodeStatusFromWorkItems(wi); err != nil {
			return nil, err
		}
	}
	if req.AssigneeUserId != nil && !finishingCompletedRequirementTask {
		oldAssignee := strings.TrimSpace(nullableString(before.AssigneeUserId))
		newAssignee := strings.TrimSpace(nullableString(wi.AssigneeUserId))
		if oldAssignee != "" && oldAssignee != newAssignee {
			if !regionalTask {
				if err := s.cascadeDevIntegrationAssignee(&before, newAssignee); err != nil {
					return nil, err
				}
			}
		}
	}

	// 线2：每次 work_item 更新都同步成员
	if !finishingCompletedRequirementTask && wi.RequirementId != "" && wi.WorkItemType != review.WorkItemTypeReview {
		logx.WithContext(s.ctx).Infof("syncMembersFromTasksDirect: wi=%s reqId=%s", wi.Id, wi.RequirementId)
		if err := syncMembersFromTasksDirect(s.svcCtx, s.ctx, wi.RequirementId); err != nil {
			return nil, err
		}
		s.syncRequirementReleasedDate(wi)
		if req.Status != nil {
			becameCompleted := !strings.EqualFold(prevStatus, "completed") &&
				strings.EqualFold(strings.TrimSpace(wi.Status), "completed")
			s.syncRequirementReleasedAt(wi, becameCompleted)
		}
	}

	eventType := "work_item.updated"
	if req.Status != nil {
		eventType = "work_item.status_changed"
	}
	if err := s.publishWorkItemWebhookEvent(wi, s.workItemWebhookContext(eventType, wi)); err != nil {
		return nil, fmt.Errorf("failed to queue %s webhook event: %w", eventType, err)
	}
	publishWorkItemWebhookEventAsync(s.ctx, s.svcCtx, wi, s.workItemWebhookContext(eventType, wi))
	if err := enqueueWorkItemPatchActivityEvents(s.ctx, s.svcCtx, &before, wi); err != nil {
		return nil, fmt.Errorf("failed to queue task activity event: %w", err)
	}
	if err := s.enqueueTaskProgressPatch(wi, taskProgressChangedFields(req)); err != nil {
		return nil, fmt.Errorf("failed to queue TaskProgress recalculation: %w", err)
	}
	if err := s.completeBugProgress(bugBefore, wi.UpdatedAt); err != nil {
		return nil, err
	}
	return wi, nil
}

func taskProgressChangedFields(req *types.PatchWorkItemRequest) []string {
	if req == nil {
		return nil
	}
	fields := make([]string, 0, 4)
	if req.AssigneeUserId != nil {
		fields = append(fields, "ASSIGNEE_USER_ID")
	}
	if req.Status != nil {
		fields = append(fields, "STATUS")
	}
	if req.PlannedStartAt.Set {
		fields = append(fields, "PLANNED_START_AT")
	}
	if req.PlannedEndAt.Set {
		fields = append(fields, "PLANNED_END_AT")
	}
	return fields
}

func (s *WorkItemService) enqueueTaskProgressPatch(workItem *model.WorkItems, changedFields []string) error {
	if s == nil || s.svcCtx == nil || s.svcCtx.TaskProgress == nil || workItem == nil ||
		workItem.WorkItemType == review.WorkItemTypeReview || workItem.WorkItemType == "bug" || len(changedFields) == 0 {
		return nil
	}
	workItemID := strings.TrimSpace(workItem.Id)
	input := taskprogress.TriggerInput{
		WorkItemID: workItemID, TriggerType: taskprogress.TriggerWorkItemFieldChanged,
		Operation: "NONE", ChangedFields: changedFields,
	}
	if s.webhookInTransaction {
		return s.svcCtx.TaskProgress.EnqueueTrigger(s.ctx, input)
	}
	run := func(committed *LifecycleAPILogic) {
		if committed == nil || committed.svcCtx == nil || committed.svcCtx.TaskProgress == nil {
			return
		}
		if err := committed.svcCtx.TaskProgress.EnqueueTrigger(asyncWebhookContext(committed.ctx), input); err != nil {
			logx.WithContext(committed.ctx).Errorf("TaskProgress work item trigger enqueue failed work_item_id=%s: %v", workItemID, err)
		}
	}
	if s.afterCommit != nil {
		*s.afterCommit = append(*s.afterCommit, run)
		return nil
	}
	run(NewLifecycleAPILogic(s.ctx, s.svcCtx))
	return nil
}

func validateWorkItemMutationPermission(admin bool, currentUserID string, wi *model.WorkItems) error {
	if admin {
		return nil
	}
	if wi == nil || currentUserID == "" || currentUserID != strings.TrimSpace(nullableString(wi.AssigneeUserId)) {
		return ErrWorkItemMutationForbidden
	}
	return nil
}

func validateWorkItemTitle(title string) error {
	if utf8.RuneCountInString(title) > workItemTitleMaxRunes {
		return ErrWorkItemTitleTooLong
	}
	return nil
}

func validateExpectedWorkItemVersion(current time.Time, raw string) error {
	expected, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	if err != nil {
		return ErrWorkItemMutationInvalidVersion
	}
	if !expected.Equal(current) {
		return ErrWorkItemMutationConflict
	}
	return nil
}

func reviewWorkItemHasRestrictedPatch(req *types.PatchWorkItemRequest) bool {
	if req == nil {
		return false
	}
	return req.Title != nil || req.Status != nil || req.PlannedStartAt.Set ||
		req.PlannedEndAt.Set || req.EstimateDays.Set || req.ReleaseTag.Set || req.ReviewResult.Set
}

func applyWorkItemReviewResultPatch(wi *model.WorkItems, req *types.PatchWorkItemRequest) error {
	if req.ReviewResult.Set {
		if !wi.TaskSubType.Valid || wi.TaskSubType.String != "review" {
			return fmt.Errorf("review_result can only be changed for review subtype work items")
		}
		if req.ReviewResult.Null {
			wi.ReviewResult = sql.NullString{}
		} else {
			if req.ReviewResult.Value != "passed" && req.ReviewResult.Value != "failed" {
				return fmt.Errorf("invalid review_result: must be passed, failed, or null")
			}
			wi.ReviewResult = sql.NullString{String: req.ReviewResult.Value, Valid: true}
		}
	}
	// Completing a manual review defaults only an unset conclusion; keep explicit results.
	if req.Status != nil && *req.Status == "completed" && wi.WorkItemType == "requirement" &&
		wi.TaskKind.Valid && wi.TaskKind.String == "operation" &&
		wi.TaskSubType.Valid && wi.TaskSubType.String == "review" &&
		(!wi.ReviewResult.Valid || wi.ReviewResult.String == "") {
		wi.ReviewResult = sql.NullString{String: "passed", Valid: true}
	}
	return nil
}

func (s *WorkItemService) syncNodeStatusFromWorkItems(wi *model.WorkItems) error {
	if wi == nil || s.svcCtx == nil || s.svcCtx.WorkItemsModel == nil || s.svcCtx.RequirementNodesModel == nil {
		return nil
	}
	// bug 类型 work_item 不关联需求节点，跳过同步
	if wi.WorkItemType == "bug" {
		return nil
	}
	nodeID := strings.TrimSpace(wi.RequirementNodeId)
	if nodeID == "" {
		return nil
	}
	incompleteCount, err := s.svcCtx.WorkItemsModel.CountIncompleteByNode(s.ctx, nodeID)
	if err != nil {
		return err
	}
	// 节点下已无任务时不联动状态，避免删除最后一个任务后将节点误置为已完成
	totalCount, err := s.svcCtx.WorkItemsModel.Count(s.ctx, model.WorkItemsFilter{
		RequirementNodeID:   nodeID,
		ExcludeWorkItemType: review.WorkItemTypeReview,
	})
	if err != nil {
		return err
	}
	if totalCount == 0 {
		if s.completionOnly {
			return ErrRequirementTypeSwitchExpired
		}
		return nil
	}
	if s.completionOnly && incompleteCount > 0 {
		return ErrRequirementTypeSwitchExpired
	}
	logx.WithContext(s.ctx).Infof("syncNodeStatusFromWorkItems: wi=%s nodeID=%s incompleteCount=%d totalCount=%d wiStatus=%s", wi.Id, nodeID, incompleteCount, totalCount, wi.Status)
	node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, nodeID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil
		}
		return err
	}
	prevStatus := node.Status
	normalizedPrevStatus := strings.ToLower(strings.TrimSpace(prevStatus))
	if normalizedPrevStatus == string(types.LifecycleCardStatusSkipped) || normalizedPrevStatus == string(types.LifecycleCardStatusTerminated) {
		return nil
	}

	now := time.Now()
	nextStatus := string(types.LifecycleCardStatusDone)
	runCompleted := true
	if incompleteCount > 0 {
		runningCount, err := s.svcCtx.WorkItemsModel.Count(s.ctx, model.WorkItemsFilter{
			RequirementNodeID:   nodeID,
			Status:              "in_progress",
			ExcludeWorkItemType: review.WorkItemTypeReview,
		})
		if err != nil {
			return err
		}
		nextStatus = nodeStatusFromWorkItemCounts(totalCount, incompleteCount, runningCount)
		if nextStatus == normalizedPrevStatus {
			return nil
		}
		runCompleted = false
		node.CompletedAt = sql.NullTime{Valid: false}
	} else if normalizedPrevStatus == string(types.LifecycleCardStatusDone) || normalizedPrevStatus == "completed" {
		return nil
	} else {
		node.CompletedAt = sql.NullTime{Time: now, Valid: true}
	}
	node.Status = nextStatus
	ensureRequirementNodeLifecycleTimes(node, node.Status, now)
	node.UpdatedAt = now
	if actorID := s.getCurrentUserID(); actorID != "" {
		node.UpdatedBy = sql.NullString{String: actorID, Valid: true}
	}
	if nextStatus == string(types.LifecycleCardStatusDone) {
		transitioned, err := s.completeNodeRuntimeIfStatus(node, prevStatus)
		if err != nil {
			return err
		}
		if !transitioned {
			// Another completion or rollback won the race. That writer owns any
			// review trigger; this request must not manufacture another round.
			if s.completionOnly {
				return ErrRequirementTypeSwitchExpired
			}
			return nil
		}
	} else if err := s.svcCtx.RequirementNodesModel.UpdateRuntimeFields(s.ctx, node); err != nil {
		return err
	}
	if nextStatus != string(types.LifecycleCardStatusDone) &&
		(normalizedPrevStatus == string(types.LifecycleCardStatusDone) || normalizedPrevStatus == "completed") &&
		strings.EqualFold(strings.TrimSpace(node.NodeCode), review.InfoNodeCode) {
		api := NewLifecycleAPILogic(s.ctx, s.svcCtx)
		api.afterCommit = s.afterCommit
		if err := api.resetNodeReviewForRollbackInTx(nodeID, s.getCurrentUserID(), now); err != nil {
			return err
		}
	}

	if s.completionOnly {
		api := NewLifecycleAPILogic(s.ctx, s.svcCtx)
		api.afterCommit = s.afterCommit
		if err := api.handleCompletedNodeReviewInTx(node, s.getCurrentUserID(), now); err != nil {
			return err
		}
	}
	completedRequirement, err := s.syncRequirementCardStatusFromNode(node, types.LifecycleCardStatus(nextStatus), runCompleted, now)
	if err != nil {
		return err
	}
	if !s.completionOnly && nextStatus == string(types.LifecycleCardStatusDone) && prevStatus != nextStatus {
		api := NewLifecycleAPILogic(s.ctx, s.svcCtx)
		api.afterCommit = s.afterCommit
		if err := api.handleCompletedNodeReviewInTx(node, s.getCurrentUserID(), now); err != nil {
			return err
		}
	}
	// 最后一个节点完成导致需求整体完成时，需求完成事件已记录，跳过节点完成事件避免重复。
	if !completedRequirement {
		if err := enqueueRequirementNodeStatusActivityEvent(s.ctx, s.svcCtx, node.RequirementId, node.Id, node.Title, prevStatus, node.Status, now, ""); err != nil {
			return err
		}
	}
	// 工作项联动改变节点状态后补发 webhook：此前该路径不发，导致工作项完成
	// 自动完成（或重开）节点时 nexus 漏同步节点状态。
	// Type switches reconcile scheduling once after all nodes have migrated.
	if !s.completionOnly && nextStatus == string(types.LifecycleCardStatusDone) {
		api := NewLifecycleAPILogic(s.ctx, s.svcCtx)
		api.afterCommit = s.afterCommit
		if err := api.afterDeliveryNodeCompleted(node); err != nil {
			return err
		}
	}
	return s.publishNodeStatusWebhookFromWorkItem(node, prevStatus)
}

func nodeStatusFromWorkItemCounts(totalCount, incompleteCount, runningCount int64) string {
	if incompleteCount == 0 {
		return string(types.LifecycleCardStatusDone)
	}
	if runningCount > 0 || incompleteCount < totalCount {
		return string(types.LifecycleCardStatusActive)
	}
	return string(types.LifecycleCardStatusPending)
}

// completeNodeRuntimeIfStatus atomically owns the non-completed -> completed
// transition used by ordinary work-item aggregation. It is intentionally
// separate from the review trigger so only the transition winner can trigger.
func (s *WorkItemService) completeNodeRuntimeIfStatus(node *model.RequirementNodes, expectedStatus string) (bool, error) {
	if s == nil || s.svcCtx == nil || s.svcCtx.DefaultDB == nil || node == nil {
		return false, fmt.Errorf("database not configured")
	}
	result := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`
		UPDATE requirement_nodes
		SET status = ?, started_at = ?, completed_at = ?, updated_at = ?, updated_by = ?
		WHERE id = ? AND deleted_at IS NULL AND status = ?
	`, node.Status, node.StartedAt, node.CompletedAt, node.UpdatedAt, node.UpdatedBy, node.Id, expectedStatus)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// publishNodeStatusWebhookFromWorkItem 在工作项联动改写节点状态后上报节点/需求
// webhook，与 lifecycle 卡片完成路径保持一致。
func (s *WorkItemService) publishNodeStatusWebhookFromWorkItem(node *model.RequirementNodes, prevStatus string) error {
	if node == nil || s.svcCtx == nil || s.svcCtx.WebhookRepo == nil {
		return nil
	}
	nodeSnapshot := cloneRequirementNode(node)
	if s.afterCommit != nil {
		queue := s.afterCommit
		ctx := s.ctx
		*queue = append(*queue, func(committed *LifecycleAPILogic) {
			if committed == nil {
				return
			}
			service := NewWorkItemService(ctx, committed.svcCtx)
			_ = service.publishNodeStatusWebhookFromWorkItem(nodeSnapshot, prevStatus)
		})
		return nil
	}
	requirementID := strings.TrimSpace(node.RequirementId)
	nodeEventType := "node.status_changed"
	if strings.TrimSpace(prevStatus) == strings.TrimSpace(node.Status) {
		nodeEventType = "node.updated"
	}
	publishWebhookEventAsync("work item lifecycle sync", func() error {
		run := NewLifecycleAPILogic(asyncWebhookContext(s.ctx), s.svcCtx)
		row, err := s.svcCtx.RequirementsModel.FindOne(run.ctx, requirementID)
		if err != nil {
			if err == model.ErrNotFound {
				return nil
			}
			return err
		}
		if err := publishRequirementNodeWebhookEvent(s.ctx, s.svcCtx, row, nodeSnapshot, nodeEventType); err != nil {
			return err
		}
		reqSnapshot, err := run.buildRequirementFromID(row.Id)
		if err != nil {
			return err
		}
		if reqSnapshot == nil {
			return nil
		}
		return publishRequirementWebhookEvent(s.ctx, s.svcCtx, *reqSnapshot, "requirement.updated")
	})
	return nil
}

func (s *WorkItemService) syncRequirementCardStatusFromNode(node *model.RequirementNodes, status types.LifecycleCardStatus, runCompleted bool, now time.Time) (bool, error) {
	if node == nil || s.svcCtx == nil || s.svcCtx.RequirementsModel == nil {
		return false, nil
	}
	cardID := ""
	nodeExtra := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(node.Extra, &nodeExtra); err == nil {
		cardID = strings.TrimSpace(nodeExtra.CardID)
	}
	cardID = firstNonEmpty(cardID, strings.TrimSpace(node.NodeCode))
	if s.completionOnly {
		// The switch rebuilds cards under the target node code; legacy cardId
		// metadata can still refer to the source template's code.
		cardID = strings.TrimSpace(node.NodeCode)
	}
	if cardID == "" {
		return false, nil
	}

	api := NewLifecycleAPILogic(s.ctx, s.svcCtx)
	api.afterCommit = s.afterCommit
	var row *model.Requirements
	var extra lifecycleRequirementExtra
	var err error
	if s.completionOnly {
		row, extra, err = api.loadTypeSwitchRuntime(node.RequirementId)
	} else {
		lockParent := node.Title == "开发联调" || node.Title == "测试验证"
		row, extra, err = api.loadRequirementRowWithLock(node.RequirementId, lockParent)
	}
	if err != nil {
		return false, err
	}
	state := extra.Cards[cardID]
	state.Status = status
	state.RunCompleted = runCompleted
	if s.completionOnly {
		state.StatusText = lifecycleCardStatusText(status)
	}
	extra.Cards[cardID] = state
	row.CurrentPhaseCode = api.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = now
	if s.completionOnly {
		// Preserve exactly the target cards; the legacy loader/saver merges in
		// default cards that the type switch has deliberately removed.
		if err := saveTypeSwitchRuntimeExtra(row, extra); err != nil {
			return false, err
		}
	} else if err := api.saveRequirementExtra(row, extra); err != nil {
		return false, err
	}
	if err := s.svcCtx.RequirementsModel.Update(s.ctx, row); err != nil {
		return false, err
	}

	// 线3：节点变为 done/skipped 后，检查是否所有节点都完成，是则自动完成需求
	completedRequirement := false
	if status == types.LifecycleCardStatusDone || status == types.LifecycleCardStatusSkipped {
		logx.WithContext(s.ctx).Infof("syncRequirementCardStatusFromNode: triggering autoComplete, req=%s node=%s status=%s", node.RequirementId, node.Id, status)
		if s.completionOnly {
			completedRequirement, err = api.autoCompleteRequirementWhenAllCardsDoneInTx(node.RequirementId, row, extra)
			if err != nil {
				return false, err
			}
		} else {
			completedRequirement = api.autoCompleteRequirementWhenAllCardsDone(node.RequirementId, row, extra)
		}
	}

	// 节点状态变更后刷新可见节点
	if s.completionOnly {
		if _, err := refreshCurrentVisibleNodeInTx(s.ctx, s.svcCtx, node.RequirementId); err != nil {
			return false, err
		}
	} else {
		refreshCurrentVisibleNode(s.ctx, s.svcCtx, node.RequirementId)
	}

	if status == types.LifecycleCardStatusDone {
		api.afterCommit = s.afterCommit
		api.notifyRequirementNodeCompleted(row, extra, node, s.getCurrentUserID(), now)
	}

	return completedRequirement, nil
}

// CheckWorkItemDeletion 检查工作项是否可以删除（有最终稿或已完成则不允许）
func (s *WorkItemService) CheckWorkItemDeletion(id string) error {
	wi, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("work item not found")
		}
		return err
	}
	if err := s.errIfOwningRequirementNotMutable(wi.RequirementId); err != nil {
		return err
	}
	if wi.WorkItemType == review.WorkItemTypeReview {
		return fmt.Errorf("review work items are system-managed and cannot be deleted")
	}
	if strings.EqualFold(strings.TrimSpace(wi.Status), "completed") {
		return fmt.Errorf("已完成的工作项不允许删除")
	}

	// 检查是否有最终稿产物
	if s.svcCtx.DefaultDB != nil {
		var finalArtifactCount int64
		err := s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`
			SELECT COUNT(*) FROM task_artifacts
			WHERE work_item_id = $1 AND artifact_type = 'FINAL' AND status = 'ACTIVE' AND deleted_at IS NULL
		`, id).Scan(&finalArtifactCount).Error
		if err == nil && finalArtifactCount > 0 {
			return fmt.Errorf("该任务已有最终稿产出，不允许删除")
		}

		// 查 requirement_assets 表：通过 requirement_tasks.work_item_id 关联
		var assetCount int64
		err = s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`
			SELECT COUNT(*) FROM requirement_assets ra
			JOIN requirement_tasks rt ON rt.id = ra.requirement_task_id AND rt.deleted_at IS NULL
			WHERE rt.work_item_id = $1 AND ra.deleted_at IS NULL
		`, id).Scan(&assetCount).Error
		if err == nil && assetCount > 0 {
			return fmt.Errorf("该任务已有产出物，不允许删除")
		}
	}
	return nil
}

// Delete 删除工作项（软删除）
func (s *WorkItemService) Delete(id string) error {
	if s.afterCommit != nil || s.webhookInTransaction {
		return s.deleteRow(id)
	}
	lifecycle := NewLifecycleAPILogic(s.ctx, s.svcCtx)
	return lifecycle.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		transactionService := NewWorkItemService(tx.ctx, tx.svcCtx)
		transactionService.afterCommit = tx.afterCommit
		transactionService.webhookInTransaction = true
		return transactionService.deleteRow(id)
	})
}

func (s *WorkItemService) deleteRow(id string) error {
	if err := s.lockWorkItemRequirement(id); err != nil {
		return err
	}
	bugBefore, err := s.captureBugProgress(id)
	if err != nil {
		return err
	}
	wi, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("work item not found")
		}
		return err
	}
	if isManualFollowupTask(wi) {
		return fmt.Errorf("执行跟进任务随研发流程开关维护")
	}
	sourceRequirementID := wi.RequirementId
	if parsed, parseErr := uuid.Parse(sourceRequirementID); s.svcCtx.DefaultDB != nil && parseErr == nil && parsed != uuid.Nil {
		wi, err = s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
		if err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(wi.RequirementId), strings.TrimSpace(sourceRequirementID)) {
			return ErrWorkItemMutationConflict
		}
	}
	regionalTask := false
	if err := s.errIfOwningRequirementNotMutable(wi.RequirementId, func(row *model.Requirements) error {
		if wi.WorkItemType == "bug" {
			return nil
		}
		regionalTask = true
		if _, err := s.validateRegionalTaskNode(row, wi.RequirementNodeId, false); err != nil {
			return err
		}
		return s.checkRegionalMinimumTasks(wi.RequirementNodeId)
	}); err != nil {
		return err
	}
	if wi.WorkItemType == review.WorkItemTypeReview {
		return fmt.Errorf("review work items are system-managed and cannot be deleted manually")
	}
	currentUserID := strings.TrimSpace(s.getCurrentUserID())
	assigneeUserID := strings.TrimSpace(nullableString(wi.AssigneeUserId))
	if !IsAdminFromCtx(s.ctx) && !IsSpaceAdminFromCtx(s.ctx) && (currentUserID == "" || currentUserID != assigneeUserID) {
		return fmt.Errorf("您没有权限删除此工作项，仅超级管理员、空间管理员或工作项指派人可操作")
	}

	// 复用保护检查
	if err := s.CheckWorkItemDeletion(id); err != nil {
		return err
	}
	postCompletionDevTask := false
	if !regionalTask {
		postCompletionDevTask, err = s.isPostCompletionDevTask(wi)
		if err != nil {
			return err
		}
	}
	if !regionalTask && !postCompletionDevTask {
		if err := s.cascadeDevIntegrationDelete(wi); err != nil {
			return err
		}
	}

	if err := s.svcCtx.WorkItemsModel.SoftDelete(s.ctx, id); err != nil {
		return err
	}
	qualityReviewWorkItemID, err := s.softDeleteQualityReviewForSourceInTx(wi)
	if err != nil {
		return err
	}
	if qualityReviewWorkItemID != "" {
		reviewID := qualityReviewWorkItemID
		run := func(committed *LifecycleAPILogic) {
			if committed != nil {
				DeleteQualityReviewAfterCommit(committed.svcCtx, reviewID)
			}
		}
		if s.afterCommit != nil {
			*s.afterCommit = append(*s.afterCommit, run)
		} else {
			run(NewLifecycleAPILogic(s.ctx, s.svcCtx))
		}
	}
	wi.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
	wi.UpdatedAt = time.Now()
	if err := s.publishWorkItemWebhookEvent(wi, s.workItemWebhookContext("work_item.deleted", wi)); err != nil {
		return err
	}
	publishWorkItemWebhookEventAsync(s.ctx, s.svcCtx, wi, s.workItemWebhookContext("work_item.deleted", wi))

	// 线2：任务删除 → 同步需求成员（3→4）
	if err := syncMembersFromTasksDirect(s.svcCtx, s.ctx, wi.RequirementId); err != nil {
		return err
	}
	s.syncRequirementReleasedDate(wi)
	// 删除未完成的发布任务可能导致剩余发布任务全部 completed → 允许写入/刷新 released_at
	wasIncomplete := !strings.EqualFold(strings.TrimSpace(wi.Status), "completed")
	s.syncRequirementReleasedAt(wi, wasIncomplete)

	// 线3：任务删除 → 联动需求节点状态（若剩余任务均已完成或无任务，节点置为已完成）
	if !postCompletionDevTask {
		if err := s.syncNodeStatusFromWorkItems(wi); err != nil {
			logx.WithContext(s.ctx).Errorf("syncNodeStatusFromWorkItems after delete: %v", err)
		}
	}

	return s.completeBugProgress(bugBefore, wi.UpdatedAt)
}

func (s *WorkItemService) publishWorkItemWebhookEvent(wi *model.WorkItems, webhookCtx workItemWebhookContext) error {
	if wi == nil || s == nil || s.svcCtx == nil {
		return nil
	}
	snapshot := *wi
	if s.webhookInTransaction {
		return publishWorkItemWebhookEvent(s.ctx, s.svcCtx, &snapshot, webhookCtx)
	}
	if s.afterCommit != nil {
		queue := s.afterCommit
		*queue = append(*queue, func(committed *LifecycleAPILogic) {
			if committed == nil || committed.svcCtx == nil || committed.svcCtx.WebhookRepo == nil {
				return
			}
			persisted := &snapshot
			if committed.svcCtx.WorkItemsModel != nil {
				if row, err := committed.svcCtx.WorkItemsModel.FindOne(asyncWebhookContext(committed.ctx), snapshot.Id); err == nil {
					persisted = row
				}
			}
			publishWorkItemWebhookEventAsync(committed.ctx, committed.svcCtx, persisted, webhookCtx)
		})
		return nil
	}
	publishWorkItemWebhookEventAsync(s.ctx, s.svcCtx, &snapshot, webhookCtx)
	return nil
}

// releaseNodeTitles 可被视为「发布节点」的 requirement_nodes.title 列表。
// 兼容「需求发布」与「生产发布」两种模板标题。
//
// 为何用 title 而非 phase_code：
// 不同需求模板的发布阶段 phase_code 不一致（Codriver 默认模板多为 ACCEPTANCE，
// 其他模板可能是 RELEASE），无法用统一 phase_code 识别发布节点；与 PM 约定以节点标题判定。
var releaseNodeTitles = []string{
	"需求发布",
	"生产发布",
}

func isReleaseNodeTitle(title string) bool {
	normalizedTitle := strings.TrimSpace(title)
	if normalizedTitle == "" {
		return false
	}
	for _, candidate := range releaseNodeTitles {
		if normalizedTitle == strings.TrimSpace(candidate) {
			return true
		}
	}
	return false
}

// resolveWorkItemReleaseTag 仅在「需求发布」节点上，按角色 key 推荐 FE/APP/SERVER。
// 非发布节点、未配置或角色未命中映射时保持 NULL。
func resolveWorkItemReleaseTag(nodeTitle, roleKey string, cfg *config.Config) sql.NullString {
	return resolveWorkItemReleaseTagFromRoleKeys(nodeTitle, []string{roleKey}, cfg)
}

func resolveWorkItemReleaseTagFromRoleKeys(nodeTitle string, roleKeys []string, cfg *config.Config) sql.NullString {
	if !isReleaseNodeTitle(nodeTitle) || cfg == nil {
		return sql.NullString{}
	}
	tag, ok := cfg.ResolveReleaseTagByRoleKey(roleKeys...)
	if !ok {
		return sql.NullString{}
	}
	return sql.NullString{String: tag, Valid: true}
}

// resolveWorkItemReleaseTagForAssignee 用分配人 userID 的平台角色（user_roles）推荐发布端。
// 需求成员槽位约定为 DEV，不能拿 members.roleKey 推断 FE/APP/SERVER。
func resolveWorkItemReleaseTagForAssignee(ctx context.Context, svcCtx *svc.ServiceContext, nodeTitle, userID string) sql.NullString {
	if !isReleaseNodeTitle(nodeTitle) || svcCtx == nil || svcCtx.UserRolesModel == nil {
		return sql.NullString{}
	}
	rows, err := svcCtx.UserRolesModel.FindActiveRoleListByUserID(ctx, strings.TrimSpace(userID))
	if err != nil {
		logx.WithContext(ctx).Infof("resolveWorkItemReleaseTagForAssignee: load roles for user %s: %v", userID, err)
		return sql.NullString{}
	}
	roleKeys := make([]string, 0, len(rows))
	for _, row := range rows {
		roleKeys = append(roleKeys, row.RoleKey)
	}
	return resolveWorkItemReleaseTagFromRoleKeys(nodeTitle, roleKeys, svcCtx.ConfPtr())
}

func applyWorkItemReleaseTagOnCreate(ctx context.Context, svcCtx *svc.ServiceContext, wi *model.WorkItems, nodeTitle string, req *types.CreateWorkItemRequest) error {
	if wi == nil || req == nil {
		return nil
	}
	if wi.TaskKind.Valid {
		if wi.TaskKind.String != "operation" || wi.TaskSubType.String != "release" {
			return nil
		}
		// Explicit release subtype works even when a node uses a custom title.
		nodeTitle = "需求发布"
	} else if !isReleaseNodeTitle(nodeTitle) {
		return nil
	}
	if req.ReleaseTag.Set {
		if req.ReleaseTag.Null || strings.TrimSpace(req.ReleaseTag.Value) == "" {
			wi.ReleaseTag = sql.NullString{}
			return nil
		}
		tag, err := normalizeWorkItemReleaseTag(req.ReleaseTag.Value)
		if err != nil {
			return err
		}
		wi.ReleaseTag = sql.NullString{String: tag, Valid: true}
		return nil
	}
	wi.ReleaseTag = resolveWorkItemReleaseTagForAssignee(ctx, svcCtx, nodeTitle, req.AssigneeUserId)
	return nil
}

func applyWorkItemReleaseTagPatch(wi *model.WorkItems, req *types.PatchWorkItemRequest) error {
	if wi == nil || req == nil || !req.ReleaseTag.Set {
		return nil
	}
	if req.ReleaseTag.Null || strings.TrimSpace(req.ReleaseTag.Value) == "" {
		wi.ReleaseTag = sql.NullString{}
		return nil
	}
	tag, err := normalizeWorkItemReleaseTag(req.ReleaseTag.Value)
	if err != nil {
		return err
	}
	wi.ReleaseTag = sql.NullString{String: tag, Valid: true}
	return nil
}

func shouldRefreshReleaseTagFromAssignee(req *types.PatchWorkItemRequest, _ string) bool {
	return req != nil && req.AssigneeUserId != nil && !req.ReleaseTag.Set
}

func refreshWorkItemReleaseTagFromAssignee(ctx context.Context, svcCtx *svc.ServiceContext, wi *model.WorkItems, nodeTitle, assigneeUserID string) {
	if wi == nil || !isReleaseNodeTitle(nodeTitle) {
		return
	}
	wi.ReleaseTag = resolveWorkItemReleaseTagForAssignee(ctx, svcCtx, nodeTitle, assigneeUserID)
}

func normalizeWorkItemReleaseTag(raw string) (string, error) {
	tag := strings.ToUpper(strings.TrimSpace(raw))
	switch tag {
	case "FE", "APP", "SERVER":
		return tag, nil
	default:
		return "", fmt.Errorf("invalid release_tag: must be FE, APP, SERVER, or null")
	}
}

// syncRequirementReleasedDate 仅对 requirement 类型 work item 触发：
// 按发布节点 title 列表汇总 work item 计划结束日，重算需求发布时间
// （released_date 以及 fe/app/server_expected_release_date）。
// 失败只记日志，不阻断主流程。
func (s *WorkItemService) syncRequirementReleasedDate(wi *model.WorkItems) {
	if wi == nil || strings.TrimSpace(wi.WorkItemType) != "requirement" {
		return
	}
	requirementID := strings.TrimSpace(wi.RequirementId)
	if requirementID == "" || s.svcCtx == nil || s.svcCtx.RequirementsModel == nil {
		return
	}
	if err := s.svcCtx.RequirementsModel.SyncReleasedDate(s.ctx, requirementID, releaseNodeTitles); err != nil {
		logx.WithContext(s.ctx).Errorf("syncRequirementReleasedDate failed: reqId=%s err=%v", requirementID, err)
	}
}

// syncRequirementReleasedAt 在「需求发布」节点下全部 work item 完成后写入 released_at=now()。
// transitionedToAllCompleted：本次操作是否可能使集合由未齐变为已齐（完成最后一条 / 删掉未完成阻塞项）。
// 失败只记日志，不阻断主流程。
func (s *WorkItemService) syncRequirementReleasedAt(wi *model.WorkItems, transitionedToAllCompleted bool) {
	if wi == nil || strings.TrimSpace(wi.WorkItemType) != "requirement" {
		return
	}
	requirementID := strings.TrimSpace(wi.RequirementId)
	if requirementID == "" || s.svcCtx == nil || s.svcCtx.RequirementsModel == nil {
		return
	}
	if err := s.svcCtx.RequirementsModel.SyncReleasedAt(s.ctx, requirementID, releaseNodeTitles, transitionedToAllCompleted); err != nil {
		logx.WithContext(s.ctx).Errorf("syncRequirementReleasedAt failed: reqId=%s err=%v", requirementID, err)
	}
}

func isBugWorkItem(ctx context.Context, svcCtx *svc.ServiceContext, wi *model.WorkItems) bool {
	if wi == nil {
		return false
	}
	return strings.TrimSpace(wi.WorkItemType) == "bug"
}

func (s *WorkItemService) workItemWebhookContext(eventType string, wi *model.WorkItems) workItemWebhookContext {
	ctx := workItemWebhookContext{EventType: eventType}
	if wi == nil || s == nil || s.svcCtx == nil {
		return ctx
	}
	ctx.RequirementID = wi.RequirementId
	ctx.NodeID = wi.RequirementNodeId
	if strings.TrimSpace(wi.WorkItemType) != "bug" {
		return ctx
	}
	if s.svcCtx.BugWorkItemsModel == nil || s.svcCtx.BugsModel == nil {
		return ctx
	}
	bugID, err := s.svcCtx.BugWorkItemsModel.FindBugIDByWorkItemID(s.ctx, wi.Id)
	if err != nil || strings.TrimSpace(bugID) == "" {
		return ctx
	}
	ctx.BugID = bugID
	bug, err := s.svcCtx.BugsModel.FindOne(s.ctx, bugID)
	if err != nil || bug == nil {
		return ctx
	}
	ctx.ProjectID = nullableStringOrEmpty(bug.ProjectId)
	ctx.RequirementID = nullableStringOrEmpty(bug.RequirementId)
	ctx.NodeID = ""
	return ctx
}

// ComputeReadiness 计算工作项就绪状态
func (s *WorkItemService) ComputeReadiness(wi *model.WorkItems) (string, []types.BlockedByNode, error) {
	return s.computeReadinessWithCache(wi, nil)
}

func (s *WorkItemService) computeReadinessWithCache(wi *model.WorkItems, cache *workItemListCache) (string, []types.BlockedByNode, error) {
	if wi.Status == "completed" {
		return "completed", nil, nil
	}
	if wi.Status == "skipped" {
		return "skipped", nil, nil
	}

	currentNode, err := s.resolveRequirementNode(wi.RequirementNodeId, cache)
	if err != nil {
		return "unknown", nil, err
	}

	currentPhase, err := s.resolveRequirementPhase(currentNode.RequirementPhaseId, cache)
	if err != nil {
		return "unknown", nil, err
	}

	blockedNodes := make([]types.BlockedByNode, 0)

	// 同阶段内 sort_order 更小的节点
	prevNodesInPhase, err := s.findPreviousNodesInPhase(currentNode.RequirementPhaseId, currentNode.SortOrder, cache)
	if err == nil {
		for _, node := range prevNodesInPhase {
			if !nodeStatusAllowsDownstreamWork(node.Status) {
				blockedNodes = append(blockedNodes, types.BlockedByNode{
					NodeId:   node.Id,
					NodeName: node.Title,
					Status:   node.Status,
				})
			}
		}
	}

	// 所有前置阶段的节点
	prevPhases, err := s.findPreviousPhases(wi.RequirementId, currentPhase.PhaseOrder, cache)
	if err == nil {
		for _, phase := range prevPhases {
			nodes, err := s.findNodesByPhase(phase.Id, cache)
			if err != nil {
				continue
			}
			for _, node := range nodes {
				if !nodeStatusAllowsDownstreamWork(node.Status) {
					blockedNodes = append(blockedNodes, types.BlockedByNode{
						NodeId:   node.Id,
						NodeName: node.Title,
						Status:   node.Status,
					})
				}
			}
		}
	}

	if len(blockedNodes) > 0 {
		return "not_ready", blockedNodes, nil
	}

	if wi.StartedAt.Valid {
		return "in_progress", nil, nil
	}
	return "ready", nil, nil
}

func nodeStatusAllowsDownstreamWork(status string) bool {
	switch strings.TrimSpace(status) {
	case string(types.LifecycleCardStatusDone), string(types.LifecycleCardStatusSkipped), "completed":
		return true
	default:
		return false
	}
}

// GetContext 获取工作项上下文（工作项详情 + 关联物料 + 关联任务）
func (s *WorkItemService) GetContext(id string) (*types.WorkItemContextResponse, error) {
	wi, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		return nil, err
	}

	roleID := ""
	if wi.WorkItemType != "bug" && wi.RequirementNodeId != "" {
		if node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId); err == nil {
			roleID = node.RoleId
		}
	}

	wiResp, err := s.toResponse(wi, roleID, wi.RequirementId)
	if err != nil {
		return nil, err
	}

	artifacts := make([]types.WorkItemArtifactSummary, 0)
	tasks := make([]types.WorkItemTaskSummary, 0)
	if wi.WorkItemType == "bug" {
		if s.svcCtx.TaskArtifactsModel != nil {
			if rows, err := s.svcCtx.TaskArtifactsModel.FindActiveByWorkItemID(s.ctx, wi.Id, ""); err == nil {
				artifacts = workItemArtifactSummaries(rows)
			}
		}
	} else if wi.RequirementNodeId != "" {
		nodeArtifacts, err := s.svcCtx.TaskArtifactsModel.FindActiveByNode(s.ctx, wi.RequirementNodeId)
		if err == nil {
			for _, a := range nodeArtifacts {
				if a.WorkItemId.Valid && a.WorkItemId.String == wi.Id {
					artifacts = append(artifacts, workItemArtifactSummary(a))
				}
			}
		}

		if wi.AssigneeUserId.Valid {
			nodeTasks, err := s.findTasksByNodeAndAssignee(wi.RequirementNodeId, wi.AssigneeUserId.String)
			if err == nil {
				for _, t := range nodeTasks {
					tasks = append(tasks, types.WorkItemTaskSummary{
						Id:        t.Id,
						TaskNo:    t.TaskNo,
						TaskType:  t.TaskType,
						Status:    t.Status,
						SkillId:   t.SkillId.String,
						CreatedAt: types.FormatTime(t.CreatedAt),
					})
				}
			}
		}
	}

	return &types.WorkItemContextResponse{
		WorkItem:  wiResp,
		Artifacts: artifacts,
		Tasks:     tasks,
	}, nil
}

func workItemArtifactSummaries(rows []*model.TaskArtifact) []types.WorkItemArtifactSummary {
	out := make([]types.WorkItemArtifactSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, workItemArtifactSummary(row))
	}
	return out
}

func workItemArtifactSummary(row *model.TaskArtifact) types.WorkItemArtifactSummary {
	if row == nil {
		return types.WorkItemArtifactSummary{}
	}
	return types.WorkItemArtifactSummary{
		Id:           row.Id,
		FileName:     row.FileName.String,
		Title:        row.Title.String,
		Format:       row.Format,
		MimeType:     row.MimeType,
		ArtifactType: row.ArtifactType,
		SizeBytes:    row.SizeBytes.Int64,
	}
}

// GetSkills 获取工作项可见技能并按个人使用习惯推荐。
func (s *WorkItemService) GetSkills(id string, input types.WorkItemSkillQuery) (*types.WorkItemSkillsResponse, error) {
	input = normalizeWorkItemSkillQuery(input)
	wi, err := s.svcCtx.WorkItemsModel.FindOne(s.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		return nil, err
	}

	lifecycle := NewLifecycleAPILogic(s.ctx, s.svcCtx)
	userID := lifecycle.currentLifecycleMemberUserID()
	if err := validateWorkItemSkillContext(wi, "", "", userID); err != nil {
		return nil, fmt.Errorf("forbidden")
	}

	node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
	if err != nil {
		return nil, err
	}

	req, err := s.svcCtx.RequirementsModel.FindOne(s.ctx, wi.RequirementId)
	if err != nil {
		return nil, err
	}
	if req == nil || req.DeletedAt.Valid {
		return nil, fmt.Errorf("forbidden")
	}

	templateID := ""
	if req.TemplateId.Valid {
		templateID = strings.TrimSpace(req.TemplateId.String)
	}

	spaceID, _ := s.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(s.ctx, wi.RequirementId)
	businessID := nullableStringOrEmpty(req.BusinessId)

	visible, err := lifecycle.authorizedSkillIDsForWorkItem(spaceID, businessID, userID)
	if err != nil {
		return nil, err
	}
	if len(visible) == 0 {
		return &types.WorkItemSkillsResponse{Skills: []types.WorkItemSkillSummary{}, Limit: input.Limit}, nil
	}
	visibleIDs := make([]string, 0, len(visible))
	for skillID := range visible {
		visibleIDs = append(visibleIDs, skillID)
	}

	templateNodeID := ""
	if templateID != "" {
		_ = s.svcCtx.DefaultDB.WithContext(s.ctx).
			Table("requirement_template_nodes rtn").
			Select("rtn.id").
			Joins("JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL").
			Where("rtp.template_id = ? AND rtn.node_code = ? AND rtn.deleted_at IS NULL", templateID, node.NodeCode).
			Limit(1).
			Scan(&templateNodeID).Error
	}

	nodeUsageJoin, nodeUsageArgs := skillUsageRecommendationJoin(userID, templateNodeID, node.Id)
	targetCategory := skillCategoryForNodeTitle(node.Title)
	defaultSkillKeys := defaultSkillKeysForNodeTitle(node.Title)

	var rows []skillRecommendationRow
	query := s.svcCtx.DefaultDB.WithContext(s.ctx).
		Table("skills s").
		Select(`s.id, s.skill_key, s.name, s.display_name, s.description, s.category,
		        s.visibility, s.updated_at, COALESCE(s.call_count, 0) AS call_count,
		        COALESCE(fc.favorite_count, 0) AS favorite_count,
		        (my_fav.user_id IS NOT NULL) AS is_favorited,
		        COALESCE(nu.node_use_count, 0) AS node_use_count,
		        nu.last_used_at AS last_used_at,
		        CASE WHEN ? <> '' AND TRIM(COALESCE(s.category, '')) = ? THEN TRUE ELSE FALSE END AS category_match,
		        CASE WHEN s.skill_key IN ? THEN TRUE ELSE FALSE END AS default_match,
		        `+normalizedSkillCallScoreSQL+` AS normalized_call_score,
		        (
		          CASE WHEN ? <> '' AND TRIM(COALESCE(s.category, '')) = ? THEN 0.5 ELSE 0 END
		          + CASE WHEN my_fav.user_id IS NOT NULL THEN 0.3 ELSE 0 END
		          + (`+normalizedSkillCallScoreSQL+`) * 0.2
		        ) AS recommendation_score`, targetCategory, targetCategory, defaultSkillKeys, targetCategory, targetCategory).
		Joins(`LEFT JOIN (
			SELECT skill_id, COUNT(*) AS favorite_count
			FROM public.skill_favorites
			GROUP BY skill_id
		) fc ON fc.skill_id = s.id`).
		Joins("LEFT JOIN public.skill_favorites my_fav ON my_fav.skill_id = s.id AND my_fav.user_id = ?", userID).
		Joins(nodeUsageJoin, nodeUsageArgs...).
		Where("s.id IN ? AND s.deleted_at IS NULL AND s.status = 'ACTIVE'", visibleIDs)
	if input.Q != "" {
		like := "%" + input.Q + "%"
		query = query.Where(`s.name ILIKE ? OR s.display_name ILIKE ? OR s.skill_key ILIKE ? OR s.description ILIKE ? OR s.category ILIKE ?`, like, like, like, like, like)
	}
	total, err := countSkillRecommendations(query)
	if err != nil {
		return nil, err
	}
	if err := applySkillRecommendationPage(query, input.ExcludeIDs, input.Offset, input.Limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	hasMore := len(rows) > input.Limit
	if hasMore {
		rows = rows[:input.Limit]
	}
	return &types.WorkItemSkillsResponse{
		Skills:  skillRecommendationSummaries(rows),
		Total:   int(total),
		Offset:  input.Offset,
		Limit:   input.Limit,
		HasMore: hasMore,
	}, nil
}

// findTasksByNodeAndAssignee 查找节点下指定负责人的任务
func (s *WorkItemService) findTasksByNodeAndAssignee(nodeID, assigneeUserID string) ([]model.RequirementTasks, error) {
	var tasks []model.RequirementTasks
	err := s.svcCtx.DefaultDB.WithContext(s.ctx).
		Table(`"public"."requirement_tasks"`).
		Where("requirement_node_id = ? AND assignee_user_id = ? AND deleted_at IS NULL", nodeID, assigneeUserID).
		Order("created_at DESC").
		Find(&tasks).Error
	if err != nil {
		return nil, err
	}
	return tasks, nil
}

// workItemRoleID uses the task's instance rule; manual and legacy tasks use the node owner.
func workItemRoleID(wi *model.WorkItems, node *model.RequirementNodes) string {
	if !wi.SourceTaskRuleKey.Valid {
		return strings.TrimSpace(node.RoleId)
	}
	rules, err := templaterules.Parse(json.RawMessage(node.DefaultTaskRules.String))
	if err != nil {
		return ""
	}
	for _, rule := range rules {
		if rule.RuleKey == wi.SourceTaskRuleKey.String {
			return rule.RoleID
		}
	}
	return ""
}

// toResponse 转换为响应格式
func (s *WorkItemService) toResponse(wi *model.WorkItems, roleID, requirementID string) (*types.WorkItemResponse, error) {
	var assigneeName string
	var assigneeAvatarURL string
	var nodeTitle string
	var nodeCode string
	if wi.SourceTaskRuleKey.Valid {
		roleID = ""
	}
	if s.svcCtx.RequirementNodesModel != nil && wi.WorkItemType != "bug" && strings.TrimSpace(wi.RequirementNodeId) != "" {
		node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
		if err == nil && node != nil {
			nodeTitle = node.Title
			nodeCode = node.NodeCode
			roleID = workItemRoleID(wi, node)
		}
	}
	if wi.AssigneeUserId.Valid {
		user, err := s.svcCtx.UsersModel.FindOne(s.ctx, wi.AssigneeUserId.String)
		if err == nil {
			assigneeName = user.Username
			if user.AvatarURL.Valid {
				assigneeAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	}

	var roleKey string
	if roleID != "" {
		role, err := s.svcCtx.RolesModel.FindOne(s.ctx, roleID)
		if err == nil {
			roleKey = role.RoleKey
		}
	}

	readiness := "unknown"
	var blockedBy []types.BlockedByNode
	if wi.WorkItemType != "bug" {
		_, b, computeErr := s.ComputeReadiness(wi)
		if computeErr == nil {
			readiness = "ready"
			blockedBy = b
		}
	}

	resp := &types.WorkItemResponse{
		Id:                wi.Id,
		RequirementId:     wi.RequirementId,
		RequirementNodeId: wi.RequirementNodeId,
		NodeTitle:         nodeTitle,
		NodeCode:          nodeCode,
		SourceWorkItemId:  nullableString(wi.SourceWorkItemId),
		WorkItemType:      wi.WorkItemType,
		TaskKind:          nullableRuleString(wi.TaskKind),
		TaskSubType:       nullableRuleString(wi.TaskSubType),
		ReviewResult:      nullableRuleString(wi.ReviewResult),
		SourceTaskRuleKey: nullableRuleString(wi.SourceTaskRuleKey),
		Title:             wi.Title,
		Description:       wi.Description,
		Priority:          agentWorkItemFieldsFromExtra(wi.Extra).Priority,
		AssigneeUserId:    nullableString(wi.AssigneeUserId),
		AssigneeName:      assigneeName,
		AssigneeAvatarURL: assigneeAvatarURL,
		RoleKey:           roleKey,
		Status:            wi.Status,
		ReleaseTag:        nullableStringPtr(wi.ReleaseTag),
		Readiness:         readiness,
		BlockedBy:         blockedBy,
		CreatedAt:         types.FormatTime(wi.CreatedAt),
		UpdatedAt:         wi.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}

	resp.PlannedStartAt = types.FormatTimePtr(wi.PlannedStartAt.Time)
	resp.PlannedEndAt = types.FormatTimePtr(wi.PlannedEndAt.Time)
	if wi.EstimateDays.Valid {
		var days float64
		fmt.Sscanf(wi.EstimateDays.String, "%f", &days)
		resp.EstimateDays = &days
	}
	resp.StartedAt = types.FormatTimePtr(wi.StartedAt.Time)
	resp.CompletedAt = types.FormatTimePtr(wi.CompletedAt.Time)

	resp.FinalArtifacts = s.loadFinalArtifacts(wi.Id, nil)
	resp.Review = workItemReviewView(wi)

	return resp, nil
}

// toListItem 转换为列表项格式
func (s *WorkItemService) toListItem(wi *model.WorkItems, cache *workItemListCache) (*types.WorkItemListItem, error) {
	reqTitle := ""
	nodeTitle := ""
	nodeCode := ""
	roleKey := ""
	readiness := "unknown"
	var blockedBy []types.BlockedByNode

	if wi.WorkItemType == "bug" {
		// bug 类型：尝试查需求标题（如果有 requirement_id）
		if wi.RequirementId != "" {
			if req, err := s.resolveRequirement(wi.RequirementId, cache); err == nil {
				reqTitle = req.Title
			}
		}
	} else {
		req, err := s.resolveRequirement(wi.RequirementId, cache)
		if model.IsNotFound(err) {
			return nil, ErrWorkItemRequirementNotFound
		}
		if err != nil {
			return nil, err
		}
		reqTitle = req.Title

		node, err := s.resolveRequirementNode(wi.RequirementNodeId, cache)
		if err != nil {
			return nil, err
		}
		nodeTitle = node.Title
		nodeCode = node.NodeCode

		if roleID := workItemRoleID(wi, node); roleID != "" {
			role, err := s.resolveRole(roleID, cache)
			if err == nil {
				roleKey = role.RoleKey
			}
		}

		_, bBy, computeErr := s.computeReadinessWithCache(wi, cache)
		if computeErr == nil {
			readiness = "ready"
		}
		blockedBy = bBy
	}

	var assigneeName string
	var assigneeAvatarURL string
	if wi.AssigneeUserId.Valid {
		user, err := s.resolveUser(wi.AssigneeUserId.String, cache)
		if err == nil {
			assigneeName = user.Username
			if user.AvatarURL.Valid {
				assigneeAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	}

	item := &types.WorkItemListItem{
		Id:                wi.Id,
		RequirementId:     wi.RequirementId,
		RequirementTitle:  reqTitle,
		RequirementNodeId: wi.RequirementNodeId,
		SourceWorkItemId:  nullableString(wi.SourceWorkItemId),
		NodeTitle:         nodeTitle,
		NodeCode:          nodeCode,
		WorkItemType:      wi.WorkItemType,
		TaskKind:          nullableRuleString(wi.TaskKind),
		TaskSubType:       nullableRuleString(wi.TaskSubType),
		ReviewResult:      nullableRuleString(wi.ReviewResult),
		SourceTaskRuleKey: nullableRuleString(wi.SourceTaskRuleKey),
		Title:             wi.Title,
		Description:       wi.Description,
		Priority:          agentWorkItemFieldsFromExtra(wi.Extra).Priority,
		AssigneeUserId:    nullableString(wi.AssigneeUserId),
		AssigneeName:      assigneeName,
		AssigneeAvatarURL: assigneeAvatarURL,
		RoleKey:           roleKey,
		Status:            wi.Status,
		ReleaseTag:        nullableStringPtr(wi.ReleaseTag),
		Readiness:         readiness,
		BlockedBy:         blockedBy,
		CreatedAt:         types.FormatTime(wi.CreatedAt),

		DevelopmentFollowup: isManualFollowupTask(wi),
	}

	item.PlannedStartAt = types.FormatTimePtr(wi.PlannedStartAt.Time)
	item.PlannedEndAt = types.FormatTimePtr(wi.PlannedEndAt.Time)
	if wi.EstimateDays.Valid {
		var days float64
		fmt.Sscanf(wi.EstimateDays.String, "%f", &days)
		item.EstimateDays = &days
	}
	item.StartedAt = types.FormatTimePtr(wi.StartedAt.Time)
	item.CompletedAt = types.FormatTimePtr(wi.CompletedAt.Time)

	item.FinalArtifacts = s.loadFinalArtifacts(wi.Id, cache)
	item.Review = workItemReviewView(wi)

	return item, nil
}

func workItemReviewView(wi *model.WorkItems) *types.WorkItemReviewView {
	if wi == nil || wi.WorkItemType != review.WorkItemTypeReview {
		return nil
	}
	var extra review.ReviewExtra
	if err := json.Unmarshal([]byte(wi.Extra), &extra); err != nil {
		return nil
	}
	return &types.WorkItemReviewView{
		ReviewType: extra.Review.ReviewType, SystemManaged: extra.Review.SystemManaged,
		DisplayInFlow: extra.Review.DisplayInFlow, FlowPosition: extra.Review.FlowPosition,
		BlocksNextNode: extra.Review.BlocksNextNode,
	}
}

// getCurrentUserID 获取当前用户 ID
func (s *WorkItemService) getCurrentUserID() string {
	if s.ctx == nil {
		return ""
	}
	userID, ok := s.ctx.Value(ctxkey.UserIDKey).(string)
	if !ok {
		return ""
	}
	return userID
}

func workItemAssigneeNames(ctx context.Context, usersModel model.UsersModel, rows []*model.WorkItems) (map[string]string, error) {
	names := map[string]string{}
	if usersModel == nil {
		return names, nil
	}
	ids := map[string]struct{}{}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if id := strings.TrimSpace(nullableString(row.AssigneeUserId)); id != "" {
			ids[id] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return names, nil
	}
	users, err := usersModel.FindByIDs(ctx, mapKeys(ids))
	if err != nil {
		return nil, err
	}
	for _, user := range users {
		if user == nil {
			continue
		}
		id := strings.TrimSpace(user.Id)
		name := strings.TrimSpace(user.Username)
		if id != "" && name != "" {
			names[id] = name
		}
	}
	return names, nil
}

// nullableString 辅助函数
func nullableString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

func nullableStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	value := ns.String
	return &value
}

// loadFinalArtifacts 查询 work_item 的终稿产物摘要列表
func (s *WorkItemService) loadFinalArtifacts(workItemID string, cache *workItemListCache) []types.FinalArtifactSummary {
	if s.svcCtx.TaskArtifactsModel == nil {
		return []types.FinalArtifactSummary{}
	}
	artifacts, err := s.resolveFinalArtifactsByWorkItem(workItemID, cache)
	if err != nil || len(artifacts) == 0 {
		return []types.FinalArtifactSummary{}
	}
	out := make([]types.FinalArtifactSummary, 0, len(artifacts))
	for _, a := range artifacts {
		summary := types.FinalArtifactSummary{
			Id:        a.Id,
			FileName:  a.FileName.String,
			Title:     a.Title.String,
			Format:    a.Format,
			MimeType:  a.MimeType,
			SizeBytes: a.SizeBytes.Int64,
			CreatedAt: types.FormatTime(a.CreatedAt),
			UpdatedAt: types.FormatTime(a.UpdatedAt),
			SourceURL: strings.TrimSpace(a.SourceUrl.String),
		}
		if a.CreatedBy.Valid {
			if user, err := s.resolveUser(a.CreatedBy.String, cache); err == nil && user != nil {
				summary.Producer = &types.LifecycleUserSummary{
					ID:       user.Id,
					UserKey:  user.UserKey,
					Username: user.Username,
				}
				if user.AvatarURL.Valid {
					summary.Producer.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
				}
			}
		}
		out = append(out, summary)
	}
	return out
}

// buildWorkItemListCache 在 List 场景下批量预加载关联数据，
// 用于减少逐条组装列表时的查询扇出。
// 返回 error 交由上层决定是否回退到旧的逐条查询路径。
func (s *WorkItemService) buildWorkItemListCache(items []*model.WorkItems) (*workItemListCache, error) {
	if len(items) == 0 {
		return nil, nil
	}
	cache := &workItemListCache{
		requirementsByID:       make(map[string]*model.Requirements),
		nodesByID:              make(map[string]*model.RequirementNodes),
		rolesByID:              make(map[string]*model.Roles),
		usersByID:              make(map[string]*model.Users),
		artifactsByWorkItemID:  make(map[string][]*model.TaskArtifact),
		phasesByID:             make(map[string]*model.RequirementPhases),
		phasesByRequirementID:  make(map[string][]*model.RequirementPhases),
		phasesByRequirementSet: make(map[string]bool),
		nodesByPhaseID:         make(map[string][]*model.RequirementNodes),
		nodesByPhaseSet:        make(map[string]bool),
	}

	requirementIDSet := make(map[string]struct{})
	nodeIDSet := make(map[string]struct{})
	assigneeIDSet := make(map[string]struct{})
	workItemIDs := make([]string, 0, len(items))

	for _, wi := range items {
		if wi == nil {
			continue
		}
		workItemIDs = append(workItemIDs, wi.Id)
		if wi.RequirementId != "" {
			requirementIDSet[wi.RequirementId] = struct{}{}
		}
		if wi.RequirementNodeId != "" {
			nodeIDSet[wi.RequirementNodeId] = struct{}{}
		}
		if wi.AssigneeUserId.Valid && strings.TrimSpace(wi.AssigneeUserId.String) != "" {
			assigneeIDSet[strings.TrimSpace(wi.AssigneeUserId.String)] = struct{}{}
		}
	}

	requirementIDs := collectStringSetValues(requirementIDSet)
	nodeIDs := collectStringSetValues(nodeIDSet)

	// 列表每一行都需要需求标题，先按 requirement_id 批量加载。
	if len(requirementIDs) > 0 && s.svcCtx.RequirementsModel != nil {
		requirements, err := s.svcCtx.RequirementsModel.FindByIDs(s.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		for _, req := range requirements {
			cache.requirementsByID[req.Id] = req
		}
	}

	// requirement 类型行需要节点信息（标题/编码/角色）。
	if len(nodeIDs) > 0 && s.svcCtx.RequirementNodesModel != nil {
		nodes, err := s.svcCtx.RequirementNodesModel.FindByIDs(s.ctx, nodeIDs)
		if err != nil {
			return nil, err
		}
		roleIDSet := make(map[string]struct{})
		for _, node := range nodes {
			cache.nodesByID[node.Id] = node
			if strings.TrimSpace(node.RoleId) != "" {
				roleIDSet[strings.TrimSpace(node.RoleId)] = struct{}{}
			}
		}
		for _, wi := range items {
			if wi == nil {
				continue
			}
			if node := cache.nodesByID[wi.RequirementNodeId]; node != nil {
				if roleID := workItemRoleID(wi, node); roleID != "" {
					roleIDSet[roleID] = struct{}{}
				}
			}
		}
		// 节点主角色和任务规则角色统一批量加载，避免逐任务查询。
		roleIDs := collectStringSetValues(roleIDSet)
		if len(roleIDs) > 0 && s.svcCtx.RolesModel != nil {
			roles, roleErr := s.svcCtx.RolesModel.FindByIDs(s.ctx, roleIDs)
			if roleErr != nil {
				return nil, roleErr
			}
			for _, role := range roles {
				cache.rolesByID[role.Id] = role
			}
		}
	}

	// 终稿产物按行展示：一次批量拉取后按 work_item_id 分组缓存。
	if len(workItemIDs) > 0 && s.svcCtx.TaskArtifactsModel != nil {
		artifacts, err := s.svcCtx.TaskArtifactsModel.FindActiveByWorkItemIDs(s.ctx, workItemIDs, "FINAL")
		if err != nil {
			return nil, err
		}
		for _, artifact := range artifacts {
			if artifact == nil || !artifact.WorkItemId.Valid {
				continue
			}
			workItemID := strings.TrimSpace(artifact.WorkItemId.String)
			if workItemID == "" {
				continue
			}
			cache.artifactsByWorkItemID[workItemID] = append(cache.artifactsByWorkItemID[workItemID], artifact)
			// 产物创建人信息属于响应摘要字段，合并到用户批量加载集合。
			if artifact.CreatedBy.Valid && strings.TrimSpace(artifact.CreatedBy.String) != "" {
				assigneeIDSet[strings.TrimSpace(artifact.CreatedBy.String)] = struct{}{}
			}
		}
	}

	// 负责人与产物创建人都来自 users 表，合并后一次批量查询。
	userIDs := collectStringSetValues(assigneeIDSet)
	if len(userIDs) > 0 && s.svcCtx.UsersModel != nil {
		users, err := s.svcCtx.UsersModel.FindByIDs(s.ctx, userIDs)
		if err != nil {
			return nil, err
		}
		for _, user := range users {
			cache.usersByID[user.Id] = user
		}
	}

	// 就绪态计算会反复读取 phase/node 拓扑，这里按 requirement 预加载并缓存。
	if len(requirementIDs) > 0 && s.svcCtx.RequirementPhasesModel != nil {
		phases, err := s.svcCtx.RequirementPhasesModel.FindByRequirements(s.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		phaseIDSet := make(map[string]struct{})
		for _, requirementID := range requirementIDs {
			cache.phasesByRequirementSet[requirementID] = true
		}
		for _, phase := range phases {
			cache.phasesByID[phase.Id] = phase
			cache.phasesByRequirementID[phase.RequirementId] = append(cache.phasesByRequirementID[phase.RequirementId], phase)
			phaseIDSet[phase.Id] = struct{}{}
		}
		phaseIDs := collectStringSetValues(phaseIDSet)
		if len(phaseIDs) > 0 && s.svcCtx.RequirementNodesModel != nil {
			for _, phaseID := range phaseIDs {
				cache.nodesByPhaseSet[phaseID] = true
			}
			phaseNodes, nodeErr := s.svcCtx.RequirementNodesModel.FindByPhases(s.ctx, phaseIDs)
			if nodeErr != nil {
				return nil, nodeErr
			}
			for _, node := range phaseNodes {
				cache.nodesByPhaseID[node.RequirementPhaseId] = append(cache.nodesByPhaseID[node.RequirementPhaseId], node)
				if _, exists := cache.nodesByID[node.Id]; !exists {
					cache.nodesByID[node.Id] = node
				}
			}
		}
	}

	return cache, nil
}

func (s *WorkItemService) resolveRequirement(id string, cache *workItemListCache) (*model.Requirements, error) {
	id = strings.TrimSpace(id)
	if cache != nil {
		if row, ok := cache.requirementsByID[id]; ok {
			return row, nil
		}
	}
	return s.svcCtx.RequirementsModel.FindOne(s.ctx, id)
}

func (s *WorkItemService) resolveRequirementNode(id string, cache *workItemListCache) (*model.RequirementNodes, error) {
	id = strings.TrimSpace(id)
	if cache != nil {
		if row, ok := cache.nodesByID[id]; ok {
			return row, nil
		}
	}
	return s.svcCtx.RequirementNodesModel.FindOne(s.ctx, id)
}

func (s *WorkItemService) resolveRequirementPhase(id string, cache *workItemListCache) (*model.RequirementPhases, error) {
	id = strings.TrimSpace(id)
	if cache != nil {
		if row, ok := cache.phasesByID[id]; ok {
			return row, nil
		}
	}
	return s.svcCtx.RequirementPhasesModel.FindOne(s.ctx, id)
}

func (s *WorkItemService) resolveRole(id string, cache *workItemListCache) (*model.Roles, error) {
	id = strings.TrimSpace(id)
	if cache != nil {
		if row, ok := cache.rolesByID[id]; ok {
			return row, nil
		}
	}
	return s.svcCtx.RolesModel.FindOne(s.ctx, id)
}

func (s *WorkItemService) resolveUser(id string, cache *workItemListCache) (*model.Users, error) {
	id = strings.TrimSpace(id)
	if cache != nil {
		if row, ok := cache.usersByID[id]; ok {
			return row, nil
		}
	}
	return s.svcCtx.UsersModel.FindOne(s.ctx, id)
}

func (s *WorkItemService) resolveFinalArtifactsByWorkItem(workItemID string, cache *workItemListCache) ([]*model.TaskArtifact, error) {
	workItemID = strings.TrimSpace(workItemID)
	if cache != nil {
		if rows, ok := cache.artifactsByWorkItemID[workItemID]; ok {
			return rows, nil
		}
		return []*model.TaskArtifact{}, nil
	}
	return s.svcCtx.TaskArtifactsModel.FindActiveByWorkItemID(s.ctx, workItemID, "FINAL")
}

func (s *WorkItemService) findPreviousPhases(requirementID string, phaseOrder int64, cache *workItemListCache) ([]*model.RequirementPhases, error) {
	requirementID = strings.TrimSpace(requirementID)
	if cache != nil && cache.phasesByRequirementSet[requirementID] {
		phases := cache.phasesByRequirementID[requirementID]
		result := make([]*model.RequirementPhases, 0, len(phases))
		for _, phase := range phases {
			if phase.PhaseOrder < phaseOrder {
				result = append(result, phase)
			}
		}
		return result, nil
	}
	return s.svcCtx.RequirementPhasesModel.FindByRequirementAndOrderLessThan(s.ctx, requirementID, phaseOrder)
}

func (s *WorkItemService) findPreviousNodesInPhase(phaseID string, sortOrder int64, cache *workItemListCache) ([]*model.RequirementNodes, error) {
	phaseID = strings.TrimSpace(phaseID)
	if cache != nil && cache.nodesByPhaseSet[phaseID] {
		nodes := cache.nodesByPhaseID[phaseID]
		result := make([]*model.RequirementNodes, 0, len(nodes))
		for _, node := range nodes {
			if node.SortOrder < sortOrder {
				result = append(result, node)
			}
		}
		return result, nil
	}
	return s.svcCtx.RequirementNodesModel.FindByPhaseAndSortOrderLessThan(s.ctx, phaseID, sortOrder)
}

func (s *WorkItemService) findNodesByPhase(phaseID string, cache *workItemListCache) ([]*model.RequirementNodes, error) {
	phaseID = strings.TrimSpace(phaseID)
	if cache != nil && cache.nodesByPhaseSet[phaseID] {
		return cache.nodesByPhaseID[phaseID], nil
	}
	return s.svcCtx.RequirementNodesModel.FindByPhase(s.ctx, phaseID)
}

func collectStringSetValues(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

// resolveRequirementMemberRoleIDs 解析需求的成员角色，返回对应的 role_id 列表
func resolveRequirementMemberRoleIDs(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) []string {
	req, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil || req == nil {
		return nil
	}
	if req.Extra == "" {
		return nil
	}

	var extraData map[string]interface{}
	if err := json.Unmarshal([]byte(req.Extra), &extraData); err != nil {
		return nil
	}
	lifecycle, ok := extraData["lifecycle"].(map[string]interface{})
	if !ok {
		return nil
	}
	membersRaw, ok := lifecycle["members"].([]interface{})
	if !ok || len(membersRaw) == 0 {
		return nil
	}

	// 提取 roleKey 列表
	roleKeys := make([]string, 0, len(membersRaw))
	for _, m := range membersRaw {
		if member, ok := m.(map[string]interface{}); ok {
			if rk, ok := member["roleKey"].(string); ok && rk != "" {
				roleKeys = append(roleKeys, rk)
			}
		}
	}
	if len(roleKeys) == 0 {
		return nil
	}

	// roleKey -> role_id
	roleIDs := make([]string, 0, len(roleKeys))
	for _, rk := range roleKeys {
		role, err := svcCtx.RolesModel.FindOneByRoleKey(ctx, rk)
		if err != nil {
			logx.WithContext(ctx).Infof("resolveRequirementMemberRoleIDs: role %s not found", rk)
			continue
		}
		roleIDs = append(roleIDs, role.Id)
	}
	return roleIDs
}

func nullableRuleString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}
