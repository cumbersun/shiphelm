package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func TestDailySourceEditorWithholdsDraftProseButKeepsSourceAndAnchors(t *testing.T) {
	in := dailyEditorInput()
	in.CallerSessionToken = "private-not-in-prompt"
	in.trustedObjectOrigin = "https://codrive.example"
	in.UserDisplayNames = map[string]string{"ou_person": "Zoe-QC-WEB3"}
	in.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-7266", URL: "https://codrive.example/project-space/requirements/verified"}}
	f := dailyFact("a", "todo", "旧稿独有的冗余过程，不应给编辑照收。")
	f.Reference = "REQ-7266"
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	agent := &dailyEditorFake{reply: `{"verdict":"revise","decision":"publish","markdown":"","issues":[{"code":"source_selection","keys":["a"],"source_message_ids":["om_sync"],"reason":"依据原始消息交接未完验收"}],"facts":[{"key":"a","category":"todo","title":"iOS验收","conclusion":"仅iOS仍需验收。","reference":"REQ-7266","source_message_ids":["om_sync"],"synced_message_id":"om_sync"}]}`}
	got, err := ReviewAbeeDailySummary(context.Background(), agent, in, draft)
	if err != nil || got.Review == nil || got.Review.Status == "unavailable" {
		t.Fatalf("rewrite failed: %v %+v", err, got.Review)
	}
	var payload struct {
		Evidence map[string]any `json:"evidence"`
		Anchors  []struct {
			Key       string   `json:"key"`
			Reference string   `json:"reference"`
			SourceIDs []string `json:"source_message_ids"`
		} `json:"source_anchors"`
	}
	prompt := agent.input.Prompt
	if strings.Contains(prompt, "旧稿独有") || strings.Contains(prompt, `"candidate_facts":`) || strings.Contains(prompt, "private-not-in-prompt") {
		t.Fatal("source edit leaks prior draft prose or caller token")
	}
	if !strings.Contains(prompt, "行情范围") || !strings.Contains(prompt, "Zoe-QC-WEB3") {
		t.Fatal("source or reliable identity removed")
	}
	if err = json.NewDecoder(strings.NewReader(strings.SplitN(prompt, "EVIDENCE_AND_DRAFT=", 2)[1])).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Anchors) != 1 || payload.Anchors[0].Key != "a" || payload.Anchors[0].Reference != "REQ-7266" || len(payload.Anchors[0].SourceIDs) != 1 {
		t.Fatal("stable source/object anchors lost")
	}
}

func TestDailySourceEditorBlindApproveCannotPassWithoutFreshFacts(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	agent := &dailyEditorFake{reply: `{"verdict":"approve","issues":[]}`}
	got, err := ReviewAbeeDailySummary(context.Background(), agent, in, draft)
	if err != nil || got.Review == nil || got.Review.Status != "unavailable" || got.CardBody != draft.CardBody || agent.calls != 2 {
		t.Fatalf("unseen draft falsely approved: %v %+v calls=%d", err, got.Review, agent.calls)
	}
}

type dailySourceAuditCapture struct{ inputs []larkabee.AskInput }

func (f *dailySourceAuditCapture) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.inputs = append(f.inputs, in)
	reply := `{"verdict":"revise","decision":"publish","markdown":"","issues":[{"code":"source_selection","keys":["a"],"source_message_ids":["om_sync"],"reason":"仅保留未完验收"}],"facts":[{"key":"a","category":"todo","title":"iOS验收","conclusion":"仅iOS仍需验收。","source_message_ids":["om_sync"],"synced_message_id":"om_sync"}]}`
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		reply = dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`)
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}
func TestDailySourceEditorFinalAuditKeepsRewrittenFactsAndCoverage(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "stage_result", "旧稿闭环事项。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailySourceAuditCapture{}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || len(f.inputs) != 2 || got.Review == nil || got.Review.Status != "revise" {
		t.Fatalf("audit not retained: %v %+v", err, got.Review)
	}
	audit := f.inputs[1].Prompt
	if !strings.Contains(audit, `"candidate_facts":`) || !strings.Contains(audit, "仅iOS仍需验收") || !strings.Contains(audit, "AUDIT_UNITS=") || !strings.Contains(audit, "AUDIT_CLAIMS=") || strings.Contains(audit, "旧稿闭环事项") {
		t.Fatal("final audit does not verify source-grounded rewritten facts")
	}
}

type dailySourceApproveShapeCapture struct{ inputs []larkabee.AskInput }

func (f *dailySourceApproveShapeCapture) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.inputs = append(f.inputs, in)
	reply := dailySourceRewriteFixture("仅iOS仍需验收。")
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		reply = `{"verdict":"approve","issues":[]}`
		if len(f.inputs) == 2 {
			reply = `{"verdict":"approve","issues":[],"decision":"publish","markdown":"","facts":[]}`
		}
		reply = dailyAuditReceiptForTest(in, reply)
	}
	return reply, []map[string]any{{"type": "ai", "content": reply}}, nil
}

func TestDailySourceEditorAuditRepairExplainsInvalidApproveShape(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailySourceApproveShapeCapture{}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || got.Review == nil || got.Review.Status == "unavailable" || len(f.inputs) != 3 {
		t.Fatalf("repair failed: %v %+v", err, got.Review)
	}
	if !strings.Contains(f.inputs[2].Prompt, "approve must omit decision, markdown and facts") {
		t.Fatal("repair loses the concrete approve shape rejection")
	}
}
