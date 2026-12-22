package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTodoDeferredSourceDoesNotBlockIndependentCommitment(t *testing.T) {
	testTodoDeferredPartition(t, false)
}
func TestTodoDeferredPartitionSurvivesDatabaseReplay(t *testing.T) {
	testTodoDeferredPartition(t, true)
}
func testTodoDeferredPartition(t *testing.T, persistent bool) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我负责今天18:00前整理截图")
	bad := todoEvidenceMessage("om_bad", "发布吧")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	evidence.isolationEnabled = true
	evidence.ReviewIsolationVersion = 1
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: &todoFailureRecorderFake{}}
	proposal := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_good","evidence_quote":"我负责今天18:00前整理截图","action":"整理截图","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`
	verdict := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责今天18:00前整理截图","reason":"独立明确承诺"}]}`
	extractor := &todoPartitionSequence{replies: []string{strings.Replace(proposal, `"status":"candidate"}`, `"status":"candidate"},{"source_handle":"om_bad","status":"defer"}`, 1), proposal}}
	reviewer := &todoPartitionSequence{replies: []string{strings.Replace(strings.Replace(verdict, `"status":"checked"}`, `"status":"checked"},{"source_handle":"om_bad","status":"needs_recheck"}`, 1), `"decision":"accept"`, `"decision":"defer"`, 1), verdict}}
	fakeRuns := &abeeTodoRunStoreFake{}
	var runs abeeTodoRunStore = fakeRuns
	var items abeeTodoReviewedSubmissionStore = &abeeTodoSubmitStoreFake{}
	verifyDatabase := func() {}
	if persistent {
		db := tasklistPipelineDB(t)
		raw, e := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(raw)).Error; e != nil {
			t.Fatal(e)
		}
		runs = repo.NewAbeeTodoRunRepository(db)
		items = repo.NewAbeeTodoRepository(db)
		input.ReviewFailures = repo.NewAbeeTodoThreadRepository(db)
		verifyDatabase = func() {
			var total int64
			if err := db.Raw("SELECT count(*) FROM lark_abee_group_todos WHERE source_message_id='om_good'").Scan(&total).Error; err != nil || total != 1 {
				t.Fatalf("duplicate or lost healthy intent: count=%d error=%v", total, err)
			}
			if err := db.Raw("SELECT count(*) FROM lark_abee_group_todos WHERE source_message_id='om_bad'").Scan(&total).Error; err != nil || total != 0 {
				t.Fatalf("uncertain source escaped review: count=%d error=%v", total, err)
			}
			if err := db.Raw("SELECT count(*) FROM lark_abee_group_todo_resource_retries WHERE status='PENDING' AND failed_sources ? 'om_bad'").Scan(&total).Error; err != nil || total != 1 {
				t.Fatalf("pending audit/retry lost: count=%d error=%v", total, err)
			}
		}

	}

	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_good": {good}, "om_bad": {bad}}}, runs, items, extractor, reviewer, evidence, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.ResourceFailures["om_bad"] != "REVIEW_NEEDS_RECHECK" {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	if extractor.calls != 2 || reviewer.calls != 2 {
		t.Fatal("partition must receive independent extraction and review")
	}
	if !persistent && !strings.Contains(fakeRuns.frozen.ResourcePartition, `"om_bad":"REVIEW_NEEDS_RECHECK"`) {
		t.Fatal("pending source missing from frozen execution partition")
	}
	if persistent {
		result2, e := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{}, nil, runs, items, nil, nil, evidence, input, func() time.Time { return end.Add(2 * time.Minute) })
		if e != nil || result2.Disposition != "already_submitted" {
			t.Fatalf("restart lost deferred partition/receipt: %+v %v", result2, e)
		}
		if extractor.calls != 2 || reviewer.calls != 2 {
			t.Fatal("restart re-ran inference")
		}
		verifyDatabase()
	}

}

type todoPartitionSequence struct {
	replies []string
	calls   int
}

func (f *todoPartitionSequence) AskWithSnapshot(_ context.Context, _ larkabee.AskInput) (string, []map[string]any, error) {
	i := f.calls
	f.calls++
	if i >= len(f.replies) {
		i = len(f.replies) - 1
	}
	reply := f.replies[i]
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}

func TestTodoReviewPartitionKeepsWholeReplyFamilyAndRejectsRemovedHandles(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我明天整理截图")
	bad := todoEvidenceMessage("om_bad", "发布吧")
	reply := todoEvidenceMessage("om_reply", "我来处理")
	bad.ThreadID = "omt_thread"
	reply.ThreadID = "omt_thread"
	reply.RootID = bad.MessageID
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad, reply}})
	if err != nil {
		t.Fatal(err)
	}
	reduced := partitionAbeeTodoReviewEvidence(e, map[string]string{"om_bad": "REVIEW_NEEDS_RECHECK"})
	if len(reduced.Sources) != 1 || reduced.Sources[0].Handle != "om_good" || reduced.UnavailableSources["om_reply"] == "" {
		t.Fatalf("related reply escaped isolation: %+v", reduced)
	}
	raw := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"}],"candidates":[{"candidate_handle":"bad","source_handle":"om_bad","evidence_quote":"发布吧","action":"发布","decision":"create","assignee_kind":"absent"}]}`
	if _, err := ValidateAbeeTodoExtraction(reduced, []byte(raw)); err == nil {
		t.Fatal("removed source resurrected as candidate")
	}
	if len(e.Sources) != 3 || len(e.UnavailableSources) != 0 {
		t.Fatal("partition mutated original evidence")
	}
}

