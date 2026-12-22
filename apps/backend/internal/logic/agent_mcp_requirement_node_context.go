package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// 节点分段。只有传了 node 才有意义，因此**不进** agentRequirementContextSectionNames——
// 那份清单在 include_sections 留空时会被整体选中，把节点分段放进去等于让每一次
// 不带 node 的调用都去加载一个不存在的节点。
const (
	agentNodeSectionRollback  = "node_rollback_preview"
	agentNodeSectionInput     = "node_input"
	agentNodeSectionDocuments = "node_documents"
	agentNodeSectionTasks     = "node_tasks"
	agentNodeSectionProgress  = "node_progress"
)

var agentRequirementNodeSectionNames = []string{
	agentNodeSectionRollback,
	agentNodeSectionInput,
	agentNodeSectionDocuments,
	agentNodeSectionTasks,
	agentNodeSectionProgress,
}

// IsAgentRequirementNodeSection 供 handler 侧把混在一起的 include_sections 拆成
// 「需求级」与「节点级」两拨，两边各自按自己的allowlist 校验。
func IsAgentRequirementNodeSection(section string) bool {
	for _, name := range agentRequirementNodeSectionNames {
		if strings.EqualFold(strings.TrimSpace(section), name) {
			return true
		}
	}
	return false
}

// GetRequirementNodeContext 在需求上下文之上附加一个节点的明细（REQ-3774 G-1）。
//
// 不传 node 时调用方走的是 GetRequirementContext，这个方法根本不会被调到——
// 「不传 node 时既有行为不变」是靠代码路径本身保证的，不是靠这里再判一次。
//
// 节点用 node_code 定位（design_2、P3），也接受节点稳定 ID：节点没有全局编号，
// 人和模型引用它的方式一直是「需求 + node_code」。
func (l *AgentMCPLogic) GetRequirementNodeContext(
	requirementID, nodeRef string,
	requirementSections, nodeSections []string,
) (*types.AgentRequirementContextResponse, error) {
	nodeRef = strings.TrimSpace(nodeRef)
	if nodeRef == "" {
		return nil, fmt.Errorf("%w: node is required", ErrAgentValidation)
	}
	result, err := l.GetRequirementContext(requirementID, requirementSections)
	if err != nil {
		return nil, err
	}
	// 需求 ID 在上一步已经解析并过了可见性校验，这里复用解析后的值。
	resolvedRequirementID := strings.TrimSpace(result.Requirement.ID)
	nodeCode, err := l.resolveAgentNodeCode(resolvedRequirementID, nodeRef, result.Nodes)
	if err != nil {
		return nil, err
	}
	card, err := l.lifecycle.GetRequirementCard(resolvedRequirementID, nodeCode)
	if err != nil {
		return nil, err
	}
	result.Node = shapeAgentRequirementNode(card, agentSelectedNodeSections(nodeSections))
	if agentSelectedNodeSections(nodeSections)[agentNodeSectionRollback] {
		preview, e := l.buildAgentNodeRollbackPreview(resolvedRequirementID, nodeCode)
		if e != nil {
			return nil, e
		}
		result.Node.RollbackPreview = preview
	}
	return result, nil
}

// resolveAgentNodeCode 把入参里的节点引用统一成 node_code。
// 先在本次已经取到的节点列表里找，找不到再报错并列出该需求真实可用的 code——
// 只说「找不到」会逼模型再猜一次。
func (l *AgentMCPLogic) resolveAgentNodeCode(requirementID, nodeRef string, nodes []types.AgentNodeSummary) (string, error) {
	if len(nodes) == 0 {
		// 调用方没选 nodes 分段时列表是空的，单独取一次。
		loaded, err := l.GetRequirementContext(requirementID, []string{agentRequirementContextSectionNodes})
		if err != nil {
			return "", err
		}
		nodes = loaded.Nodes
	}
	available := make([]string, 0, len(nodes))
	for _, node := range nodes {
		code := strings.TrimSpace(node.Code)
		if code != "" {
			available = append(available, code)
		}
		if strings.EqualFold(code, nodeRef) || strings.TrimSpace(node.ID) == nodeRef {
			return code, nil
		}
	}
	return "", fmt.Errorf("%w: node %q not found in this requirement; available node codes: %s",
		ErrAgentValidation, nodeRef, strings.Join(available, ", "))
}

