package logic

import (
	"strings"

	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/types"
)

const (
	agentWorkbenchDefaultPageSize = 30
	agentWorkbenchMaxPageSize     = 100
)

// QueryWorkbenchBoard 读"我的工作"看板（REQ-3774 G-1）。
//
// "我的"这个语义由服务端定人：不接受调用方传 user_id，一律取上下文里的登录用户。
// 让调用方指定"谁的工作台"等于把越权读做成一个入参，模型再怎么老实也架不住一次传错。
//
// 页面那套"列 → 需求分组 → 卡片"的三层结构是给 UI 用的，这里摊平成行 + 分组键：
// 模型需要的是"我手上有哪些活、各是什么状态"，不是渲染树。
func (l *AgentMCPLogic) QueryWorkbenchBoard(request *types.AgentWorkbenchBoardRequest) (*types.AgentWorkbenchBoardResponse, error) {
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if request == nil {
		return nil, ErrAgentValidation
	}
	if len(request.ResourceTypes) > 0 {
		board, err := l.queryTypedWorkbench(userID, request)
		if err == nil {
			l.enrichWorkbenchPeople(board, userID)
		}
		return board, err
	}
	// MCP 保留工作项口径和既有 all 游标；浏览器新增的独立 Bug 实体
	// 不能作为 WorkItemID 返回，也不能绕过 MCP 分页上限。
	service := workbench.NewBoardService(l.svcCtx.WorkbenchBoardRepo).WithBugs(nil)
	pageSize := agentPageSize(request.PageSize, agentWorkbenchDefaultPageSize, agentWorkbenchMaxPageSize)

	// 指定了状态就翻那一列（带游标），没指定就一次给全部四列——
	// 两条路径均只返回原有任务，不附加浏览器看板的独立 Bug 实体。
	if status := strings.TrimSpace(request.Status); status != "" {
		page, err := service.QueryColumnPage(l.ctx, userID, workbench.BoardStatus(status), strings.TrimSpace(request.Cursor), pageSize)
		if err != nil {
			return nil, agentWorkbenchError(err)
		}
		columns := []types.AgentWorkbenchColumn{shapeAgentWorkbenchColumn(page.Column)}
		l.fillAgentWorkbenchBoardNos(columns)
		result := &types.AgentWorkbenchBoardResponse{
			Columns:     columns,
			GeneratedAt: page.GeneratedAt,
		}
		l.enrichWorkbenchPeople(result, userID)
		return result, nil
	}

	// 必须用 QueryPaginated 而不是 Query。
	//
	// Query 是页面用的"一次给全部四列"接口，**不接受 pageSize**，会把这个人名下
	// 所有卡片一次性吐出来。页面能扛（它自己会渲染成滚动列表），模型扛不住：
	// 2026-09-10 在 test 上实测，一个普通账号的看板是 741 行 / 291KB，
	// 直接把工具结果撑爆被 MCP 客户端拒收——而"不带 status 看全部四列"
	// 正是 describe 里推荐的默认用法，等于默认调用就废。
	// QueryPaginated 逐列按 pageSize 取，并给出每列的 next_cursor。
	board, err := service.QueryPaginated(l.ctx, userID, pageSize)
	if err != nil {
		return nil, agentWorkbenchError(err)
	}
	columns := make([]types.AgentWorkbenchColumn, 0, len(board.Columns))
	for _, column := range board.Columns {
		columns = append(columns, shapeAgentWorkbenchColumn(column))
	}
	l.fillAgentWorkbenchBoardNos(columns)
	result := &types.AgentWorkbenchBoardResponse{Columns: columns, GeneratedAt: board.GeneratedAt}
	l.enrichWorkbenchPeople(result, userID)
	return result, nil
}

// agentWorkbenchError 把看板的入参类错误映射成 Agent 侧的校验错误，
// 否则非法 status / 游标会被当成 500，模型只会原样重试。
func agentWorkbenchError(err error) error {
	switch err {
	case workbench.ErrInvalidBoardStatus, workbench.ErrInvalidBoardCursor:
		return ErrAgentValidation
	default:
		return err
	}
}

