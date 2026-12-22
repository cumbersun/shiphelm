package taskengine

import (
	"encoding/json"
	"testing"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"
)

func TestAbeeIntentOnlyWritesForActionableDailyScan(t *testing.T) {
	t.Parallel()
	yellowAction := RuleOutput{Urgency: UrgencyYellow, ActionRequired: true}
	redAction := RuleOutput{Urgency: UrgencyRed, ActionRequired: true}
	green := RuleOutput{Urgency: UrgencyGreen, ActionRequired: false}
	for _, triggerType := range []string{
		string(taskenginev1.TriggerWorkItemCommentChanged),
		string(taskenginev1.TriggerRequirementCommentChanged),
		string(taskenginev1.TriggerAbeeCommentReplied),
		string(taskenginev1.TriggerWorkItemFieldChanged),
		string(taskenginev1.TriggerRequirementFieldChanged),
		string(taskenginev1.TriggerManualReplay),
	} {
		job := taskenginestore.CalculationJob{TriggerType: triggerType, TriggerOperation: "UPDATED"}
		if shouldWriteAbee(job, redAction, "", "old", "new") {
			t.Fatalf("non-daily trigger %q must not create Abee comment", triggerType)
		}
	}
	daily := taskenginestore.CalculationJob{TriggerType: "DAILY_SCAN"}
	if shouldWriteAbee(daily, green, "", "same", "same") {
		t.Fatal("green daily calculation must not create Abee comment")
	}
	if !shouldWriteAbee(daily, yellowAction, "", "same", "same") || !shouldWriteAbee(daily, redAction, "", "same", "same") {
		t.Fatal("yellow and red actionable daily calculations must create Abee comments")
	}
	for _, output := range []RuleOutput{
		{Urgency: UrgencyYellow, ActionRequired: false},
		{Urgency: UrgencyRed, ActionRequired: false},
		{Urgency: UrgencyGreen, ActionRequired: true},
		{Urgency: UrgencyNone, ActionRequired: true},
	} {
		if shouldWriteAbee(daily, output, "", "same", "same") {
			t.Fatalf("non-actionable daily output %+v must not create Abee comment", output)
		}
	}
	if reason := abeeReason(daily, false, "", "same", "same"); reason != "DAILY_SCAN_GREEN_NOT_REQUIRED" {
		t.Fatalf("green daily reason = %q", reason)
	}
	comment := taskenginestore.CalculationJob{TriggerType: string(taskenginev1.TriggerWorkItemCommentChanged)}
	if reason := abeeReason(comment, false, "", "old", "new"); reason != "NOT_REQUIRED" {
		t.Fatalf("non-daily comment reason = %q", reason)
	}
	manual := taskenginestore.CalculationJob{TriggerType: string(taskenginev1.TriggerManualReplay)}
	if reason := abeeReason(manual, false, "", "old", "new"); reason != "MANUAL_REPLAY_ONLY" {
		t.Fatalf("manual replay reason = %q", reason)
	}
}

