package logic

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

const agentDefaultWorkItemPriority = "P2"

var ErrAgentWorkItemStatusPermissionDenied = errors.New("您没有权限更新此子任务状态，仅负责人或管理员可操作")

type agentWorkItemFields struct {
	Description string `json:"description,omitempty"`
	Priority    string `json:"priority,omitempty"`
}

func decodeAgentWorkItemCreateArguments(raw json.RawMessage) (types.AgentWorkItemCreateArguments, error) {
	var arguments types.AgentWorkItemCreateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	arguments.NodeID = strings.TrimSpace(arguments.NodeID)
	arguments.Title = strings.TrimSpace(arguments.Title)
	arguments.Description = strings.TrimSpace(arguments.Description)
	arguments.AssigneeUserID = strings.TrimSpace(arguments.AssigneeUserID)
	arguments.Priority = strings.TrimSpace(arguments.Priority)
	if arguments.Priority == "" {
		arguments.Priority = agentDefaultWorkItemPriority
	}
	if err := validateAgentWorkItemCreateArguments(arguments); err != nil {
		return arguments, err
	}
	if arguments.AssigneeUserID != "" {
		parsedAssigneeID, _ := uuid.Parse(arguments.AssigneeUserID)
		arguments.AssigneeUserID = parsedAssigneeID.String()
	}
	return arguments, nil
}

// assignee_user_id 不强制：模型不一定能确定经办人，允许留空调用。
// 但 T74（QC 2026-08-25）起「留空」不再等于「建成未分配」——CreateWorkItem 会在进事务前
// 把空值填成创建人本人（口径与建 Bug/建需求一致），2026-08-14 那版「留空建成未分配交给人工补」
// 的口径已作废。这里仍不强制，是为了让模型可以放心留空，而不是为了保留未分配态。
func validateAgentWorkItemCreateArguments(arguments types.AgentWorkItemCreateArguments) error {
	if arguments.RequirementID == "" || arguments.NodeID == "" || arguments.Title == "" {
		return fmt.Errorf("%w: requirement_id, node_id and title are required", ErrAgentValidation)
	}
	if arguments.AssigneeUserID != "" {
		if _, err := uuid.Parse(arguments.AssigneeUserID); err != nil {
			return fmt.Errorf("%w: assignee_user_id must be a UUID", ErrAgentValidation)
		}
	}
	if !isValidPriority(arguments.Priority) {
		return fmt.Errorf("%w: priority must be one of P0, P1, P2, P3", ErrAgentValidation)
	}
	if arguments.EstimateDays != nil && *arguments.EstimateDays <= 0 {
		return fmt.Errorf("%w: estimate_days must be positive", ErrAgentValidation)
	}
	start, err := parseAgentWorkItemOptionalTime(arguments.PlannedStartAt, "planned_start_at")
	if err != nil {
		return err
	}
	end, err := parseAgentWorkItemOptionalTime(arguments.PlannedEndAt, "planned_end_at")
	if err != nil {
		return err
	}
	if !start.IsZero() && !end.IsZero() && start.After(end) {
		return fmt.Errorf("%w: planned_start_at must not be after planned_end_at", ErrAgentValidation)
	}
	return nil
}

