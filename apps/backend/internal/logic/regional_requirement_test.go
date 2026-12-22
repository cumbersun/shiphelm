package logic

import (
	"fmt"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func TestConfiguredRegionalFlowIsIndependentOfTemplateVersion(t *testing.T) {
	for _, version := range []int{1, 2, 4, 17} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			tpl := &repo.RequirementTemplate{
				RequirementTemplateSummary: repo.RequirementTemplateSummary{ID: "regional", TemplateKey: regionalTemplateKey, Version: version},
				Phases:                     []repo.RequirementTemplatePhase{{PhaseCode: "RESEARCH", Nodes: []repo.RequirementTemplateNode{{NodeCode: "research_1"}}}},
			}
			if isLegacyRegionalTemplate(tpl) || buildTemplateCards(tpl)["research_1"].Status != types.LifecycleCardStatusPending {
				t.Fatal("a manually created template must use standard card and task initialization")
			}
			if snapshotDevelopmentFlow(tpl) != nil {
				t.Fatal("unconfigured template exposed a group")
			}
			tpl.DevelopmentFlow = &types.LifecycleDevelopmentFlowConfig{Enabled: true, PhaseCodes: []string{"RESEARCH"}}
			flow := snapshotDevelopmentFlow(tpl)
			if flow == nil || len(flow.CardIDs) != 1 || flow.CardIDs[0] != "research_1" {
				t.Fatalf("configured group missing: %+v", flow)
			}
		})
	}
}

func TestRegionalTemplateInitialFlow(t *testing.T) {
	template := &repo.RequirementTemplate{
		RequirementTemplateSummary: repo.RequirementTemplateSummary{TemplateKey: "regional_requirement"},
		LegacyRegionalFlow:         true,
		Phases: []repo.RequirementTemplatePhase{
			{PhaseCode: "START", Nodes: []repo.RequirementTemplateNode{{NodeCode: "rg_start", SkipTaskGeneration: true}}},
			{PhaseCode: "RESEARCH", Nodes: []repo.RequirementTemplateNode{
				{NodeCode: "rg_assess"},
				{NodeCode: "rg_local_review"},
				{NodeCode: "rg_followup", CanSkip: true},
			}},
			{PhaseCode: "DESIGN", Nodes: []repo.RequirementTemplateNode{{NodeCode: "rg_design"}}},
			{PhaseCode: "ACCEPTANCE", Nodes: []repo.RequirementTemplateNode{{NodeCode: "rg_accept"}}},
			{PhaseCode: "RELEASE", Nodes: []repo.RequirementTemplateNode{{NodeCode: "rg_release"}}},
		},
	}
	cards := buildTemplateCards(template)
	if !cards["rg_start"].RunCompleted || cards["rg_start"].Status != types.LifecycleCardStatusDone {
		t.Fatalf("new node must be complete without tasks: %+v", cards["rg_start"])
	}
	for _, code := range []string{"rg_assess", "rg_local_review", "rg_followup", "rg_accept"} {
		if got := cards[code].Status; got != types.LifecycleCardStatusPending {
			t.Errorf("%s should be available by default, got %s", code, got)
		}
	}
	for _, code := range []string{"rg_design", "rg_release"} {
		if got := cards[code].Status; got != types.LifecycleCardStatusSkipped {
			t.Errorf("%s should be skipped by default, got %s", code, got)
		}
	}
	if got := currentPhaseCodeForTemplate(cards, template); got != "RESEARCH" {
		t.Errorf("new requirement should start assessment: %s", got)
	}
}

func TestRegionalCollaborationTeamOptions(t *testing.T) {
	legacy := "旧团队名称"
	info := types.RegionalRequirementFields{CollaborationTeam: &legacy}
	for _, option := range []string{"分站团队", "主站（外部团队）", ""} {
		got, _, err := patchRegionalFields(info, &types.RegionalRequirementFields{CollaborationTeam: &option})
		if err != nil || pointerStringValue(got.CollaborationTeam) != option {
			t.Fatalf("option %q: %+v, %v", option, got, err)
		}
	}
	invalid, publicity := "随意输入", "是"
	if _, _, err := patchRegionalFields(info, &types.RegionalRequirementFields{CollaborationTeam: &invalid}); err == nil {
		t.Fatal("free text must not be accepted as a new team value")
	}
	got, _, err := patchRegionalFields(info, &types.RegionalRequirementFields{Publicity: &publicity})
	if err != nil || got.CollaborationTeam == nil || *got.CollaborationTeam != legacy {
		t.Fatalf("editing another field should preserve the old team: %+v, %v", got, err)
	}
}

func TestRegionalEarlyStepsCanBeRestoredBeforeDownstreamWork(t *testing.T) {
	nodes := []regionalFlowNode{
		{Code: "rg_start", Status: "done"},
		{Code: "rg_assess", Status: "skipped"},
		{Code: "rg_local_review", Status: "skipped"},
		{Code: "rg_followup", Status: "pending"},
		{Code: "rg_accept", Status: "pending"},
	}
	on := true
	for _, control := range []string{"assessment", "localReview"} {
		change := &types.RegionalFlowChange{Control: control, Enabled: &on}
		plan, err := planRegionalFlow(nodes, "ACTIVE", change, false)
		if err != nil || len(plan) != 1 {
			t.Errorf("%s should reopen before downstream work: %v, %v", control, plan, err)
		}
		nodes[3].Protected = true
		if _, err := planRegionalFlow(nodes, "ACTIVE", change, false); err == nil {
			t.Errorf("%s should stay locked after downstream tasks start", control)
		}
		nodes[3].Protected = false
	}
}

func TestSuspendedRequirementRejectsTaskMutations(t *testing.T) {
	if err := errIfRequirementNotMutable("SUSPENDED"); err == nil {
		t.Fatal("suspended requirements must reject task and flow mutations")
	}
}

func TestRegionalScheduleIsOneCalendarDay(t *testing.T) {
	start := types.NullableString{Set: true, Value: "2026-11-24T00:00:00+08:00"}
	end := types.NullableString{Set: true, Value: "2026-11-24T23:59:59+08:00"}
	req := types.PatchWorkItemRequest{PlannedStartAt: start, PlannedEndAt: end}
	if err := normalizeRegionalTaskSchedule(&req); err != nil || req.PlannedEndAt != end {
		t.Fatalf("same calendar day: %+v, %v", req, err)
	}
	req.PlannedEndAt.Value = "2026-11-25T23:59:59+08:00"
	if err := normalizeRegionalTaskSchedule(&req); err == nil {
		t.Fatal("different days must be rejected")
	}
	req = types.PatchWorkItemRequest{PlannedStartAt: types.NullableString{Set: true, Null: true}}
	if err := normalizeRegionalTaskSchedule(&req); err != nil || !req.PlannedEndAt.Null {
		t.Fatalf("clearing the single day must clear both boundaries: %+v, %v", req, err)
	}
}

func TestRegionalActivitySummaries(t *testing.T) {
	closed := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "development", Label: "研发流程", OldValue: true, NewValue: false}}}
	if got := renderActivitySummaryFromDetail("requirement", "requirement_regional_flow_changed", closed); got != "关闭了研发流程" {
		t.Fatalf("flow event summary: %s", got)
	}
	resume := &ActivityEventDetailInput{DetailTarget: map[string]any{"nodeTitle": "需求评估"}}
	if got := renderActivitySummaryFromDetail("requirement", "requirement_regional_resumed", resume); got != "恢复了需求，当前节点：「需求评估」" {
		t.Fatalf("resume event summary: %s", got)
	}
}
