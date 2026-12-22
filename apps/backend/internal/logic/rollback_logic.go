package logic

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// RollbackCardResult 回滚结果；AffectedCardIds 为因依赖被重置的下游已完成卡片 node_code（不含本卡）。
type RollbackCardResult struct {
	AffectedCardIds []string `json:"affectedCardIds"`
}

type RollbackCardLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewRollbackCardLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RollbackCardLogic {
	return &RollbackCardLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// persistNodeAfterRollback 将节点库表与 extra.lifecycle 同步为「进行中」；受依赖影响时打 DEPENDENCY_CHANGED 标。
func (l *RollbackCardLogic) persistNodeAfterRollback(node *model.RequirementNodes, markDependency bool, now time.Time) error {
	if node == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil
	}
	node.Status = string(types.LifecycleCardStatusActive)
	node.CompletedAt = sql.NullTime{}
	node.UpdatedAt = now
	if markDependency {
		node.RollbackMarkType = sql.NullString{String: "DEPENDENCY_CHANGED", Valid: true}
	} else {
		node.RollbackMarkType = sql.NullString{}
	}
	ensureRequirementNodeLifecycleTimes(node, node.Status, now)
	nodeExtra := lifecycleNodeExtra{}
	root, err := parseExtraBucket(node.Extra, &nodeExtra)
	if err != nil {
		return err
	}
	nodeExtra.RunCompleted = false
	nodeText, err := writeExtraBucket(root, nodeExtra)
	if err != nil {
		return err
	}
	node.Extra = nodeText
	return l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node)
}

