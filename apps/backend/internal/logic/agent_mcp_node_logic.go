package logic

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm/clause"
)

const (
	agentNodeAssignMaxAssignments = 50
	agentNodeAssignMaxMembers     = 50
)

type AgentBusinessRuleBlockedError struct {
	Blockers []types.AgentBlocker
}

func (e *AgentBusinessRuleBlockedError) Error() string {
	if e == nil || len(e.Blockers) == 0 {
		return ErrAgentBusinessRule.Error()
	}
	return fmt.Sprintf("%s: %d blocker(s)", ErrAgentBusinessRule.Error(), len(e.Blockers))
}

func (e *AgentBusinessRuleBlockedError) Unwrap() error { return ErrAgentBusinessRule }

type agentNodeCompletionWorkItem struct {
	ID             string
	Title          string
	Status         string
	AssigneeUserID sql.NullString `gorm:"column:assignee_user_id"`
}

type agentNodeCompletionMember struct {
	UserID string `gorm:"column:user_id"`
}

type agentNodeCompletionSnapshot struct {
	Requirement *model.Requirements
	Node        *model.RequirementNodes
	WorkItems   []agentNodeCompletionWorkItem
	Members     []agentNodeCompletionMember
}

func decodeAgentNodeTransitionArguments(raw []byte) (types.AgentNodeTransitionArguments, error) {
	var arguments types.AgentNodeTransitionArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	arguments.NodeID = strings.TrimSpace(arguments.NodeID)
	arguments.Transition = strings.TrimSpace(arguments.Transition)
	arguments.CompletionNote = strings.TrimSpace(arguments.CompletionNote)
	if arguments.RequirementID == "" {
		return arguments, fmt.Errorf("%w: requirement_id is required", ErrAgentValidation)
	}
	if arguments.NodeID == "" {
		return arguments, fmt.Errorf("%w: node_id is required", ErrAgentValidation)
	}
	if arguments.Transition != "complete" && arguments.Transition != "rollback" && arguments.Transition != "complete_own_part" {
		return arguments, fmt.Errorf("%w: unknown transition", ErrAgentValidation)
	}
	if arguments.Transition != "complete" && arguments.PreviewToken == "" {
		return arguments, fmt.Errorf("%w: preview_token required", ErrAgentValidation)
	}
	if len([]rune(arguments.CompletionNote)) > 2000 {
		return arguments, fmt.Errorf("%w: completion_note cannot exceed 2000 characters", ErrAgentValidation)
	}
	return arguments, nil
}

func (l *AgentMCPLogic) CompleteNode(requirementID, nodeID string, req *types.AgentNodeTransitionRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: requirement id, node id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentNodeTransitionArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	if arguments.Transition != "complete" {
		return nil, ErrAgentValidation
	}
	// 与读工具同口径：requirement_id 也接受 REQ-XXXX 与纯数字。
	// 必须在与 path 参数比对之前完成解析，否则"path 给 UUID、arguments 给编号"
	// 这种完全合理的组合会被判成两者不一致。
	if resolvedRequirementID, resolveErr := l.resolveAgentRequirementRef(arguments.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.RequirementID = resolvedRequirementID
	}
	if resolvedPathRequirementID, resolveErr := l.resolveAgentRequirementRef(requirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		requirementID = resolvedPathRequirementID
	}
	if strings.TrimSpace(requirementID) != arguments.RequirementID || strings.TrimSpace(nodeID) != arguments.NodeID {
		return nil, fmt.Errorf("%w: requirement_id and node_id must match path", ErrAgentValidation)
	}
	actorID, err := l.validateAgentWrite(req, "codrive.node.transition")
	if err != nil {
		return nil, err
	}
	return l.executeAgentNodeCompletion(arguments, req, actorID, agentNodeCompletionSpec{
		Tool: "codrive.node.transition", Intent: "node.complete", ActionType: "AGENT_NODE_COMPLETE",
	})
}

type agentNodeCompletionSpec struct {
	Tool       string
	Intent     string
	ActionType string
	Validate   func(*AgentMCPLogic, *agentNodeCompletionSnapshot) error
	Decorate   func(map[string]any, *agentNodeCompletionSnapshot, *model.Requirements)
}

