package logic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryDailyAskerFake struct {
	input    larkabee.AskInput
	reply    string
	snapshot []map[string]any
	replies  []string
	calls    int
}

func (f *ordinaryDailyAskerFake) AskWithSnapshot(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	f.input = input
	f.calls++
	if len(f.replies) > 0 {
		idx := f.calls - 1
		if idx >= len(f.replies) {
			idx = len(f.replies) - 1
		}
		return f.replies[idx], f.snapshot, nil
	}
	return f.reply, f.snapshot, nil
}

func TestAbeeOrdinarySummaryCorrectsOnlyOneMalformedJSONReceipt(t *testing.T) {
	start := time.Date(2026, 10, 24, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_plain", GroupScope: "unbound", LocalDate: "2026-10-24", WindowStart: start, WindowEnd: start.Add(time.Hour)}
	f := &ordinaryDailyAskerFake{replies: []string{"All files read.\n```json\n{\"decision\":skip,\"markdown\":\"\"}\n```", `{"decision":"skip","markdown":""}`}, snapshot: []map[string]any{{"type": "ai"}}}
	got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), f, input)
	if err != nil || got.Outcome != "no_change" || f.calls != 2 || !strings.Contains(f.input.Prompt, "严格 JSON") {
		t.Fatalf("format correction failed: result=%+v calls=%d err=%v", got, f.calls, err)
	}
	f.calls = 0
	f.replies = []string{"still invalid"}
	if _, err = GenerateAbeeDailyOrdinarySummary(context.Background(), f, input); err == nil || f.calls != 2 {
		t.Fatalf("malformed correction was unbounded: calls=%d err=%v", f.calls, err)
	}
}

func TestAbeeOrdinarySummaryClientNeverBorrowsUserIdentity(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("X-Limen-Codrive-Token") != "" || !strings.HasPrefix(r.Header.Get("X-Gate-User-Id"), "codrive-abee-ordinary-daily-") || r.Header.Get("X-Limen-Token") != "platform-token" {
			t.Fatal("ordinary summary sent a user or shared Codrive credential")
		}
		switch r.URL.Path {
		case "/limen/api/v1/threads":
			fmt.Fprint(w, `{"thread_id":"thread-1"}`)
		case "/limen/api/v1/threads/thread-1/runs/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{BaseURL: server.URL, AssistantID: "assistant", Token: "platform-token",
		DailySummaryOrdinaryExpertKey: "abee_daily_ordinary_summary", LarkDebugToken: "must-not-be-used"}}
	client, err := NewAbeeDailyOrdinarySummaryLimenClient(conf)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "summary"}); err == nil || requests != 0 {
		t.Fatal("unscoped ordinary client called Limen")
	}
	joined := time.Now().Add(-time.Hour)
	scoped, err := client.ForJob(repo.AbeeDailySummaryJob{ID: "job-one", Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := scoped.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "summary"}); err != nil || requests != 2 {
		t.Fatalf("ordinary summary client request failed: requests=%d err=%v", requests, err)
	}
	if _, _, err := scoped.AskWithSnapshot(context.Background(), larkabee.AskInput{Prompt: "summary", UserID: "creator", SessionToken: "personal-token"}); err == nil || requests != 2 {
		t.Fatalf("ordinary summary accepted borrowed user identity: requests=%d err=%v", requests, err)
	}
}

