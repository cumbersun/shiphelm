package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Disposable PG and HTTP exercise both review gates, restart and unique create.
// Controlled model replies do not count as a real-model or real-group E2E.
func TestAbeeTodoPendingEditPostgresHTTPCreatesOnceAfterFreshReview(t *testing.T) {
	testAbeeTodoPendingEditPipeline(t, "debug")
}
func TestAbeeTodoPendingFormalEditPostgresKeepsBatchAndCreatesOnce(t *testing.T) {
	testAbeeTodoPendingEditPipeline(t, "daily")
}
func testAbeeTodoPendingEditPipeline(t *testing.T, mode string) {
	db := tasklistPipelineDB(t)
	for _, n := range []string{"group_memberships", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + n + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	app, chat := "pending-pipeline", "oc_group"
	campaign := ""
	if mode == "debug" {
		campaign = "campaign"
	}
	members := repo.NewAbeeGroupMembershipRepository(db)
	for _, at := range []time.Time{now.Add(-2 * time.Hour), now.Add(-12 * time.Minute)} {
		if _, e := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, at); e != nil {
			t.Fatal(e)
		}
	}
	m := todoEvidenceMessage("om_one", "我明天提交列表回归记录")
	m.CreateTime = timeStringMillis(now.Add(-40 * time.Minute))
	m.MessagePosition = "42"
	oldVersion, _ := abeeTodoMessageVersion(m)
	m.UpdateTime = timeStringMillis(now.Add(-23 * time.Minute))
	m.Body.Content = `{"text":"我明天下午15:30提交移动端回归记录，Web不纳入"}`
	items, runs := repo.NewAbeeTodoRepository(db), repo.NewAbeeTodoRunRepository(db)
	old := repo.AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: mode, DebugRunID: campaign, WindowStart: now.Add(-40 * time.Minute), WindowEnd: now.Add(-30 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
	id, e := runs.Freeze(ctx, old)
	if e != nil {
		t.Fatal(e)
	}
	item := repo.AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: mode, DebugRunID: campaign, SourceMessageID: "om_one", SourceVersion: oldVersion, Summary: "提交列表回归记录", Description: "仅列表", AssigneeOpenID: "ou_sender", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-29 * time.Minute), CreateAfter: now.Add(-19 * time.Minute)}
	if mode == "daily" {
		item.CreateAfter = now.Add(-10 * time.Minute)
	}
	submitted, e := items.SubmitReviewedRun(ctx, id, "test", app, old.EvidenceDigest, strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "one", Item: item}})
	if e != nil || len(submitted) != 1 {
		t.Fatal(e)
	}
	before, _, e := items.Load(ctx, submitted[0].ID, "test", app)
	if e != nil {
		t.Fatal(e)
	}
	claims, e := items.ClaimSourceRechecks(ctx, repo.AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 2 * time.Hour, Limit: 1})
	if e != nil || len(claims) != 1 {
		t.Fatal(e)
	}
	reader := sourceEditReaderFake{abeeTodoSourceReaderFake: abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {m}}}, members: []string{"ou_sender"}}
	extract := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","decision":"create","action":"提交移动端回归记录","assignee_kind":"absent","due_text":"明天下午15:30","evidence_quote":"我明天下午15:30提交移动端回归记录，Web不纳入"}]}`}}
	review := &sourceEditCountingAgent{abeeTodoAgentFake: abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我明天下午15:30提交移动端回归记录，Web不纳入","reason":"新范围明确"}]}`}}
	_, _, editAPI := todoEditFixture()
	editor := abeeTodoSourceEditor{items: items, runs: runs, membership: members, binding: abeeTodoBindingFake{scope: "unbound"}, reader: reader, api: editAPI, extractor: extract, reviewer: review, contractDigest: old.ContractDigest, activation: now.Add(-time.Hour), maxAge: 2 * time.Hour, now: func() time.Time { return now.Add(-12 * time.Minute) }}
	if e = editor.recheck(ctx, claims[0], m); e != nil {
		t.Fatal(e)
	}
	refreshed, _, e := items.Load(ctx, before.ID, "test", app)
	if mode == "daily" && !refreshed.CreateAfter.Equal(before.CreateAfter) {
		t.Fatalf("formal source edit shifted original batch %s to %s", before.CreateAfter, refreshed.CreateAfter)
	}
	if e != nil || refreshed.Status != "PENDING" || refreshed.RunID == before.RunID || refreshed.CreateToken != before.CreateToken || (mode == "debug" && refreshed.CreateAfter.Sub(refreshed.RecognizedAt) != 10*time.Minute) || editAPI.patches != 0 {
		t.Fatalf("edit not durable: %+v %v", refreshed, e)
	}
	if _, e = members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now); e != nil {
		t.Fatal(e)
	}
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "tenant_access_token"):
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"local-test-token","expire":7200}`)
		case r.Method == http.MethodPost && r.URL.Path == "/open-apis/task/v2/tasks":
			posts.Add(1)
			var body larktask.InputTask
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
				t.Error(e)
			}
			if body.ClientToken == nil || *body.ClientToken != before.CreateToken || body.Summary == nil || *body.Summary != "提交移动端回归记录" {
				t.Error("original identity/latest action changed")
			}
			fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"unique-guid"}}}`)
		default:
			t.Errorf("unexpected HTTP %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	// New instances model a worker restart after the edit transaction commits.
	restarted, restartedRuns := repo.NewAbeeTodoRepository(db), repo.NewAbeeTodoRunRepository(db)
	client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: app, AppSecret: "local-test-secret", TimeoutSeconds: 3})
	preflight := func(ctx context.Context, i repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
		return RequireAbeeTodoCreationEvidence(ctx, i, restartedRuns, members, abeeTodoBindingFake{scope: "unbound"}, &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: chat}}}, contents: []larkopenapi.ChatMessage{m}}, &abeeTodoThreadIndexFake{}, nil, old.ContractDigest, time.Now, 2*time.Hour)
	}
	input := AbeeTodoTaskTickInput{Environment: "test", AppID: app, RunKind: mode, DebugRunID: campaign, AllowedChatIDs: []string{chat}, CreateEnabled: true, CleanupEnabled: true, DebugWindowStart: now.Add(-time.Hour), DebugWindowEnd: now.Add(time.Hour), DebugRolling: true, DebugCreateDelay: 10 * time.Minute, DebugWindowSize: 10 * time.Minute, AppLinkHost: "applink.larksuite.com", LeaseSeconds: 120}
	if mode == "daily" {
		input.AllowedChatIDs = nil
		input.DebugRolling = false
		input.DebugCreateDelay = 0
	}
	result, e := RunAbeeTodoTaskTick(ctx, restarted, client, preflight, input)
	if e != nil || result.CreateClaims != 1 {
		t.Fatalf("edited item blocked during real creation tick: %+v %v", result, e)
	}
	after, _, e := restarted.Load(ctx, before.ID, "test", app)
	if e != nil || after.Status != "CREATED" || after.TaskGUID != "unique-guid" || after.CreateToken != before.CreateToken || !strings.Contains(after.SourceURL, "position=42") {
		t.Fatalf("final intent mismatch: %+v %v", after, e)
	}
	if _, e = RunAbeeTodoTaskTick(ctx, restarted, client, preflight, input); e != nil {
		t.Fatal(e)
	}
	if e = editor.recheck(ctx, claims[0], m); e != nil {
		t.Fatal(e)
	}
	if posts.Load() != 1 || extract.calls != 1 || review.calls != 1 {
		t.Fatalf("duplicate create/review: %d %d/%d", posts.Load(), extract.calls, review.calls)
	}
}
