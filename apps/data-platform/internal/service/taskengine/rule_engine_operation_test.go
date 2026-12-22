package taskengine

import (
	"strings"
	"testing"
	"time"
)

func TestRuleEngineOperationWithoutStartUsesDeadline(t *testing.T) {
	today := time.Date(2026, 10, 14, 12, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	for _, status := range []WorkStatus{StatusPending, StatusInProgress, StatusPendingReview} {
		for _, tc := range []struct {
			days    int
			rule    string
			urgency Urgency
			action  ActionCode
		}{
			{2, "R11", UrgencyGreen, ActionNone},
			{1, "R12", UrgencyYellow, ActionFinishTomorrow},
			{0, "R13", UrgencyYellow, ActionFinishToday},
			{-1, "R14", UrgencyRed, ActionUpdateProgress},
		} {
			end := today.AddDate(0, 0, tc.days)
			t.Run(string(status)+"/"+tc.rule, func(t *testing.T) {
				wantRule, wantUrgency, wantAction := tc.rule, tc.urgency, tc.action
				if status == StatusPendingReview {
					wantRule, wantUrgency, wantAction = "R15", UrgencyYellow, ActionCloseTask
					if tc.days < 0 {
						wantRule, wantUrgency, wantAction = "R16", UrgencyRed, ActionCloseTaskNow
					}
				}
				input := RuleInput{WorkItemID: "w", AssigneeUserID: "u", TaskKind: "operation", Status: status, PlannedEndAt: &end}
				out, err := NewRuleEngine("v1").Evaluate(input, today)
				wantResult := ResultActionRequired
				if status == StatusPendingReview {
					wantResult = ResultConfirmComplete
				} else if tc.days > 1 {
					wantResult = ResultOnTrack
				}
				if err != nil || out.RuleID != wantRule || out.ResultType != wantResult || out.Urgency != wantUrgency || out.ActionCode != wantAction || out.ActionRequired != (wantAction != ActionNone) {
					t.Fatalf("output=%+v error=%v", out, err)
				}
				if input.PlannedStartAt != nil {
					t.Fatal("rule evaluation must not fill in a start date")
				}
			})
		}
	}
	for _, kind := range []string{"operation", "delivery", ""} {
		for _, status := range []WorkStatus{StatusPending, StatusInProgress, StatusPendingReview} {
			for _, hasEnd := range []bool{false, true} {
				if kind == "operation" && hasEnd {
					continue
				}
				input := RuleInput{WorkItemID: "w", AssigneeUserID: "u", TaskKind: kind, Status: status}
				if hasEnd {
					input.PlannedEndAt = &today
				}
				out, err := NewRuleEngine("v1").Evaluate(input, today)
				if err != nil || out.RuleID != "R07" || out.ResultType != ResultScheduleMissing || out.Urgency != UrgencyYellow {
					t.Fatalf("kind=%q status=%s hasEnd=%t output=%+v error=%v", kind, status, hasEnd, out, err)
				}
				if kind == "operation" && strings.Contains(out.Recommendation, "开始") {
					t.Fatalf("deadline-only operation asked for start date: %+v", out)
				}
			}
		}
	}
	start, end := today.AddDate(0, 0, -1), today.AddDate(0, 0, 2)
	out, err := NewRuleEngine("v1").Evaluate(RuleInput{WorkItemID: "w", AssigneeUserID: "u", TaskKind: "operation", Status: StatusPending, PlannedStartAt: &start, PlannedEndAt: &end}, today)
	if err != nil || out.RuleID != "R10" {
		t.Fatalf("operation with start must keep existing rules: output=%+v error=%v", out, err)
	}
}

func TestRuleEngineOperationSignalUrgencyUsesDeadline(t *testing.T) {
	today := time.Date(2026, 10, 14, 12, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	for _, tc := range []struct {
		signal SignalType
		rule   string
	}{
		{SignalPossibleBlocker, "R03"},
		{SignalClaimedComplete, "R05"},
		{SignalScheduleChangeRequest, "R06"},
	} {
		for _, days := range []int{-1, 1} {
			end := today.AddDate(0, 0, days)
			input := RuleInput{WorkItemID: "w", AssigneeUserID: "u", TaskKind: "operation", Status: StatusPending, PlannedEndAt: &end, Signals: []Signal{{Type: tc.signal, State: SignalActive, EvidenceIDs: []string{"comment-1"}}}}
			out, err := NewRuleEngine("v1").Evaluate(input, today)
			want := UrgencyYellow
			if days < 0 {
				want = UrgencyRed
			}
			if err != nil || out.RuleID != tc.rule || out.Urgency != want || len(out.EvidenceIDs) != 1 || out.EvidenceIDs[0] != "comment-1" {
				t.Fatalf("signal=%s days=%d output=%+v error=%v", tc.signal, days, out, err)
			}
		}
	}
	out, err := NewRuleEngine("v1").Evaluate(RuleInput{WorkItemID: "w", AssigneeUserID: "u", TaskKind: "operation", Status: StatusPending, Signals: []Signal{{Type: SignalExplicitBlocker, State: SignalActive}}}, today)
	if err != nil || out.RuleID != "R02" || out.Urgency != UrgencyRed {
		t.Fatalf("explicit blocker must precede missing deadline: output=%+v error=%v", out, err)
	}
}
