package logic

import (
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// attachAgentIterationPhases 给迭代补上各阶段的起止日期（REQ-3774 G-2 扩参）。
//
// 迭代本身只有整体起止；"研发到哪天、测试到哪天"落在 iteration_calendars 上。
// 排期类问题（"这个迭代还剩几天开发时间"）没有这一段就答不了。
// 默认不带：多一次查询、多一层嵌套，不问就不给。
func (l *AgentMCPLogic) attachAgentIterationPhases(items []types.AgentIterationItem) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || len(items) == 0 {
		return
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id := strings.TrimSpace(item.ID); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	type phaseRow struct {
		IterationID string
		PhaseKey    string
		ActualStart *time.Time
		ActualEnd   *time.Time
		IsManual    bool
	}
	var rows []phaseRow
	// 查不到阶段不该让整份迭代列表失败——它只是可选的补充信息。
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("iteration_calendars").
		Select("iteration_id, phase_key, actual_start, actual_end, is_manual").
		Where("iteration_id IN ? AND deleted_at IS NULL", ids).
		Order("iteration_id, actual_start").Scan(&rows).Error; err != nil {
		return
	}
	byIteration := make(map[string][]types.AgentIterationPhase, len(ids))
	for _, row := range rows {
		byIteration[row.IterationID] = append(byIteration[row.IterationID], types.AgentIterationPhase{
			Key:       strings.TrimSpace(row.PhaseKey),
			IsManual:  row.IsManual,
			StartDate: agentIterationDate(row.ActualStart),
			EndDate:   agentIterationDate(row.ActualEnd),
		})
	}
	for index := range items {
		items[index].Phases = byIteration[strings.TrimSpace(items[index].ID)]
	}
}

func agentIterationDate(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format("2006-01-02")
}

// ListAgentSpaceTags 读某个空间的标签清单（REQ-3774 G-2 扩参）。
//
// 挂在 enum.list 下而不是另开工具：对模型来说"这个字段有哪些可选值"是同一个问题，
// 标签只是取值来源不同（按空间维护，不是全局枚举表）。多一个工具就多一个选择点。
func (l *AgentMCPLogic) ListAgentSpaceTags(spaceID string) ([]types.AgentTagOption, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return []types.AgentTagOption{}, nil
	}
	resp, err := NewTagLogic(l.ctx, l.svcCtx).List(types.ListTagsQuery{
		SpaceID:  spaceID,
		Page:     1,
		PageSize: 200,
	})
	if err != nil {
		return nil, err
	}
	options := make([]types.AgentTagOption, 0, len(resp.List))
	for _, tag := range resp.List {
		options = append(options, types.AgentTagOption{
			Code: strings.TrimSpace(tag.Code),
			Name: strings.TrimSpace(tag.Name),
			Kind: strings.TrimSpace(tag.Kind),
		})
	}
	return options, nil
}
