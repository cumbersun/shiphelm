package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"strings"
	"testing"
)

type dailyEditorFake struct {
	reply string
	err   error
	input larkabee.AskInput
	calls int
}

func dailyEditorInput() AbeeDailySummaryInput {
	in := dailyFactsInput()
	in.Messages[0].Body.Content = `{"text":"行情范围：仅iOS仍需验收，修复已结束。"}`
	return in
}

// Positive protocol fixtures only. Coverage/quote rejection is tested with
// independent fixed receipts in abee_daily_audit_receipt_test.go.
func dailyAuditReceiptForTest(in larkabee.AskInput, reply string) string {
	if !strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		return reply
	}
	var units []abeeDailyAuditUnit
	var claims []abeeDailyAuditClaim
	_ = json.NewDecoder(strings.NewReader(strings.SplitN(in.Prompt, "AUDIT_UNITS=", 2)[1])).Decode(&units)
	_ = json.NewDecoder(strings.NewReader(strings.SplitN(in.Prompt, "AUDIT_CLAIMS=", 2)[1])).Decode(&claims)
	var payload struct {
		Facts []abeeDailyFact `json:"candidate_facts"`
	}
	_ = json.NewDecoder(strings.NewReader(strings.SplitN(in.Prompt, "EVIDENCE_AND_DRAFT=", 2)[1])).Decode(&payload)
	var result map[string]any
	_ = json.Unmarshal([]byte(reply), &result)
	final := payload.Facts
	if result["verdict"] == "revise" {
		raw, _ := json.Marshal(result["facts"])
		_ = json.Unmarshal(raw, &final)
	}
	if result["verdict"] == "skip" {
		final = nil
	}
	coverage := []map[string]any{}
	checks := []map[string]any{}
	for _, u := range units {
		keys := []string{}
		for _, f := range final {
			for _, id := range f.SourceMessageIDs {
				if id == u.SourceMessageID {
					keys = append(keys, f.Key)
					break
				}
			}
		}
		use := "closed"
		if len(keys) > 0 {
			use = "kept"
		}
		coverage = append(coverage, map[string]any{"unit_id": u.ID, "use": use, "fact_keys": keys})
	}
	for _, c := range claims {
		quote := ""
		for _, u := range units {
			if u.Text != "" {
				quote = u.Text
				break
			}
		}
		state := "supported"
		if result["verdict"] == "revise" {
			state = "corrected"
		}
		if result["verdict"] == "skip" {
			state = "removed"
		}
		checks = append(checks, map[string]any{"claim_id": c.ID, "verdict": state, "purpose": "active_action", "quote": quote})
	}
	result["audit_receipt"] = map[string]any{"coverage": coverage, "claims": checks}
	encoded, _ := json.Marshal(result)
	return string(encoded)
}