func TestTodoReviewPartitionMatchesExecutionRecollection(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我明天整理截图")
	bad := todoEvidenceMessage("om_bad", "发布吧")
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, group)
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	e.ReviewIsolationVersion = 1
	e.RetryAttempt = 7
	reduced := partitionAbeeTodoReviewEvidence(e, map[string]string{"om_bad": "REVIEW_NEEDS_RECHECK"})
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{good, bad}}}
	fresh, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, AbeeTodoWindowCollectionInput{FrozenIsolationVersion: reduced.ReviewIsolationVersion, Environment: "test", AppID: "abee-dev", Group: group, RunKind: "daily", WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, ResourceFailures: abeeTodoReadOnlyResourceFailures{}, FrozenResourceFailures: reduced.UnavailableSources, FrozenReadOnlySources: reduced.ReadOnlySourceHandles, RetryAttempt: 7}, func() time.Time { return end.Add(time.Minute) })
	if err != nil {
		t.Fatal(err)
	}
	want, _ := reduced.Digest()
	got, _ := fresh.Digest()
	if want != got {
		t.Fatalf("execution cannot reconstruct exact reduced evidence: want=%s got=%s\n%+v\n%+v", want, got, reduced, fresh)
	}
}

func TestTodoAllDeferredSourcesStayDurableWithoutBlockingNextWindow(t *testing.T) {
	for _, queueFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "queued", true: "queue-unavailable"}[queueFails], func(t *testing.T) {
			start, end := todoEvidenceWindow()
			m := todoEvidenceMessage("om_one", "发布吧")
			e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
			if err != nil {
				t.Fatal(err)
			}
			e.isolationEnabled = true
			sink := &todoFailureRecorderFake{fail: queueFails}
			input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}
			extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"defer"}],"candidates":[]}`}
			review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"needs_recheck"}],"verdicts":[]}`}
			runs := &abeeTodoRunStoreFake{}
			items := &abeeTodoSubmitStoreFake{}
			result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {m}}}, runs, items, extract, review, e, input, func() time.Time { return end.Add(time.Minute) })
			if items.called {
				t.Fatal("uncertain source created an intent")
			}
			if queueFails {
				if err == nil || result.Disposition == "no_todo" {
					t.Fatalf("lost queue failure: %+v %v", result, err)
				}
				return
			}
			if err != nil || result.Disposition != "no_todo" || len(sink.failures) != 1 || result.ResourceFailures["om_one"] == "" {
				t.Fatalf("pending source lost or next window blocked: %+v %v", result, err)
			}
		})
	}
}

func TestTodoSameMessageDeferredActionDoesNotEraseAcceptedAction(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_two_actions", "我今天18:00前提交报表；如果审批通过，我再发布页面。")
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_two_actions","status":"candidate"}],"candidates":[{"candidate_handle":"report","source_handle":"om_two_actions","evidence_quote":"我今天18:00前提交报表","action":"提交报表","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"},{"candidate_handle":"publish","source_handle":"om_two_actions","evidence_quote":"如果审批通过，我再发布页面。","action":"发布页面","decision":"defer","assignee_kind":"absent","condition_text":"如果审批通过"}]}`}
	review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_two_actions","status":"checked"}],"verdicts":[{"candidate_handle":"report","decision":"accept","evidence_quote":"我今天18:00前提交报表","reason":"明确独立承诺，无需等待页面审批"},{"candidate_handle":"publish","decision":"defer","evidence_quote":"如果审批通过，我再发布页面。","reason":"等待审批"}]}`}
	sink := &todoFailureRecorderFake{}
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_two_actions": {message}}}, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extract, review, e, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].Summary != "提交报表" || len(sink.failures) != 1 {
		t.Fatalf("accepted action lost or pending action not durable: %+v error=%v pending=%v", result, err, sink.failures)
	}
}