// RollbackCard 执行卡片回滚：需求 extra、requirement_nodes 与卡片状态一致。
// 返回因依赖被一并重置的下游已完成卡片 node_code 列表（不含本次操作的本卡，与预览 affectedCards 语义一致）。
func (l *RollbackCardLogic) RollbackCard(requirementID, cardID string, rollbackReason, reasonDetail string) (*RollbackCardResult, error) {
	if rollbackReason == "" {
		return nil, fmt.Errorf("reason_required")
	}

	switch rollbackReason {
	case "REQUIREMENT_CHANGE", "MISTAKE", "OTHER":
	default:
		return nil, fmt.Errorf("reason_required")
	}

	// 不做强制校验req.ReasonDetail为空
	if len(reasonDetail) > 500 {
		return nil, fmt.Errorf("变更详情超过500字符")
	}

	apiLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	var out *RollbackCardResult
	if err := apiLogic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		txRollback := *l
		txRollback.ctx = tx.ctx
		txRollback.svcCtx = tx.svcCtx
		var err error
		out, err = txRollback.rollbackCardInTx(tx, requirementID, cardID, rollbackReason, reasonDetail)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *RollbackCardLogic) rollbackCardInTx(apiLogic *LifecycleAPILogic, requirementID, cardID string, rollbackReason, reasonDetail string) (*RollbackCardResult, error) {
	row, extra, err := apiLogic.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	regional := isRegionalRequirement(row)
	if regional {
		row, extra, err = apiLogic.loadRequirementRowWithLock(requirementID, true)
		if err != nil {
			return nil, err
		}
		if err := errIfRequirementNotMutable(row.Status); err != nil {
			return nil, err
		}
	}
	preRollbackVisibleNodeID := ""
	if row.CurrentVisibleNodeId.Valid {
		preRollbackVisibleNodeID = strings.TrimSpace(row.CurrentVisibleNodeId.String)
	}

	wasCompleted := strings.EqualFold(row.Status, "DONE")
	if strings.EqualFold(row.Status, "DONE") || strings.EqualFold(row.Status, "TERMINATED") {
		return nil, fmt.Errorf("需求已完成或已终止，不支持回滚")
	}

	targetNode, _, err := apiLogic.findRequirementCardNode(requirementID, cardID)
	if err != nil {
		return nil, err
	}
	if regional && targetNode.SkipTaskGeneration {
		return nil, fmt.Errorf("新建节点不能回滚")
	}

	// 权限校验：只有管理员或节点负责人可以回滚卡片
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
			return nil, ErrPermRollback
		}
	}

	if !strings.EqualFold(strings.TrimSpace(targetNode.Status), "done") {
		return nil, fmt.Errorf("card_not_done")
	}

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

	phaseOrderMap := make(map[string]int64)
	for _, p := range allPhases {
		phaseOrderMap[p.Id] = p.PhaseOrder
	}

	var downstreamDoneNodes []*model.RequirementNodes
	for _, node := range allNodes {
		if node == nil || node.Id == targetNode.Id || node.DeletedAt.Valid {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(node.Status), "done") {
			continue
		}
		if isRollbackDownstreamNode(targetNode, node, phaseOrderMap, regional) {
			downstreamDoneNodes = append(downstreamDoneNodes, node)
		}
	}

	now := time.Now().UTC()

	// 本卡：extra + 库表 → 进行中，清除依赖标
	if cs, ok := extra.Cards[cardID]; ok {
		cs.Status = types.LifecycleCardStatusActive
		cs.StatusText = cardStatusText(string(cs.Status))
		cs.RunCompleted = false
		cs.RollbackMarkType = ""
		extra.Cards[cardID] = cs
	} else {
		extra.Cards[cardID] = types.LifecycleCardState{
			Status:       types.LifecycleCardStatusActive,
			StatusText:   cardStatusText(string(types.LifecycleCardStatusActive)),
			RunCompleted: false,
		}
	}

	affectedCardIDs := make([]string, 0, len(downstreamDoneNodes))

	for _, node := range downstreamDoneNodes {
		code := node.NodeCode
		if cs, ok := extra.Cards[code]; ok {
			cs.Status = types.LifecycleCardStatusActive
			cs.StatusText = cardStatusText(string(cs.Status))
			cs.RollbackMarkType = "DEPENDENCY_CHANGED"
			cs.RunCompleted = false
			extra.Cards[code] = cs
		} else {
			extra.Cards[code] = types.LifecycleCardState{
				Status:           types.LifecycleCardStatusActive,
				StatusText:       cardStatusText(string(types.LifecycleCardStatusActive)),
				RollbackMarkType: "DEPENDENCY_CHANGED",
				RunCompleted:     false,
			}
		}
		affectedCardIDs = append(affectedCardIDs, code)
	}

	row.CurrentPhaseCode = apiLogic.currentPhaseCodeForRequirement(row, extra.Cards)
	// 线3补充：如果需求之前是 completed 状态，回滚节点后重置为 in_progress
	if wasCompleted {
		row.Status = "ACTIVE"
		row.CompletedAt = sql.NullTime{}
	}
	row.UpdatedAt = now
	if err := apiLogic.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}

	if err := l.persistNodeAfterRollback(targetNode, false, now); err != nil {
		return nil, err
	}
	actorID := apiLogic.currentUserID()
	if err := apiLogic.resetNodeReviewForRollbackInTx(targetNode.Id, actorID, now); err != nil {
		return nil, err
	}
	changedNodes := []*model.RequirementNodes{targetNode}
	for _, node := range downstreamDoneNodes {
		if node == nil {
			continue
		}
		if err := l.persistNodeAfterRollback(node, true, now); err != nil {
			return nil, err
		}
		if err := apiLogic.resetNodeReviewForRollbackInTx(node.Id, actorID, now); err != nil {
			return nil, err
		}
		changedNodes = append(changedNodes, node)
	}

	// 回滚后刷新可见节点
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, requirementID)

	fromTitle := ""
	sourceID, sourceFallback := rollbackActivitySource(preRollbackVisibleNodeID, targetNode, downstreamDoneNodes, phaseOrderMap)
	if sourceID == "" {
		sourceID = loadNextRequirementNodeTitle(l.ctx, l.svcCtx, row.Id, targetNode.Id, true)
	}
	if sourceID != "" {
		fromTitle, err = loadActivityNodeStatus(l.ctx, l.svcCtx, sourceID, sourceFallback)
		if err != nil {
			return nil, err
		}
	}
	toStatus, err := loadActivityNodeStatus(l.ctx, l.svcCtx, targetNode.Id, targetNode.Title)
	if err != nil {
		return nil, err
	}
	rollbackReasonDisplay := formatRollbackReasonDisplay(rollbackReason, reasonDetail)
	if err := enqueueRequirementNodeRollbackActivityEvent(l.ctx, l.svcCtx, row.Id, targetNode.Id, fromTitle, toStatus, rollbackReasonDisplay, now, targetNode.Title); err != nil {
		return nil, err
	}

	apiLogic.publishRequirementNodesWebhookEventsAfterCommitAsync(row, changedNodes, "node.status_changed")
	apiLogic.publishRequirementWebhookEventByIDAfterCommitAsync(row.Id, "requirement.updated")

	// 批量查询通知所需的全部用户，避免 N+1
	var assigneeID string
	if targetNode != nil && targetNode.AssigneeUserId.Valid {
		assigneeID = targetNode.AssigneeUserId.String
	}
	nc := apiLogic.buildNotifyContext(actorID, assigneeID, extra.Members)

	var affectedLines []string
	for _, node := range downstreamDoneNodes {
		affectedLines = append(affectedLines, fmt.Sprintf("卡片「%s」", cardNotifyLabel(node.NodeCode, node)))
	}
	actionLine := fmt.Sprintf("\n1) 更新对象：卡片「%s」回滚至进行中", cardNotifyLabel(cardID, targetNode))
	if len(affectedCardIDs) > 0 {
		actionLine += fmt.Sprintf("\n2) 联动回滚：%s（依赖关系自动重置）", strings.Join(affectedLines, "、"))
	}
	actionLine += fmt.Sprintf("\n%d) 回滚原因：%s", 3, rollbackReason)
	if reasonDetail != "" {
		actionLine += fmt.Sprintf(" - %s", reasonDetail)
	}

	apiLogic.afterCommitOrRun(func(run *LifecycleAPILogic) {
		larknotify.SendLifecyclePushAsync(run.ctx, run.svcCtx.ConfPtr(), larknotify.LifecyclePush{
			TemplateType:     "requirement_status",
			PostTitle:        "⏪ 卡片已回滚",
			CardTitle:        "⏪ 卡片已回滚",
			RequirementTitle: row.Title,
			RequirementNo:    row.RequirementNo,
			OperatorUserID:   nc.OperatorUserID,
			OperatorUsername: nc.OperatorUsername,
			NodeName:         fmt.Sprintf("卡片「%s」", cardNotifyLabel(cardID, targetNode)),
			PrevStatus:       larknotify.FormatCardStatusPlain("done"),
			NewStatus:        larknotify.FormatCardStatusPlain("active"),
			AssigneeUserID:   nc.AssigneeUserID,
			AssigneeDisplay:  nc.AssigneeUsername,
			UpdateTime:       larknotify.FormatUpdateTime(now),
			FollowerUserIDs:  nc.FollowerUserIDs,
			RequirementID:    row.Id,
			ActionLine:       actionLine,
			DMTargets:        nc.DMTargets,
			DMClient:         run.svcCtx.LarkOpenAPIClient,
		}, run.svcCtx.UsersModel)
	})

	return &RollbackCardResult{
		AffectedCardIds: affectedCardIDs,
	}, nil
}

