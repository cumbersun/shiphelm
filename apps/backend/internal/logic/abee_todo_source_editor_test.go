package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type sourceEditCoordinatorStoreFake struct {
	todoEditStoreFake
	item     repo.AbeeTodoItem
	multiple bool
	intent   *repo.AbeeTodoEditIntent
	staged   []repo.AbeeTodoSubmission
}

func (f *sourceEditCoordinatorStoreFake) SourceEditItems(context.Context, repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoItem, error) {
	if f.multiple {
		return []repo.AbeeTodoItem{f.item, f.item}, nil
	}
	return []repo.AbeeTodoItem{f.item}, nil
}
func (f *sourceEditCoordinatorStoreFake) ActiveSourceEdit(context.Context, string, string, string) (*repo.AbeeTodoEditIntent, error) {
	if f.intent != nil && f.intent.Status != "APPLIED" && f.intent.Status != "DEFERRED" {
		return f.intent, nil
	}
	return nil, nil
}
func (f *sourceEditCoordinatorStoreFake) SourceEditForVersion(context.Context, string, string, string, string) (*repo.AbeeTodoEditIntent, error) {
	return nil, nil
}
func (f *sourceEditCoordinatorStoreFake) Load(context.Context, string, string, string) (repo.AbeeTodoItem, bool, error) {
	return f.item, true, nil
}
func (f *sourceEditCoordinatorStoreFake) StageSourceEdit(_ context.Context, s repo.AbeeTodoSourceRecheck, run, evidence, review string, p repo.AbeeTodoSubmission, _ time.Duration) (repo.AbeeTodoEditIntent, error) {
	f.staged = append(f.staged, p)
	after := p.Item
	after.ID = f.item.ID
	after.TaskGUID = f.item.TaskGUID
	after.SourceURL = f.item.SourceURL
	after.CreateToken = f.item.CreateToken
	after.Status = f.item.Status
	after.RunID = run
	i := repo.AbeeTodoEditIntent{ID: "edit", ItemID: f.item.ID, Environment: s.Environment, AppID: s.AppID, ChatID: s.ChatID, SourceMessageID: s.SourceMessageID, MembershipGeneration: s.MembershipGeneration, SourceVersion: p.Item.SourceVersion, Status: "PREPARED", Before: f.item, After: after}
	if repo.PendingSourceEditEligible(f.item) {
		i.Status = "APPLIED"
		i.After.Status = "PENDING"
		f.item = i.After
	}
	f.intent = &i
	return i, nil
}
func (f *sourceEditCoordinatorStoreFake) ClaimSourceEdit(context.Context, string, repo.AbeeTodoSourceRecheck, time.Duration) (repo.AbeeTodoEditIntent, bool, error) {
	f.intent.Status = "PRECHECKING"
	f.intent.LeaseID = "lease"
	return *f.intent, true, nil
}
func (f *sourceEditCoordinatorStoreFake) MarkSourceEditDispatch(context.Context, repo.AbeeTodoEditIntent, time.Duration) (bool, error) {
	f.dispatched++
	f.intent.Status = "PATCH_UNKNOWN"
	return true, nil
}
func (f *sourceEditCoordinatorStoreFake) FinishSourceEdit(context.Context, repo.AbeeTodoEditIntent, time.Duration) (bool, error) {
	f.finished++
	f.item = f.intent.After
	f.intent.Status = "APPLIED"
	return true, nil
}
func (f *sourceEditCoordinatorStoreFake) DeferSourceEdit(context.Context, repo.AbeeTodoEditIntent, string) (bool, error) {
	f.deferred++
	f.intent.Status = "DEFERRED"
	return true, nil
}

type sourceEditCountingAgent struct {
	abeeTodoAgentFake
	calls int
}

func (f *sourceEditCountingAgent) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	return f.abeeTodoAgentFake.AskWithSnapshot(ctx, in)
}

type sourceEditReaderFake struct {
	abeeTodoSourceReaderFake
	members []string
}

func (f sourceEditReaderFake) ListChatMemberOpenIDs(context.Context, string) ([]string, error) {
	return f.members, nil
}

