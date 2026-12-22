package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func TestAbeeJSONEnvelopeAtTodoAgentBoundary(t *testing.T) {
	e := todoPlanEvidence(t, "我来整理回归清单")
	x := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我来整理回归清单","action":"整理回归清单","decision":"create","assignee_kind":"absent"}]}`
	r := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我来整理回归清单","reason":"完整独立核对"}]}`
	for _, language := range []string{"json", "JSON", ""} {
		t.Run(language, func(t *testing.T) {
			extractor := &todoReviewSequence{replies: []string{"```" + language + "\r\n" + x + "\r\n```"}}
			reviewer := &todoReviewSequence{replies: []string{"```" + language + "\n" + r + "\n```"}}
			got, err := RunAbeeTodoAgents(context.Background(), extractor, reviewer, e)
			if err != nil || len(got.Accepted) != 1 || extractor.calls != 1 || reviewer.calls != 1 {
				t.Fatalf("valid JSON wrapper caused inference repair: accepted=%d calls=%d/%d err=%v", len(got.Accepted), extractor.calls, reviewer.calls, err)
			}
		})
	}
	for _, bad := range []string{
		"```json\n" + x + "\n```\n{}",
		"```json\n" + x + "\n{}\n```",
		"```json\n" + strings.Replace(x, `"assignee_kind":"absent"`, `"assignee_kind":"mention","assignee_ref":"@_user_999"`, 1) + "\n```",
	} {
		if _, err := ValidateAbeeTodoExtraction(e, []byte(bad)); err == nil {
			t.Fatal("wrapper bypassed trailing-data or identity validation")
		}
	}
}

type dailyWrappedEditorBoundary struct{ inner dailyFinalFactAuditFake }

func (f *dailyWrappedEditorBoundary) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	reply, snapshot, err := f.inner.AskWithSnapshot(ctx, in)
	return "```json\n" + reply + "\n```", snapshot, err
}

func TestAbeeJSONEnvelopePreservesIndependentDailyEditorAndAudit(t *testing.T) {
	in := dailyEditorInput()
	in.Messages[0].Body.Content = `{"text":"App原先按开关拦截，问题已修复，待回归；未说明具体改法。"}`
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "App已取消开关拦截，待回归。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &dailyWrappedEditorBoundary{}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || len(f.inner.inputs) != 2 || got.Review == nil || got.Review.AuditStatus != "revise" || got.Review.AuditedUnits == 0 || got.Review.AuditedClaims == 0 || strings.Contains(got.CardBody, "取消开关拦截") {
		t.Fatalf("wrapper caused extra inference or bypassed audit: calls=%d review=%+v err=%v", len(f.inner.inputs), got.Review, err)
	}
}

func TestAbeeJSONEnvelopeOrdinarySummaryStillRejectsExtraData(t *testing.T) {
	good := "```json\n{\"decision\":\"skip\",\"markdown\":\"\"}\n```"
	if got, err := decodeAbeeOrdinaryDecision(good); err != nil || got.Decision != "skip" {
		t.Fatalf("ordinary summary rejected valid JSON envelope: %+v %v", got, err)
	}
	for _, bad := range []string{good + "\n解释", "```json\n{\"decision\":\"skip\",\"invented\":true}\n```", "```json\n{}\n{}\n```"} {
		if _, err := decodeAbeeOrdinaryDecision(bad); err == nil {
			t.Fatal("ordinary summary envelope bypassed strict fields or EOF")
		}
	}
}