func agentSelectedNodeSections(sections []string) map[string]bool {
	selected := make(map[string]bool, len(agentRequirementNodeSectionNames))
	if len(sections) == 0 {
		// 只传了 node、没点名要哪些分段时，只给最小的那份：标识 + 状态 + 计划。
		// 正文、文档、任务、成员进度都要显式点名——它们各自都可能很长。
		return selected
	}
	for _, section := range sections {
		selected[strings.ToLower(strings.TrimSpace(section))] = true
	}
	return selected
}

func shapeAgentRequirementNode(card *types.LifecycleCardDetail, selected map[string]bool) *types.AgentRequirementNodeDetail {
	if card == nil {
		return nil
	}
	// 节点对外只有 node_id + node_code：源结构里的 ID（requirement_nodes.id）与
	// CardID（node_code）是同一行的两种叫法，两个都往外发只会让模型挑错那一个。
	detail := &types.AgentRequirementNodeDetail{
		NodeID:      strings.TrimSpace(card.ID),
		NodeCode:    strings.TrimSpace(card.CardID),
		Title:       card.Title,
		NodeType:    card.NodeType,
		Status:      strings.TrimSpace(card.Status),
		StatusLabel: agentNodeStatusLabel(card.Status),
		Phase: types.AgentRefView{
			ID:   strings.TrimSpace(card.Phase.ID),
			No:   strings.TrimSpace(card.Phase.PhaseCode),
			Name: card.Phase.PhaseName,
		},
		CanSkip: card.CanSkip,
	}
	if card.StatusText != "" {
		detail.StatusLabel = card.StatusText
	}
	if card.Role != nil {
		detail.Role = agentUserRef(card.Role.ID, card.Role.Name)
	}
	if card.Assignee != nil {
		detail.Assignee = agentUserRef(card.Assignee.ID, card.Assignee.Username)
	}
	if selected[agentNodeSectionInput] {
		detail.Description = card.Description
		detail.InputContext = card.InputContext
		detail.OutputSummary = card.OutputSummary
	}
	if selected[agentNodeSectionDocuments] {
		detail.Documents = make([]types.AgentRequirementNodeDocument, 0, len(card.Documents))
		for _, document := range card.Documents {
			detail.Documents = append(detail.Documents, types.AgentRequirementNodeDocument{
				DocumentID: strings.TrimSpace(document.DocumentID),
				TaskID:     strings.TrimSpace(document.TaskID),
				WorkItemID: strings.TrimSpace(document.WorkItemID),
				ArtifactID: strings.TrimSpace(document.ArtifactID),
				Name:       document.Name,
				FileName:   document.FileName,
				Format:     document.Format,
				MimeType:   document.MimeType,
				SizeBytes:  document.SizeBytes,
			})
		}
	}
	if selected[agentNodeSectionTasks] {
		detail.Tasks = make([]types.AgentRequirementNodeTask, 0, len(card.Tasks))
		for _, task := range card.Tasks {
			// prompt / input_payload / generated_material 一律不外泄：
			// 它们是任务的内部输入与产物正文，正文要读走 artifact.get。
			detail.Tasks = append(detail.Tasks, types.AgentRequirementNodeTask{
				TaskID:        strings.TrimSpace(task.ID),
				TaskNo:        strings.TrimSpace(task.TaskNo),
				TaskType:      task.TaskType,
				Status:        strings.TrimSpace(task.Status),
				StatusLabel:   agentWorkItemStatusLabel(task.Status),
				ResultSummary: task.ResultSummary,
				Assignee:      agentUserRef(task.AssigneeUserID, ""),
			})
		}
	}
	if selected[agentNodeSectionProgress] && card.MemberProgress != nil {
		progress := &types.AgentRequirementNodeProgress{
			Mode:               card.MemberProgress.Mode,
			TotalAssignees:     card.MemberProgress.TotalAssignees,
			CompletedAssignees: card.MemberProgress.CompletedAssignees,
			ProgressText:       card.MemberProgress.ProgressText,
			Members:            make([]types.AgentRequirementNodeMember, 0, len(card.MemberProgress.Members)),
		}
		for _, member := range card.MemberProgress.Members {
			progress.Members = append(progress.Members, types.AgentRequirementNodeMember{
				User:       agentUserRef(member.UserID, member.Username),
				RoleKey:    member.RoleKey,
				RoleName:   member.RoleName,
				PartStatus: strings.TrimSpace(member.PartStatus),
				PartLabel:  agentWorkItemStatusLabel(member.PartStatus),
				TaskCount:  member.TaskCount,
			})
		}
		detail.Progress = progress
	}
	return detail
}
