package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoBatchReviewer struct {
	mu    sync.Mutex
	packs [][]string
	bad   string
}

func (f *todoBatchReviewer) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	var e AbeeTodoEvidence
	var x AbeeTodoExtraction
	if err := json.NewDecoder(strings.NewReader(strings.SplitN(in.Prompt, "证据：", 2)[1])).Decode(&e); err != nil {
		return "", nil, err
	}
	if err := json.NewDecoder(strings.NewReader(strings.SplitN(in.Prompt, "\n提议：", 2)[1])).Decode(&x); err != nil {
		return "", nil, err
	}
	ids := []string{}
	bad := false
	for _, s := range e.Sources {
		ids = append(ids, s.Handle)
		bad = bad || s.Handle == f.bad
	}
	f.mu.Lock()
	f.packs = append(f.packs, ids)
	f.mu.Unlock()
	if bad {
		return "", nil, errors.New("isolated model dependency failed")
	}
	r := AbeeTodoReview{SchemaVersion: x.SchemaVersion, Coverage: []AbeeTodoCoverage{}, Verdicts: []AbeeTodoReviewVerdict{}}
	for _, s := range e.Sources {
		r.Coverage = append(r.Coverage, AbeeTodoCoverage{SourceHandle: s.Handle, Status: "checked"})
	}
	for _, c := range x.Candidates {
		r.Verdicts = append(r.Verdicts, AbeeTodoReviewVerdict{CandidateHandle: c.CandidateHandle, Decision: "accept", EvidenceQuote: c.EvidenceQuote, Reason: "明确本人承诺", Supplements: c.Supplements})
	}
	raw, err := json.Marshal(r)
	return string(raw), []map[string]any{{"type": "ai", "content": string(raw)}}, err
}

func todoBatchFixture(t *testing.T) (AbeeTodoEvidence, string) {
	t.Helper()
	start, end := todoEvidenceWindow()
	msgs := []larkopenapi.ChatMessage{}
	x := AbeeTodoExtraction{SchemaVersion: "1", Coverage: []AbeeTodoCoverage{}, Candidates: []AbeeTodoExtractCandidate{}}
	for i := 0; i < 14; i++ {
		id := fmt.Sprintf("om_%02d", i)
		text := fmt.Sprintf("我负责整理第%d份独立记录", i)
		m := todoEvidenceMessage(id, text)
		if i == 1 {
			m.RootID = "om_00"
			m.ParentID = "om_00"
		}
		msgs = append(msgs, m)
		x.Coverage = append(x.Coverage, AbeeTodoCoverage{SourceHandle: id, Status: "candidate"})
		x.Candidates = append(x.Candidates, AbeeTodoExtractCandidate{CandidateHandle: "c_" + id, SourceHandle: id, EvidenceQuote: text, Action: text, Decision: "create", AssigneeKind: "absent"})
	}
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: msgs})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	e.ReviewIsolationVersion = 2
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return e, string(raw)
}

func TestTodoReviewBatchFailureDoesNotClearIndependentAcceptedActions(t *testing.T) {
	e, raw := todoBatchFixture(t)
	x := &todoReviewSequence{replies: []string{raw}}
	r := &todoBatchReviewer{bad: "om_00"}
	out, err := RunAbeeTodoAgents(context.Background(), x, r, e, &todoCheckpointFake{})
	if err != nil || !out.Ready || len(out.Accepted) == 0 || len(out.Accepted) >= 14 || out.PendingSources["om_00"] == "" || out.PendingSources["om_01"] == "" {
		t.Fatalf("one audit failure blocked healthy actions: accepted=%d pending=%v error=%v", len(out.Accepted), out.PendingSources, err)
	}
	if x.calls != 1 {
		t.Fatalf("re-extracted completed proposal %d times", x.calls)
	}
	for _, pack := range r.packs {
		a, b := false, false
		for _, id := range pack {
			a = a || id == "om_00"
			b = b || id == "om_01"
		}
		if a != b {
			t.Fatal("reply family split across independent audits", pack)
		}
	}
	for _, c := range out.Accepted {
		if out.PendingSources[c.SourceHandle] != "" {
			t.Fatal("unreviewed failed family accepted")
		}
	}
}