func TestAbeeOrdinarySummaryAcceptsStrictDirectDecisionWithoutMCP(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_plain", GroupScope: "unbound", LocalDate: "2026-10-19", WindowStart: start, WindowEnd: start.AddDate(0, 0, 1)}
	asker := &ordinaryDailyAskerFake{reply: `{"decision":"skip","markdown":""}`, snapshot: []map[string]any{{"type": "ai", "content": `{"decision":"skip","markdown":""}`}}}
	result, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input)
	if err != nil || result.Outcome != "no_change" || asker.input.UserID != "" || asker.input.SessionToken != "" ||
		strings.Contains(asker.input.Prompt, "最终调用 codrive.abee.daily.submit") || !strings.Contains(asker.input.Prompt, "执行 abee-daily-ordinary-summary Skill") ||
		!strings.Contains(asker.input.Prompt, `"group_scope":"unbound"`) {
		t.Fatalf("ordinary summary contract/identity failed: result=%+v input=%+v err=%v", result, asker.input, err)
	}
	for _, reply := range []string{`先解释一下 {"decision":"skip","markdown":""}`, "All files read.\n```json\n{\"decision\":\"skip\",\"markdown\":\"\"}\n```"} {
		asker.reply = reply
		if got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input); err != nil || got.Outcome != "no_change" {
			t.Fatalf("single complete model JSON wrapper was rejected: result=%+v err=%v", got, err)
		}
	}
	for _, reply := range []string{
		`{"decision":"skip","markdown":"","object_status":"done"}`,
		`{"decision":"skip","markdown":""} extra`,
		`先解释一下 {"decision":"skip","markdown":""} {"decision":"skip","markdown":""}`,
	} {
		asker.reply = reply
		if got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input); err == nil || got.Outcome == "no_change" {
			t.Fatalf("untrusted direct reply accepted: reply=%q result=%+v err=%v", reply, got, err)
		}
	}
	withAttachment := input
	withAttachment.Attachments = []AbeeDailyAttachment{{SourceMessageID: "om_source", File: larkabee.UploadFile{Name: "note.txt", Data: []byte("check")}}}
	if got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, withAttachment); err == nil || got.Outcome == "no_change" {
		t.Fatalf("unverified attachment coverage accepted: result=%+v err=%v", got, err)
	}
	asker.reply = `{"decision":"skip","markdown":""}`
	asker.snapshot = nil
	if got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input); err == nil || got.Outcome == "no_change" {
		t.Fatalf("missing run snapshot accepted: result=%+v err=%v", got, err)
	}
	asker.snapshot = []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "one", "name": "mcp__codriver_agent_mcp__codrive_requirement_context"}}}}
	if got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), asker, input); err == nil || got.Outcome == "no_change" {
		t.Fatalf("Codrive tool call accepted in ordinary summary: result=%+v err=%v", got, err)
	}
}

func TestAbeeOrdinarySummaryOwnerSeparatesFrozenJobsAndJoinGenerations(t *testing.T) {
	c := &abeeDailyOrdinarySummaryLimenClient{server: &larkabee.ServerClient{}}
	joined := time.Now().UTC()
	base := repo.AbeeDailySummaryJob{ID: "job1", Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined}
	owner := func(j repo.AbeeDailySummaryJob) string {
		v, err := c.ForJob(j)
		if err != nil {
			t.Fatal(err)
		}
		return v.(*abeeDailyOrdinarySummaryLimenClient).owner
	}
	first := owner(base)
	if owner(base) != first {
		t.Fatal("same frozen scope changed owner")
	}
	for _, change := range []func(*repo.AbeeDailySummaryJob){func(j *repo.AbeeDailySummaryJob) { j.ID = "job2" }, func(j *repo.AbeeDailySummaryJob) { j.Environment = "staging" }, func(j *repo.AbeeDailySummaryJob) { j.AppID = "another" }, func(j *repo.AbeeDailySummaryJob) { j.ChatID = "oc_other" }, func(j *repo.AbeeDailySummaryJob) { j.MembershipGeneration = 2 }, func(j *repo.AbeeDailySummaryJob) { v := joined.Add(time.Second); j.MembershipJoinedAt = &v }} {
		j := base
		change(&j)
		if owner(j) == first {
			t.Fatal("distinct frozen scope reused Limen owner")
		}
	}
}

func TestAbeeOrdinarySummaryCorrectsUnverifiedReferenceOnce(t *testing.T) {
	input := dailyFactsInput()
	input.Environment, input.LocalDate, input.GroupScope = "test", "2026-10-21", "unbound"
	fact := dailyFact("plan", "plan", "周五提测。")
	clean := dailyFactsReply([]abeeDailyFact{fact})
	fact.Reference = "REQ-999"
	bad := dailyFactsReply([]abeeDailyFact{fact})
	for _, second := range []string{clean, bad} {
		f := &ordinaryDailyAskerFake{replies: []string{bad, second}, snapshot: []map[string]any{{"type": "ai"}}}
		got, err := GenerateAbeeDailyOrdinarySummary(context.Background(), f, input)
		if f.calls != 2 || !strings.Contains(f.input.Prompt, "object_reference_unverified") || (err == nil) != (second == clean) {
			t.Fatalf("invalid correction decision: calls=%d err=%v", f.calls, err)
		}
		if err == nil && (len(got.Items) != 1 || strings.Contains(got.CardBody, "REQ-999")) {
			t.Fatal("ungrounded reference survived correction")
		}
	}
}