func TestAbeeTodoSourceEditorRunsReviewedSingleItemAndSkipsReplay(t *testing.T) {
	for _, withDeadline := range []bool{true, false} {
		t.Run(map[bool]string{true: "explicit_deadline", false: "preserve_deadline"}[withDeadline], func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			edited := now.Add(-time.Minute)
			old := todoEvidenceMessage("om_one", "我来整理回归记录")
			old.CreateTime = timeStringMillis(now.Add(-24 * time.Hour))
			oldVersion, _ := abeeTodoMessageVersion(old)
			message := old
			message.UpdateTime = timeStringMillis(edited)
			message.Body.Content = `{"text":"我明天下午15:30提交移动端回归记录，Web不纳入"}`
			i, _, api := todoEditFixture()
			before := i.Before
			before.SourceMessageID = "om_one"
			before.SourceVersion = oldVersion
			before.AssigneeOpenID = "ou_sender"
			before.RunKind = "daily"
			before.MembershipGeneration = 3
			before.RunID = "old-run"
			before.SourceItemKey = "old-item"
			before.CreateToken = "original-token"
			before.RecognizedAt = now.Add(-time.Hour)
			before.CreateAfter = now.Add(-time.Hour)
			store := &sourceEditCoordinatorStoreFake{item: before}
			store.allow = true
			api.store = &store.todoEditStoreFake
			api.task.Members[0].Id = strPtr("ou_sender")
			extract := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","decision":"create","action":"提交移动端回归记录","assignee_kind":"absent","due_text":"明天下午15:30","evidence_quote":"我明天下午15:30提交移动端回归记录，Web不纳入"}]}`}}
			review := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我明天下午15:30提交移动端回归记录，Web不纳入","reason":"单事项与明确范围"}]}`}}
			if !withDeadline {
				message.Body.Content = strings.ReplaceAll(message.Body.Content, "明天下午15:30", "")
				extract.reply = strings.ReplaceAll(extract.reply, "明天下午15:30", "")
				review.reply = strings.ReplaceAll(review.reply, "明天下午15:30", "")
			}
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}, members: []string{"ou_sender"}}
			editor := abeeTodoSourceEditor{items: store, runs: &abeeTodoRunStoreFake{}, membership: abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: now.Add(-48 * time.Hour)}}, binding: abeeTodoBindingFake{scope: "unbound"}, reader: reader, api: api, extractor: extract, reviewer: review, contractDigest: strings.Repeat("b", 64), activation: now.Add(-time.Hour), maxAge: time.Minute, now: func() time.Time { return now }}
			source := repo.AbeeTodoSourceRecheck{Environment: "test", AppID: "app", ChatID: "oc_group", SourceMessageID: "om_one", MembershipGeneration: 3, Revision: 1}
			editor.reader = sourceEditReaderFake{abeeTodoSourceReaderFake: reader.abeeTodoSourceReaderFake}
			if err := editor.recheck(context.Background(), source, message); err == nil || extract.calls != 0 || api.patches != 0 {
				t.Fatal("departed participants reached review or Task PATCH")
			}
			editor.reader = reader
			if e := editor.recheck(context.Background(), source, message); e != nil {
				t.Fatal(e)
			}
			if len(store.staged) != 1 || !strings.Contains(store.staged[0].Item.Description, "Web不纳入") || api.patches != 1 || store.finished != 1 || extract.calls != 1 || review.calls != 1 || store.item.ID != before.ID || store.item.TaskGUID != before.TaskGUID || store.item.CreateToken != before.CreateToken {
				t.Fatalf("same-item edit lost scope or identity: staged=%+v patch=%d finished=%d calls=%d/%d", store.staged, api.patches, store.finished, extract.calls, review.calls)
			}
			if !withDeadline && (store.item.DueDate != before.DueDate || !repoEditSameDue(store.item.DueAt, before.DueAt)) {
				t.Fatal("omitted deadline changed original due")
			}
			if e := editor.recheck(context.Background(), source, message); e != nil {
				t.Fatal(e)
			}
			if api.patches != 1 || extract.calls != 1 || review.calls != 1 {
				t.Fatal("unchanged source reran models or PATCH")
			}
			store.item.SourceVersion = oldVersion
			store.multiple = true
			if e := editor.recheck(context.Background(), source, message); e == nil || api.patches != 1 {
				t.Fatal("ambiguous multi-item source edited an arbitrary Task")
			}
			store.multiple = false
			editor.activation = now
			if e := editor.recheck(context.Background(), source, message); e != nil {
				t.Fatal(e)
			}
			if extract.calls != 1 || api.patches != 1 {
				t.Fatal("pre-activation edit caused new work")
			}

		})
	}
}
func TestAbeeTodoSourceEditorDefaultOffAndInvalidOptInFailsClosed(t *testing.T) {
	s := &svc.ServiceContext{}
	editor, e := newAbeeTodoSourceEditor(s, repo.AbeeTodoSourceRecheckScope{})
	if e != nil || editor != nil {
		t.Fatal("source editing enabled by default")
	}
	s.Config.LarkAbee.TodoSourceEditEnabled = true
	if _, e := newAbeeTodoSourceEditor(s, repo.AbeeTodoSourceRecheckScope{}); e == nil {
		t.Fatal("source editing accepted incomplete configuration")
	}
}

