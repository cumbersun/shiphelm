package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestDailyEditorIssueEvidenceCorrectionExplainsExactFailure(t *testing.T) {
	in := dailyEditorInput()
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, issue, want string }{
		{"missing_code", `{"keys":["a"],"source_message_ids":["om_sync"],"reason":"精简"}`, "code"},
		{"missing_reason", `{"code":"shorten","keys":["a"],"source_message_ids":["om_sync"]}`, "reason"},
		{"missing_sources", `{"code":"shorten","keys":["a"],"source_message_ids":[],"reason":"精简"}`, "source_message_ids"},
		{"unknown_source", `{"code":"shorten","keys":["a"],"source_message_ids":["om_foreign"],"reason":"精简"}`, "om_foreign"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := `{"verdict":"revise","decision":"publish","markdown":"","issues":[` + tc.issue + `],"facts":[]}`
			f := &dailyEditorRepairFake{replies: []string{bad, dailySourceRewriteFixture("仅iOS仍需验收。")}}
			got, err := reviewAbeeDailyPass(context.Background(), f, in, draft, "edit", 2)
			if err != nil || got.Review == nil || got.Review.Status != "revise" || len(f.inputs) != 2 {
				t.Fatalf("correction failed: review=%+v err=%v calls=%d", got.Review, err, len(f.inputs))
			}
			var rejected map[string]string
			if err := json.Unmarshal([]byte(strings.SplitN(f.inputs[1].Prompt, "REJECTED_RECEIPT=", 2)[1]), &rejected); err != nil {
				t.Fatal(err)
			}
			if rejected["failure_stage"] != "issue_evidence" || !strings.Contains(rejected["failure_reason"], tc.want) || !strings.Contains(rejected["failure_reason"], "issues[0]") {
				t.Fatalf("repair lacks exact invalid issue diagnostic: %+v", rejected)
			}
			stillInvalid := &dailyEditorRepairFake{replies: []string{bad, bad}}
			blocked, err := reviewAbeeDailyPass(context.Background(), stillInvalid, in, draft, "edit", 2)
			if err != nil || blocked.Review == nil || blocked.Review.Status != "unavailable" || blocked.Review.Attempts != 2 || len(stillInvalid.inputs) != 2 || blocked.CardBody != draft.CardBody {
				t.Fatalf("invalid issue bypassed bounded review: report=%+v err=%v", blocked.Review, err)
			}
		})
	}
}
