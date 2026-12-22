package logic

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// ListWorkbenchMyRequirements 返回当前用户「我的」全部需求及参与节点，供工作台前端本地筛选/分页。
func (l *LifecycleAPILogic) ListWorkbenchMyRequirements() (*types.WorkbenchMyRequirementsResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	mineUserID, err := l.resolveLifecycleMineUserID("")
	if err != nil {
		return nil, err
	}
	if mineUserID == "" {
		return &types.WorkbenchMyRequirementsResponse{
			List:    []types.WorkbenchMyRequirement{},
			Summary: types.LifecycleRequirementsSummary{},
		}, nil
	}

	requirementFilter := model.RequirementsFilter{}
	if scope, hasScope := ctxkey.GetListScope(l.ctx); hasScope {
		if len(scope.BusinessIDs) == 0 {
			return &types.WorkbenchMyRequirementsResponse{
				List:    []types.WorkbenchMyRequirement{},
				Summary: types.LifecycleRequirementsSummary{},
			}, nil
		}
		requirementFilter.BusinessIDs = scope.BusinessIDs
	}

	totalRows, err := l.svcCtx.RequirementsModel.Count(l.ctx, requirementFilter)
	if err != nil {
		return nil, err
	}
	if totalRows == 0 {
		return &types.WorkbenchMyRequirementsResponse{
			List:    []types.WorkbenchMyRequirement{},
			Summary: types.LifecycleRequirementsSummary{},
		}, nil
	}
	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, requirementFilter, 0, int(totalRows))
	if err != nil {
		return nil, err
	}
	batch, err := l.loadRequirementBatchData(rows)
	if err != nil {
		return nil, err
	}

	list := make([]types.WorkbenchMyRequirement, 0)
	summary := types.LifecycleRequirementsSummary{}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if !requirementMatchesMine(row, batch, mineUserID) {
			continue
		}
		item, err := l.buildRequirementListItem(row, batch)
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		myNodes := collectMyNodeCalendarItemsForRequirement(mineUserID, row, batch)
		list = append(list, types.WorkbenchMyRequirement{
			LifecycleRequirement: *item,
			MyNodes:              myNodes,
		})
		summary.Total++
		switch item.Status {
		case types.LifecycleRequirementStatusCompleted:
			summary.Completed++
		case types.LifecycleRequirementStatusTerminated:
			summary.Terminated++
		default:
			summary.InProgress++
		}
	}
	return &types.WorkbenchMyRequirementsResponse{List: list, Summary: summary}, nil
}

func collectMyNodeCalendarItemsForRequirement(
	userID string,
	row *model.Requirements,
	batch *lifecycleRequirementBatchData,
) []types.MyNodeCalendarItem {
	if row == nil || batch == nil || userID == "" {
		return []types.MyNodeCalendarItem{}
	}
	requirementStatus := requirementStatusToLifecycle(row.Status)
	participants := batch.participantsByRequirement[row.Id]
	items := make([]types.MyNodeCalendarItem, 0)
	for _, phase := range batch.phasesByRequirement[row.Id] {
		if phase == nil {
			continue
		}
		for _, node := range batch.nodesByPhase[phase.Id] {
			if node == nil {
				continue
			}
			nodeExtra := lifecycleNodeExtra{}
			if _, err := parseExtraBucket(node.Extra, &nodeExtra); err != nil {
				continue
			}
			status := requirementNodeStatusToLifecycle(node.Status)
			memberIDs := batch.memberUserIDsByNode[node.Id]
			if !nodeParticipatesUser(userID, node, nodeExtra, memberIDs, participants) {
				continue
			}
			startMs, endMs := myNodePlannedRange(userID, node, nodeExtra, memberIDs)
			if startMs == nil || endMs == nil {
				continue
			}
			if requirementStatus == types.LifecycleRequirementStatusTerminated {
				terminatedAt := row.UpdatedAt
				if row.TerminatedAt.Valid {
					terminatedAt = row.TerminatedAt.Time
				}
				terminatedMs := terminatedAt.UnixMilli()
				if *startMs > terminatedMs {
					continue
				}
				if *endMs > terminatedMs {
					cappedEndMs := terminatedMs
					endMs = &cappedEndMs
				}
			}
			items = append(items, types.MyNodeCalendarItem{
				RequirementID:    row.Id,
				RequirementTitle: row.Title,
				CardID:           node.NodeCode,
				NodeTitle:        node.Title,
				Status:           string(status),
				StatusText:       lifecycleCardStatusText(status),
				PlannedStartAt:   startMs,
				PlannedEndAt:     endMs,
			})
		}
	}
	if requirementStatus == types.LifecycleRequirementStatusTerminated &&
		!myNodeCalendarItemsCoverTerminatedAt(items, row) {
		terminatedAt := row.UpdatedAt
		if row.TerminatedAt.Valid {
			terminatedAt = row.TerminatedAt.Time
		}
		terminatedMs := terminatedAt.UnixMilli()
		items = append(items, types.MyNodeCalendarItem{
			RequirementID:    row.Id,
			RequirementTitle: row.Title,
			CardID:           "",
			NodeTitle:        "需求终止",
			Status:           string(types.LifecycleCardStatusSkipped),
			StatusText:       "已终止",
			PlannedStartAt:   &terminatedMs,
			PlannedEndAt:     &terminatedMs,
		})
	}
	return items
}

func myNodeCalendarItemsCoverTerminatedAt(items []types.MyNodeCalendarItem, row *model.Requirements) bool {
	if row == nil {
		return false
	}
	terminatedAt := row.UpdatedAt
	if row.TerminatedAt.Valid {
		terminatedAt = row.TerminatedAt.Time
	}
	terminatedMs := terminatedAt.UnixMilli()
	for _, item := range items {
		if item.PlannedStartAt == nil || item.PlannedEndAt == nil {
			continue
		}
		if *item.PlannedStartAt <= terminatedMs && terminatedMs <= *item.PlannedEndAt {
			return true
		}
	}
	return false
}