func shapeAgentWorkbenchColumn(column workbench.BoardColumnDTO) types.AgentWorkbenchColumn {
	shaped := types.AgentWorkbenchColumn{
		Status:      string(column.Status),
		StatusLabel: agentBoardColumnLabel(string(column.Status)),
		Count:       column.Count,
		Rows:        make([]types.AgentWorkbenchRow, 0, len(column.Groups)),
		NextCursor:  column.NextCursor,
	}
	for _, group := range column.Groups {
		for _, card := range group.Cards {
			shaped.Rows = append(shaped.Rows, shapeAgentWorkbenchRow(group, card))
		}
	}
	return shaped
}

func shapeAgentWorkbenchRow(group workbench.BoardGroupDTO, card workbench.BoardCardDTO) types.AgentWorkbenchRow {
	// 分组键用需求编号而不是需求 uuid：模型要把这一行讲给人听，编号才是人认的东西。
	requirementID := strings.TrimSpace(card.ParentRequirementID)
	if requirementID == "" {
		requirementID = strings.TrimSpace(group.RequirementID)
	}
	requirementTitle := strings.TrimSpace(card.ParentRequirementTitle)
	if requirementTitle == "" {
		requirementTitle = strings.TrimSpace(group.RequirementTitle)
	}
	requirement := agentTitledRef(requirementID, card.ParentRequirementNo, requirementTitle)
	groupKey := strings.TrimSpace(card.ParentRequirementNo)
	if groupKey == "" {
		groupKey = requirementID
	}

	row := types.AgentWorkbenchRow{
		Kind:         strings.TrimSpace(card.Kind),
		Title:        card.Title,
		Priority:     card.Priority,
		Status:       string(card.Status),
		StatusLabel:  agentWorkItemStatusLabel(string(card.Status)),
		OverdueHint:  card.OverdueHint,
		PlannedStart: card.ScheduleStart,
		PlannedEnd:   card.ScheduleEnd,
		CompletedAt:  card.CompletedAt,
		UpdatedAt:    card.UpdatedAt,
		Requirement:  requirement,
		Assignee:     agentUserRef(card.Assignee.ID, card.Assignee.Name),
		GroupKey:     groupKey,
		HasMaterials: card.HasMaterials,
		WorkItemID:   strings.TrimSpace(card.ID),
		EntityType:   "work_item", EntityID: strings.TrimSpace(card.ID),
	}
	// Bug 卡摊平：把 bug 的编号与严重级别提到行上，模型不必再下钻一层对象。
	if card.Bug != nil {
		row.BugID = strings.TrimSpace(card.Bug.ID)
		row.BugNo = strings.TrimSpace(card.Bug.BugNo)
		row.Severity = strings.TrimSpace(card.Bug.Severity)
		row.SeverityLabel = agentBugSeverityLabel(card.Bug.Severity)
	}
	return row
}

// ListWorkbenchMentions 读 @我的评论（REQ-3774 G-1）。
// 同样由服务端定人，不接受调用方指定被 @ 的是谁。
func (l *AgentMCPLogic) ListWorkbenchMentions() (*types.AgentWorkbenchMentionsResponse, error) {
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	mentions, err := workbench.NewBoardService(l.svcCtx.WorkbenchBoardRepo).Mentions(l.ctx, userID)
	if err != nil {
		return nil, err
	}
	response := &types.AgentWorkbenchMentionsResponse{
		Items:       make([]types.AgentWorkbenchMention, 0, len(mentions.List)),
		UnreadCount: mentions.UnreadCount,
	}
	for _, item := range mentions.List {
		response.Items = append(response.Items, types.AgentWorkbenchMention{
			CommentID: strings.TrimSpace(item.ID),
			Object: types.AgentWorkbenchMentionObject{
				Type:  strings.TrimSpace(item.ObjectType),
				ID:    strings.TrimSpace(item.ObjectID),
				No:    strings.TrimSpace(item.ObjectNo),
				Title: strings.TrimSpace(item.ObjectTitle),
			},
			Author:    agentUserRef(item.Author.ID, item.Author.Name),
			Excerpt:   item.Content,
			CreatedAt: item.At,
			Read:      item.Read,
		})
	}
	return response, nil
}
