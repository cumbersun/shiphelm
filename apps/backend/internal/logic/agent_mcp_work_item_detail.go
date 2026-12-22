package logic

import (
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// GetWorkItemDetail 读取单条工作项的完整内容。
//
// 补的是一个读能力空洞：work_item.search 的投影只有标题与状态类字段，不含描述正文、
// 就绪状态、被谁挡住、终稿产物、审查信息——Agent 想回答"这个工作项现在能不能开工、
// 卡在哪、产出是什么"，此前一条路都没有。
//
// 可见性复用 EnsureRequirementReadable：人用与 Agent 两条路径共用同一份校验，
// 不在这里另写一套（Bug 类工作项没有归属需求，退回按 Bug 校验）。
func (l *AgentMCPLogic) GetWorkItemDetail(workItemRef string) (*types.AgentWorkItemDetail, error) {
	// REQ-3774 A：双接受 uuid 与 WI-123；传成 REQ-/BUG- 编号会当场说清期望的是哪一种。
	workItemID, err := l.resolveAgentWorkItemRef(workItemRef)
	if err != nil {
		return nil, err
	}
	if workItemID == "" {
		return nil, ErrAgentValidation
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.WorkItemsModel == nil {
		return nil, model.ErrNotFound
	}
	row, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, model.ErrNotFound
	}
	if err := l.ensureAgentWorkItemReadable(row); err != nil {
		return nil, err
	}
	detail, err := NewWorkItemService(l.ctx, l.svcCtx).Get(workItemID)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, model.ErrNotFound
	}
	shaped := shapeAgentWorkItemDetail(detail, l.requirementRefFor(detail.RequirementId))
	// 返回体同时给 uuid 与编号：模型拿 id 继续调工具，拿编号向用户复述。
	shaped.No = l.agentWorkItemNo(shaped.WorkItemID)
	return shaped, nil
}

// ensureAgentWorkItemReadable 把可见性判据落回工作项真正归属的那个对象上。
// 普通工作项归需求，Bug 工作项归 Bug——两类都直接复用人工路径那份校验。
func (l *AgentMCPLogic) ensureAgentWorkItemReadable(row *model.WorkItems) error {
	if l.lifecycle == nil {
		return nil
	}
	requirementID := strings.TrimSpace(row.RequirementId)
	if requirementID != "" {
		return l.lifecycle.EnsureRequirementReadable(requirementID)
	}
	if bugID := agentWorkItemBugID(l, row); bugID != "" {
		return l.lifecycle.EnsureBugReadable(bugID)
	}
	// 既不挂需求也查不到 Bug 的工作项没有可判定的可见性边界，一律不给读。
	return model.ErrNotFound
}

func agentWorkItemBugID(l *AgentMCPLogic, row *model.WorkItems) string {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || row == nil {
		return ""
	}
	var bugID string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bug_work_items").
		Select("bug_id").Where("work_item_id = ?", row.Id).Limit(1).Scan(&bugID).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(bugID)
}

// requirementRefFor 给工作项配上"这是哪个需求"的可读引用。查不到就只给 id，
// 不因为一次附带查询失败就让主查询失败。
func (l *AgentMCPLogic) requirementRefFor(requirementID string) *types.AgentRefView {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return agentTitledRef(requirementID, "", "")
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil || row == nil {
		return agentTitledRef(requirementID, "", "")
	}
	return agentTitledRef(requirementID, row.RequirementNo, row.Title)
}

func shapeAgentWorkItemDetail(source *types.WorkItemResponse, requirement *types.AgentRefView) *types.AgentWorkItemDetail {
	detail := &types.AgentWorkItemDetail{
		WorkItemID:   strings.TrimSpace(source.Id),
		Title:        source.Title,
		Description:  source.Description,
		WorkItemType: source.WorkItemType,
		Priority:     source.Priority,
		Status:       strings.TrimSpace(source.Status),
		StatusLabel:  agentWorkItemStatusLabel(source.Status),
		Readiness:    strings.TrimSpace(source.Readiness),
		// 数组字段一律给空切片而不是 nil：nil 序列化成 null，调用方的数组校验会直接失败。
		BlockedBy:      make([]types.AgentWorkItemBlocker, 0, len(source.BlockedBy)),
		FinalArtifacts: make([]types.AgentWorkItemArtifact, 0, len(source.FinalArtifacts)),
		PlannedStartAt: agentStringValue(source.PlannedStartAt),
		PlannedEndAt:   agentStringValue(source.PlannedEndAt),
		StartedAt:      agentStringValue(source.StartedAt),
		CompletedAt:    agentStringValue(source.CompletedAt),
		CreatedAt:      source.CreatedAt,
		UpdatedAt:      source.UpdatedAt,
	}
	detail.Requirement = requirement
	// 节点对外只有 node_id + node_code：源结构里的 RequirementNodeId 与页面用的 cardId
	// 是同一行的两种叫法，两个都往外发只会让模型在写工具里挑错那一个。
	detail.Node = agentNodeRefOf(source.RequirementNodeId, source.NodeCode, source.NodeTitle)
	detail.Assignee = agentUserRef(source.AssigneeUserId, source.AssigneeName)
	if source.EstimateDays != nil {
		days := *source.EstimateDays
		detail.EstimateDays = &days
	}
	for _, blocker := range source.BlockedBy {
		detail.BlockedBy = append(detail.BlockedBy, types.AgentWorkItemBlocker{
			Node:        agentNodeRefOf(blocker.NodeId, "", blocker.NodeName),
			Status:      strings.TrimSpace(blocker.Status),
			StatusLabel: agentNodeStatusLabel(blocker.Status),
		})
	}
	for _, artifact := range source.FinalArtifacts {
		item := types.AgentWorkItemArtifact{
			ArtifactID: strings.TrimSpace(artifact.Id),
			FileName:   artifact.FileName,
			Title:      artifact.Title,
			Format:     artifact.Format,
			MimeType:   artifact.MimeType,
			SizeBytes:  artifact.SizeBytes,
			CreatedAt:  artifact.CreatedAt,
			UpdatedAt:  artifact.UpdatedAt,
		}
		if artifact.Producer != nil {
			item.Producer = agentUserRef(artifact.Producer.ID, artifact.Producer.Username)
		}
		detail.FinalArtifacts = append(detail.FinalArtifacts, item)
	}
	if source.Review != nil {
		detail.Review = &types.AgentWorkItemReview{
			ReviewType:     source.Review.ReviewType,
			SystemManaged:  source.Review.SystemManaged,
			BlocksNextNode: source.Review.BlocksNextNode,
		}
	}
	return detail
}