func (l *AgentMCPLogic) executeAgentNodeCompletion(arguments types.AgentNodeTransitionArguments, req *types.AgentWriteRequest, actorID string, spec agentNodeCompletionSpec) (*types.AgentActionResponse, error) {
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: spec.Tool, Intent: spec.Intent,
		ResourceType: "NODE", ResourceID: arguments.NodeID, RequirementID: arguments.RequirementID, ActionType: spec.ActionType,
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		snapshot, err := tx.prepareAgentNodeCompletionExecution(arguments)
		if err != nil {
			return nil, err
		}
		alreadyCompleted := strings.EqualFold(strings.TrimSpace(snapshot.Node.Status), "done") || strings.EqualFold(strings.TrimSpace(snapshot.Node.Status), "completed")
		if !alreadyCompleted && spec.Validate != nil {
			if err := spec.Validate(tx, snapshot); err != nil {
				return nil, err
			}
		}
		if !alreadyCompleted {
			if blockers := agentNodeIncompleteWorkItemBlockers(snapshot.WorkItems); len(blockers) > 0 {
				return nil, &AgentBusinessRuleBlockedError{Blockers: blockers}
			}
		}
		completed, err := tx.lifecycle.completeRequirementNodeInTx(arguments.RequirementID, arguments.NodeID, &types.LifecycleCompleteCardRequest{Remark: arguments.CompletionNote})
		if err != nil {
			return nil, err
		}
		updatedRequirement, _, err := tx.lifecycle.loadRequirementRow(arguments.RequirementID)
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"requirement_id": arguments.RequirementID, "node_id": arguments.NodeID,
			"status": "done", "completed_by_user_id": actorID,
			"requirement_status": updatedRequirement.Status, "current_phase_code": updatedRequirement.CurrentPhaseCode,
		}
		result["completed_at"] = nil
		if seconds, ok := completed["closedAt"].(int64); ok && seconds > 0 {
			result["completed_at"] = formatAgentUnixTime(seconds)
		}
		if spec.Decorate != nil {
			spec.Decorate(result, snapshot, updatedRequirement)
		}
		changeRecords := make([]types.AgentChangeRecord, 0, 3)
		if !strings.EqualFold(strings.TrimSpace(snapshot.Node.Status), "done") && !strings.EqualFold(strings.TrimSpace(snapshot.Node.Status), "completed") {
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "node.status", Before: strings.TrimSpace(snapshot.Node.Status), After: "done"})
		}
		if snapshot.Requirement.Status != updatedRequirement.Status {
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "requirement.status", Before: snapshot.Requirement.Status, After: updatedRequirement.Status})
		}
		if snapshot.Requirement.CurrentPhaseCode != updatedRequirement.CurrentPhaseCode {
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "requirement.current_phase_code", Before: snapshot.Requirement.CurrentPhaseCode, After: updatedRequirement.CurrentPhaseCode})
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID, Result: result,
			ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID), Error: nil,
			ChangeRecords: changeRecords,
		}, nil
	})
}

