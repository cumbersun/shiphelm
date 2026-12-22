package logic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoCountedExtraction struct {
	abeeTodoAgentFake
	calls int
}

func TestTodoReducedProposalCannotPromoteOldAcceptanceOrBypassReadFailure(t *testing.T) {
	e, raw := todoBatchFixture(t)
	var x AbeeTodoExtraction
	if err := json.Unmarshal([]byte(raw), &x); err != nil {
		t.Fatal(err)
	}
	r := AbeeTodoReview{extractionProposal: &x}
	for _, cause := range []error{errors.New("Lark read unavailable"), &abeeTodoSourceRevisionError{SourceHandle: "om_unknown_context", Code: "SOURCE_CHANGED_AFTER_WINDOW"}} {
		if _, ok := isolateAbeeTodoSourceRevision(e, r, cause); ok {
			t.Fatal("unknown dependency/read failure granted source-local permission")
		}
	}
	next, ok := isolateAbeeTodoSourceRevision(e, r, &abeeTodoSourceRevisionError{SourceHandle: "om_08", Code: "SOURCE_CHANGED_AFTER_WINDOW"})
	if !ok {
		t.Fatal("no reduced evidence")
	}
	reviewer := &todoRejectReducedAudit{}
	extractor := &todoCountedExtraction{abeeTodoAgentFake: abeeTodoAgentFake{err: errors.New("must not extract again")}}
	out, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, next)
	if err != nil || extractor.calls != 0 || reviewer.calls == 0 || len(out.Accepted) != 0 || !out.Ready {
		t.Fatalf("reduced review was not authoritative: err=%v accepted=%d calls=%d/%d", err, len(out.Accepted), extractor.calls, reviewer.calls)
	}
	next.extractionSeed.Candidates[0].EvidenceQuote = "编造的原文"
	if _, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, next); err == nil {
		t.Fatal("corrupt reduced proposal passed same source/identity checks")
	}
}

type todoRejectReducedAudit struct {
	base  todoBatchReviewer
	calls int
	mu    sync.Mutex
}

func (r *todoRejectReducedAudit) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	raw, _, err := r.base.AskWithSnapshot(ctx, in)
	raw = strings.ReplaceAll(raw, `"decision":"accept"`, `"decision":"reject"`)
	return raw, []map[string]any{{"type": "ai", "content": raw}}, err
}

