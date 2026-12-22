package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestV2ViewPreservesMissionAndFeedbackIdentity(t *testing.T) {
	for _, key := range []string{"missionNo", "mission_no", "feedbackNo", "feedback_no", "spaceId", "space_id"} {
		row := shapeAgentViewRow(map[string]any{"id": "id", key: "stable", "title": "title"}, []string{"title"}, nil)
		if row[key] != "stable" || truncateAgentViewRow(row, nil, nil)[key] != "stable" {
			t.Errorf("lost %s: %v", key, row)
		}
	}
}
func TestV2MissionCapabilities(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "owner")
	data := &types.MissionData{ID: "m", CreatedBy: "creator", AssigneeUserID: "owner", Status: "pending", UpdatedAt: "v"}
	caps := missionCapabilities(ctx, data, false)
	if len(caps.AllowedActions) != 1 || caps.AllowedActions[0] != "update" {
		t.Fatalf("owner capabilities: %+v", caps)
	}
	data.Status = "completed"
	caps = missionCapabilities(ctx, data, false)
	if len(caps.AllowedStatusTransitions) != 0 {
		t.Fatal("completed can reopen")
	}
	data.AssigneeUserID = "someone"
	if len(missionCapabilities(ctx, data, false).AllowedActions) != 0 {
		t.Fatal("reader gets writes")
	}
}

func TestV2MissionFormattedBodyIsAppliedOnlyWhenRequested(t *testing.T) {
	body := "# 标题\n\n**正文**"
	current := &types.MissionData{Status: "pending", Description: "old"}
	patch, _, err := prepareAgentMissionPatch(agentMissionFields{Description: &body, DescriptionFormat: "markdown"}, current, "caller")
	if err != nil || patch.Description == nil || !strings.Contains(*patch.Description, "<strong>正文</strong>") {
		t.Fatalf("format not applied %+v %v", patch, err)
	}
	title := "只改标题"
	patch, _, err = prepareAgentMissionPatch(agentMissionFields{Title: &title}, current, "caller")
	if err != nil || patch.Description != nil {
		t.Fatal("partial update overwrites body")
	}
	if _, _, err = prepareAgentMissionPatch(agentMissionFields{DescriptionFormat: "markdown"}, current, "caller"); err == nil {
		t.Fatal("orphan format accepted")
	}
}