func (l *AgentMCPLogic) prepareAgentNodeCompletionExecution(arguments types.AgentNodeTransitionArguments) (*agentNodeCompletionSnapshot, error) {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	requirement, err := findRequirementForUpdate(l.ctx, l.svcCtx, arguments.RequirementID)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.ensureRequirementModifiableRow(arguments.RequirementID, requirement); err != nil {
		return nil, err
	}
	requirementStatus := requirementStatusToLifecycle(strings.ToUpper(strings.TrimSpace(requirement.Status)))
	if requirementStatus == types.LifecycleRequirementStatusTerminated {
		return nil, fmt.Errorf("%w: requirement is frozen", ErrAgentValidation)
	}
	var nodes []*model.RequirementNodes
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND deleted_at IS NULL", arguments.NodeID).Order("id ASC").Find(&nodes).Error; err != nil {
		return nil, err
	}
	if len(nodes) != 1 {
		return nil, model.ErrNotFound
	}
	node := nodes[0]
	if strings.TrimSpace(node.RequirementId) != arguments.RequirementID {
		return nil, fmt.Errorf("%w: node does not belong to requirement", ErrAgentValidation)
	}
	if requirementStatus == types.LifecycleRequirementStatusCompleted && !strings.EqualFold(strings.TrimSpace(node.Status), "done") && !strings.EqualFold(strings.TrimSpace(node.Status), "completed") {
		return nil, fmt.Errorf("%w: requirement is frozen", ErrAgentValidation)
	}
	if agentNodeCompletionClosed(node.Status) {
		return nil, agentNodeClosedBlocker(node)
	}
	snapshot, err := l.loadAgentNodeCompletionDependencies(arguments, true, requirement, node)
	if err != nil {
		return nil, err
	}
	if err := l.ensureAgentNodeCompletionPermissionFromSnapshot(node, snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

func (l *AgentMCPLogic) loadAgentNodeCompletionDependencies(arguments types.AgentNodeTransitionArguments, lock bool, requirement *model.Requirements, node *model.RequirementNodes) (*agentNodeCompletionSnapshot, error) {
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	workQuery := db.Table("work_items").Select("id, title, status, assignee_user_id").Where("requirement_node_id = ? AND deleted_at IS NULL AND work_item_type <> 'review'", arguments.NodeID).Order("id ASC")
	memberQuery := db.Table("requirement_node_members").Select("user_id").Where("requirement_node_id = ? AND deleted_at IS NULL", arguments.NodeID).Order("id ASC")
	if lock {
		workQuery = workQuery.Clauses(clause.Locking{Strength: "SHARE"})
		memberQuery = memberQuery.Clauses(clause.Locking{Strength: "SHARE"})
	}
	snapshot := &agentNodeCompletionSnapshot{Requirement: requirement, Node: node, WorkItems: []agentNodeCompletionWorkItem{}, Members: []agentNodeCompletionMember{}}
	if err := workQuery.Find(&snapshot.WorkItems).Error; err != nil {
		return nil, err
	}
	if err := memberQuery.Find(&snapshot.Members).Error; err != nil {
		return nil, err
	}
	return snapshot, nil
}

func (l *AgentMCPLogic) ensureAgentNodeCompletionPermission(node *model.RequirementNodes) error {
	if l.lifecycle.isSpaceOrSystemAdmin() {
		return nil
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	allowed, err := IsNodeMember(l.ctx, l.svcCtx, node.Id, actorID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrPermCardComplete
	}
	return nil
}

func (l *AgentMCPLogic) ensureAgentNodeCompletionPermissionFromSnapshot(node *model.RequirementNodes, snapshot *agentNodeCompletionSnapshot) error {
	if l.lifecycle.isSpaceOrSystemAdmin() {
		return nil
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if node.AssigneeUserId.Valid && strings.TrimSpace(node.AssigneeUserId.String) == actorID {
		return nil
	}
	for _, schedule := range schedulesFromNode(node) {
		if strings.TrimSpace(schedule.AssigneeUserID) == actorID {
			return nil
		}
	}
	for _, member := range snapshot.Members {
		if strings.TrimSpace(member.UserID) == actorID {
			return nil
		}
	}
	for _, workItem := range snapshot.WorkItems {
		if workItem.AssigneeUserID.Valid && strings.TrimSpace(workItem.AssigneeUserID.String) == actorID {
			return nil
		}
	}
	return ErrPermCardComplete
}

func agentNodeCompletionClosed(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "skipped", "terminated":
		return true
	default:
		return false
	}
}

func agentNodeClosedBlocker(node *model.RequirementNodes) error {
	id := "node"
	title := "Node"
	if node != nil {
		id = firstNonEmpty(strings.TrimSpace(node.Id), id)
		title = firstNonEmpty(strings.TrimSpace(node.Title), title)
	}
	return &AgentBusinessRuleBlockedError{Blockers: []types.AgentBlocker{{
		Type: "node_state", ID: id, Title: title,
		Reason: "node is already closed", SuggestedAction: "refresh the node context",
	}}}
}

func agentNodeIncompleteWorkItemBlockers(workItems []agentNodeCompletionWorkItem) []types.AgentBlocker {
	blockers := make([]types.AgentBlocker, 0)
	for _, workItem := range workItems {
		if workItem.Status == "completed" {
			continue
		}
		blockers = append(blockers, types.AgentBlocker{
			Type:            "work_item",
			ID:              strings.TrimSpace(workItem.ID),
			Title:           firstNonEmpty(strings.TrimSpace(workItem.Title), "Work item"),
			Reason:          "work item is not completed",
			SuggestedAction: "complete the work item",
		})
	}
	sort.Slice(blockers, func(i, j int) bool {
		return blockers[i].ID < blockers[j].ID
	})
	return blockers
}

var _ error = (*AgentBusinessRuleBlockedError)(nil)

func decodeAgentNodeAssignArguments(raw []byte) (types.AgentNodeAssignArguments, error) {
	type wireAssignment struct {
		NodeID        *string   `json:"node_id"`
		MemberUserIDs *[]string `json:"member_user_ids"`
	}
	var wire struct {
		RequirementID *string           `json:"requirement_id"`
		Assignments   *[]wireAssignment `json:"assignments"`
	}
	var arguments types.AgentNodeAssignArguments
	if err := decodeAgentArguments(raw, &wire); err != nil {
		return arguments, err
	}
	if wire.RequirementID != nil {
		arguments.RequirementID = *wire.RequirementID
	}
	if wire.Assignments != nil {
		arguments.Assignments = make([]types.AgentNodeAssignment, 0, len(*wire.Assignments))
		for index, assignment := range *wire.Assignments {
			if assignment.MemberUserIDs == nil {
				return arguments, fmt.Errorf("%w: assignments[%d].member_user_ids is required", ErrAgentValidation, index)
			}
			mapped := types.AgentNodeAssignment{MemberUserIDs: append([]string(nil), (*assignment.MemberUserIDs)...)}
			if assignment.NodeID != nil {
				mapped.NodeID = *assignment.NodeID
			}
			arguments.Assignments = append(arguments.Assignments, mapped)
		}
	}
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	if arguments.RequirementID == "" {
		return arguments, fmt.Errorf("%w: requirement_id is required", ErrAgentValidation)
	}
	if len(arguments.Assignments) < 1 || len(arguments.Assignments) > agentNodeAssignMaxAssignments {
		return arguments, fmt.Errorf("%w: assignments must contain between 1 and %d items", ErrAgentValidation, agentNodeAssignMaxAssignments)
	}
	seenNodes := make(map[string]struct{}, len(arguments.Assignments))
	for index := range arguments.Assignments {
		assignment := &arguments.Assignments[index]
		assignment.NodeID = strings.TrimSpace(assignment.NodeID)
		if assignment.NodeID == "" {
			return arguments, fmt.Errorf("%w: assignments[%d].node_id is required", ErrAgentValidation, index)
		}
		if _, duplicate := seenNodes[assignment.NodeID]; duplicate {
			return arguments, fmt.Errorf("%w: duplicate node_id %s", ErrAgentValidation, assignment.NodeID)
		}
		seenNodes[assignment.NodeID] = struct{}{}
		if len(assignment.MemberUserIDs) > agentNodeAssignMaxMembers {
			return arguments, fmt.Errorf("%w: assignments[%d].member_user_ids cannot contain more than %d items", ErrAgentValidation, index, agentNodeAssignMaxMembers)
		}
		members := make([]string, 0, len(assignment.MemberUserIDs))
		for memberIndex, rawUserID := range assignment.MemberUserIDs {
			userID := strings.TrimSpace(rawUserID)
			if userID == "" {
				return arguments, fmt.Errorf("%w: assignments[%d].member_user_ids[%d] is required", ErrAgentValidation, index, memberIndex)
			}
			members = append(members, userID)
		}
		assignment.MemberUserIDs = sortedUniqueAgentCreateLockValues(members...)
	}
	sort.Slice(arguments.Assignments, func(i, j int) bool {
		return arguments.Assignments[i].NodeID < arguments.Assignments[j].NodeID
	})
	return arguments, nil
}

func (l *AgentMCPLogic) AssignNodes(requirementID string, req *types.AgentNodeAssignRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: requirement id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentNodeAssignArguments(req.Arguments)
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
	if resolvedPathRequirementID, resolveErr := l.resolveAgentRequirementRef(requirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		requirementID = resolvedPathRequirementID
	}
	if err := validateAgentNodeAssignRequest(requirementID, req, arguments); err != nil {
		return nil, err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.node.assign", Intent: "node.assign",
		ResourceType: "REQUIREMENT", ResourceID: arguments.RequirementID, RequirementID: arguments.RequirementID, ActionType: "AGENT_NODE_ASSIGN",
		SourceApp:         req.MCPContext.SourceApp,
		MCPClientID:       req.MCPContext.MCPClientID,
		ConfirmationMode:  req.MCPContext.ConfirmationMode,
		AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey:    req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		nodes, err := tx.prepareAgentNodeAssignExecution(arguments)
		if err != nil {
			return nil, err
		}
		return tx.replaceAgentNodeMembers(arguments, nodes, actorID, actionID)
	})
}

func validateAgentNodeAssignRequest(requirementID string, req *types.AgentNodeAssignRequest, arguments types.AgentNodeAssignArguments) error {
	if strings.TrimSpace(requirementID) == "" || req == nil {
		return fmt.Errorf("%w: requirement id and body are required", ErrAgentValidation)
	}
	if arguments.RequirementID != strings.TrimSpace(requirementID) {
		return fmt.Errorf("%w: requirement_id must match path id", ErrAgentValidation)
	}
	return validateAgentWriteRequest(req, "codrive.node.assign")
}

func (l *AgentMCPLogic) prepareAgentNodeAssignExecution(arguments types.AgentNodeAssignArguments) (map[string]*model.RequirementNodes, error) {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	requirement, err := findRequirementForUpdate(l.ctx, l.svcCtx, arguments.RequirementID)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.ensureRequirementModifiableRow(arguments.RequirementID, requirement); err != nil {
		return nil, err
	}
	if agentNodeRequirementFrozen(requirement) {
		return nil, fmt.Errorf("%w: requirement is frozen", ErrAgentValidation)
	}

	nodeIDs := agentNodeAssignmentNodeIDs(arguments.Assignments)
	lockedNodes := make([]*model.RequirementNodes, 0, len(nodeIDs))
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ? AND deleted_at IS NULL", nodeIDs).Order("id ASC").Find(&lockedNodes).Error; err != nil {
		return nil, err
	}
	if len(lockedNodes) != len(nodeIDs) {
		return nil, model.ErrNotFound
	}
	nodes := make(map[string]*model.RequirementNodes, len(lockedNodes))
	for _, node := range lockedNodes {
		if node == nil || strings.TrimSpace(node.RequirementId) != arguments.RequirementID {
			return nil, fmt.Errorf("%w: every node must belong to requirement", ErrAgentValidation)
		}
		nodes[node.Id] = node
	}

	userIDs := agentNodeAssignmentUserIDs(arguments.Assignments)
	lockedUsers := make([]*model.Users, 0, len(userIDs))
	if len(userIDs) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").
			Clauses(clause.Locking{Strength: "SHARE"}).
			Where("id IN ? AND deleted_at IS NULL", userIDs).Order("id ASC").Find(&lockedUsers).Error; err != nil {
			return nil, err
		}
		if len(lockedUsers) != len(userIDs) {
			return nil, model.ErrNotFound
		}
	}

	return nodes, nil
}

