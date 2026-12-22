package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type todoPriorActionStore struct{ abeeTodoSubmitStoreFake }

func (f *todoPriorActionStore) SubmittedSourceVersions(context.Context, string, string, string, string, string, int, []string) (map[string]string, error) {
	return map[string]string{"om_clarified": "v1"}, nil
}
func (f *todoPriorActionStore) SubmittedSourceActions(context.Context, string, string, string, string, string, int, []string) ([]repo.AbeeTodoSubmittedAction, error) {
	return []repo.AbeeTodoSubmittedAction{{ItemID: "existing", SourceMessageID: "om_clarified", Summary: "提交报表", AssigneeOpenID: "ou_sender", LocalStatus: "CREATED"}}, nil
}

type todoPriorActionAgent struct {
	review   bool
	sawPrior bool
}

func (f *todoPriorActionAgent) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.sawPrior = strings.Contains(in.Prompt, `"submitted_actions":[`)
	coverage := `[{"source_handle":"om_original","status":"none"},{"source_handle":"om_clarified","status":"none"}]`
	reply := `{"schema_version":"1","coverage":` + coverage + `,"candidates":[]}`
	if !f.sawPrior {
		reply = `{"schema_version":"1","coverage":[{"source_handle":"om_original","status":"candidate"},{"source_handle":"om_clarified","status":"none"}],"candidates":[{"candidate_handle":"original-again","source_handle":"om_original","evidence_quote":"我负责提交报表","action":"提交报表","decision":"create","assignee_kind":"absent"}]}`
	}
	if f.review {
		reply = `{"schema_version":"1","coverage":[{"source_handle":"om_original","status":"checked"},{"source_handle":"om_clarified","status":"checked"}],"verdicts":[]}`
		if !f.sawPrior {
			reply = `{"schema_version":"1","coverage":[{"source_handle":"om_original","status":"checked"},{"source_handle":"om_clarified","status":"checked"}],"verdicts":[{"candidate_handle":"original-again","decision":"accept","evidence_quote":"我负责提交报表","reason":"明确承诺"}]}`
		}
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestTodoRetryShowsBothExpertsExistingActionFromClarifyingSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	a := todoEvidenceMessage("om_original", "我负责提交报表")
	b := todoEvidenceMessage("om_clarified", "报表还是我负责，刚才那条不用另起一份")
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{a, b}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	e.RetrySourceHandles = []string{"om_original"}
	store := &todoPriorActionStore{}
	extract := &todoPriorActionAgent{}
	review := &todoPriorActionAgent{review: true}
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_original": {a}, "om_clarified": {b}}}, &abeeTodoRunStoreFake{}, store, extract, review, e, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: time.Minute, ReviewFailures: &todoFailureRecorderFake{}}, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "no_todo" || store.called || !extract.sawPrior || !review.sawPrior {
		t.Fatalf("sibling submission lost, original proposed again: %+v error=%v extract=%v review=%v writes=%v", result, err, extract.sawPrior, review.sawPrior, store.called)
	}
}
