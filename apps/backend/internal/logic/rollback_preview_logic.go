package logic

import (
	"context"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type RollbackCardPreviewLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewRollbackCardPreviewLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RollbackCardPreviewLogic {
	return &RollbackCardPreviewLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// RollbackCardPreview 回滚前置预览，返回受影响的下游 done 卡片列表
func (l *RollbackCardPreviewLogic) RollbackCardPreview(requirementID, cardID string) (*types.RollbackPreviewResponse, error) {
	apiLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)

	row, _, err := apiLogic.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}

	// 查找目标卡片节点
	targetNode, _, err := apiLogic.findRequirementCardNode(requirementID, cardID)
	if err != nil {
		return nil, err
	}

	// 权限校验：管理员、节点负责人、或业务线/空间成员可以预览回滚（读权限）
	if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		isNodeMember, err := IsNodeMember(l.ctx, l.svcCtx, targetNode.Id, userID)
		if err != nil {
			return nil, err
		}
		if !isNodeMember {
			// 放宽：业务线/空间成员可预览回滚（读权限，不影响实际回滚权限）
			hasBizAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
			if err != nil || !hasBizAccess {
				return nil, ErrPermRollbackPreview
			}
		}
	}

	// 获取所有 phase
	allPhases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}

	phaseIDs := make([]string, 0, len(allPhases))
	for _, p := range allPhases {
		phaseIDs = append(phaseIDs, p.Id)
	}

	allNodes, err := l.svcCtx.RequirementNodesModel.FindByPhases(l.ctx, phaseIDs)
	if err != nil {
		return nil, err
	}

	// 构建 phase ID -> order 和 phase ID -> phase 映射
	phaseOrderMap := make(map[string]int64)
	phaseMap := make(map[string]*model.RequirementPhases)
	for _, p := range allPhases {
		phaseOrderMap[p.Id] = p.PhaseOrder
		phaseMap[p.Id] = p
	}

	targetPhaseOrder := phaseOrderMap[targetNode.RequirementPhaseId]

	// 查询同级和后续 phase 中 status = done 的卡片（排除当前卡片）
	var affectedCards []types.AffectedCardPreview
	for _, node := range allNodes {
		if node.Id == targetNode.Id || node.DeletedAt.Valid || !strings.EqualFold(strings.TrimSpace(node.Status), "done") {
			continue
		}
		nodePhaseOrder := phaseOrderMap[node.RequirementPhaseId]
		if !isRollbackDownstreamNode(targetNode, node, phaseOrderMap, isRegionalRequirement(row)) {
			continue
		}

		phase := phaseMap[node.RequirementPhaseId]
		affectedCards = append(affectedCards, types.AffectedCardPreview{
			CardID:      node.NodeCode,
			Title:       node.Title,
			Status:      node.Status,
			StatusText:  cardStatusText(node.Status),
			PhaseCode:   phase.PhaseCode,
			PhaseName:   phase.PhaseName,
			IsSamePhase: nodePhaseOrder == targetPhaseOrder,
		})
	}

	// 按 isSamePhase 降序、cardID 排序
	// (same phase first for better UX)
	sort.Slice(affectedCards, func(i, j int) bool {
		if affectedCards[i].IsSamePhase != affectedCards[j].IsSamePhase {
			return affectedCards[i].IsSamePhase
		}
		return affectedCards[i].CardID < affectedCards[j].CardID
	})

	return &types.RollbackPreviewResponse{
		HasDownstreamDone: len(affectedCards) > 0,
		AffectedCards:     affectedCards,
	}, nil
}