func (l *AgentMCPLogic) replaceAgentNodeMembers(arguments types.AgentNodeAssignArguments, nodes map[string]*model.RequirementNodes, actorID, actionID string) (*types.AgentActionResponse, error) {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	now := time.Now().UTC()
	changeRecords := make([]types.AgentChangeRecord, 0, len(arguments.Assignments))
	resultNodes := make([]map[string]any, 0, len(arguments.Assignments))
	for _, assignment := range arguments.Assignments {
		node := nodes[assignment.NodeID]
		if node == nil {
			return nil, model.ErrNotFound
		}
		before := agentNonNilStrings(agentNodeMemberIDs(node))
		replacement := replacementAgentNodeSchedules(schedulesFromNode(node), assignment.MemberUserIDs)
		nodeExtra := lifecycleNodeExtra{}
		root, err := parseExtraBucket(node.Extra, &nodeExtra)
		if err != nil {
			return nil, err
		}
		nodeExtra.Schedules = replacement
		node.Extra, err = writeExtraBucket(root, nodeExtra)
		if err != nil {
			return nil, err
		}
		applyPrimaryCardSchedule(node, replacement)
		node.UpdatedAt = now
		node.UpdatedBy = sql.NullString{String: actorID, Valid: actorID != ""}
		if err := l.lifecycle.syncNodeMembersFromSchedules(arguments.RequirementID, node, replacement); err != nil {
			return nil, err
		}
		if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
			return nil, err
		}
		// 空成员列表要序列化成 []，不能是 null。
		// `append([]string(nil))` 在入参为空时返回 nil，JSON 出去就是 null——
		// 而 MCP 侧的写结果契约把这个字段声明成 z.array(id)，null 过不了；
		// 眼下靠宽松的结构化备选 schema 兜住了，一旦哪天以详细契约为准就会
		// 把一次成功的"清空成员"判成响应不匹配。2026-09-10 test 实测发现。
		after := agentNonNilStrings(assignment.MemberUserIDs)
		primaryAssigneeUserID := ""
		if node.AssigneeUserId.Valid {
			primaryAssigneeUserID = strings.TrimSpace(node.AssigneeUserId.String)
		}
		changeRecords = append(changeRecords, types.AgentChangeRecord{
			Field: "nodes." + assignment.NodeID + ".members", Before: before, After: after,
		})
		resultNodes = append(resultNodes, map[string]any{
			"node_id": assignment.NodeID, "before_member_user_ids": before,
			"member_user_ids": after, "primary_assignee_user_id": primaryAssigneeUserID,
		})
	}
	if result := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements").Where("id = ?", arguments.RequirementID).
		Updates(map[string]any{"updated_at": now, "updated_by": actorID}); result.Error != nil {
		return nil, result.Error
	}
	return &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID,
		Result:    map[string]any{"requirement_id": arguments.RequirementID, "nodes": resultNodes},
		ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID), Error: nil,
		ChangeRecords: changeRecords,
	}, nil
}