func decodeAgentWorkItemUpdateArguments(raw json.RawMessage) (types.AgentWorkItemUpdateArguments, error) {
	var arguments types.AgentWorkItemUpdateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.WorkItemID = strings.TrimSpace(arguments.WorkItemID)
	if arguments.WorkItemID == "" {
		return arguments, fmt.Errorf("%w: work_item_id is required", ErrAgentValidation)
	}
	if agentWorkItemPatchEmpty(arguments.Patch) {
		return arguments, fmt.Errorf("%w: patch must contain at least one field", ErrAgentValidation)
	}
	if arguments.Patch.Title != nil {
		value := strings.TrimSpace(*arguments.Patch.Title)
		arguments.Patch.Title = &value
		if value == "" {
			return arguments, fmt.Errorf("%w: title cannot be empty", ErrAgentValidation)
		}
	}
	if arguments.Patch.Description != nil {
		value := strings.TrimSpace(*arguments.Patch.Description)
		arguments.Patch.Description = &value
	}
	if arguments.Patch.Priority != nil {
		value := strings.TrimSpace(*arguments.Patch.Priority)
		arguments.Patch.Priority = &value
		if !isValidPriority(value) {
			return arguments, fmt.Errorf("%w: priority must be one of P0, P1, P2, P3", ErrAgentValidation)
		}
	}
	if arguments.Patch.AssigneeUserID != nil {
		value := strings.TrimSpace(*arguments.Patch.AssigneeUserID)
		arguments.Patch.AssigneeUserID = &value
		if value == "" {
			return arguments, fmt.Errorf("%w: assignee_user_id cannot be empty", ErrAgentValidation)
		}
		parsed, err := uuid.Parse(value)
		if err != nil {
			return arguments, fmt.Errorf("%w: assignee_user_id must be a UUID", ErrAgentValidation)
		}
		canonical := parsed.String()
		arguments.Patch.AssigneeUserID = &canonical
	}
	if arguments.Patch.Status != nil {
		value := strings.TrimSpace(*arguments.Patch.Status)
		arguments.Patch.Status = &value
		if _, ok := agentWorkItemStatuses[value]; !ok {
			return arguments, fmt.Errorf("%w: status must be pending, in_progress, completed or skipped", ErrAgentValidation)
		}
	}
	if arguments.Patch.EstimateDays != nil && *arguments.Patch.EstimateDays <= 0 {
		return arguments, fmt.Errorf("%w: estimate_days must be positive", ErrAgentValidation)
	}
	for name, value := range map[string]*string{"planned_start_at": arguments.Patch.PlannedStartAt, "planned_end_at": arguments.Patch.PlannedEndAt} {
		if value != nil {
			trimmed := strings.TrimSpace(*value)
			*value = trimmed
			if _, err := parseAgentWorkItemOptionalTime(trimmed, name); err != nil {
				return arguments, err
			}
		}
	}
	return arguments, nil
}

func decodeAgentWorkItemDeleteArguments(raw json.RawMessage) (types.AgentWorkItemDeleteArguments, error) {
	var arguments types.AgentWorkItemDeleteArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.WorkItemID = strings.TrimSpace(arguments.WorkItemID)
	if arguments.WorkItemID == "" {
		return arguments, fmt.Errorf("%w: work_item_id is required", ErrAgentValidation)
	}
	return arguments, nil
}

func agentWorkItemPatchEmpty(patch types.AgentWorkItemPatch) bool {
	return patch.Title == nil && patch.Description == nil && patch.Priority == nil && patch.AssigneeUserID == nil &&
		patch.Status == nil && patch.PlannedStartAt == nil && patch.PlannedEndAt == nil && patch.EstimateDays == nil
}

func parseAgentWorkItemOptionalTime(raw, field string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(types.TimeFormatDate, strings.TrimSpace(raw))
	if err != nil || parsed.IsZero() {
		return time.Time{}, fmt.Errorf("%w: %s must be a valid ISO date", ErrAgentValidation, field)
	}
	return parsed.UTC(), nil
}

func validateAgentWorkItemPatchAgainstDates(patch types.AgentWorkItemPatch, currentStart, currentEnd time.Time) error {
	start, end := currentStart, currentEnd
	var err error
	if patch.PlannedStartAt != nil {
		start, err = parseAgentWorkItemOptionalTime(*patch.PlannedStartAt, "planned_start_at")
		if err != nil {
			return err
		}
	}
	if patch.PlannedEndAt != nil {
		end, err = parseAgentWorkItemOptionalTime(*patch.PlannedEndAt, "planned_end_at")
		if err != nil {
			return err
		}
	}
	if !start.IsZero() && !end.IsZero() && start.After(end) {
		return fmt.Errorf("%w: planned_start_at must not be after planned_end_at", ErrAgentValidation)
	}
	return nil
}

