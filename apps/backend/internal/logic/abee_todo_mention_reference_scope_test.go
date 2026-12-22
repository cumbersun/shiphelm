package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
)

func TestTodoMentionReferenceRepairKeepsSourceIdentityAndReview(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "@_user_1 请整理说明")
	m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_known","name":"同名成员"}`)}
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理说明","action":"整理说明","decision":"create","assignee_kind":"mention","assignee_ref":"@_user_1"}]}`
	bad := strings.Replace(good, `"assignee_ref":"@_user_1"`, `"assignee_ref":"ou_known"`, 1)
	_, err = ValidateAbeeTodoExtraction(e, []byte(bad))
	var scoped *abeeTodoSourceContractError
	if !errors.As(err, &scoped) || scoped.SourceHandle != "om_one" || !strings.Contains(err.Error(), "@_user_1") || !strings.Contains(err.Error(), "assignee_ref") {
		t.Fatalf("invalid identity has no precise source-local repair: %v", err)
	}
	x := &todoReviewSequence{replies: []string{bad, good}}
	r := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理说明","reason":"明确委派"}]}`}}
	out, err := RunAbeeTodoAgents(context.Background(), x, r, e)
	if err != nil || x.calls != 2 || r.calls != 1 || len(out.Accepted) != 1 || out.Accepted[0].AssigneeOpenID != "ou_known" {
		t.Fatalf("strict repair/review pipeline changed: calls=%d/%d out=%+v err=%v", x.calls, r.calls, out, err)
	}
	if !strings.Contains(x.inputs[1].Prompt, "source_handle=om_one") || !strings.Contains(x.inputs[1].Prompt, "allowed_mention_keys") {
		t.Fatal("bounded repair lacks actual source and allowed reference keys")
	}
}

func TestTodoOutputScopeListsOnlyActionableSourceMentionKeys(t *testing.T) {
	e := AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{{Handle: "om_one"}, {Handle: "om_two"}}, ContextSources: []AbeeTodoEvidenceSource{{Handle: "om_context"}}, mentions: map[string]map[string]string{"om_one": {"@_user_2": "ou_b", "@_user_1": "ou_a"}, "om_context": {"@_context_1": "ou_other"}}}
	s := abeeTodoOutputScope(e, nil)
	marker := "本轮输出范围（由 Backend 确定）："
	line := strings.Split(strings.SplitN(s, marker, 2)[1], "\n")[0]
	var scope struct {
		Keys map[string][]string `json:"allowed_mention_keys_by_source"`
	}
	if err := json.Unmarshal([]byte(line), &scope); err != nil {
		t.Fatal(err)
	}
	if strings.Join(scope.Keys["om_one"], ",") != "@_user_1,@_user_2" || len(scope.Keys) != 1 || strings.Contains(line, "ou_a") || strings.Contains(line, "om_context") {
		t.Fatalf("output scope loses canonical source-local keys or exposes background references: %s", line)
	}
}
