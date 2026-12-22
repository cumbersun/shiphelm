package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestProcessAbeeTodoEvidenceSubmitsReadyAndSkipsTerminalReplay(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "请整理登录问题")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{message}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}
	extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`}
	review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	result, err := ProcessAbeeTodoEvidence(context.Background(), membership, reader, runs, items, extract, review,
		evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.RunID != "run-1" || result.Disposition != "submitted" || len(result.Items) != 1 || !items.called || runs.recorded {
		t.Fatalf("ready pipeline result=%+v submitted=%v recorded=%v err=%v", result, items.called, runs.recorded, err)
	}
	submittedAt := end.Add(2 * time.Minute)
	runs.state = repo.AbeeTodoRunReviewState{Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Disposition: "ready", ReviewedAt: end.Add(time.Minute), SubmittedAt: &submittedAt}
	items.called = false
	result, err = ProcessAbeeTodoEvidence(context.Background(), nil, nil, runs, items, nil, nil,
		evidence, input, func() time.Time { return end.Add(3 * time.Minute) })
	if err != nil || result.Disposition != "already_submitted" || items.called {
		t.Fatalf("terminal replay called dependencies: result=%+v called=%v err=%v", result, items.called, err)
	}
}

func TestProcessAbeeTodoEvidenceDoesNotReportSubmittedWhenStoreFails(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "请整理登录问题")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{message}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{err: errors.New("database unavailable")}
	result, err := ProcessAbeeTodoEvidence(context.Background(),
		abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}},
		abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}, runs, items,
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`},
		evidence, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily",
			ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute},
		func() time.Time { return end.Add(time.Minute) })
	if err == nil || result.Disposition == "submitted" || !items.called || runs.recorded {
		t.Fatalf("failed submit was reported committed: result=%+v called=%v recorded=%v err=%v", result, items.called, runs.recorded, err)
	}
}

func TestProcessAbeeTodoEvidenceDoesNotSubmitNoTodo(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "只是讨论一下")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{message}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	result, err := ProcessAbeeTodoEvidence(context.Background(),
		abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}},
		abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}, runs, items,
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`},
		evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "no_todo" || items.called || !runs.recorded || runs.outcome != "no_todo" {
		t.Fatalf("no-todo pipeline result=%+v called=%v receipt=%+v err=%v", result, items.called, runs, err)
	}
}
