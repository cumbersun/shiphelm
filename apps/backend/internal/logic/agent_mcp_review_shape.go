package logic

import (
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

// agentReviewType 读出这个工作项是哪一种审查。
// 判据与前端 buildRequirementReviewFlowNodes 同源：work_items.extra 里的 review.reviewType。
// 读不到就是"不是审查类工作项"——不是查询失败。
func (l *AgentMCPLogic) agentReviewType(workItemID string) (string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", model.ErrNotFound
	}
	var reviewType string
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").
		Select("COALESCE(extra #>> '{review,reviewType}', '')").
		Where("id = ? AND deleted_at IS NULL", workItemID).
		Limit(1).Scan(&reviewType).Error
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(reviewType), nil
}

// shapeAgentQualityReview 把质量审查视图整形成 Agent 契约。
//
// **guard 四字段（cycleId / roundId / expectedArtifactId / expectedChecksum）在这里被剔除。**
// 它们是人工前端用的乐观锁，模型既猜不出也不该拿——一旦出现在返回体里，
// 模型下一步就会试着把它们回填进写请求，而它们每轮都在变，抄过去就是抄旧的。
// 服务端在写的时候自己现算，这是本子需求的核心。
func shapeAgentQualityReview(view *review.QualityReviewViewResponse) *types.AgentReviewView {
	shaped := &types.AgentReviewView{
		Kind:       "quality",
		WorkItemID: strings.TrimSpace(view.WorkItemID),
		Round: types.AgentReviewRound{
			RoundNo:     view.CurrentRoundNo,
			Status:      strings.TrimSpace(view.Status),
			StatusLabel: agentQualityStatusLabel(view.Status),
		},
		Findings: []types.AgentReviewFinding{},
		Items:    []types.AgentReviewItem{},
	}
	if view.CurrentAttemptStartedAt != nil {
		shaped.Round.StartedAt = view.CurrentAttemptStartedAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	if view.Review != nil && view.Review.Score != nil {
		percentage := view.Review.Score.Percentage
		shaped.Round.Score = &percentage
	}
	resolved := make(map[string]string, len(view.Resolutions))
	for _, resolution := range view.Resolutions {
		resolved[strings.TrimSpace(resolution.FindingID)] = strings.TrimSpace(resolution.Action)
	}
	if view.Review == nil {
		return shaped
	}
	for _, finding := range view.Review.Findings {
		findingID := strings.TrimSpace(finding.ID)
		item := types.AgentReviewFinding{
			FindingID:     findingID,
			Title:         finding.Title,
			Severity:      strings.TrimSpace(finding.Severity),
			LocationLabel: finding.LocationLabel,
			Excerpt:       finding.Excerpt,
			Suggestion:    finding.Suggestion,
			// write_mode 决定这条能不能用 apply_finding 处理：只有结构化补丁能应用，
			// 手工项只能标不适用。先告诉模型，好过让它试一次再吃 409。
			WriteMode: strings.TrimSpace(finding.WritePlan.Mode),
			Status:    strings.TrimSpace(finding.Status),
		}
		if action, ok := resolved[findingID]; ok {
			item.Status = "resolved"
			item.ResolvedAs = action
		}
		item.StatusLabel = agentReviewFindingStatusLabel(item.Status)
		shaped.Findings = append(shaped.Findings, item)
	}
	return shaped
}

// shapeAgentInfoReview 把信息审查视图整形成同一个契约。
//
// 信息审查检查的是"需求字段填没填全/填得对不对"，因此摊成逐字段的 items：
// AI 对该字段有意见就是没过，意见本身就是 message。
func shapeAgentInfoReview(workItemID string, view *review.CurrentReviewResponse) *types.AgentReviewView {
	shaped := &types.AgentReviewView{
		Kind:       "info",
		WorkItemID: strings.TrimSpace(workItemID),
		Round: types.AgentReviewRound{
			Status:      strings.TrimSpace(view.ReviewStatus),
			StatusLabel: agentReviewStatusLabel(view.ReviewStatus),
		},
		Findings: []types.AgentReviewFinding{},
		Items:    []types.AgentReviewItem{},
	}
	if view.CurrentRound != nil {
		shaped.Round.RoundNo = view.CurrentRound.RoundNo
	}
	if view.AISuggestion == nil {
		return shaped
	}
	reasons := view.AISuggestion.Reasons
	for _, entry := range []struct {
		field  string
		label  string
		reason string
	}{
		{field: "title", label: "标题", reason: reasons.Title},
		{field: "description", label: "描述", reason: reasons.Description},
		{field: "priority", label: "优先级", reason: reasons.Priority},
		{field: "complexity", label: "复杂度", reason: reasons.Complexity},
		{field: "requirement_type", label: "需求类型", reason: reasons.RequirementType},
		{field: "client_types", label: "客户端", reason: reasons.ClientTypes},
	} {
		message := strings.TrimSpace(entry.reason)
		shaped.Items = append(shaped.Items, types.AgentReviewItem{
			Item:    entry.field,
			Label:   entry.label,
			Passed:  message == "",
			Message: message,
		})
	}
	return shaped
}

func agentQualityStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "queued":
		return "待审查"
	case "running", "in_progress":
		return "审查中"
	case "pending_actions":
		return "待处理问题"
	case "passed", "completed":
		return "已通过"
	case "failed":
		return "审查失败"
	default:
		return ""
	}
}

func agentReviewStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "queued":
		return "待审查"
	case "running", "in_progress":
		return "审查中"
	case "confirmed", "completed", "passed":
		return "已确认"
	case "failed":
		return "审查失败"
	default:
		return ""
	}
}

func agentReviewFindingStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "open":
		return "待处理"
	case "resolved", "confirmed":
		return "已处理"
	case "not_applicable":
		return "已标记不适用"
	default:
		return ""
	}
}