func repoEditSameDue(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

func TestAbeeTodoSourceEditorPendingEditReviewsWithoutRemotePatch(t *testing.T) {
	for _, state := range []string{"PENDING", "PRECHECK_BLOCKED"} {
		t.Run(state, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			old := todoEvidenceMessage("om_one", "我明天提交回归记录")
			old.CreateTime = timeStringMillis(now.Add(-time.Hour))
			version, _ := abeeTodoMessageVersion(old)
			message := old
			message.UpdateTime = timeStringMillis(now.Add(-time.Minute))
			message.Body.Content = `{"text":"我明天下午15:30提交移动端回归记录，Web不纳入"}`
			_, _, api := todoEditFixture()
			store := &sourceEditCoordinatorStoreFake{item: repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_group", SourceMessageID: "om_one", SourceVersion: version, SourceItemKey: "old", RunID: "old-run", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", Summary: "提交回归记录", AssigneeOpenID: "ou_sender", DueDate: "2026-11-01", Status: state, LastErrorCode: "PRECHECK_FAILED", CreateToken: "original-token", RecognizedAt: now.Add(-20 * time.Minute), CreateAfter: now.Add(-10 * time.Minute)}}
			extract := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","decision":"create","action":"提交移动端回归记录","assignee_kind":"absent","due_text":"明天下午15:30","evidence_quote":"我明天下午15:30提交移动端回归记录，Web不纳入"}]}`}}
			review := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我明天下午15:30提交移动端回归记录，Web不纳入","reason":"明确新范围"}]}`}}
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}, members: []string{"ou_sender"}}
			editor := abeeTodoSourceEditor{items: store, runs: &abeeTodoRunStoreFake{}, membership: abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: now.Add(-2 * time.Hour)}}, binding: abeeTodoBindingFake{scope: "unbound"}, reader: reader, api: api, extractor: extract, reviewer: review, contractDigest: strings.Repeat("b", 64), activation: now.Add(-time.Hour), maxAge: time.Minute, now: func() time.Time { return now }}
			source := repo.AbeeTodoSourceRecheck{Environment: "test", AppID: "app", ChatID: "oc_group", SourceMessageID: "om_one", MembershipGeneration: 3, Revision: 1}
			if err := editor.recheck(context.Background(), source, message); err != nil {
				t.Fatal(err)
			}
			if len(store.staged) != 1 || api.patches != 0 || store.dispatched != 0 || extract.calls != 1 || review.calls != 1 || store.item.Status != "PENDING" || store.item.ID != "item" || store.item.CreateToken != "original-token" || !store.item.CreateAfter.Equal(now.Add(10*time.Minute)) {
				t.Fatalf("pending edit not safely requeued: staged=%d patches=%d review=%d/%d item=%+v", len(store.staged), api.patches, extract.calls, review.calls, store.item)
			}
			if err := editor.recheck(context.Background(), source, message); err != nil {
				t.Fatal(err)
			}
			if len(store.staged) != 1 || extract.calls != 1 || review.calls != 1 {
				t.Fatal("unchanged edit reran review")
			}
		})
	}
}
