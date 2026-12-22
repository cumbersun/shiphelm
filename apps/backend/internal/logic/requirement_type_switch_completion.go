package logic

import (
	"gateai_aicp/apps/backend/internal/model"
)

// Unlike legacy lifecycle loading, retain exactly the migrated target cards.
func (l *LifecycleAPILogic) loadTypeSwitchRuntime(requirementID string) (*model.Requirements, lifecycleRequirementExtra, error) {
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		return nil, lifecycleRequirementExtra{}, err
	}
	var extra lifecycleRequirementExtra
	_, err = parseExtraBucket(row.Extra, &extra)
	return row, extra, err
}

func saveTypeSwitchRuntimeExtra(row *model.Requirements, extra lifecycleRequirementExtra) error {
	root, err := parseExtraBucket(row.Extra, &lifecycleRequirementExtra{})
	if err != nil {
		return err
	}
	row.Extra, err = writeExtraBucket(root, extra)
	return err
}

// Run after all task migration, using the transaction-bound models and normal
// completion path, including review gates and after-commit notifications.
func (l *LifecycleAPILogic) completeTypeSwitchNodesInTx(requirementID string, plan typeSwitchPlan, result *typeSwitchApplyResult) ([]map[string]any, error) {
	completed := make([]map[string]any, 0, len(plan.AutoCompleteNodeKeys))
	service := NewWorkItemService(l.ctx, l.svcCtx)
	service.afterCommit = l.afterCommit
	service.completionOnly = true
	for _, key := range plan.AutoCompleteNodeKeys {
		nodeID := result.NodeIDByKey[key]
		if nodeID == "" {
			return nil, ErrRequirementTypeSwitchExpired
		}
		node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, nodeID)
		if err != nil {
			return nil, err
		}
		if typeSwitchNodeClosed(node.Status) {
			continue
		}
		before := node.Status
		if err := service.syncNodeStatusFromWorkItems(&model.WorkItems{RequirementId: requirementID, RequirementNodeId: nodeID, WorkItemType: "requirement"}); err != nil {
			return nil, err
		}
		completed = append(completed, map[string]any{"nodeId": nodeID, "title": node.Title, "fromStatus": before, "toStatus": "done"})
	}
	// Removing the last open node can complete the requirement even when no
	// surviving node needed a new completion transition.
	row, extra, err := l.loadTypeSwitchRuntime(requirementID)
	if err != nil {
		return nil, err
	}
	closed, err := l.autoCompleteRequirementWhenAllCardsDoneInTx(requirementID, row, extra)
	if err != nil {
		return nil, err
	}
	if closed {
		if _, err := refreshCurrentVisibleNodeInTx(l.ctx, l.svcCtx, requirementID); err != nil {
			return nil, err
		}
		l.publishRequirementWebhookEventByIDAfterCommitAsync(requirementID, "requirement.updated")
	}
	return completed, nil
}
