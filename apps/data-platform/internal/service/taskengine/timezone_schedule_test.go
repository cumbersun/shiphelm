package taskengine

import (
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"testing"
	"time"
)

// Same instants returned by work-item APIs after selecting November 14 in the UI.
func TestScheduleInstantMatchesShanghaiCalendarDay(t *testing.T) {
	start, _ := time.Parse(time.RFC3339, "2026-11-13T16:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-11-14T15:59:59Z")
	normalized := normalizeWorkItemContextTimezone(backendclient.WorkItemContext{PlannedStartAt: &start, PlannedEndAt: &end})
	if got := normalized.PlannedStartAt.Format(time.RFC3339); got != "2026-11-14T00:00:00+08:00" {
		t.Errorf("start=%s", got)
	}
	if !normalized.PlannedStartAt.Equal(start) || !normalized.PlannedEndAt.Equal(end) {
		t.Error("normalization changed schedule instants")
	}
	bundle := normalizeRequirementBundleTimezone(backendclient.RequirementBundle{CandidateWorkItems: []backendclient.RequirementWorkItem{{PlannedStartAt: &start, PlannedEndAt: &end}}})
	if got := bundle.CandidateWorkItems[0].PlannedStartAt.Format(time.RFC3339); got != "2026-11-14T00:00:00+08:00" {
		t.Errorf("candidate start=%s", got)
	}
	for _, tc := range []struct {
		now    string
		action ActionCode
	}{
		{"2026-11-13T15:59:59Z", ActionNone},
		{"2026-11-13T16:00:00Z", ActionStartTask},
		{"2026-11-14T15:59:59Z", ActionStartTask},
		{"2026-11-14T16:00:00Z", ActionStartOrReschedule},
	} {
		t.Run(tc.now, func(t *testing.T) {
			now, _ := time.Parse(time.RFC3339, tc.now)
			result, err := NewRuleEngine("test").Evaluate(RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: normalized.PlannedStartAt, PlannedEndAt: normalized.PlannedEndAt}, now)
			if err != nil {
				t.Fatal(err)
			}
			if result.ActionCode != tc.action {
				t.Errorf("action=%s want=%s", result.ActionCode, tc.action)
			}
		})
	}
}

func TestDeadlineRulesUseShanghaiMidnight(t *testing.T) {
	start, _ := time.Parse(time.RFC3339, "2026-11-13T16:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-11-14T15:59:59Z")
	for _, tc := range []struct {
		now    string
		action ActionCode
	}{
		{"2026-11-13T15:59:59Z", ActionFinishTomorrow},
		{"2026-11-13T16:00:00Z", ActionFinishToday},
		{"2026-11-14T15:59:59Z", ActionFinishToday},
		{"2026-11-14T16:00:00Z", ActionUpdateProgress},
	} {
		t.Run(tc.now, func(t *testing.T) {
			now, _ := time.Parse(time.RFC3339, tc.now)
			result, err := NewRuleEngine("test").Evaluate(RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &start, PlannedEndAt: &end}, now)
			if err != nil {
				t.Fatal(err)
			}
			if result.ActionCode != tc.action {
				t.Errorf("action=%s want=%s", result.ActionCode, tc.action)
			}
		})
	}
}
