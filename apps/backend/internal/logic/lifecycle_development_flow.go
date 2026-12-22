package logic

import (
	"fmt"
	"reflect"
	"slices"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

// The requirement owns its scope from creation onward. PreviousStatuses contains
// only the cards changed by the group, so restoring it preserves existing skips.
type lifecycleDevelopmentFlow struct {
	ManualCard       string                               `json:"manualCard,omitempty"`
	Skipped          bool                                 `json:"skipped,omitempty"`
	TemplateID       string                               `json:"templateId"`
	CardIDs          []string                             `json:"cardIds"`
	PreviousStatuses map[string]types.LifecycleCardStatus `json:"previousStatuses,omitempty"`
}

func snapshotDevelopmentFlow(template *repo.RequirementTemplate) *lifecycleDevelopmentFlow {
	config := template.DevelopmentFlow
	if config == nil || !config.Enabled || isLegacyRegionalTemplate(template) {
		return nil
	}
	flow := &lifecycleDevelopmentFlow{TemplateID: template.ID}
	for _, phase := range template.Phases {
		if slices.Contains(config.PhaseCodes, phase.PhaseCode) {
			for _, node := range phase.Nodes {
				flow.CardIDs = append(flow.CardIDs, node.NodeCode)
			}
		}
	}
	if len(flow.CardIDs) == 0 {
		return nil
	}
	used := make(map[string]bool)
	for _, phase := range template.Phases {
		for _, node := range phase.Nodes {
			used[node.NodeCode] = true
		}
	}
	flow.ManualCard = availableFollowupCode(used)
	return flow
}

// Instance node codes are stored in varchar(16). A template can already use the preferred code.
func availableFollowupCode(used map[string]bool) string {
	code := "dev_followup"
	for i := 1; used[code]; i++ {
		code = fmt.Sprintf("follow_%x", i)
	}
	return code
}

func (extra lifecycleRequirementExtra) developmentFlowFor(row *model.Requirements) *lifecycleDevelopmentFlow {
	if flow := extra.DevelopmentFlow; flow != nil && row.TemplateId.Valid && flow.TemplateID == row.TemplateId.String {
		return flow
	}
	return nil
}

func (flow *lifecycleDevelopmentFlow) isSkipped() bool {
	return flow != nil && (flow.Skipped || len(flow.PreviousStatuses) > 0)
}

func (flow *lifecycleDevelopmentFlow) holdsCard(cardID string) bool {
	return flow.isSkipped() && slices.Contains(flow.CardIDs, cardID)
}

func isDevelopmentFlowSkippable(status types.LifecycleCardStatus) bool {
	return status == types.LifecycleCardStatusPending || status == types.LifecycleCardStatusActive
}

func (flow *lifecycleDevelopmentFlow) control(cards map[string]types.LifecycleCardState) *types.LifecycleDevelopmentFlowControl {
	if flow == nil {
		return nil
	}
	skipped := flow.isSkipped()
	state := &types.LifecycleDevelopmentFlowControl{Skipped: skipped, CanToggle: skipped}
	if skipped {
		state.HiddenCardIDs = flow.CardIDs
	}
	for _, id := range flow.CardIDs {
		status := cards[id].Status
		if skipped && status == types.LifecycleCardStatusSkipped {
			state.SkippedCardIDs = append(state.SkippedCardIDs, id)
		}
		if isDevelopmentFlowSkippable(status) {
			state.CanToggle = true
		}
	}
	return state
}

func (l *LifecycleAPILogic) patchDevelopmentFlow(requirementID string, req *types.LifecyclePatchRequirementRequest) (*types.LifecycleRequirement, error) {
	remaining := *req
	remaining.SkipDevelopmentFlow = nil
	if !reflect.DeepEqual(remaining, types.LifecyclePatchRequirementRequest{}) {
		return nil, fmt.Errorf("研发流程操作需单独提交")
	}
	row, extra, err := l.loadRequirementRowWithLock(requirementID, true)
	if err != nil {
		return nil, err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	if err := l.ensureRequirementModifiableRow(requirementID, row); err != nil {
		return nil, err
	}
	flow := extra.developmentFlowFor(row)
	if flow == nil {
		return nil, fmt.Errorf("当前需求未启用研发流程跳过")
	}
	skip := *req.SkipDevelopmentFlow
	if skip == flow.isSkipped() {
		return l.buildRequirementDetailFromDB(row)
	}

	if err := l.applyDevelopmentFlow(row, extra, skip, false); err != nil {
		return nil, err
	}
	out, err := l.buildRequirementDetailFromID(row.Id)
	if err != nil {
		return nil, err
	}
	l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.updated")
	return out, nil
}

// Creation applies the same reversible transition after role-based skips are known.
// A scope with no eligible cards already satisfies the initial skip preference.
func (l *LifecycleAPILogic) applyDevelopmentFlow(row *model.Requirements, extra lifecycleRequirementExtra, skip, onCreate bool) error {
	flow := extra.DevelopmentFlow
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, row.Id)
	if err != nil {
		return err
	}
	previousStatuses := make(map[string]types.LifecycleCardStatus)
	now := time.Now().UTC()
	for _, node := range nodes {
		if !slices.Contains(flow.CardIDs, node.NodeCode) {
			continue
		}
		before := types.LifecycleCardStatus(node.Status)
		var next types.LifecycleCardStatus
		if skip && isDevelopmentFlowSkippable(before) {
			previousStatuses[node.NodeCode] = before
			next = types.LifecycleCardStatusSkipped
		}
		if !skip && before == types.LifecycleCardStatusSkipped {
			next = flow.PreviousStatuses[node.NodeCode]
		}
		if next == "" {
			continue
		}
		// Group skips are reversible. Keep the task, assignee and node timestamps
		// that describe actual work, and record the transition in Activity.
		result := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").
			Where("id = ? AND status = ? AND deleted_at IS NULL", node.Id, before).
			Updates(map[string]any{"status": next, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrObjectVersionConflict
		}
		node.Status, node.UpdatedAt = string(next), now
		card := extra.Cards[node.NodeCode]
		card.Status = next
		card.StatusText = lifecycleCardStatusText(next)
		extra.Cards[node.NodeCode] = card
		if err := enqueueRequirementNodeStatusActivityEvent(l.ctx, l.svcCtx, row.Id, node.Id, node.Title, string(before), node.Status, now, ""); err != nil {
			return err
		}
		l.publishRequirementNodeWebhookEventAfterCommitAsync(row, node, "node.status_changed")
	}
	if skip && !onCreate && len(previousStatuses) == 0 {
		return fmt.Errorf("研发流程中没有可跳过的节点")
	}
	if len(flow.ManualCard) > 16 {
		// Earlier snapshots could reserve a code that PostgreSQL never allowed inserting.
		used := make(map[string]bool, len(nodes))
		for _, node := range nodes {
			used[node.NodeCode] = true
		}
		flow.ManualCard = availableFollowupCode(used)
	}
	if flow.ManualCard != "" {
		if err := l.setManualFollowup(row.Id, &extra, skip); err != nil {
			return err
		}
	}
	flow.Skipped = skip
	flow.PreviousStatuses = previousStatuses
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = now
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return err
	}
	// Do not finalize the requirement from a reversible group action, even when
	// all remaining stages belong to the group.
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id)
	return nil
}
