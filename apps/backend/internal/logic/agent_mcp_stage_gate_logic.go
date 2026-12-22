package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm/clause"
)

func decodeAgentStageAdvanceArguments(raw []byte) (types.AgentStageAdvanceArguments, error) {
	var arguments types.AgentStageAdvanceArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	arguments.PhaseCode = strings.ToUpper(strings.TrimSpace(arguments.PhaseCode))
	arguments.NodeID = strings.TrimSpace(arguments.NodeID)
	arguments.CompletionNote = strings.TrimSpace(arguments.CompletionNote)
	if arguments.RequirementID == "" || arguments.PhaseCode == "" || arguments.NodeID == "" {
		return arguments, fmt.Errorf("%w: requirement_id, phase_code and node_id are required", ErrAgentValidation)
	}
	if len([]rune(arguments.CompletionNote)) > 2000 {
		return arguments, fmt.Errorf("%w: completion_note cannot exceed 2000 characters", ErrAgentValidation)
	}
	return arguments, nil
}

func decodeAgentGatePassArguments(raw []byte) (types.AgentGatePassArguments, error) {
	var arguments types.AgentGatePassArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	arguments.NodeID = strings.TrimSpace(arguments.NodeID)
	arguments.Decision = strings.ToLower(strings.TrimSpace(arguments.Decision))
	arguments.Note = strings.TrimSpace(arguments.Note)
	if arguments.RequirementID == "" || arguments.NodeID == "" || arguments.Decision != "pass" {
		return arguments, fmt.Errorf("%w: requirement_id, node_id and decision=pass are required", ErrAgentValidation)
	}
	if len([]rune(arguments.Note)) > 2000 {
		return arguments, fmt.Errorf("%w: note cannot exceed 2000 characters", ErrAgentValidation)
	}
	return arguments, nil
}

func (l *AgentMCPLogic) validateAgentStageAdvance(arguments types.AgentStageAdvanceArguments, lock bool) error {
	if err := l.lifecycle.EnsureRequirementModifiable(arguments.RequirementID); err != nil {
		return err
	}
	requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, arguments.RequirementID)
	if err != nil {
		return err
	}
	// T32：归属还是「无」占位的需求不允许推进。写入侧在 completeRequirementCardState 已有兜底，
	// 这里再挡一道是为了让 Abee 在前置校验阶段就拿到可行动的错误，而不是走到写入才失败。
	if err := ensureRequirementOwnershipResolved(l.ctx, l.svcCtx.DefaultDB, requirement); err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(requirement.CurrentPhaseCode), arguments.PhaseCode) {
		return fmt.Errorf("%w: current phase is %s, not %s", ErrAgentBusinessRule, requirement.CurrentPhaseCode, arguments.PhaseCode)
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, arguments.NodeID)
	if err != nil {
		return err
	}
	if node.DeletedAt.Valid || strings.TrimSpace(node.RequirementId) != arguments.RequirementID {
		return fmt.Errorf("%w: node does not belong to requirement", ErrAgentValidation)
	}
	phase, err := l.svcCtx.RequirementPhasesModel.FindOne(l.ctx, node.RequirementPhaseId)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(phase.PhaseCode), arguments.PhaseCode) {
		return fmt.Errorf("%w: node is not in phase %s", ErrAgentValidation, arguments.PhaseCode)
	}
	var nodes []model.RequirementNodes
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").Where("requirement_phase_id = ? AND deleted_at IS NULL", phase.Id).Order("sort_order ASC, id ASC")
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Find(&nodes).Error; err != nil {
		return err
	}
	blockers := make([]types.AgentBlocker, 0)
	for _, candidate := range nodes {
		if candidate.Id == arguments.NodeID || agentNodeCompletionClosed(candidate.Status) {
			continue
		}
		blockers = append(blockers, types.AgentBlocker{Type: "node", ID: candidate.Id, Title: candidate.Title, Reason: "node status is " + candidate.Status, SuggestedAction: "complete the node before advancing the stage"})
	}
	if len(blockers) > 0 {
		return &AgentBusinessRuleBlockedError{Blockers: blockers}
	}
	return nil
}

