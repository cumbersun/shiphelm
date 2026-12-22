package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// SearchBugsWithPeople is the MCP search projection. Internal consumers such as
// reminder candidate selection keep using SearchBugs without extra lookups.
func (l *AgentMCPLogic) SearchBugsWithPeople(req *types.AgentBugSearchRequest) (*types.AgentBugSearchResponse, error) {
	result, err := l.SearchBugs(req)
	if err == nil && result != nil && len(result.Items) > 0 {
		l.enrichAgentBugPeople(result.Items)
	}
	return result, err
}

// Add optional contact details without changing the existing assignees contract.
// Legacy unpaged requests are handled in small batches under one shared deadline.
func (l *AgentMCPLogic) enrichAgentBugPeople(items []types.AgentBugListItem) {
	if l == nil || l.ctx == nil {
		return
	}
	ctx, cancel := context.WithTimeout(l.ctx, 800*time.Millisecond)
	defer cancel()
	worker := *l
	worker.ctx = ctx
	for start := 0; start < len(items) && ctx.Err() == nil; start += 100 {
		end := start + 100
		if end > len(items) {
			end = len(items)
		}
		rows := make([]types.AgentWorkbenchRow, 0, end-start)
		for i := start; i < end; i++ {
			rows = append(rows, types.AgentWorkbenchRow{BugID: items[i].ID})
			for _, assignee := range items[i].Assignees {
				if assignee.UserId != "" {
					rows = append(rows, types.AgentWorkbenchRow{Assignee: &types.AgentRefView{ID: assignee.UserId}})
				}
			}
		}
		board := &types.AgentWorkbenchBoardResponse{Columns: []types.AgentWorkbenchColumn{{Rows: rows}}}
		people, primary := worker.enrichWorkbenchPeople(board, "")
		creators := map[string]*types.AgentWorkbenchPerson{}
		for _, row := range board.Columns[0].Rows {
			if row.BugID != "" && row.BugCreator != nil {
				creators[row.BugID] = row.BugCreator
			}
		}
		for i := start; i < end; i++ {
			item := &items[i]
			if creator := creators[item.ID]; creator != nil {
				item.CreatedByID, item.CreatedByName = creator.ID, creator.Name
				item.CreatedByAvatarURL, item.CreatedByLarkOpenID = creator.AvatarURL, creator.LarkOpenID
			}
			seen := map[string]bool{}
			ids := []string{primary[item.ID]}
			for _, a := range item.Assignees {
				ids = append(ids, a.UserId)
			}
			for _, id := range ids {
				if person := people[id]; id != "" && !seen[id] && person != nil {
					item.AssigneeProfiles = append(item.AssigneeProfiles, person)
					seen[id] = true
				}
			}
		}
	}
}