func (f *dailyEditorFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		return dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`), []map[string]any{{"type": "ai"}}, nil
	}
	f.calls++
	f.input = in
	return f.reply, []map[string]any{{"type": "ai", "content": f.reply}}, f.err
}
func dailySourceRewriteFixture(conclusion string) string {
	f := dailyFact("a", "todo", conclusion)
	b, _ := json.Marshal(map[string]any{"verdict": "revise", "decision": "publish", "markdown": "", "issues": []map[string]any{{"code": "source_rewrite", "keys": []string{"a"}, "source_message_ids": []string{"om_sync"}, "reason": "从完整原文交接当前事项"}}, "facts": []abeeDailyFact{f}})
	return string(b)
}

func TestDailyEditorRewritesWithSourcesAndPreservesWarnings(t *testing.T) {
	in := dailyEditorInput()
	in.CallerSessionToken = "never-export-this-secret"
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "stage_result", "修复已结束。"), dailyFact("b", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.InputWarnings = []string{"未读资料"}
	f := &dailyEditorFake{reply: `{"verdict":"revise","issues":[{"code":"terminal_without_impact","keys":["a"],"source_message_ids":["om_sync"],"reason":"修复已结束且无后续影响"}],"decision":"publish","markdown":"","facts":[{"key":"b","category":"todo","title":"验收","conclusion":"仅iOS仍需验收。","source_message_ids":["om_sync"],"synced_message_id":"om_sync"}]}`}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.displayFacts) != 1 || len(got.InputWarnings) != 1 || got.Review == nil || got.Review.Status != "revise" || !strings.Contains(f.input.Prompt, "修复已结束") || strings.Contains(f.input.Prompt, "never-export-this-secret") || f.input.SessionToken != "" || f.calls != 1 {
		t.Fatalf("invalid review: %#v", got)
	}
}
func TestDailyEditorFailureKeepsDraftAndInvalidSourcesRejected(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []*dailyEditorFake{{err: errors.New("unavailable")}, {reply: `{"verdict":"revise","issues":[{"code":"wrong_scope","keys":["a"],"source_message_ids":["om_sync"],"reason":"修正范围"}],"decision":"publish","markdown":"","facts":[{"key":"x","category":"todo","title":"伪造","conclusion":"扩大范围","source_message_ids":["om_fake"],"synced_message_id":"om_fake"}]}`}} {
		got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
		if err != nil || got.CardBody != draft.CardBody || got.Review == nil || got.Review.Status != "unavailable" || len(got.InputWarnings) == 0 {
			t.Fatalf("failed review erased valid draft: %#v %v", got, err)
		}
	}
}

func TestDailyDraftInvokesIndependentEditorAfterGeneration(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	in.LocalDate = "2026-10-21"
	in.Messages[0].MsgType = "text"
	in.Messages[0].Body.Content = `{"text":"已修复，无后续工作。"}`
	editor := &dailyEditorFake{reply: `{"verdict":"skip","decision":"skip","markdown":"","issues":[{"code":"terminal_without_impact","keys":["a"],"source_message_ids":["om_sync"],"reason":"原稿只含已解决且无后续事项"}]}`}
	in.reviewer = editor
	summary := &dailySummaryAskerFake{reply: dailyFactsReply([]abeeDailyFact{dailyFact("a", "stage_result", "已修复，无后续工作。")})}
	result, err := GenerateAbeeDailyDraft(context.Background(), nil, summary, nil, nil, in)
	if err != nil || editor.calls != 1 || result.Outcome != "no_change" || result.Review == nil || result.Review.Status != "skip" {
		t.Fatalf("editor not joined after generation: %#v %v", result, err)
	}
}

func TestDailyEditorAcceptsLocalEvidenceToolsWithoutBusinessAccess(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := dailyEditorTraceFake{}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || got.Review == nil || got.Review.Status != "revise" {
		t.Fatalf("authorized isolated local tool rejected: %#v %v", got, err)
	}
}

type dailyEditorTraceFake struct{}

func (dailyEditorTraceFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	reply := dailySourceRewriteFixture("仅iOS仍需验收。")
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		reply = dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`)
	}
	return reply, []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "local", "name": "bash"}}}, {"type": "tool", "tool_call_id": "local"}, {"type": "ai"}}, nil
}

func TestDailyEditorCannotDiscardValidDraftUsingRecalledEvidence(t *testing.T) {
	in := dailyEditorInput()
	old := in.Messages[0]
	old.MessageID = "om_recalled"
	in.Messages = append(in.Messages, old)
	in.RecalledMessageIDs = []string{"om_recalled"}
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailyEditorFake{reply: `{"verdict":"skip","decision":"skip","markdown":"","issues":[{"code":"resolved","keys":["a"],"source_message_ids":["om_recalled"],"reason":"使用已撤回消息判断完成"}]}`}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || got.CardBody != draft.CardBody || got.Review == nil || got.Review.Status != "unavailable" {
		t.Fatalf("invalid removal evidence erased draft: %#v %v", got, err)
	}
}

type dailyEditorRepairFake struct {
	replies []string
	inputs  []larkabee.AskInput
}

