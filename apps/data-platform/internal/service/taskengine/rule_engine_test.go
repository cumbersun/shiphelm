package taskengine

import (
	"testing"
	"time"
)

func TestRuleEngineBaseRules(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 9, 4, 8, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	yesterday, tomorrow, later := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1), today.AddDate(0, 0, 2)
	tests := []struct {
		name       string
		input      RuleInput
		ruleID     string
		result     ResultType
		urgency    Urgency
		action     bool
		actionCode ActionCode
	}{
		{name: "completed", input: RuleInput{WorkItemID: "w", Status: StatusCompleted}, ruleID: "R01", result: ResultCompleted, urgency: UrgencyNone, actionCode: ActionNone},
		{name: "explicit blocker wins", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedEndAt: &yesterday, Signals: []Signal{{Type: SignalExplicitBlocker, State: SignalActive, EvidenceIDs: []string{"c1"}}}}, ruleID: "R02", result: ResultBlocked, urgency: UrgencyRed, action: true, actionCode: ActionResolveBlocker},
		{name: "possible blocker not overdue", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &later, Signals: []Signal{{Type: SignalPossibleBlocker, State: SignalActive}}}, ruleID: "R03", result: ResultPossibleBlocker, urgency: UrgencyYellow, action: true, actionCode: ActionConfirmBlocker},
		{name: "possible blocker overdue", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &yesterday, Signals: []Signal{{Type: SignalPossibleBlocker, State: SignalActive}}}, ruleID: "R03", result: ResultPossibleBlocker, urgency: UrgencyRed, action: true, actionCode: ActionConfirmBlocker},
		{name: "possible blocker pending overdue by start", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: &yesterday, PlannedEndAt: &later, Signals: []Signal{{Type: SignalPossibleBlocker, State: SignalActive}}}, ruleID: "R03", result: ResultPossibleBlocker, urgency: UrgencyRed, action: true, actionCode: ActionConfirmBlocker},
		{name: "claimed complete", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &later, Signals: []Signal{{Type: SignalClaimedComplete, State: SignalActive}}}, ruleID: "R05", result: ResultConfirmComplete, urgency: UrgencyYellow, action: true, actionCode: ActionConfirmComplete},
		{name: "claimed complete pending overdue by start", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: &yesterday, PlannedEndAt: &later, Signals: []Signal{{Type: SignalClaimedComplete, State: SignalActive}}}, ruleID: "R05", result: ResultConfirmComplete, urgency: UrgencyRed, action: true, actionCode: ActionConfirmComplete},
		{name: "claimed complete in progress overdue by end", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &yesterday, Signals: []Signal{{Type: SignalClaimedComplete, State: SignalActive}}}, ruleID: "R05", result: ResultConfirmComplete, urgency: UrgencyRed, action: true, actionCode: ActionConfirmComplete},
		{name: "schedule request", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &later, Signals: []Signal{{Type: SignalScheduleChangeRequest, State: SignalActive}}}, ruleID: "R06", result: ResultActionRequired, urgency: UrgencyYellow, action: true, actionCode: ActionUpdateSchedule},
		{name: "schedule request pending overdue by original start", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: &yesterday, PlannedEndAt: &later, Signals: []Signal{{Type: SignalScheduleChangeRequest, State: SignalActive}}}, ruleID: "R06", result: ResultActionRequired, urgency: UrgencyRed, action: true, actionCode: ActionUpdateSchedule},
		{name: "schedule request in progress overdue by original end", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &yesterday, Signals: []Signal{{Type: SignalScheduleChangeRequest, State: SignalActive}}}, ruleID: "R06", result: ResultActionRequired, urgency: UrgencyRed, action: true, actionCode: ActionUpdateSchedule},
		{name: "unscheduled", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending}, ruleID: "R07", result: ResultScheduleMissing, urgency: UrgencyYellow, action: true, actionCode: ActionAddSchedule},
		{name: "pending future", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: &tomorrow, PlannedEndAt: &later}, ruleID: "R08", result: ResultNoAction, urgency: UrgencyGreen, actionCode: ActionNone},
		{name: "pending today", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: &today, PlannedEndAt: &later}, ruleID: "R09", result: ResultActionRequired, urgency: UrgencyYellow, action: true, actionCode: ActionStartTask},
		{name: "pending overdue", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPending, PlannedStartAt: &yesterday, PlannedEndAt: &later}, ruleID: "R10", result: ResultActionRequired, urgency: UrgencyRed, action: true, actionCode: ActionStartOrReschedule},
		{name: "in progress later", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &later}, ruleID: "R11", result: ResultOnTrack, urgency: UrgencyGreen, actionCode: ActionNone},
		{name: "in progress tomorrow", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &tomorrow}, ruleID: "R12", result: ResultActionRequired, urgency: UrgencyYellow, action: true, actionCode: ActionFinishTomorrow},
		{name: "in progress today", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &today}, ruleID: "R13", result: ResultActionRequired, urgency: UrgencyYellow, action: true, actionCode: ActionFinishToday},
		{name: "in progress overdue", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress, PlannedStartAt: &yesterday, PlannedEndAt: &yesterday}, ruleID: "R14", result: ResultActionRequired, urgency: UrgencyRed, action: true, actionCode: ActionUpdateProgress},
		{name: "review does not require artifact", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPendingReview, PlannedStartAt: &yesterday, PlannedEndAt: &tomorrow}, ruleID: "R15", result: ResultConfirmComplete, urgency: UrgencyYellow, action: true, actionCode: ActionCloseTask},
		{name: "review overdue does not require artifact", input: RuleInput{WorkItemID: "w", AssigneeUserID: "u", Status: StatusPendingReview, PlannedStartAt: &yesterday, PlannedEndAt: &yesterday}, ruleID: "R16", result: ResultConfirmComplete, urgency: UrgencyRed, action: true, actionCode: ActionCloseTaskNow},
	}

	engine := NewRuleEngine("task-progress-rules.v1")
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output, err := engine.Evaluate(tc.input, today)
			if err != nil {
				t.Fatalf("Evaluate() error = %v", err)
			}
			if output.RuleID != tc.ruleID || output.ResultType != tc.result || output.Urgency != tc.urgency || output.ActionRequired != tc.action || output.ActionCode != tc.actionCode {
				t.Fatalf("output = %#v", output)
			}
		})
	}
}

