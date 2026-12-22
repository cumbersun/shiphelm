package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// Historical omission keys and confirmed tombstones are metadata witnesses, not
// permission to publish missing or withdrawn message content.
func TestDailyEditorOmissionMetadataDoesNotBlockHealthyPublication(t *testing.T) {
	for _, kind := range []string{"previous", "unknown_previous", "tombstone", "unknown_tombstone", "foreign_tombstone", "future_tombstone", "tombstone_as_fact"} {
		t.Run(kind, func(t *testing.T) {
			in := dailyEditorInput()
			in.PreviousItems = []AbeeDailySummaryItem{{Key: "old", Title: "已发事项", Summary: "之前已交接", SourceMessageIDs: []string{"om_old"}}}
			tomb := todoEvidenceMessage("om_tomb", "撤回占位")
			tomb.ChatID = in.ChatID
			tomb.Deleted = true
			tomb.CreateTime = fmt.Sprint(in.WindowStart.Add(1).UnixMilli())
			in.Messages = append(in.Messages, tomb)
			issue := AbeeDailyReviewIssue{Code: "skip_published_todo", Keys: []string{"old"}, SourceMessageIDs: []string{}, Reason: "既有已发结论无变化，不重复。"}
			switch kind {
			case "unknown_previous":
				issue.Keys = []string{"invented"}
			case "tombstone", "unknown_tombstone", "foreign_tombstone", "future_tombstone", "tombstone_as_fact":
				issue = AbeeDailyReviewIssue{Code: "omit_recalled", SourceMessageIDs: []string{"om_tomb"}, Reason: "已确认撤回占位不入正文。"}
				if kind == "unknown_tombstone" {
					issue.SourceMessageIDs = []string{"om_foreign"}
				}
				if kind == "foreign_tombstone" {
					in.Messages[len(in.Messages)-1].ChatID = "oc_other"
				}
				if kind == "future_tombstone" {
					in.Messages[len(in.Messages)-1].CreateTime = fmt.Sprint(in.WindowEnd.UnixMilli())
				}
			}
			draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			var receipt map[string]any
			json.Unmarshal([]byte(dailySourceRewriteFixture("仅iOS仍需验收。")), &receipt)
			receipt["issues"] = []AbeeDailyReviewIssue{issue}
			if kind == "tombstone_as_fact" {
				f := dailyFact("a", "todo", "撤回内容不可作为事实")
				f.SourceMessageIDs = []string{"om_tomb"}
				f.SyncedMessageID = "om_tomb"
				receipt["facts"] = []abeeDailyFact{f}
			}
			raw, _ := json.Marshal(receipt)
			fake := &dailyEditorRepairFake{replies: []string{string(raw), string(raw)}}
			got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
			if err != nil {
				t.Fatal(err)
			}
			want := kind == "previous" || kind == "tombstone"
			if got.Review == nil || (got.Review.Status == "revise") != want {
				t.Fatalf("allowed=%v review=%+v", want, got.Review)
			}
			if want && (len(fake.inputs) != 1 || len(got.displayFacts) != 1 || got.displayFacts[0].SourceMessageIDs[0] != "om_sync") {
				t.Fatal("metadata changed publication provenance or repeated model")
			}
		})
	}
}