func TestTodoPartialDefaultDeadlineDoesNotInheritDeferredSiblingDate(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_two_actions", "我负责提交报表；如果审批通过，下周再发布页面。")
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_two_actions","status":"candidate"}],"candidates":[{"candidate_handle":"report","source_handle":"om_two_actions","evidence_quote":"我负责提交报表","action":"提交报表","decision":"create","assignee_kind":"absent"},{"candidate_handle":"publish","source_handle":"om_two_actions","evidence_quote":"如果审批通过，下周再发布页面。","action":"发布页面","decision":"defer","assignee_kind":"absent","condition_text":"如果审批通过"}]}`}
	review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_two_actions","status":"checked"}],"verdicts":[{"candidate_handle":"report","decision":"accept","evidence_quote":"我负责提交报表","reason":"明确独立承诺，无需等待页面审批"},{"candidate_handle":"publish","decision":"defer","evidence_quote":"如果审批通过，下周再发布页面。","reason":"等待审批"}]}`}
	sink := &todoFailureRecorderFake{}
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_two_actions": {message}}}, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extract, review, e, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].Summary != "提交报表" || len(sink.failures) != 1 {
		t.Fatalf("accepted action lost or pending action not durable: %+v error=%v pending=%v", result, err, sink.failures)
	}
}

func TestTodoIndependentCheckedSourcesKeepFirstReviewReceipt(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我负责整理截图")
	bad := todoEvidenceMessage("om_bad", "请小李发布页面")
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	proposal := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"},{"source_handle":"om_bad","status":"candidate"}],"candidates":[{"candidate_handle":"good","source_handle":"om_good","evidence_quote":"我负责整理截图","action":"整理截图","decision":"create","assignee_kind":"absent"},{"candidate_handle":"bad","source_handle":"om_bad","evidence_quote":"请小李发布页面","action":"发布页面","decision":"defer","assignee_kind":"unresolved","assignee_ref":"小李"}]}`
	verdict := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"checked"},{"source_handle":"om_bad","status":"needs_recheck"}],"verdicts":[{"candidate_handle":"good","decision":"accept","evidence_quote":"我负责整理截图","reason":"独立明确自承诺"},{"candidate_handle":"bad","decision":"defer","evidence_quote":"请小李发布页面","reason":"纯文本人名无法唯一映射"}]}`
	extract := &todoPartitionSequence{replies: []string{proposal}}
	reviewer := &todoPartitionSequence{replies: []string{verdict}}
	sink := &todoFailureRecorderFake{}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	clock := end.Add(time.Minute)
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_good": {good}, "om_bad": {bad}}}, runs, items, extract, reviewer, e, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc-first-receipt", DebugCreateDelay: 10 * time.Minute, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}, func() time.Time { return clock })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].SourceMessageID != "om_good" || extract.calls != 1 || reviewer.calls != 1 || len(sink.failures) != 1 || result.ResourceFailures["om_bad"] != "REVIEW_NEEDS_RECHECK" {
		t.Fatalf("healthy checked action restarted or blocked: result=%+v error=%v extraction=%d review=%d pending=%v", result, err, extract.calls, reviewer.calls, sink.failures)
	}
	if !result.Items[0].RecognizedAt.Equal(clock) || !result.Items[0].CreateAfter.Equal(clock.Add(10*time.Minute)) {
		t.Fatalf("first independent receipt time or complete buffer changed: recognized=%s create_after=%s expected=%s", result.Items[0].RecognizedAt, result.Items[0].CreateAfter, clock.Add(10*time.Minute))
	}
}

func TestTodoPartialCoverageCannotReleaseUncheckedOrRelatedSources(t *testing.T) {
	for _, kind := range []string{"own source unchecked", "same topic family", "isolation disabled"} {
		t.Run(kind, func(t *testing.T) {
			start, end := todoEvidenceWindow()
			good := todoEvidenceMessage("om_good", "我负责整理截图")
			bad := todoEvidenceMessage("om_bad", "请小李发布页面")
			if kind == "same topic family" {
				good.ThreadID = "omt_family"
				bad.ThreadID = "omt_family"
			}
			e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
			if err != nil {
				t.Fatal(err)
			}
			e.isolationEnabled = kind != "isolation disabled"
			p := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"},{"source_handle":"om_bad","status":"defer"}],"candidates":[{"candidate_handle":"good","source_handle":"om_good","evidence_quote":"我负责整理截图","action":"整理截图","decision":"create","assignee_kind":"absent"}]}`
			v := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"checked"},{"source_handle":"om_bad","status":"needs_recheck"}],"verdicts":[{"candidate_handle":"good","decision":"accept","evidence_quote":"我负责整理截图","reason":"独立明确自承诺"}]}`
			if kind == "own source unchecked" {
				v = strings.Replace(v, `"source_handle":"om_good","status":"checked"`, `"source_handle":"om_good","status":"needs_recheck"`, 1)
			}
			proposal, err := ValidateAbeeTodoExtraction(e, []byte(p))
			if err != nil {
				t.Fatal(err)
			}
			r, err := ValidateAbeeTodoReview(e, proposal, []byte(v))
			if err != nil {
				t.Fatal(err)
			}
			if r.Ready || len(r.Accepted) > 0 {
				t.Fatalf("unchecked/dependent action escaped: %+v", r)
			}
		})
	}
}
