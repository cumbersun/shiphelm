package logic

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/types"
)

// Both the batch enrichment and fallback paths start with a bounded query.
// The capability changes only BUG visibility; no shared permission context is widened.
func (l *AgentMCPLogic) searchBugsPage(req *types.AgentBugSearchRequest, requirementID, projectID string, statuses, severities []string, resolved agentBugSearchResolvedFilters) (*types.AgentBugSearchResponse, error) {
	if l.svcCtx == nil || l.svcCtx.BugsModel == nil {
		return nil, fmt.Errorf("bug query storage unavailable")
	}
	filter := l.agentBugSearchFilter(req, requirementID, projectID, statuses, severities, resolved)
	filter.StableOrder = true
	grouped, err := l.svcCtx.BugsModel.CountGrouped(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	cells := make([]agentBugStatusSeverityCount, 0, len(grouped))
	for _, row := range grouped {
		cells = append(cells, agentBugStatusSeverityCount{Status: row.Status, Severity: row.Severity, Count: int(row.Count)})
	}
	summary := agentBugListSummary(cells)
	result := &types.AgentBugSearchResponse{Items: []types.AgentBugListItem{}, Total: summary.Total, OpenCount: *summary.OpenCount}
	if req.SummaryOnly {
		result.Summary = summary
		return result, nil
	}
	page, size := req.Page, req.PageSize
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = 50
	}
	result.Page = page
	result.PageSize = size
	more := page*size < result.Total
	result.HasMore = &more
	rows, _, err := l.svcCtx.BugsModel.FindList(l.ctx, filter, (page-1)*size, size)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.BugWorkItemsModel != nil && l.svcCtx.WorkItemsModel != nil && l.svcCtx.UsersModel != nil && l.svcCtx.RequirementsModel != nil && l.svcCtx.ProjectsModel != nil {
		result.Items, _, err = l.buildAgentBugListItems(rows)
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	bugs := NewBugLogic(l.ctx, l.svcCtx)
	for _, row := range rows {
		if row == nil || row.DeletedAt.Valid {
			continue
		}
		if l.svcCtx.BugWorkItemsModel == nil ||
			(row.RequirementId.Valid && l.svcCtx.RequirementsModel == nil) ||
			(row.ProjectId.Valid && l.svcCtx.ProjectsModel == nil) {
			return nil, fmt.Errorf("bug list enrichment unavailable")
		}
		workIDs, err := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, row.Id)
		if err != nil {
			return nil, err
		}
		if len(workIDs) > 0 && l.svcCtx.WorkItemsModel == nil {
			return nil, fmt.Errorf("bug work items unavailable")
		}
		item, err := bugs.toBugListItemStrict(row, workIDs, nil)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, toAgentBugListItem(item))
	}
	if err := l.enrichAgentBugRequirementTitles(result.Items); err != nil {
		return nil, err
	}
	return result, nil
}