func mergeAgentWorkItemFields(raw string, description, priority *string) (string, error) {
	root := map[string]json.RawMessage{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &root); err != nil {
			return "", fmt.Errorf("decode work item extra: %w", err)
		}
	}
	fields := map[string]json.RawMessage{}
	if existing := root["agent_fields"]; len(existing) > 0 && string(existing) != "null" {
		if err := json.Unmarshal(existing, &fields); err != nil {
			return "", fmt.Errorf("decode work item agent_fields: %w", err)
		}
	}
	if description != nil {
		encoded, err := json.Marshal(*description)
		if err != nil {
			return "", err
		}
		fields["description"] = encoded
	}
	if priority != nil {
		encoded, err := json.Marshal(*priority)
		if err != nil {
			return "", err
		}
		fields["priority"] = encoded
	}
	encodedFields, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	root["agent_fields"] = encodedFields
	payload, err := json.Marshal(root)
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

func agentWorkItemFieldsFromExtra(raw string) agentWorkItemFields {
	var root map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &root) != nil {
		return agentWorkItemFields{}
	}
	var encodedFields map[string]json.RawMessage
	if json.Unmarshal(root["agent_fields"], &encodedFields) != nil {
		return agentWorkItemFields{}
	}
	fields := agentWorkItemFields{}
	_ = json.Unmarshal(encodedFields["description"], &fields.Description)
	_ = json.Unmarshal(encodedFields["priority"], &fields.Priority)
	return fields
}

func (l *AgentMCPLogic) CreateWorkItem(req *types.AgentWorkItemCreateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: body is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentWorkItemCreateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 与读工具同口径：requirement_id 也接受 REQ-XXXX 与纯数字。
	// 必须在与 path 参数比对之前完成解析，否则"path 给 UUID、arguments 给编号"
	// 这种完全合理的组合会被判成两者不一致。
	if resolvedRequirementID, resolveErr := l.resolveAgentRequirementRef(arguments.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.RequirementID = resolvedRequirementID
	}
	if err := validateAgentWriteRequest(req, "codrive.work_item.create"); err != nil {
		return nil, err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	arguments.AssigneeUserID = defaultAgentWorkItemAssignee(arguments.AssigneeUserID, actorID)
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{ActionID: actionID, Tool: "codrive.work_item.create", Intent: "work_item.create", ResourceType: "WORK_ITEM", RequirementID: arguments.RequirementID, ActionType: "AGENT_WORK_ITEM_CREATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if err := tx.prepareAgentWorkItemCreateExecution(arguments); err != nil {
			return nil, err
		}
		return tx.createAgentWorkItem(arguments, actorID, actionID)
	})
}

