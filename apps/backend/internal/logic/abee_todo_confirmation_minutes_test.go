package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTodoConfirmationQuestionIsNotExecutionCondition(t *testing.T) {
	text := "待PD确认项及待更新项：如果补水涉及人工转账，转账后信息如何同步"
	e := todoPlanEvidence(t, text)
	c := AbeeTodoExtractCandidate{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: text, Action: "确认人工转账后的信息同步方式", Decision: "create", reviewedDeadline: true, Execution: &AbeeTodoExecutionParameters{Status: "ready", Quote: text}, reviewedExecution: true, AssigneeKind: "absent", SourceSenderOpenID: "ou_sender", Deadline: &AbeeTodoDeadlineParameters{Status: "none", Quote: text}}
	r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{c}}
	plan, err := PlanAbeeTodoReviewedRun(e, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("reviewed confirmation task blocked: %v; plans=%d", err, len(plan))
	}
}

func TestTodoExecutionDeclarationRequiresIndependentAgreement(t *testing.T) {
	text := "待PD确认：如果人工转账，信息如何同步"
	e := todoPlanEvidence(t, text)
	c := AbeeTodoExtractCandidate{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: text, Action: "确认同步方案", Decision: "create", AssigneeKind: "absent", Deadline: &AbeeTodoDeadlineParameters{Status: "none", Quote: text}, Execution: &AbeeTodoExecutionParameters{Status: "ready", Quote: text}}
	raw, _ := json.Marshal(AbeeTodoExtraction{SchemaVersion: "2", Coverage: []AbeeTodoCoverage{{SourceHandle: "om_one", Status: "candidate"}}, Candidates: []AbeeTodoExtractCandidate{c}})
	ex, err := ValidateAbeeTodoExtraction(e, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, status, quote string
		omit, valid         bool
	}{
		{"agreement", "ready", text, false, true},
		{"disagree", "waiting", text, false, false},
		{"invented_quote", "ready", "不存在的原文", false, false},
		{"missing", "", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := AbeeTodoReviewVerdict{CandidateHandle: "c1", Decision: "accept", EvidenceQuote: text, Reason: "独立确认当前委派", Deadline: c.Deadline}
			if !tc.omit {
				v.Execution = &AbeeTodoExecutionParameters{Status: tc.status, Quote: tc.quote}
			}
			raw, _ := json.Marshal(AbeeTodoReview{SchemaVersion: "2", Coverage: []AbeeTodoCoverage{{SourceHandle: "om_one", Status: "checked"}}, Verdicts: []AbeeTodoReviewVerdict{v}})
			rv, err := ValidateAbeeTodoReview(e, ex, raw)
			if !tc.valid {
				if err == nil {
					t.Fatal("invalid execution accepted")
				}
				return
			}
			if err != nil || !rv.Ready {
				t.Fatalf("review: %v", err)
			}
			rv.ResultDigest = strings.Repeat("a", 64)
			rv.RecognizedAt = time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)
			plan, err := PlanAbeeTodoReviewedRun(e, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
			if err != nil || len(plan) != 1 {
				t.Fatalf("reviewed task: %v", err)
			}
		})
	}
	if err := validateAbeeTodoExecution(&AbeeTodoExecutionParameters{Status: "waiting", Quote: text}, "create", []string{text}); err == nil {
		t.Fatal("waiting condition became executable")
	}
}