func TestRuleEngineTreatsUTCDateLabelAsShanghaiCalendarDay(t *testing.T) {
	t.Parallel()
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, location)
	start := time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 9, 14, 23, 59, 59, 0, time.UTC)

	output, err := NewRuleEngine("v1").Evaluate(RuleInput{
		WorkItemID: "work-item-1", AssigneeUserID: "user-1", Status: StatusPending,
		PlannedStartAt: &start, PlannedEndAt: &end,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if output.RuleID != "R09" || output.Urgency != UrgencyYellow || !output.ActionRequired {
		t.Fatalf("UTC date label evaluated as %+v", output)
	}
}

func TestRuleEngineRejectsBrokenRequiredFacts(t *testing.T) {
	t.Parallel()
	engine := NewRuleEngine("v1")
	_, err := engine.Evaluate(RuleInput{WorkItemID: "w", Status: StatusInProgress}, time.Now())
	if err == nil {
		t.Fatal("Evaluate() error = nil")
	}
}

func TestRuleEngineRendersSignalArgumentsDeterministically(t *testing.T) {
	t.Parallel()
	engine := NewRuleEngine("v1")
	output, err := engine.Evaluate(RuleInput{
		WorkItemID: "w", AssigneeUserID: "u", Status: StatusInProgress,
		Signals: []Signal{{
			Type: SignalExplicitBlocker, State: SignalActive, Subject: "回调接口",
			RelatedPerson: "李四", ExpectedDate: "2026-09-05", EvidenceIDs: []string{"comment-1"},
		}},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if output.ActionArgs["subject"] != "回调接口" || output.ActionArgs["relatedPerson"] != "李四" || output.ActionArgs["expectedDate"] != "2026-09-05" {
		t.Fatalf("action args = %#v", output.ActionArgs)
	}
	if output.Recommendation != "请尽快解除“回调接口”阻塞，联系李四并同步进展" {
		t.Fatalf("recommendation = %q", output.Recommendation)
	}
}
