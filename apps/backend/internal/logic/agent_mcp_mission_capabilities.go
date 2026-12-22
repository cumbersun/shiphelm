package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/types"
)

type agentMissionCapabilities struct {
	AllowedActions           []string          `json:"allowed_actions"`
	AllowedStatusTransitions []string          `json:"allowed_status_transitions"`
	FieldRules               map[string]any    `json:"field_rules"`
	BlockedReasons           map[string]string `json:"blocked_reasons"`
}

// missionCapabilities mirrors the Agent write boundary; writes revalidate under the row lock.
func missionCapabilities(ctx context.Context, data *types.MissionData, protected bool) agentMissionCapabilities {
	caps := agentMissionCapabilities{AllowedActions: []string{}, AllowedStatusTransitions: []string{}, FieldRules: map[string]any{"title": map[string]any{"required": true, "max_length": 100}, "assignee_user_id": map[string]any{"required": true}, "planned_dates": map[string]any{"paired": true}, "estimate_days": map[string]any{"nullable": true, "step": 0.1}, "space_id": map[string]any{"immutable": true}}, BlockedReasons: map[string]string{}}
	actor, err := GetUserIDFromCtx(ctx)
	manager := IsAdminFromCtx(ctx) || IsManagedSpaceFromCtx(ctx, data.SpaceID)
	creator := err == nil && actor != "" && actor == data.CreatedBy
	editor := manager || creator || (err == nil && actor != "" && actor == data.AssigneeUserID)
	if editor {
		caps.AllowedActions = append(caps.AllowedActions, "update")
	} else {
		caps.BlockedReasons["update"] = "Only creator, owner or space administrator may edit"
	}
	if editor && data.Status != "completed" {
		for _, s := range []string{"pending", "in_progress", "completed"} {
			if s != data.Status {
				caps.AllowedStatusTransitions = append(caps.AllowedStatusTransitions, s)
			}
		}
	}
	if data.Status == "completed" {
		caps.BlockedReasons["status"] = "Completed is terminal"
	}
	switch {
	case !manager && !creator:
		caps.BlockedReasons["delete"] = "Only creator or space administrator may delete"
	case data.Status == "completed":
		caps.BlockedReasons["delete"] = "Completed mission cannot be deleted"
	case protected:
		caps.BlockedReasons["delete"] = "Mission has protected FINAL artifacts"
	default:
		caps.AllowedActions = append(caps.AllowedActions, "delete")
	}
	return caps
}
