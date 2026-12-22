package logic

import (
	"context"
	"strings"
	"testing"
)

// An initial skip with incomplete material is not a reviewed empty window.
// Source-first editing must still inspect the readable evidence and final audit
// must check anything it elects to publish. Missing material remains explicit.
func TestDailyIncompleteCandidateStillReceivesIndependentSourceReview(t *testing.T) {
	for _, name := range []string{"recover_readable_fact", "still_incomplete", "unverified_source"} {
		t.Run(name, func(t *testing.T) {
			in := dailyEditorInput()
			in.GroupScope = "unbound"
			in.Environment = "test"
			in.LocalDate = "2026-10-21"
			in.Messages[0].MsgType = "text"
			in.InputWarnings = []string{"本轮附件尚未完整取得"}
			summary := &ordinaryDailyAskerFake{reply: `{"decision":"skip","markdown":""}`, snapshot: []map[string]any{{"type": "ai"}}}
			reply := dailySourceRewriteFixture("仅iOS仍需验收。")
			if name == "still_incomplete" {
				reply = `{"verdict":"skip","decision":"skip","markdown":"","issues":[{"code":"no_action","source_message_ids":["om_sync"],"reason":"已读证据无新行动，未读资料不能猜测"}]}`
			}
			if name == "unverified_source" {
				reply = strings.ReplaceAll(reply, "om_sync", "om_unseen")
			}
			editor := &dailyEditorFake{reply: reply}
			in.reviewer = editor
			got, err := GenerateAbeeDailyDraft(context.Background(), nil, summary, nil, nil, in)
			if editor.calls == 0 {
				t.Fatalf("incomplete empty draft blocked source-first review: err=%v review=%+v", err, got.Review)
			}
			if name == "unverified_source" {
				if err == nil {
					t.Fatal("unverified editor facts published")
				}
				return
			}
			if err != nil || got.Review == nil || got.Review.Status == "unavailable" {
				t.Fatalf("source review failed: review=%+v err=%v", got.Review, err)
			}
			if len(got.InputWarnings) == 0 {
				t.Fatal("missing evidence warning erased")
			}
			if name == "recover_readable_fact" {
				if got.Outcome != "changes" || len(got.displayFacts) != 1 || got.Review.AuditStatus != "approve" || got.Review.AuditedUnits == 0 {
					t.Fatalf("readable fact did not cross final audit: %+v", got)
				}
			} else if got.Outcome != "incomplete" || len(got.displayFacts) != 0 {
				t.Fatalf("unknown material became quiet or fabricated facts: %+v", got)
			}
		})
	}
}
