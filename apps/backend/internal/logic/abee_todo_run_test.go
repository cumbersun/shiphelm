package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoRunStoreFake struct {
	frozen            repo.AbeeTodoRun
	state             repo.AbeeTodoRunReviewState
	recorded          bool
	budgetDenied      bool
	inferenceAttempts int
	digest            string
	outcome           string
}

func (f *abeeTodoRunStoreFake) LoadReviewState(_ context.Context, _, _, _, _ string) (repo.AbeeTodoRunReviewState, error) {
	return f.state, nil
}

func (f *abeeTodoRunStoreFake) Freeze(_ context.Context, run repo.AbeeTodoRun) (string, error) {
	f.frozen = run
	return "run-1", nil
}

func (f *abeeTodoRunStoreFake) RecordReview(_ context.Context, id, environment, appID, evidenceDigest, reviewDigest, disposition string) (time.Time, error) {
	f.recorded = true
	f.digest = reviewDigest
	f.outcome = disposition
	if id != "run-1" || environment != "test" || appID != "abee-dev" || evidenceDigest != f.frozen.EvidenceDigest {
		return time.Time{}, errors.New("review scope mismatch")
	}
	return time.Date(2026, 10, 19, 12, 1, 0, 0, abeeDailyZone), nil
}

func TestAbeeTodoReviewedWindowFreezesEvidenceBeforeExpertsWithoutReadyReceipt(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoRunStoreFake{}
	extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`}
	reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "req6493-smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "请整理登录问题")}}}
	result, runID, err := RunAbeeTodoReviewedWindow(context.Background(), membership, reader, store, extractor, reviewer, evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || runID != "run-1" || !result.Ready || len(result.Accepted) != 1 || store.recorded || store.outcome != "" || store.digest != "" || result.ResultDigest == "" || result.RecognizedAt.IsZero() ||
		store.frozen.EvidenceDigest == "" || store.frozen.MembershipGeneration != 3 {
		t.Fatalf("run=%q review=%+v store=%+v err=%v", runID, result, store, err)
	}
	if !strings.HasPrefix(extractor.input.UserID, "codrive-abee-todo-job-") || extractor.input.UserID != reviewer.input.UserID ||
		extractor.input.SessionToken != "" || reviewer.input.SessionToken != "" {
		t.Fatal("reviewed run did not isolate both experts under its non-human owner")
	}
}

func TestAbeeTodoReviewedWindowRecordsNoTodoWhenAllObjectReferencesAreDropped(t *testing.T) {
	start, end := todoEvidenceWindow()
	text := "请整理 REQ-6493 登录问题"
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", text)}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoRunStoreFake{}
	extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理 REQ-6493 登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent","object_reference":"REQ-6493"}]}`}
	reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理 REQ-6493 登录问题","reason":"明确任务"}]}`}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", text)}}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "req6493-object-drop",
		ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute,
		ObjectVerifier: abeeTodoObjectVerifierFunc(func(_ context.Context, in AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
			if len(in.References) != 1 || in.References[0].Reference != "REQ-6493" {
				t.Fatalf("unexpected object lookup input: %+v", in)
			}
			return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-6493", Status: "not_found"}}}, nil
		}),
	}
	result, runID, err := RunAbeeTodoReviewedWindow(context.Background(), membership, reader, store, extractor, reviewer, evidence, input,
		func() time.Time { return end.Add(time.Minute) })
	if err != nil || runID != "run-1" || !result.Ready || len(result.Accepted) != 0 || result.AlreadyReviewed || result.RecognizedAt.IsZero() ||
		!store.recorded || store.outcome != "no_todo" || store.digest == "" {
		t.Fatalf("all invalid object candidates must persist no_todo: run=%q review=%+v store=%+v err=%v", runID, result, store, err)
	}
}

func TestAbeeTodoReviewedWindowSkipsExpertsAfterAtomicSubmission(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	reviewedAt := end.Add(time.Minute)
	submittedAt := reviewedAt.Add(time.Second)
	store := &abeeTodoRunStoreFake{state: repo.AbeeTodoRunReviewState{
		Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Disposition: "ready",
		ReviewedAt: reviewedAt, SubmittedAt: &submittedAt,
	}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	review, runID, err := RunAbeeTodoReviewedWindow(context.Background(),
		nil, nil, store, nil, nil,
		evidence, input, func() time.Time { return end.Add(2 * time.Minute) })
	if err != nil || runID != "run-1" || !review.AlreadySubmitted || !review.AlreadyReviewed || !review.RecognizedAt.Equal(reviewedAt) || store.recorded {
		t.Fatalf("submitted replay re-ran experts or lost receipt: review=%+v run=%q err=%v", review, runID, err)
	}
}

func TestAbeeTodoReviewedWindowRejectsFutureEndBeforeExperts(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoRunStoreFake{}
	extractor := &abeeTodoAgentFake{reply: `{}`}
	reviewer := &abeeTodoAgentFake{reply: `{}`}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "请整理登录问题")}}}
	_, runID, err := RunAbeeTodoReviewedWindow(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, reader, store, extractor, reviewer, evidence, input, func() time.Time { return end.Add(-time.Second) })
	if err == nil || runID != "" || store.frozen.ChatID != "" {
		t.Fatalf("future window froze a run: id=%q store=%+v err=%v", runID, store, err)
	}
}