func (l *AgentMCPLogic) UpdateWorkItem(workItemID string, req *types.AgentWorkItemUpdateRequest) (*types.AgentActionResponse, error) {
	if req == nil || strings.TrimSpace(workItemID) == "" {
		return nil, fmt.Errorf("%w: work item id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentWorkItemUpdateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// REQ-3774 A：两边都先解析成稳定 ID 再比对。必须在比对**之前**做——
	// 否则"path 给 uuid、arguments 给 WI-123"这种完全合理的组合会被判成两者不一致
	// （与 requirement 那几个写入口同一条教训）。
	if resolved, resolveErr := l.resolveAgentWorkItemRef(arguments.WorkItemID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.WorkItemID = resolved
	}
	if resolved, resolveErr := l.resolveAgentWorkItemRef(workItemID); resolveErr != nil {
		return nil, resolveErr
	} else {
		workItemID = resolved
	}
	if arguments.WorkItemID != strings.TrimSpace(workItemID) {
		return nil, fmt.Errorf("%w: work_item_id must match path id", ErrAgentValidation)
	}
	if err := validateAgentWriteRequest(req, "codrive.work_item.update"); err != nil {
		return nil, err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{ActionID: actionID, Tool: "codrive.work_item.update", Intent: "work_item.update", ResourceType: "WORK_ITEM", ResourceID: arguments.WorkItemID, ActionType: "AGENT_WORK_ITEM_UPDATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		row, err := tx.prepareAgentWorkItemUpdateExecution(arguments)
		if err != nil {
			return nil, err
		}
		return tx.updateAgentWorkItem(row, arguments.Patch, actorID, actionID)
	})
}

func (l *AgentMCPLogic) DeleteWorkItem(workItemID string, req *types.AgentWorkItemDeleteRequest) (*types.AgentActionResponse, error) {
	if req == nil || strings.TrimSpace(workItemID) == "" {
		return nil, fmt.Errorf("%w: work item id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentWorkItemDeleteArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// REQ-3774 A：两边都先解析成稳定 ID 再比对。必须在比对**之前**做——
	// 否则"path 给 uuid、arguments 给 WI-123"这种完全合理的组合会被判成两者不一致
	// （与 requirement 那几个写入口同一条教训）。
	if resolved, resolveErr := l.resolveAgentWorkItemRef(arguments.WorkItemID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.WorkItemID = resolved
	}
	if resolved, resolveErr := l.resolveAgentWorkItemRef(workItemID); resolveErr != nil {
		return nil, resolveErr
	} else {
		workItemID = resolved
	}
	if arguments.WorkItemID != strings.TrimSpace(workItemID) {
		return nil, fmt.Errorf("%w: work_item_id must match path id", ErrAgentValidation)
	}
	if err := validateAgentWriteRequest(req, "codrive.work_item.delete"); err != nil {
		return nil, err
	}
	if _, err := GetUserIDFromCtx(l.ctx); err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{ActionID: actionID, Tool: "codrive.work_item.delete", Intent: "work_item.delete", ResourceType: "WORK_ITEM", ResourceID: arguments.WorkItemID, ActionType: "AGENT_WORK_ITEM_DELETE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.deleteAgentWorkItem(arguments.WorkItemID, actionID)
	})
}

// defaultAgentWorkItemAssignee 实现 T74（QC 2026-08-25）：建工作项未指定经办人时挂创建人本人，
// 不再建成「未分配」。这补齐的是 2026-08-14 旧口径与 T63/T66c/T69.1/T69.2 的最后一处不一致——
// 建 Bug、单条/批量建需求都已是「未指定就挂创建人」，只有工作项还留空。
//
// 调用点放在进事务之前，是为了让 prepareAgentWorkItemCreateExecution 的用户存在性校验/加锁
// 与显式指定经办人走完全相同的一条路径，不额外开一个只有默认值才走的旁路。
// 只作用于创建：更新路径不传 assignee 仍然表示「不动这个字段」，不能被默认值覆盖。
func defaultAgentWorkItemAssignee(assigneeUserID, actorID string) string {
	if strings.TrimSpace(assigneeUserID) != "" {
		return assigneeUserID
	}
	// actorID 取不到时保持空值，宁可维持旧的未分配行为，也不写入一个空串当经办人。
	return strings.TrimSpace(actorID)
}

func (l *AgentMCPLogic) prepareAgentWorkItemCreateExecution(arguments types.AgentWorkItemCreateArguments) error {
	_, _, _, err := l.lockAgentWorkItemDependencies(arguments.RequirementID, arguments.NodeID, []string{arguments.AssigneeUserID})
	if err != nil {
		return err
	}
	return nil
}

func (l *AgentMCPLogic) prepareAgentWorkItemUpdateExecution(arguments types.AgentWorkItemUpdateArguments) (*model.WorkItems, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var initial model.WorkItems
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").Where("id = ? AND deleted_at IS NULL", arguments.WorkItemID).Take(&initial).Error; err != nil {
		return nil, err
	}
	assigneeChangeRequested := arguments.Patch.AssigneeUserID != nil &&
		!sameAgentWorkItemAssignee(*arguments.Patch.AssigneeUserID, nullableString(initial.AssigneeUserId))
	userIDs := []string{}
	if assigneeChangeRequested {
		userIDs = []string{*arguments.Patch.AssigneeUserID}
	}
	requirement, node, _, err := l.lockAgentWorkItemDependencies(initial.RequirementId, initial.RequirementNodeId, userIDs)
	if err != nil {
		return nil, err
	}
	var locked model.WorkItems
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", arguments.WorkItemID).Take(&locked).Error; err != nil {
		return nil, err
	}
	if locked.RequirementId != requirement.Id || locked.RequirementNodeId != node.Id || locked.WorkItemType == "bug" {
		return nil, fmt.Errorf("%w: work item relation changed or is unsupported", ErrAgentValidation)
	}
	if arguments.Patch.Status != nil {
		if err := l.ensureAgentWorkItemStatusUpdatePermission(&locked, requirement); err != nil {
			return nil, err
		}
	}
	if arguments.Patch.AssigneeUserID != nil && !assigneeChangeRequested &&
		!sameAgentWorkItemAssignee(*arguments.Patch.AssigneeUserID, nullableString(locked.AssigneeUserId)) {
		return nil, fmt.Errorf("%w: work item assignee changed, retry the update", ErrAgentValidation)
	}
	if err := validateAgentWorkItemPatchAgainstDates(arguments.Patch, locked.PlannedStartAt.Time, locked.PlannedEndAt.Time); err != nil {
		return nil, err
	}
	return &locked, nil
}

// ensureAgentWorkItemStatusUpdatePermission is intentionally scoped to the
// Agent/MCP write path. The public WorkItemService keeps its existing contract.
func (l *AgentMCPLogic) ensureAgentWorkItemStatusUpdatePermission(workItem *model.WorkItems, requirement *model.Requirements) error {
	if l == nil || l.svcCtx == nil || workItem == nil {
		return fmt.Errorf("work item status permission is not configured")
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if workItem.AssigneeUserId.Valid && sameAgentWorkItemAssignee(actorID, workItem.AssigneeUserId.String) {
		return nil
	}

	// A system administrator is global. Do not trust the generic
	// is_space_admin context flag here because Agent work-item routes do not
	// resolve the target work item's space in middleware.
	if l.lifecycle != nil && l.lifecycle.isSystemAdmin() {
		return nil
	}
	if l.svcCtx.RoleAssignmentsModel == nil {
		return fmt.Errorf("role assignments model not configured")
	}
	isSystemAdmin, err := l.svcCtx.RoleAssignmentsModel.IsSystemAdmin(l.ctx, actorID)
	if err != nil {
		return err
	}
	if isSystemAdmin {
		return nil
	}

	if requirement == nil || !requirement.ProjectId.Valid || strings.TrimSpace(requirement.ProjectId.String) == "" {
		return ErrAgentWorkItemStatusPermissionDenied
	}
	if l.svcCtx.ProjectsModel == nil {
		return fmt.Errorf("projects model not configured")
	}
	spaceID, err := l.svcCtx.ProjectsModel.GetSpaceIDByProjectID(l.ctx, strings.TrimSpace(requirement.ProjectId.String))
	if err != nil {
		return err
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return ErrAgentWorkItemStatusPermissionDenied
	}
	isSpaceAdmin, err := l.svcCtx.RoleAssignmentsModel.IsSpaceAdmin(l.ctx, actorID, spaceID)
	if err != nil {
		return err
	}
	if !isSpaceAdmin {
		return ErrAgentWorkItemStatusPermissionDenied
	}
	return nil
}

func sameAgentWorkItemAssignee(left, right string) bool {
	normalize := func(raw string) string {
		id := strings.TrimSpace(raw)
		if parsed, err := uuid.Parse(id); err == nil {
			return parsed.String()
		}
		return id
	}
	return normalize(left) == normalize(right)
}

func (l *AgentMCPLogic) lockAgentWorkItemDependencies(requirementID, nodeID string, userIDs []string) (*model.Requirements, *model.RequirementNodes, []*model.Users, error) {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementsModel == nil {
		return nil, nil, nil, fmt.Errorf("database not configured")
	}
	requirement, err := findRequirementForUpdate(l.ctx, l.svcCtx, requirementID)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := l.lifecycle.ensureRequirementModifiableRow(requirementID, requirement); err != nil {
		return nil, nil, nil, err
	}
	var node model.RequirementNodes
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", nodeID).Take(&node).Error; err != nil {
		return nil, nil, nil, err
	}
	if node.RequirementId != requirementID {
		return nil, nil, nil, fmt.Errorf("%w: node does not accept work item changes", ErrAgentValidation)
	}
	normalizedUserIDs := make([]string, 0, len(userIDs))
	for _, raw := range userIDs {
		id := strings.TrimSpace(raw)
		if parsed, parseErr := uuid.Parse(id); parseErr == nil {
			id = parsed.String()
		}
		normalizedUserIDs = append(normalizedUserIDs, id)
	}
	ids := sortedUniqueAgentCreateLockValues(normalizedUserIDs...)
	users := make([]*model.Users, 0, len(ids))
	if len(ids) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").Clauses(clause.Locking{Strength: "SHARE"}).Where("id IN ? AND deleted_at IS NULL", ids).Order("id ASC").Find(&users).Error; err != nil {
			return nil, nil, nil, err
		}
		if len(users) != len(ids) {
			return nil, nil, nil, fmt.Errorf("%w: one or more assignee users do not exist", ErrAgentValidation)
		}
	}
	return requirement, &node, users, nil
}