type todoStageTimedExpert struct {
	reply string
	delay time.Duration
}

func (f todoStageTimedExpert) AskWithSnapshot(ctx context.Context, _ larkabee.AskInput) (string, []map[string]any, error) {
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case <-time.After(f.delay):
		return f.reply, nil, nil
	}
}

func TestTodoExtractionAndAuditHaveIndependentBoundedTime(t *testing.T) {
	e := todoPlanEvidence(t, "请整理登录问题")
	x := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`
	r := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`
	// 80ms extraction + 80ms review must fit two 120ms stage budgets.
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Millisecond)
	defer cancel()
	ctx = context.WithValue(ctx, abeeTodoStageTimeoutKey{}, 120*time.Millisecond)
	out, err := RunAbeeTodoAgents(ctx, todoStageTimedExpert{x, 80 * time.Millisecond}, todoStageTimedExpert{r, 80 * time.Millisecond}, e, &todoCheckpointFake{})
	if err != nil || !out.Ready {
		t.Fatalf("audit lost its independent stage budget: %v", err)
	}
	// Exhausting the extraction stage must not consume the audit allowance.
	ctx2, stop := context.WithTimeout(context.Background(), 240*time.Millisecond)
	defer stop()
	ctx2 = context.WithValue(ctx2, abeeTodoStageTimeoutKey{}, 40*time.Millisecond)
	started := time.Now()
	out, err = RunAbeeTodoAgents(ctx2, todoStageTimedExpert{x, 120 * time.Millisecond}, todoStageTimedExpert{r, 0}, e, &todoCheckpointFake{})
	if time.Since(started) > 100*time.Millisecond || out.Ready || err == nil {
		t.Fatalf("extract borrowed audit budget: ready=%v err=%v elapsed=%s", out.Ready, err, time.Since(started))
	}
}

func TestTodoBatchedReviewCommitsHealthyItemsAndReplaysWithoutModels(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	e, proposal := todoBatchFixture(t)
	e.MembershipGeneration = 3
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{}}
	for _, source := range e.Sources {
		m := todoEvidenceMessage(source.Handle, e.parts[source.Handle][0])
		m.RootID = source.RootID
		m.ParentID = source.ParentID
		reader.items[m.MessageID] = []larkopenapi.ChatMessage{m}
	}
	_, end := todoEvidenceWindow()
	clock := func() time.Time { return end.Add(time.Minute) }
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	x := &abeeTodoAgentFake{reply: proposal}
	r := &todoBatchReviewer{bad: "om_00"}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "batch", DebugCreateDelay: 10 * time.Minute, MembershipMaxAge: time.Hour, ContractDigest: strings.Repeat("b", 64), ReviewFailures: repo.NewAbeeTodoThreadRepository(db)}
	runs := repo.NewAbeeTodoRunRepository(db)
	items := repo.NewAbeeTodoRepository(db)
	result, err := ProcessAbeeTodoEvidence(context.Background(), member, reader, runs, items, x, r, e, input, clock)
	if err != nil || result.Disposition != "submitted" || len(result.Items) == 0 || result.ResourceFailures["om_00"] == "" {
		t.Fatalf("healthy audit did not reach durable intent: %+v %v", result, err)
	}
	before := len(result.Items)
	for _, i := range result.Items {
		if i.SourceMessageID == "om_00" || i.SourceMessageID == "om_01" || !i.CreateAfter.Equal(clock().Add(10*time.Minute)) {
			t.Fatalf("unsafe intent or shortened buffer: %+v", i)
		}
	}
	again, err := ProcessAbeeTodoEvidence(context.Background(), member, reader, runs, items, nil, nil, e, input, clock)
	if err != nil || again.Disposition != "already_submitted" {
		t.Fatalf("restart did not reuse atomic receipt: %+v %v", again, err)
	}
	var count int64
	db.Table("lark_abee_group_todos").Count(&count)
	if count != int64(before) {
		t.Fatal("replay duplicated healthy tasks", count, before)
	}
}