func (f *dailyEditorRepairFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		return dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`), []map[string]any{{"type": "ai"}}, nil
	}
	f.inputs = append(f.inputs, in)
	reply := f.replies[len(f.inputs)-1]
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyEditorRepairsProtocolOnceWithOriginalEvidence(t *testing.T) {
	in := dailyEditorInput()
	in.CallerSessionToken = "never-export-this-secret"
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	bad := `{"verdict":"approve","issues":[],"reference":null}</parameter>`
	for _, tc := range []struct{ second, status string }{{dailySourceRewriteFixture("仅iOS仍需验收。"), "revise"}, {bad, "unavailable"}} {
		f := &dailyEditorRepairFake{replies: []string{bad, tc.second}}
		got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
		if err != nil || got.Review == nil || got.Review.Status != tc.status || got.Review.Attempts != map[string]int{"revise": 3, "unavailable": 2}[tc.status] || len(f.inputs) != 2 || got.CardBody != draft.CardBody {
			t.Fatalf("invalid bounded protocol repair: calls=%d review=%+v err=%v", len(f.inputs), got.Review, err)
		}
		var rejected map[string]string
		if err := json.Unmarshal([]byte(strings.Split(f.inputs[1].Prompt, "REJECTED_RECEIPT=")[1]), &rejected); err != nil || rejected["rejected_reply"] != bad {
			t.Fatal("rejected receipt not preserved as data")
		}
		if !strings.Contains(f.inputs[1].Prompt, "EVIDENCE_AND_DRAFT=") || !strings.Contains(f.inputs[1].Prompt, "REJECTED_RECEIPT=") || strings.Contains(f.inputs[1].Prompt, "never-export-this-secret") || f.inputs[1].SessionToken != "" {
			t.Fatal("repair lost evidence or leaked identity")
		}
	}
}

func TestDailyEditorPresentsSourcesWithoutCandidateProse(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailyEditorFake{reply: `{"verdict":"approve","issues":[]}`}
	_, err = ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil {
		t.Fatal(err)
	}
	source, candidate := strings.Index(f.input.Prompt, `"messages":`), strings.Index(f.input.Prompt, `"candidate_facts":`)
	if source < 0 || candidate >= 0 || !strings.Contains(f.input.Prompt, `"source_anchors":`) {
		t.Fatal("editor must reconstruct from sources with provenance anchors only")
	}
}

type dailyFinalFactAuditFake struct {
	inputs    []larkabee.AskInput
	failAudit bool
}

func (f *dailyFinalFactAuditFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.inputs = append(f.inputs, in)
	reply := dailySourceRewriteFixture("App已取消开关拦截，待回归。")
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		if f.failAudit {
			return "", nil, errors.New("audit unavailable")
		}
		reply = `{"verdict":"revise","decision":"publish","markdown":"","issues":[{"code":"unsupported_implementation","keys":["a"],"source_message_ids":["om_sync"],"reason":"修复结果不能证明具体改法"}],"facts":[{"key":"a","category":"todo","title":"App回归","conclusion":"App问题已修复，待回归。","source_message_ids":["om_sync"],"synced_message_id":"om_sync"}]}`
	}
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		reply = dailyAuditReceiptForTest(in, reply)
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyFinalAuditChecksEditedClaimsWithoutUserIdentity(t *testing.T) {
	in := dailyEditorInput()
	in.CallerSessionToken = "never-export-this-secret"
	in.Messages[0].Body.Content = `{"text":"App原先按开关拦截，问题已修复，待回归；未说明具体改法。"}`
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "App已取消开关拦截，待回归。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, fail := range []bool{false, true} {
		f := &dailyFinalFactAuditFake{failAudit: fail}
		got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
		if err != nil || len(f.inputs) != 2 || got.Review == nil {
			t.Fatalf("final audit not joined: calls=%d report=%+v err=%v", len(f.inputs), got.Review, err)
		}
		if fail {
			if got.Review.Status != "unavailable" || got.CardBody != draft.CardBody || !strings.HasPrefix(got.Review.FailureStage, "factual_audit/") {
				t.Fatalf("audit failure erased edited card or falsely passed: %+v", got.Review)
			}
		} else if got.Review.Status != "revise" || strings.Contains(got.CardBody, "取消开关拦截") || !strings.Contains(got.CardBody, "待回归") {
			t.Fatalf("invented implementation survived: %s", got.CardBody)
		}
		for _, ask := range f.inputs {
			if ask.SessionToken != "" || strings.Contains(ask.Prompt, "never-export-this-secret") || !strings.HasPrefix(ask.UserID, "codrive-abee-daily-editor-") {
				t.Fatal("audit leaked human identity")
			}
		}
	}
}

type dailyReviewBudgetFake struct{ inputs []larkabee.AskInput }

func (f *dailyReviewBudgetFake) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.inputs = append(f.inputs, in)
	reply := `{"verdict":"approve","reference":null}`
	if len(f.inputs) == 2 {
		reply = dailySourceRewriteFixture("仅iOS仍需验收。")
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailyEditorAndFinalAuditShareCorrectionBudget(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailyReviewBudgetFake{}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || len(f.inputs) != 3 || got.Review == nil || got.Review.Status != "unavailable" || got.Review.Attempts != 3 || got.Review.EditorStatus != "revise" || got.Review.AuditStatus != "unavailable" || got.CardBody != draft.CardBody {
		t.Fatalf("unbounded or falsely successful two-stage correction: calls=%d report=%+v err=%v", len(f.inputs), got.Review, err)
	}
}

func TestDailyEditorCannotSilentlyDropRetainedObjectLink(t *testing.T) {
	in := dailyEditorInput()
	in.trustedObjectOrigin = "https://codrive.example"
	link := "https://codrive.example/project-space/requirements/verified"
	in.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-7266", URL: link}}
	fact := dailyFact("a", "todo", "仅iOS仍需验收。")
	fact.Reference = "REQ-7266"
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{fact}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailyEditorFake{reply: `{"verdict":"revise","issues":[{"code":"shorten","keys":["a"],"source_message_ids":["om_sync"],"reason":"精简表述"}],"decision":"publish","markdown":"","facts":[{"key":"a","category":"todo","title":"iOS验收","conclusion":"iOS待验收。","source_message_ids":["om_sync"],"synced_message_id":"om_sync"}]}`}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte("[]"), got)
	if err == nil {
		pub.CardContent, err = composeAbeeDailyFactsCard(pub.CardContent, pub.DisplayFacts, nil, nil, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pub.CardContent), link) {
		t.Fatalf("editor silently dropped a retained object's verified link: review=%+v card=%s", got.Review, pub.CardContent)
	}
	if got.Review == nil || got.Review.Status != "unavailable" || f.calls != 2 {
		t.Fatalf("lost link must trigger bounded correction and preserve fallback: calls=%d review=%+v", f.calls, got.Review)
	}
	f = &dailyEditorFake{reply: strings.Replace(f.reply, `"key":"a","category"`, `"key":"a","reference":"REQ-7266","category"`, 1)}
	got, err = ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || got.Review == nil || got.Review.Status != "revise" || !strings.Contains(got.CardBody, link) || f.calls != 1 {
		t.Fatalf("valid linked edit rejected: review=%+v err=%v", got.Review, err)
	}
	auditCalls := 0
	audit := dailyDeliveryAskerFunc(func(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
		auditCalls++
		reply := f.reply
		if strings.Contains(input.Prompt, "review_mode=factual_final_audit") {
			reply = strings.Replace(f.reply, `"reference":"REQ-7266",`, "", 1)
			reply = dailyAuditReceiptForTest(input, reply)
		}
		return reply, []map[string]any{{"type": "ai"}}, nil
	})
	got, err = ReviewAbeeDailySummary(context.Background(), audit, in, draft)
	if err != nil || got.Review == nil || got.Review.Status != "unavailable" || auditCalls != 3 || !strings.Contains(got.CardBody, link) {
		t.Fatalf("final audit lost link or bypassed bounded fallback: calls=%d report=%+v err=%v", auditCalls, got.Review, err)
	}

}