func TestAbeeTodoReviewedWindowDoesNotRecordFailedExpertResult(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoRunStoreFake{}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "req6493-smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "请整理登录问题")}}}
	_, runID, err := RunAbeeTodoReviewedWindow(context.Background(), membership, reader, store,
		&abeeTodoAgentFake{err: errors.New("limen failed")}, &abeeTodoAgentFake{}, evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err == nil || runID != "run-1" || store.recorded {
		t.Fatalf("failed expert got a review receipt: run=%q store=%+v err=%v", runID, store, err)
	}
}

func TestAbeeTodoReviewedWindowRejectsGroupRejoinAfterExperts(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoRunStoreFake{}
	membership := &abeeTodoMembershipSequence{}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "req6493-smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`}
	reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "请整理登录问题")}}}
	_, runID, err := RunAbeeTodoReviewedWindow(context.Background(), membership, reader, store, extractor, reviewer,
		evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err == nil || runID != "run-1" || store.recorded || membership.reads != 2 {
		t.Fatalf("rejoined group result was accepted: run=%q store=%+v checks=%d err=%v", runID, store, membership.reads, err)
	}
}

func TestAbeeTodoReviewedWindowRejectsEditedSourceBeforeReceipt(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	changed := todoEvidenceMessage("om_one", "不要整理登录问题")
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {changed}}}
	store := &abeeTodoRunStoreFake{}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "req6493-smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`}
	reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`}
	_, runID, err := RunAbeeTodoReviewedWindow(context.Background(), membership, reader, store, extractor, reviewer,
		evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err == nil || runID != "run-1" || store.recorded {
		t.Fatalf("edited source review was recorded: run=%q store=%+v err=%v", runID, store, err)
	}
}

func TestAbeeTodoEditedReviewFreezesOnlyItsExactSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我来整理移动端回归记录")
	evidence, e := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if e != nil {
		t.Fatal(e)
	}
	for _, source := range []string{"om_one", "om_other"} {
		store := &abeeTodoRunStoreFake{state: repo.AbeeTodoRunReviewState{Disposition: "deferred", Digest: "review", ReviewedAt: end.Add(time.Second)}}
		_, _, e := RunAbeeTodoReviewedWindow(context.Background(), nil, nil, store, nil, nil, evidence, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily", SourceEditMessageID: source}, func() time.Time { return end.Add(time.Minute) })
		if source == "om_one" {
			if e != nil || store.frozen.SourceEditMessageID != source {
				t.Fatalf("edit-source marker missing: %+v %v", store.frozen, e)
			}
		} else if e == nil {
			t.Fatal("wrong source marker froze an edit review")
		}
	}
}

func TestAbeeTodoVerdictDeferPersistsDeferredInsteadOfNoTodo(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "审批通过后我再提交回归记录，审批还未通过")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	for _, decision := range []string{"defer", "reject"} {
		store := &abeeTodoRunStoreFake{}
		extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"审批通过后我再提交回归记录，审批还未通过","action":"提交回归记录","decision":"defer","assignee_kind":"absent","condition_text":"审批通过后"}]}`}
		reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"` + decision + `","evidence_quote":"审批通过后我再提交回归记录，审批还未通过","reason":"独立核实结论"}]}`}
		member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
		reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}
		result, _, err := RunAbeeTodoReviewedWindow(context.Background(), member, reader, store, extractor, reviewer, evidence, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}, func() time.Time { return end.Add(time.Minute) })
		want := "deferred"
		if decision == "reject" {
			want = "no_todo"
		}
		if err != nil || !store.recorded || store.outcome != want || (decision == "defer" && result.Ready) || len(result.Accepted) != 0 {
			t.Fatalf("verdict=%s disposition=%s ready=%v err=%v", decision, store.outcome, result.Ready, err)
		}
	}
}

func (f *abeeTodoRunStoreFake) ReserveInferenceAttempt(_ context.Context, _, _, _, _ string) (bool, error) {
	if f.budgetDenied {
		return false, nil
	}
	f.inferenceAttempts++
	return true, nil
}

func TestAbeeTodoReviewedWindowStopsBeforeExpertsWhenEvidenceBudgetSpent(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoRunStoreFake{budgetDenied: true}
	extractor := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`}
	reviewer := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "req6493-smoke",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "请整理登录问题")}}}
	result, runID, err := RunAbeeTodoReviewedWindow(context.Background(), membership, reader, store, extractor, reviewer, evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err == nil || runID != "run-1" || result.Ready || extractor.input.Prompt != "" || reviewer.input.Prompt != "" {
		t.Fatalf("exhausted evidence invoked expert: result=%+v err=%v", result, err)
	}
}