func (l *AgentMCPLogic) validateAgentGatePass(arguments types.AgentGatePassArguments, lock bool) error {
	if err := l.lifecycle.EnsureRequirementModifiable(arguments.RequirementID); err != nil {
		return err
	}
	requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, arguments.RequirementID)
	if err != nil {
		return err
	}
	// T32：同 validateAgentStageAdvance，归属未补全不允许过闸。
	if err := ensureRequirementOwnershipResolved(l.ctx, l.svcCtx.DefaultDB, requirement); err != nil {
		return err
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, arguments.NodeID)
	if err != nil {
		return err
	}
	if node.DeletedAt.Valid || strings.TrimSpace(node.RequirementId) != arguments.RequirementID {
		return fmt.Errorf("%w: node does not belong to requirement", ErrAgentValidation)
	}
	phase, err := l.svcCtx.RequirementPhasesModel.FindOne(l.ctx, node.RequirementPhaseId)
	if err != nil {
		return err
	}
	if !agentGateLikeNode(node, phase) {
		return fmt.Errorf("%w: target node is not an acceptance or review gate", ErrAgentValidation)
	}
	if err := validateAgentGateCurrentPhase(requirement, node, phase); err != nil {
		return err
	}
	var bugs []model.Bugs
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs").
		Where("requirement_id = ? AND deleted_at IS NULL AND status <> ? AND severity IN ?", arguments.RequirementID, types.BugStatusClosed, []string{types.BugSeverityBlocker, types.BugSeverityCritical}).
		Order("severity ASC, updated_at DESC, id ASC")
	if lock {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	if err := query.Find(&bugs).Error; err != nil {
		return err
	}
	if len(bugs) == 0 {
		return nil
	}
	blockers := make([]types.AgentBlocker, 0, len(bugs))
	for _, bug := range bugs {
		blockers = append(blockers, types.AgentBlocker{Type: "bug", ID: bug.Id, Title: bug.BugNo + " " + bug.Title, Reason: bug.Severity + " bug status is " + bug.Status, SuggestedAction: "resolve and close the blocking bug before passing the gate"})
	}
	return &AgentBusinessRuleBlockedError{Blockers: blockers}
}

func validateAgentGateCurrentPhase(requirement *model.Requirements, node *model.RequirementNodes, phase *model.RequirementPhases) error {
	if requirement != nil && node != nil && phase != nil &&
		strings.EqualFold(strings.TrimSpace(requirement.CurrentPhaseCode), strings.TrimSpace(phase.PhaseCode)) {
		return nil
	}
	blocker := types.AgentBlocker{Type: "phase", Reason: "gate is not in the current requirement phase", SuggestedAction: "advance the requirement to the gate phase first"}
	if node != nil {
		blocker.ID = node.Id
		blocker.Title = node.Title
	}
	return &AgentBusinessRuleBlockedError{Blockers: []types.AgentBlocker{blocker}}
}

func agentGateLikeNode(node *model.RequirementNodes, phase *model.RequirementPhases) bool {
	text := strings.ToLower(strings.Join([]string{node.NodeType, node.NodeCode, node.Title, phase.PhaseCode, phase.PhaseName}, " "))
	for _, marker := range []string{"gate", "acceptance", "验收", "评审", "确认", "回归", "测试", "扫描"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func (l *AgentMCPLogic) AdvanceStage(requirementID string, req *types.AgentStageAdvanceRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentStageAdvanceArguments(req.Arguments)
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
	if strings.TrimSpace(requirementID) != arguments.RequirementID {
		return nil, fmt.Errorf("%w: requirement_id must match path", ErrAgentValidation)
	}
	actorID, err := l.validateAgentWrite(req, "codrive.stage.advance")
	if err != nil {
		return nil, err
	}
	nodeArguments := types.AgentNodeTransitionArguments{RequirementID: arguments.RequirementID, NodeID: arguments.NodeID, Transition: "complete", CompletionNote: arguments.CompletionNote}
	return l.executeAgentNodeCompletion(nodeArguments, req, actorID, agentNodeCompletionSpec{
		Tool: "codrive.stage.advance", Intent: "stage.advance", ActionType: "AGENT_STAGE_ADVANCE",
		Validate: func(tx *AgentMCPLogic, _ *agentNodeCompletionSnapshot) error {
			return tx.validateAgentStageAdvance(arguments, true)
		},
		Decorate: func(result map[string]any, snapshot *agentNodeCompletionSnapshot, updated *model.Requirements) {
			result["from_phase_code"] = arguments.PhaseCode
			result["to_phase_code"] = updated.CurrentPhaseCode
			result["advanced"] = !strings.EqualFold(snapshot.Requirement.CurrentPhaseCode, updated.CurrentPhaseCode)
		},
	})
}

func (l *AgentMCPLogic) PassGate(requirementID, nodeID string, req *types.AgentGatePassRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentGatePassArguments(req.Arguments)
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
	if strings.TrimSpace(requirementID) != arguments.RequirementID || strings.TrimSpace(nodeID) != arguments.NodeID {
		return nil, fmt.Errorf("%w: requirement_id and node_id must match path", ErrAgentValidation)
	}
	actorID, err := l.validateAgentWrite(req, "codrive.gate.pass")
	if err != nil {
		return nil, err
	}
	nodeArguments := types.AgentNodeTransitionArguments{RequirementID: arguments.RequirementID, NodeID: arguments.NodeID, Transition: "complete", CompletionNote: arguments.Note}
	return l.executeAgentNodeCompletion(nodeArguments, req, actorID, agentNodeCompletionSpec{
		Tool: "codrive.gate.pass", Intent: "gate.pass", ActionType: "AGENT_GATE_PASS",
		Validate: func(tx *AgentMCPLogic, _ *agentNodeCompletionSnapshot) error {
			return tx.validateAgentGatePass(arguments, true)
		},
		Decorate: func(result map[string]any, _ *agentNodeCompletionSnapshot, _ *model.Requirements) {
			result["decision"] = "pass"
			result["blocking_bug_count"] = 0
		},
	})
}