func TestTodoBatchSharesOneExpertCallBudgetAcrossAllPacks(t *testing.T) {
	e, raw := todoBatchFixture(t)
	x := &todoReviewSequence{replies: []string{raw}}
	r := &todoBatchReviewer{}
	ctx := context.WithValue(context.Background(), abeeTodoExpertCallLimitKey{}, 2)
	out, err := RunAbeeTodoAgents(ctx, x, r, e, &todoCheckpointFake{})
	if err != nil || len(out.Accepted) == 0 || len(out.PendingSources) == 0 || len(r.packs) != 1 || x.calls != 1 {
		t.Fatalf("shared budget not enforced: accepted=%d pending=%d audits=%d extracts=%d err=%v", len(out.Accepted), len(out.PendingSources), len(r.packs), x.calls, err)
	}
}

func TestTodoReviewPacksRetainCrossSourceSupplementFamilyAndReadOnlyContext(t *testing.T) {
	e, raw := todoBatchFixture(t)
	var x AbeeTodoExtraction
	if err := json.Unmarshal([]byte(raw), &x); err != nil {
		t.Fatal(err)
	}
	x.Candidates[0].Supplements = []AbeeTodoSupplement{{SourceHandle: "om_07", Quote: e.parts["om_07"][0]}}
	packs := abeeTodoReviewPacks(e, x, 3)
	found := false
	for _, ids := range packs {
		for _, id := range ids {
			if id == "om_00" {
				seen := map[string]bool{}
				for _, v := range ids {
					seen[v] = true
				}
				if !seen["om_01"] || !seen["om_07"] {
					t.Fatal("supplement/root/reply family split", ids)
				}
				found = true
			}
		}
		pe, _, manifest, err := abeeTodoReviewPack(e, x, ids, []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if len(pe.Sources)+len(pe.ContextSources) != 14 {
			t.Fatal("original context lost")
		}
		if !strings.Contains(string(manifest), "om_13") {
			t.Fatal("unrelated read-only context lost")
		}
	}
	if !found {
		t.Fatal("lost primary source")
	}
}

func TestTodoContinuationChangedEvidenceStopsBeforeExperts(t *testing.T) {
	e := todoPlanEvidence(t, "请整理登录问题")
	e.MembershipGeneration = 3
	_, end := todoEvidenceWindow()
	x := &todoReviewSequence{replies: []string{`{}`}}
	_, _, err := RunAbeeTodoReviewedWindow(context.Background(), abeeTodoMembershipFake{}, abeeTodoSourceReaderFake{}, &abeeTodoRunStoreFake{}, x, x, e, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", ExpectedRunID: "different-original-partial", MembershipMaxAge: time.Hour, ContractDigest: strings.Repeat("b", 64)}, func() time.Time { return end.Add(time.Minute) })
	if err == nil || x.calls != 0 {
		t.Fatal("changed continuation entered model or lost gate", x.calls, err)
	}
}

func TestTodoRecursiveIsolationCannotRefundSharedExpertBudget(t *testing.T) {
	e := todoPlanEvidence(t, "请整理登录问题")
	e.isolationEnabled = true
	xraw := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`
	raw := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`
	x := &todoReviewSequence{replies: []string{xraw}}
	r := &todoReviewSequence{replies: []string{raw}}
	cp := &todoCheckpointFake{}
	ctx := withAbeeTodoExpertBudget(context.Background(), 2)
	first, err := RunAbeeTodoAgents(ctx, x, r, e, cp)
	if err != nil || !first.Ready {
		t.Fatal(err)
	}
	second, err := RunAbeeTodoAgents(ctx, x, r, e, cp)
	if err != nil || second.Ready || r.calls != 1 || x.calls != 1 || second.PendingSources["om_one"] == "" {
		t.Fatalf("recursive call refunded expert quota: ready=%v extracts=%d audits=%d pending=%v err=%v", second.Ready, x.calls, r.calls, second.PendingSources, err)
	}
}
