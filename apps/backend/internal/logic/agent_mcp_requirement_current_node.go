package logic

import (
	"context"
	"database/sql"
	"strings"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// isAgentFlowNodeTerminal 判断流程节点（真实节点或审查虚拟节点）状态是否为完成态。
// 状态词表与前端 requirementDetailStatusDisplay.tsx 的 resolveRequirementActiveNodeTitle 一致。
func isAgentFlowNodeTerminal(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	return s == "done" || s == "skipped" || s == "terminated"
}

// agentReviewFlowRow 只取重建"审查虚拟节点状态"所需的三列——归属哪个真实锚点节点
// 由 review_type 决定（跟前端 buildRequirementReviewFlowNodes 按 reviewType 过滤同一口径），
// 不需要 requirement_node_id。
type agentReviewFlowRow struct {
	Status              sql.NullString `gorm:"column:status"`
	ReviewType          sql.NullString `gorm:"column:review_type"`
	DisplayInFlow       sql.NullBool   `gorm:"column:display_in_flow"`
	AnchorHasIncomplete sql.NullBool   `gorm:"column:anchor_has_incomplete"`
}

// resolveAgentReviewFlowNodeStatus 复刻前端 requirementReviewFlow.ts 的 resolveReviewNodeStatus：
// 一组审查工作项里只要有一个处于 in_progress/running 就是 active；全部完成才是 done。
// 锚点 active 且没有未完成普通任务时视为回滚重开，虚拟节点跟着退回 active；如果是 UI 等
// 普通任务尚未完成导致锚点 active，已经完成的审查仍保持 done。其余情况 pending。
func resolveAgentReviewFlowNodeStatus(items []agentReviewFlowRow, anchorNodeStatus string) string {
	if len(items) == 0 {
		return "pending"
	}
	allDone := true
	for _, item := range items {
		status := strings.ToLower(strings.TrimSpace(item.Status.String))
		if status == "in_progress" || status == "running" {
			return "active"
		}
		if status != "completed" && status != "done" {
			allDone = false
		}
	}
	if allDone {
		anchorHasIncomplete := false
		for _, item := range items {
			if item.AnchorHasIncomplete.Valid && item.AnchorHasIncomplete.Bool {
				anchorHasIncomplete = true
				break
			}
		}
		if strings.ToLower(strings.TrimSpace(anchorNodeStatus)) == "active" && !anchorHasIncomplete {
			return "active"
		}
		return "done"
	}
	return "pending"
}

// resolveAgentCurrentFlowNode 复刻需求详情页"流程条"的当前节点算法（前端
// BoardPageV5.tsx 的 mindMapPhases 拼接 + requirementDetailStatusDisplay.tsx 的
// resolveRequirementActiveNodeTitle）：把"需求信息审查""需求质量审查"两个虚拟节点，
// 按各自锚点真实节点（start_1/research_1）插回真实节点序列后，取流程里第一个未完成
// （非 done/skipped/terminated）节点的标题与状态，作为"当前进展"的权威结论。
//
// 真实节点直接用调用方已加载的 phases（跟页面详情页同一份 requirement_nodes 投影，
// 不重复查询）；虚拟审查节点现查 work_items(work_item_type='review')，数据源与前端
// mindMapPhases 依赖的 work-items 接口一致，不使用可能滞后于"是否阻塞下一节点"判定的
// requirements.current_visible_node_id（那个字段只在 blocksNextNode=true 时才会锚定在
// 审查节点上，非阻塞审查进行中时会误判成已推进到下一个真实节点，与页面流程条的高亮不符，
// 这正是 T87 复现的问题）。
func resolveAgentCurrentFlowNode(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, phases []types.AgentPhaseSummary) (title string, status string, flowNodes []types.AgentFlowNodeSummary) {
	if svcCtx == nil || svcCtx.DefaultDB == nil || strings.TrimSpace(requirementID) == "" {
		return "", "", nil
	}

	var reviewRows []agentReviewFlowRow
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT wi.status,
		       wi.extra #>> '{review,reviewType}' AS review_type,
		       COALESCE((wi.extra #>> '{review,displayInFlow}')::boolean, true) AS display_in_flow,
		       EXISTS (
		         SELECT 1 FROM work_items ordinary
		         WHERE ordinary.requirement_node_id = wi.requirement_node_id
		           AND ordinary.work_item_type <> 'review'
		           AND ordinary.deleted_at IS NULL
		           AND LOWER(BTRIM(ordinary.status)) NOT IN ('completed', 'done')
		       ) AS anchor_has_incomplete
		FROM work_items wi
		WHERE wi.requirement_id = ? AND wi.work_item_type = ? AND wi.deleted_at IS NULL
	`, requirementID, review.WorkItemTypeReview).Scan(&reviewRows).Error
	if err != nil {
		// fail-open：查不到审查项就退化成"只看真实节点"，不阻塞主流程（跟 refreshCurrentVisibleNode
		// 对不可评估情况的处理原则一致：宁可少一层信息，也不能让这条查询失败拖垮整个 context 工具）。
		reviewRows = nil
	}

	byReviewType := make(map[string][]agentReviewFlowRow, 2)
	for _, row := range reviewRows {
		if !row.DisplayInFlow.Valid || !row.DisplayInFlow.Bool {
			continue
		}
		reviewType := strings.TrimSpace(row.ReviewType.String)
		if reviewType == "" {
			continue
		}
		byReviewType[reviewType] = append(byReviewType[reviewType], row)
	}

	type flowSpec struct {
		reviewType     string
		anchorNodeCode string
		title          string
	}
	specs := []flowSpec{
		{review.TypeRequirementInfo, review.InfoNodeCode, review.InfoTitle},
		{review.TypeRequirementQuality, review.QualityNodeCode, review.QualityTitle},
	}

	var sequence []types.AgentFlowNodeSummary
	for _, phase := range phases {
		for _, card := range phase.Cards {
			sequence = append(sequence, types.AgentFlowNodeSummary{
				Title:       card.Name,
				Status:      card.Status,
				StatusLabel: agentNodeStatusLabel(card.Status),
			})
			for _, spec := range specs {
				if card.Code != spec.anchorNodeCode {
					continue
				}
				items, ok := byReviewType[spec.reviewType]
				if !ok {
					continue
				}
				reviewStatus := resolveAgentReviewFlowNodeStatus(items, card.Status)
				sequence = append(sequence, types.AgentFlowNodeSummary{
					Title:        spec.title,
					Status:       reviewStatus,
					StatusLabel:  agentNodeStatusLabel(reviewStatus),
					IsReviewNode: true,
				})
			}
		}
	}

	title, status = "", ""
	for index, node := range sequence {
		if !isAgentFlowNodeTerminal(node.Status) {
			title, status = node.Title, node.Status
			sequence[index].IsCurrent = true
			break
		}
	}
	if title == "" && len(sequence) > 0 {
		title, status = "已完成", "done"
	}
	return title, status, sequence
}
