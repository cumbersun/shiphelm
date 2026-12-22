package logic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeTodoAgentFake struct {
	reply  string
	err    error
	prompt string
	input  larkabee.AskInput
}

func (f *abeeTodoAgentFake) AskWithSnapshot(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	f.prompt = input.Prompt
	f.input = input
	return f.reply, []map[string]any{{"type": "ai", "content": f.reply}}, f.err
}

func TestAbeeTodoAgentRunsSeparatedExtractAndReviewWithFrozenEvidence(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "请整理登录问题")
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}})
	if err != nil {
		t.Fatal(err)
	}
	extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`}
	reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`}
	result, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, evidence)
	if err != nil || !result.Ready || len(result.Accepted) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if len(result.ResultDigest) != 64 {
		t.Fatalf("expert result has no durable receipt digest: %q", result.ResultDigest)
	}
	if !strings.Contains(extractor.prompt, `"group_scope":"unbound"`) || !strings.Contains(extractor.prompt, `"source_handle":"om_one"`) || !strings.Contains(reviewer.prompt, `"candidate_handle":"c1"`) {
		t.Fatal("agents did not receive frozen evidence and proposal")
	}
	changedExtractor := &abeeTodoAgentFake{reply: strings.Replace(extractor.reply, `"action":"整理登录问题"`, `"action":"整理接口问题"`, 1)}
	changed, err := RunAbeeTodoAgents(context.Background(), changedExtractor, &abeeTodoAgentFake{reply: reviewer.reply}, evidence)
	if err != nil || changed.ResultDigest == result.ResultDigest {
		t.Fatalf("changed extraction was hidden by unchanged review: before=%s after=%s err=%v", result.ResultDigest, changed.ResultDigest, err)
	}
}

func TestAbeeTodoAgentFailureNeverBecomesNoTodo(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}})
	if err != nil {
		t.Fatal(err)
	}
	for name, extractor := range map[string]*abeeTodoAgentFake{
		"transport":  {err: errors.New("limen unavailable")},
		"plain_text": {reply: "没有待办"},
		"partial":    {reply: `{"schema_version":"1","coverage":[],"candidates":[]}`},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := RunAbeeTodoAgents(context.Background(), extractor, &abeeTodoAgentFake{}, evidence); err == nil {
				t.Fatal("agent failure passed as no TODO")
			}
		})
	}
}

type todoReviewSequence struct {
	replies []string
	calls   int
	inputs  []larkabee.AskInput
}

func (f *todoReviewSequence) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.inputs = append(f.inputs, in)
	i := f.calls
	f.calls++
	if i >= len(f.replies) {
		i = len(f.replies) - 1
	}
	return f.replies[i], nil, nil
}
func TestAbeeTodoReviewMissingDecisionGetsOnlyOneContractRetry(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}})
	if err != nil {
		t.Fatal(err)
	}
	extraction := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`
	bad := strings.Replace(good, `"decision":"accept",`, "", 1)
	for _, tc := range []struct {
		name    string
		replies []string
		wantErr bool
		calls   int
	}{{"repair", []string{bad, good}, false, 2}, {"still_invalid", []string{bad, bad}, true, 2}, {"valid_defer", []string{strings.Replace(good, `"decision":"accept"`, `"decision":"defer"`, 1)}, false, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			reviewer := &todoReviewSequence{replies: tc.replies}
			result, err := RunAbeeTodoAgents(context.Background(), &abeeTodoAgentFake{reply: extraction}, reviewer, evidence)
			if (err != nil) != tc.wantErr || reviewer.calls != tc.calls {
				t.Fatalf("calls=%d err=%v", reviewer.calls, err)
			}
			if tc.name == "repair" && (len(result.Accepted) != 1 || !strings.Contains(reviewer.inputs[1].Prompt, "decision")) {
				t.Fatal("repair did not require a validated explicit decision")
			}
			if tc.name == "valid_defer" && len(result.Accepted) != 0 {
				t.Fatal("valid defer was coerced into accept")
			}
		})
	}
}
