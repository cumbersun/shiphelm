package logic

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type sourceCancelStoreFake struct {
	sourceEditCoordinatorStoreFake
	cancelled int
}

func TestAbeeTodoPendingCancellationPostgresNativeSourceTickConsumesCachedReview(t *testing.T) {
	db := tasklistPipelineDB(t)
	for _, name := range []string{"group_memberships", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
		b, err := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(b)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	const app, chat = "source-cancel-native", "oc_group"
	members := repo.NewAbeeGroupMembershipRepository(db)
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now); err != nil {
		t.Fatal(err)
	}
	old := todoEvidenceMessage("om_one", "我明天整理日报核对清单")
	old.CreateTime = timeStringMillis(now.Add(-time.Hour))
	oldVersion, _ := abeeTodoMessageVersion(old)
	message := old
	message.UpdateTime = timeStringMillis(now.Add(-time.Minute))
	message.Body.Content = `{"text":"这轮日报核对清单先取消，不用再安排也不用创建待办"}`
	runs, items := repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db)
	oldRun, err := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", WindowStart: now.Add(-61 * time.Minute), WindowEnd: now.Add(-59 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := items.SubmitReviewedRun(ctx, oldRun, "test", app, strings.Repeat("a", 64), strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "original", Item: repo.AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", SourceMessageID: "om_one", SourceVersion: oldVersion, Summary: "整理日报核对清单", AssigneeOpenID: "ou_sender", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-58 * time.Minute), CreateAfter: now.Add(-48 * time.Minute)}}})
	if err != nil || len(rows) != 1 {
		t.Fatal("original intent", err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECK_BLOCKED',last_error_code='REVIEW_REFRESH_REQUIRED' WHERE id=?::uuid`, rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}, members: []string{"ou_sender"}}
	extract, review := &sourceEditCountingAgent{}, &sourceEditCountingAgent{}
	_, _, api := todoEditFixture()
	editor := abeeTodoSourceEditor{items: items, runs: runs, membership: members, binding: abeeTodoBindingFake{scope: "unbound"}, reader: reader, api: api, extractor: extract, reviewer: review, contractDigest: strings.Repeat("b", 64), activation: now.Add(-2 * time.Hour), maxAge: 5 * time.Minute, now: func() time.Time { return now }}
	source := repo.AbeeTodoSourceRecheck{Environment: "test", AppID: app, ChatID: chat, SourceMessageID: "om_one", MembershipGeneration: 1}
	evidence, err := editor.evidence(ctx, source, message, now.Add(-time.Minute), now.Add(-time.Minute+time.Second))
	if err != nil {
		t.Fatal(err)
	}
	digest, err := evidence.Digest()
	if err != nil {
		t.Fatal(err)
	}
	reviewRun, err := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", SourceEditMessageID: "om_one", ResourcePartition: abeeTodoResourcePartitionJSON(evidence), WindowStart: now.Add(-time.Minute), WindowEnd: now.Add(-time.Minute + time.Second), EvidenceDigest: digest, ContractDigest: editor.contractDigest})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runs.RecordReview(ctx, reviewRun, "test", app, digest, strings.Repeat("d", 64), "no_todo"); err != nil {
		t.Fatal(err)
	}
	scope := repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 5 * time.Minute, Limit: 1}
	result, err := RunAbeeTodoSourceRecheckTick(ctx, items, reader, scope, editor.recheck)
	after, ok, readErr := items.Load(ctx, rows[0].ID, "test", app)
	if err != nil || result.Claimed != 1 || result.Failed != 0 || readErr != nil || !ok || after.Status != "CANCELLED" || after.TaskGUID != "" || after.RunID != oldRun || after.CreateToken != rows[0].CreateToken || api.patches != 0 || extract.calls != 0 || review.calls != 0 {
		t.Fatalf("normal source tick did not consume cached no_todo exactly once: result=%+v after=%+v errors=%v/%v", result, after, err, readErr)
	}
	var receipt struct{ SourceCheckError string }
	if err := db.Raw(`SELECT source_check_error FROM lark_abee_group_todo_sources WHERE source_message_id='om_one'`).Scan(&receipt).Error; err != nil || receipt.SourceCheckError != "" {
		t.Fatal("source failure persisted after successful cancellation", err)
	}
	again, err := RunAbeeTodoSourceRecheckTick(ctx, items, reader, scope, editor.recheck)
	if err != nil || again.Claimed != 0 {
		t.Fatal("cancelled source kept entering the worker", err)
	}
}