func TestTodoChangedFamilyPersistsSeparateAuditAndRestartReceipt(t *testing.T) {
	db := tasklistPipelineDB(t)
	b, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	e, raw := todoBatchFixture(t)
	e.MembershipGeneration = 3
	reader := todoRevisionHistory{abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{}}}
	for _, s := range e.Sources {
		m := todoEvidenceMessage(s.Handle, e.parts[s.Handle][0])
		m.RootID, m.ParentID = s.RootID, s.ParentID
		reader.items[s.Handle] = []larkopenapi.ChatMessage{m}
	}
	_, end := todoEvidenceWindow()
	clock := func() time.Time { return end.Add(time.Minute) }
	x := &todoCountedExtraction{abeeTodoAgentFake: abeeTodoAgentFake{reply: raw}}
	audit := &todoEditDuringAudit{edit: func() {
		m := reader.items["om_08"][0]
		m.UpdateTime = timeStringMillis(end.Add(time.Second))
		reader.items["om_08"] = []larkopenapi.ChatMessage{m}
	}}
	runs, items := repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db)
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	in := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "changed-family", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: time.Hour, DebugCreateDelay: 10 * time.Minute, ReviewFailures: repo.NewAbeeTodoThreadRepository(db)}
	out, err := ProcessAbeeTodoEvidence(context.Background(), member, reader, runs, items, x, audit, e, in, clock)
	if err != nil || len(out.Items) != 13 || x.calls != 1 {
		t.Fatalf("healthy durable submission missing: err=%v items=%d calls=%d", err, len(out.Items), x.calls)
	}
	var states []struct {
		Disposition string
		Attempts    int
	}
	if err = db.Raw(`SELECT review_disposition AS disposition,inference_attempt_count AS attempts FROM lark_abee_group_todo_runs ORDER BY frozen_at`).Scan(&states).Error; err != nil || len(states) != 2 || states[0].Disposition != "deferred" || states[1].Disposition != "ready" || states[0].Attempts != 1 || states[1].Attempts != 1 {
		t.Fatalf("old failure or real new audit lost: %+v %v", states, err)
	}
	newRun, err := runs.Load(context.Background(), out.RunID, in.Environment, in.AppID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodeAbeeTodoResourcePartition(newRun.ResourcePartition)
	if err != nil || len(p.ReadOnlySourceHandles) != 1 || p.ReadOnlySourceHandles[0] != "om_08" {
		t.Fatal("execution lost exact blocked source partition", err)
	}
	reduced, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, AbeeTodoWindowCollectionInput{Environment: in.Environment, AppID: in.AppID, RunKind: in.RunKind, DebugRunID: in.DebugRunID, Group: AbeeTodoGroupContext{ChatID: e.ChatID, GroupScope: e.GroupScope, MembershipGeneration: 3}, WindowStart: newRun.WindowStart, WindowEnd: newRun.WindowEnd, CoverageComplete: true, IndexedMessageIDs: p.CollectedSourceHandles, RetrySourceIDs: p.RetrySourceHandles, RetryAttempt: p.RetryAttempt, MembershipMaxAge: time.Hour, ResourceFailures: p.recorder(), FrozenResourceFailures: p.UnavailableSources, FrozenIsolationVersion: p.ReviewIsolationVersion}, clock)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ProcessAbeeTodoEvidence(context.Background(), member, reader, repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db), nil, nil, reduced, in, clock)
	if err != nil || again.Disposition != "already_submitted" {
		t.Fatalf("restart reran experts: %+v %v", again, err)
	}
	var count int64
	db.Table("lark_abee_group_todos").Count(&count)
	if count != 13 {
		t.Fatal("restart duplicated an intent", count)
	}
}

func (x *todoCountedExtraction) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	x.calls++
	return x.abeeTodoAgentFake.AskWithSnapshot(ctx, in)
}

type todoRevisionHistory struct{ abeeTodoSourceReaderFake }

func (r todoRevisionHistory) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	return []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, nil
}
func (r todoRevisionHistory) ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error) {
	var out []larkopenapi.ChatMessage
	for _, ms := range r.items {
		out = append(out, ms...)
	}
	return out, nil
}
func (r todoRevisionHistory) ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return nil, nil
}

type todoEditDuringAudit struct {
	base               todoBatchReviewer
	once               sync.Once
	edit               func()
	cancelOnNewContext bool
	newContextSeen     bool
	mu                 sync.Mutex
}

func (a *todoEditDuringAudit) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	raw, snapshot, err := a.base.AskWithSnapshot(ctx, in)
	if a.cancelOnNewContext && strings.Contains(in.Prompt, "这批先都取消") {
		a.mu.Lock()
		a.newContextSeen = true
		a.mu.Unlock()
		raw = strings.ReplaceAll(raw, `"decision":"accept"`, `"decision":"reject"`)
		snapshot = []map[string]any{{"type": "ai", "content": raw}}
	}
	a.once.Do(a.edit)
	return raw, snapshot, err
}