func isRollbackDownstreamNode(target, node *model.RequirementNodes, phaseOrder map[string]int64, regional bool) bool {
	targetPhase, nodePhase := phaseOrder[target.RequirementPhaseId], phaseOrder[node.RequirementPhaseId]
	if nodePhase == targetPhase {
		return !regional || node.SortOrder > target.SortOrder
	}
	return nodePhase > targetPhase
}

func rollbackActivitySource(preRollbackVisibleNodeID string, targetNode *model.RequirementNodes, downstreamDoneNodes []*model.RequirementNodes, phaseOrderMap map[string]int64) (string, string) {
	preRollbackVisibleNodeID = strings.TrimSpace(preRollbackVisibleNodeID)
	if preRollbackVisibleNodeID != "" && (targetNode == nil || preRollbackVisibleNodeID != targetNode.Id) {
		return preRollbackVisibleNodeID, ""
	}
	if source := firstRollbackFromNode(targetNode, downstreamDoneNodes, phaseOrderMap); source != nil {
		return source.Id, source.Title
	}
	return "", ""
}

func formatRollbackReasonDisplay(rollbackReason, reasonDetail string) string {
	label := rollbackReasonLabel(rollbackReason)
	detail := strings.TrimSpace(reasonDetail)
	if label == "" {
		return detail
	}
	if detail == "" {
		return label
	}
	return label + "：" + detail
}

func rollbackReasonLabel(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "REQUIREMENT_CHANGE":
		return "需求变更"
	case "MISTAKE":
		return "误操作"
	case "OTHER":
		return "其他"
	default:
		return strings.TrimSpace(code)
	}
}

// cardStatusText 返回卡片状态对应的中文文本
func cardStatusText(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending":
		return "待开始"
	case "active":
		return "进行中"
	case "done":
		return "已完成"
	case "skipped":
		return "已跳过"
	default:
		return status
	}
}