func (f *sourceCancelStoreFake) CancelReviewedPendingSource(_ context.Context, _ repo.AbeeTodoSourceRecheck, item, run, version, evidence, review string, _ time.Duration) (repo.AbeeTodoEditIntent, error) {
	f.cancelled++
	f.item.Status = "CANCELLED"
	f.item.SourceVersion = version
	return repo.AbeeTodoEditIntent{Status: "APPLIED"}, nil
}

func TestAbeeTodoPendingSourceCancellationConsumesFreshAndCachedNoTodo(t *testing.T) {
	for _, mode := range []string{"fresh_pending", "cached_blocked", "deferred", "remote", "changed_again"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			old := todoEvidenceMessage("om_one", "我明天整理日报核对清单")
			old.CreateTime = timeStringMillis(now.Add(-time.Hour))
			oldVersion, _ := abeeTodoMessageVersion(old)
			message := old
			message.UpdateTime = timeStringMillis(now.Add(-time.Minute))
			message.Body.Content = `{"text":"日报核对清单先取消，不用再创建待办"}`
			store := &sourceCancelStoreFake{sourceEditCoordinatorStoreFake: sourceEditCoordinatorStoreFake{item: repo.AbeeTodoItem{ID: "original-item", Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, SourceMessageID: "om_one", SourceVersion: oldVersion, RunID: "old-run", RunKind: "debug", DebugRunID: "campaign", AssigneeOpenID: "ou_sender", Status: "PENDING", CreateToken: "original-token", RecognizedAt: now.Add(-20 * time.Minute), CreateAfter: now.Add(-10 * time.Minute)}}}
			if mode == "cached_blocked" {
				store.item.Status, store.item.LastErrorCode = "PRECHECK_BLOCKED", repo.AbeeTodoReviewRefreshRequired
			}
			if mode == "remote" {
				store.item.Status, store.item.TaskGUID = "CREATED", "existing-task"
			}
			runs := &abeeTodoRunStoreFake{}
			if mode != "fresh_pending" {
				runs.state = repo.AbeeTodoRunReviewState{Disposition: "no_todo", Digest: strings.Repeat("c", 64), ReviewedAt: now.Add(-30 * time.Second)}
			}
			if mode == "deferred" {
				runs.state.Disposition = "deferred"
			}
			extract := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`}}
			review := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`}}
			latest := message
			if mode == "changed_again" {
				latest.UpdateTime = timeStringMillis(now.Add(-10 * time.Second))
				latest.Body.Content = `{"text":"还是需要整理清单，我明天提交"}`
			}
			reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {latest}}}, members: []string{"ou_sender"}}
			_, _, api := todoEditFixture()
			editor := abeeTodoSourceEditor{items: store, runs: runs, membership: abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: now.Add(-2 * time.Hour)}}, binding: abeeTodoBindingFake{scope: "unbound"}, reader: reader, api: api, extractor: extract, reviewer: review, contractDigest: strings.Repeat("b", 64), activation: now.Add(-time.Hour), maxAge: time.Minute, now: func() time.Time { return now }}
			source := repo.AbeeTodoSourceRecheck{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", SourceMessageID: "om_one", MembershipGeneration: 3, Revision: 1}
			err := editor.recheck(t.Context(), source, message)
			allowed := mode == "fresh_pending" || mode == "cached_blocked"
			if !allowed {
				if store.cancelled != 0 || api.patches != 0 {
					t.Fatalf("unsafe %s cancellation: calls=%d patches=%d", mode, store.cancelled, api.patches)
				}
				return
			}
			if err != nil || store.cancelled != 1 || store.item.Status != "CANCELLED" || store.item.TaskGUID != "" || store.item.RunID != "old-run" || store.item.CreateToken != "original-token" || api.patches != 0 {
				t.Fatalf("reviewed cancellation did not close original unsent item: calls=%d item=%+v error=%v", store.cancelled, store.item, err)
			}
			if err := editor.recheck(t.Context(), source, message); err != nil || store.cancelled != 1 {
				t.Fatal("same source replay repeated cancellation", err)
			}
			wantCalls := 0
			if mode == "fresh_pending" {
				wantCalls = 1
			}
			if extract.calls != wantCalls || review.calls != wantCalls {
				t.Fatalf("cached review reran models: %d/%d", extract.calls, review.calls)
			}
		})
	}
}