func TestAbeeIntentPolicyIncludesTaskKind(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"operation", "delivery", ""} {
		for _, tc := range []struct {
			name       string
			trigger    string
			urgency    Urgency
			actionable bool
			wantWrite  bool
			wantReason string
		}{
			{"daily red", "DAILY_SCAN", UrgencyRed, true, true, "DAILY_SCAN_ACTION_REQUIRED"},
			{"daily yellow", "DAILY_SCAN", UrgencyYellow, true, true, "DAILY_SCAN_ACTION_REQUIRED"},
			{"daily green", "DAILY_SCAN", UrgencyGreen, false, false, "DAILY_SCAN_GREEN_NOT_REQUIRED"},
			{"daily none", "DAILY_SCAN", UrgencyNone, false, false, "DAILY_SCAN_GREEN_NOT_REQUIRED"},
			{"daily no action", "DAILY_SCAN", UrgencyRed, false, false, "DAILY_SCAN_GREEN_NOT_REQUIRED"},
			{"task comment", string(taskenginev1.TriggerWorkItemCommentChanged), UrgencyRed, true, false, "NOT_REQUIRED"},
			{"requirement comment", string(taskenginev1.TriggerRequirementCommentChanged), UrgencyRed, true, false, "NOT_REQUIRED"},
			{"abee reply", string(taskenginev1.TriggerAbeeCommentReplied), UrgencyRed, true, false, "NOT_REQUIRED"},
			{"task field", string(taskenginev1.TriggerWorkItemFieldChanged), UrgencyRed, true, false, "FIELD_RECALCULATION_ONLY"},
			{"requirement field", string(taskenginev1.TriggerRequirementFieldChanged), UrgencyRed, true, false, "FIELD_RECALCULATION_ONLY"},
			{"manual replay", string(taskenginev1.TriggerManualReplay), UrgencyRed, true, false, "MANUAL_REPLAY_ONLY"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				job := taskenginestore.CalculationJob{TriggerType: tc.trigger}
				output := RuleOutput{Urgency: tc.urgency, ActionRequired: tc.actionable}
				wantWrite, wantReason := tc.wantWrite, tc.wantReason
				if kind == "operation" {
					wantWrite, wantReason = false, "OPERATION_TASK_NOT_REQUIRED"
				}
				got := shouldWriteAbee(job, output, kind, "old", "new")
				if got != wantWrite {
					t.Errorf("shouldWriteAbee=%t, want %t", got, wantWrite)
				}
				if reason := abeeReason(job, got, kind, "old", "new"); reason != wantReason {
					t.Errorf("abeeReason=%q, want %q", reason, wantReason)
				}
			})
		}
	}
}

func TestPreviousIndicatorsKeepsOnlyStoredPayloads(t *testing.T) {
	t.Parallel()

	rows := []taskenginestore.StoredAIResult{
		{Indicators: json.RawMessage(`{"schemaVersion":"ai-context.v1"}`)},
		{Indicators: nil},
		{Indicators: json.RawMessage(`{"schemaVersion":"ai-context.v1","signals":[]}`)},
	}
	got := previousIndicators(rows)
	if len(got) != 2 || string(got[0]) != string(rows[0].Indicators) || string(got[1]) != string(rows[2].Indicators) {
		t.Fatalf("previous indicators = %#v", got)
	}
}

func TestTraceHeadersAreForwardedWithoutInventingTrace(t *testing.T) {
	t.Parallel()
	if headers := traceHeaders(""); headers != nil {
		t.Fatalf("empty trace headers = %#v", headers)
	}
	headers := traceHeaders("00-trace-span-01")
	if headers["traceparent"] != "00-trace-span-01" {
		t.Fatalf("trace headers = %#v", headers)
	}
}

func TestCollectEvidenceIDsDeduplicatesAcrossSignals(t *testing.T) {
	t.Parallel()
	result := AIContext{Signals: []AISignal{
		{Evidence: []AIEvidence{{ReferenceID: "comment-1"}, {ReferenceID: "comment-2"}}},
		{Evidence: []AIEvidence{{ReferenceID: "comment-1"}}},
	}}
	ids := collectEvidenceIDs(result)
	if len(ids) != 2 || ids[0] != "comment-1" || ids[1] != "comment-2" {
		t.Fatalf("evidence IDs = %#v", ids)
	}
}

func TestSemanticResultHashCoversHandlerEvidenceAndActionArguments(t *testing.T) {
	t.Parallel()
	base := RuleOutput{
		RuleID: "R02", ResultType: ResultBlocked, Urgency: UrgencyRed, ActionRequired: true,
		ActionCode: ActionResolveBlocker, Recommendation: "处理阻塞", EvidenceIDs: []string{"comment-1"},
		ActionArgs: map[string]string{"subject": "回调接口"},
	}
	baseHash := semanticResultHash(base, "user-1")

	withOtherEvidence := base
	withOtherEvidence.EvidenceIDs = []string{"comment-2"}
	withOtherArgs := base
	withOtherArgs.ActionArgs = map[string]string{"subject": "鉴权接口"}
	if baseHash == semanticResultHash(base, "user-2") || baseHash == semanticResultHash(withOtherEvidence, "user-1") || baseHash == semanticResultHash(withOtherArgs, "user-1") {
		t.Fatal("semantic hash must cover handler, evidence and action arguments")
	}
}