func (l *AgentMCPLogic) createAgentWorkItem(arguments types.AgentWorkItemCreateArguments, actorID, actionID string) (*types.AgentActionResponse, error) {
	service := newAgentTransactionWorkItemService(l)
	// The surrounding Agent action already owns the database transaction. The
	// created event must be inserted into that transaction before it commits;
	// an after-commit goroutine can lose the event while the WorkItem survives.
	service.webhookInTransaction = true
	row, _, err := service.createRow(&types.CreateWorkItemRequest{RequirementId: arguments.RequirementID, RequirementNodeId: arguments.NodeID, WorkItemType: "requirement", Title: arguments.Title, Description: arguments.Description, AssigneeUserId: arguments.AssigneeUserID, Status: "pending", PlannedStartAt: arguments.PlannedStartAt, PlannedEndAt: arguments.PlannedEndAt, EstimateDays: arguments.EstimateDays}, false)
	if err != nil {
		return nil, err
	}
	row.Extra, err = mergeAgentWorkItemFields(row.Extra, &arguments.Description, &arguments.Priority)
	if err != nil {
		return nil, err
	}
	row.CreatedBy = sql.NullString{String: actorID, Valid: actorID != ""}
	row.UpdatedBy = row.CreatedBy
	if err := l.svcCtx.WorkItemsModel.UpdateRuntimeFields(l.ctx, row); err != nil {
		return nil, err
	}
	if result := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").Where("id = ?", row.Id).Updates(map[string]any{"created_by": actorID, "updated_by": actorID}); result.Error != nil {
		return nil, result.Error
	}
	result := l.withAgentWorkItemNo(agentWorkItemResult(row), row.Id)
	return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: actionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID), ChangeRecords: []types.AgentChangeRecord{{Field: "work_item.created", Before: nil, After: result}}}, nil
}