func TestTodoEditedGlobalCancellationRemainsVisibleToNewAudit(t *testing.T) {
	e, raw := todoBatchFixture(t)
	e.MembershipGeneration = 3
	reader := todoRevisionHistory{abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{}}}
	for _, s := range e.Sources {
		m := todoEvidenceMessage(s.Handle, e.parts[s.Handle][0])
		m.RootID, m.ParentID = s.RootID, s.ParentID
		reader.items[s.Handle] = []larkopenapi.ChatMessage{m}
	}
	_, end := todoEvidenceWindow()
	audit := &todoEditDuringAudit{cancelOnNewContext: true, edit: func() {
		m := reader.items["om_08"][0]
		m.UpdateTime = timeStringMillis(end.Add(time.Second))
		m.Body.Content = `{"text":"这批先都取消，别继续安排"}`
		reader.items["om_08"] = []larkopenapi.ChatMessage{m}
	}}
	items := &abeeTodoSubmitStoreFake{}
	x := &todoCountedExtraction{abeeTodoAgentFake: abeeTodoAgentFake{reply: raw}}
	in := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "cancel-context", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: time.Hour, DebugCreateDelay: 10 * time.Minute, ReviewFailures: &todoFailureRecorderFake{}}
	out, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, reader, &abeeTodoRunStoreFake{}, items, x, audit, e, in, func() time.Time { return end.Add(time.Minute) })
	if err != nil || items.called || !audit.newContextSeen || x.calls != 1 || out.Disposition != "no_todo" {
		t.Fatalf("global cancellation was hidden by isolation: %+v err=%v submit=%t seen=%t extracts=%d", out, err, items.called, audit.newContextSeen, x.calls)
	}
}

func TestTodoEditDuringAuditReusesProposalButReauditsIndependentPartition(t *testing.T) {
	for _, changed := range []string{"om_08", "om_00"} {
		t.Run(changed, func(t *testing.T) {
			e, proposal := todoBatchFixture(t)
			e.MembershipGeneration = 3
			reader := todoRevisionHistory{abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{}}}
			for _, s := range e.Sources {
				m := todoEvidenceMessage(s.Handle, e.parts[s.Handle][0])
				m.RootID, m.ParentID = s.RootID, s.ParentID
				reader.items[s.Handle] = []larkopenapi.ChatMessage{m}
			}
			_, end := todoEvidenceWindow()
			x := &todoCountedExtraction{abeeTodoAgentFake: abeeTodoAgentFake{reply: proposal}}
			audit := &todoEditDuringAudit{edit: func() {
				m := reader.items[changed][0]
				m.UpdateTime = timeStringMillis(end.Add(time.Second))
				m.Body.Content = `{"text":"这份先取消，其他独立事项照常"}`
				reader.items[changed] = []larkopenapi.ChatMessage{m}
			}}
			runs, items, pending := &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, &todoFailureRecorderFake{}
			in := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "edit-isolation", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: time.Hour, DebugCreateDelay: 10 * time.Minute, ReviewFailures: pending}
			out, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, reader, runs, items, x, audit, e, in, func() time.Time { return end.Add(time.Minute) })
			want := 13
			if changed == "om_00" {
				want = 12
			}
			if err != nil || out.Disposition != "submitted" || !items.called || len(items.items) != want || x.calls != 1 {
				t.Logf("audits=%v pending=%v outcome=%s", audit.base.packs, pending.failures, runs.outcome)
				t.Fatalf("source edit restarted or blocked independent work: err=%v disposition=%s items=%d extract=%d", err, out.Disposition, len(items.items), x.calls)
				t.Logf("audits=%v pending=%v outcome=%s", audit.base.packs, pending.failures, runs.outcome)
			}
			if len(audit.base.packs) <= 3 || pending.failures[changed] != "SOURCE_CHANGED_AFTER_WINDOW" {
				t.Fatalf("reduced input was not independently reaudited or failure lost: audits=%d pending=%v", len(audit.base.packs), pending.failures)
			}
			for _, row := range items.items {
				if row.Item.SourceMessageID == changed || (changed == "om_00" && row.Item.SourceMessageID == "om_01") || !row.Item.CreateAfter.Equal(end.Add(11*time.Minute)) {
					t.Fatalf("changed family escaped or new audit buffer shortened: %+v", row.Item)
				}
			}
		})
	}
}