func agentNodeRequirementFrozen(requirement *model.Requirements) bool {
	if requirement == nil {
		return true
	}
	switch requirementStatusToLifecycle(strings.ToUpper(strings.TrimSpace(requirement.Status))) {
	case types.LifecycleRequirementStatusCompleted, types.LifecycleRequirementStatusTerminated:
		return true
	default:
		return false
	}
}

func agentNodeAssignmentNodeIDs(assignments []types.AgentNodeAssignment) []string {
	result := make([]string, 0, len(assignments))
	for _, assignment := range assignments {
		result = append(result, assignment.NodeID)
	}
	return result
}

func agentNodeAssignmentUserIDs(assignments []types.AgentNodeAssignment) []string {
	values := make([]string, 0)
	for _, assignment := range assignments {
		values = append(values, assignment.MemberUserIDs...)
	}
	return sortedUniqueAgentCreateLockValues(values...)
}

func agentNodeMemberIDs(node *model.RequirementNodes) []string {
	if node == nil {
		return []string{}
	}
	values := make([]string, 0)
	schedules := schedulesFromNode(node)
	for _, schedule := range schedules {
		values = append(values, schedule.AssigneeUserID)
	}
	if len(schedules) == 0 && node.AssigneeUserId.Valid {
		values = append(values, node.AssigneeUserId.String)
	}
	return sortedUniqueAgentCreateLockValues(values...)
}

func replacementAgentNodeSchedules(existing []lifecycleNodeSchedule, memberUserIDs []string) []lifecycleNodeSchedule {
	byUser := make(map[string]lifecycleNodeSchedule, len(existing))
	for _, schedule := range existing {
		userID := strings.TrimSpace(schedule.AssigneeUserID)
		if userID != "" {
			byUser[userID] = schedule
		}
	}
	result := make([]lifecycleNodeSchedule, 0, len(memberUserIDs))
	for _, userID := range memberUserIDs {
		if schedule, ok := byUser[userID]; ok {
			schedule.AssigneeUserID = userID
			result = append(result, schedule)
			continue
		}
		result = append(result, lifecycleNodeSchedule{AssigneeUserID: userID})
	}
	return result
}