func (l *AgentMCPLogic) updateAgentWorkItem(before *model.WorkItems, patch types.AgentWorkItemPatch, actorID, actionID string) (*types.AgentActionResponse, error) {
	if before == nil {
		return nil, model.ErrNotFound
	}
	if before.WorkItemType == "review" && (patch.Description != nil || patch.Priority != nil) {
		return nil, fmt.Errorf("review work items are system-managed; only the assignee can be changed")
	}
	beforeResult := l.withAgentWorkItemNo(agentWorkItemResult(before), before.Id)
	servicePatch := &types.PatchWorkItemRequest{Title: patch.Title, Description: patch.Description, Status: patch.Status, AssigneeUserId: patch.AssigneeUserID, PlannedStartAt: nullableStringFromPtr(patch.PlannedStartAt), PlannedEndAt: nullableStringFromPtr(patch.PlannedEndAt)}
	if patch.EstimateDays != nil {
		servicePatch.EstimateDays = types.NullableFloat64{Set: true, Value: *patch.EstimateDays}
	}
	workItemService := newAgentTransactionWorkItemService(l)
	after, err := workItemService.patchRow(before.Id, servicePatch)
	if err != nil {
		return nil, err
	}
	if patch.Description != nil || patch.Priority != nil {
		after.Extra, err = mergeAgentWorkItemFields(after.Extra, patch.Description, patch.Priority)
		if err != nil {
			return nil, err
		}
	}
	after.UpdatedBy = sql.NullString{String: actorID, Valid: actorID != ""}
	if err := l.svcCtx.WorkItemsModel.UpdateRuntimeFields(l.ctx, after); err != nil {
		return nil, err
	}
	if patch.Priority != nil {
		if err := workItemService.enqueueTaskProgressPatch(after, []string{"AGENT_PRIORITY"}); err != nil {
			return nil, err
		}
	}
	afterResult := l.withAgentWorkItemNo(agentWorkItemResult(after), after.Id)
	changes := agentWorkItemChangeRecords(beforeResult, afterResult)
	return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: actionID, Result: afterResult, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID), ChangeRecords: changes}, nil
}

