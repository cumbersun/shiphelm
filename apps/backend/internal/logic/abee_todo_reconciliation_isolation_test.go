package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type todoReconciliationStore struct{ abeeTodoSubmitStoreFake }

func (s *todoReconciliationStore) SubmittedSourceVersions(context.Context, string, string, string, string, string, int, []string) (map[string]string, error) {
	return map[string]string{"om_bad": "v1"}, nil
}
func (s *todoReconciliationStore) SubmittedCandidateReceipts(context.Context, string, string, string, string, string, int, []string) (map[string][]repo.AbeeTodoCandidateReceipt, error) {
	return map[string][]repo.AbeeTodoCandidateReceipt{"om_bad": {{SourceVersion: "v1", EvidenceQuote: "我负责今天18:00前整理报表", ItemKey: "old1"}, {SourceVersion: "v1", EvidenceQuote: "我负责今天18:00前整理报表", ItemKey: "old2"}}}, nil
}
func TestTodoReconciliationConflictDoesNotLoseIndependentTask(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我负责今天18:00前整理截图")
	bad := todoEvidenceMessage("om_bad", "我负责今天18:00前整理报表")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	evidence.isolationEnabled = true
	evidence.ReviewIsolationVersion = 1
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: &todoFailureRecorderFake{}}
	proposal := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_good","evidence_quote":"我负责今天18:00前整理截图","action":"整理截图","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`
	verdict := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责今天18:00前整理截图","reason":"独立明确承诺"}]}`
	fullP := strings.Replace(proposal, `"status":"candidate"}`, `"status":"candidate"},{"source_handle":"om_bad","status":"candidate"}`, 1)
	fullP = strings.TrimSuffix(fullP, `}]}`) + `},{"candidate_handle":"c2","source_handle":"om_bad","evidence_quote":"我负责今天18:00前整理报表","action":"整理报表","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`
	fullR := strings.Replace(verdict, `"status":"checked"}`, `"status":"checked"},{"source_handle":"om_bad","status":"checked"}`, 1)
	fullR = strings.TrimSuffix(fullR, `}]}`) + `},{"candidate_handle":"c2","decision":"accept","evidence_quote":"我负责今天18:00前整理报表","reason":"明确"}]}`
	extractor := &todoPartitionSequence{replies: []string{fullP, proposal}}
	reviewer := &todoPartitionSequence{replies: []string{fullR, verdict}}
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_good": {good}, "om_bad": {bad}}}, &abeeTodoRunStoreFake{}, &todoReconciliationStore{}, extractor, reviewer, evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].SourceMessageID != "om_good" || result.ResourceFailures["om_bad"] != "CANDIDATE_RECONCILIATION_REQUIRED" {
		t.Fatalf("healthy task blocked or ambiguous task escaped: %+v %v", result, err)
	}
	if extractor.calls != 2 || reviewer.calls != 2 {
		t.Fatalf("reduced evidence not independently re-reviewed: %d/%d", extractor.calls, reviewer.calls)
	}
}