// deleteAgentWorkItem deliberately delegates all authorization and deletion
// protection checks to the canonical platform service. The Agent layer only
// adds the confirmed-write envelope, result contract and synchronous audit.
func (l *AgentMCPLogic) deleteAgentWorkItem(workItemID, actionID string) (*types.AgentActionResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	before, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err != nil {
		return nil, err
	}
	// 编号要在删除**之前**读——删掉之后再查就只剩空串，
	// 返回体里没编号，MCP 侧用 WI-123 发起的删除又会退回"无法校验"。
	beforeResult := l.withAgentWorkItemNo(agentWorkItemResult(before), workItemID)
	if err := newAgentTransactionWorkItemService(l).Delete(workItemID); err != nil {
		return nil, err
	}
	result := make(map[string]any, len(beforeResult)+1)
	for key, value := range beforeResult {
		result[key] = value
	}
	result["deleted"] = true
	return &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID, Result: result,
		ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
		ChangeRecords: []types.AgentChangeRecord{{Field: "work_item.deleted", Before: beforeResult, After: nil}},
	}, nil
}

func agentWorkItemResult(row *model.WorkItems) map[string]any {
	fields := agentWorkItemFieldsFromExtra(row.Extra)
	description := row.Description
	if description == "" {
		description = fields.Description
	}
	var estimate any
	if row.EstimateDays.Valid {
		if value, err := strconv.ParseFloat(row.EstimateDays.String, 64); err == nil {
			estimate = value
		}
	}
	return map[string]any{"id": row.Id, "work_item_id": row.Id, "requirement_id": row.RequirementId, "node_id": row.RequirementNodeId, "title": row.Title, "description": description, "priority": fields.Priority, "assignee_user_id": nullableString(row.AssigneeUserId), "status": row.Status, "planned_start_at": types.FormatTimePtr(row.PlannedStartAt.Time), "planned_end_at": types.FormatTimePtr(row.PlannedEndAt.Time), "estimate_days": estimate, "updated_at": types.FormatTime(row.UpdatedAt)}
}

func agentWorkItemChangeRecords(before, after map[string]any) []types.AgentChangeRecord {
	fields := []string{"title", "description", "priority", "assignee_user_id", "status", "planned_start_at", "planned_end_at", "estimate_days"}
	changes := make([]types.AgentChangeRecord, 0, len(fields))
	for _, field := range fields {
		if !reflect.DeepEqual(before[field], after[field]) {
			changes = append(changes, types.AgentChangeRecord{Field: field, Before: before[field], After: after[field]})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })
	return changes
}

func newAgentTransactionWorkItemService(l *AgentMCPLogic) *WorkItemService {
	service := NewWorkItemService(l.ctx, l.svcCtx)
	if l != nil && l.lifecycle != nil {
		service.afterCommit = l.lifecycle.afterCommit
	}
	return service
}

func nullableStringFromPtr(p *string) types.NullableString {
	if p == nil {
		return types.NullableString{}
	}
	return types.NullableString{Set: true, Value: *p}
}
