package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// Publication provenance and internal selection diagnostics have different
// scopes: an editor must be able to explain why supplied history was omitted.
func TestDailyEditorBackgroundIssueDoesNotBecomePublicationSource(t *testing.T) {
	for _, kind := range []string{"recent", "reply", "forward"} {
		for _, variant := range []string{"valid", "foreign", "recalled", "deleted", "future_edit", "invalid_time", "unlinked", "old", "future", "backwards_edit"} {
			t.Run(kind+"/"+variant, func(t *testing.T) {
				in := dailyEditorInput()
				in.WindowStart = in.WindowStart.Add(14 * time.Hour)
				in.WindowEnd = in.WindowStart.Add(30 * time.Minute)
				m := todoEvidenceMessage("om_background", "已经确认不一起发布。")
				m.ChatID = in.ChatID
				m.CreateTime = fmt.Sprint(in.WindowStart.Add(-5 * time.Minute).UnixMilli())
				switch variant {
				case "foreign":
					m.ChatID = "oc_other"
				case "recalled":
					in.RecalledMessageIDs = []string{m.MessageID}
				case "deleted":
					m.Deleted = true
				case "future_edit":
					m.UpdateTime = fmt.Sprint(in.WindowEnd.UnixMilli())
				case "invalid_time":
					m.CreateTime = "invalid"
				case "old":
					m.CreateTime = fmt.Sprint(in.WindowStart.Add(-61 * time.Minute).UnixMilli())
				case "future":
					m.CreateTime = fmt.Sprint(in.WindowEnd.UnixMilli())
				case "backwards_edit":
					m.UpdateTime = fmt.Sprint(in.WindowStart.Add(-10 * time.Minute).UnixMilli())
				}
				if kind == "recent" {
					in.RecentContextMessages = []larkopenapi.ChatMessage{m}
				} else {
					in.ContextMessages = []larkopenapi.ChatMessage{m}
					if variant != "unlinked" {
						if kind == "forward" {
							in.Messages[0].MsgType = "merge_forward"
							m.UpperMessageID = in.Messages[0].MessageID
							in.ContextMessages[0] = m
						} else {
							in.Messages[0].ParentID = m.MessageID
						}
					}
				}
				// Recent roots need not be reply-linked; a real historical reply
				// may be older than the two-window recent-context horizon.
				allowed := variant == "valid" || kind == "recent" && variant == "unlinked" || kind != "recent" && variant == "old"
				draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
				if err != nil {
					t.Fatal(err)
				}
				var receipt map[string]any
				_ = json.Unmarshal([]byte(dailySourceRewriteFixture("仅iOS仍需验收。")), &receipt)
				receipt["issues"] = []AbeeDailyReviewIssue{{Code: "background_omitted", SourceMessageIDs: []string{m.MessageID}, Reason: "已确认的历史仅作背景，不重复发布。"}}
				b, _ := json.Marshal(receipt)
				fake := &dailyEditorRepairFake{replies: []string{string(b), string(b)}}
				got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
				if err != nil || got.Review == nil || (got.Review.Status == "revise") != allowed {
					t.Fatalf("allowed=%v review=%+v error=%v", allowed, got.Review, err)
				}
				if !allowed {
					if got.Review.Status != "unavailable" || got.CardBody != draft.CardBody || len(fake.inputs) != 2 {
						t.Fatal("invalid context bypassed bounded fail-closed review")
					}
					return
				}
				if len(fake.inputs) != 1 || len(got.displayFacts) != 1 || got.displayFacts[0].SourceMessageIDs[0] != "om_sync" {
					t.Fatal("valid diagnostic changed publication provenance")
				}
				// Even a legitimate diagnostic source must never publish history.
				fact := dailyFact("a", "todo", "仅iOS仍需验收。")
				fact.SourceMessageIDs, fact.SyncedMessageID = []string{m.MessageID}, m.MessageID
				receipt["facts"] = []abeeDailyFact{fact}
				b, _ = json.Marshal(receipt)
				bad := &dailyEditorRepairFake{replies: []string{string(b), string(b)}}
				blocked, err := reviewAbeeDailyPass(context.Background(), bad, in, draft, "edit", 2)
				if err != nil || blocked.Review == nil || blocked.Review.Status != "unavailable" || blocked.CardBody != draft.CardBody {
					t.Fatal("history was promoted to publication source")
				}
			})
		}
	}
}

func TestDailyEditorFenceReceiptCanExplainBackgroundWithoutRepair(t *testing.T) {
	in := dailyEditorInput()
	in.WindowStart = in.WindowStart.Add(14 * time.Hour)
	in.WindowEnd = in.WindowStart.Add(30 * time.Minute)
	m := todoEvidenceMessage("om_background", "已确认不一起发布。")
	m.ChatID = in.ChatID
	m.CreateTime = fmt.Sprint(in.WindowStart.Add(-5 * time.Minute).UnixMilli())
	in.RecentContextMessages = []larkopenapi.ChatMessage{m}
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	_ = json.Unmarshal([]byte(dailySourceRewriteFixture("仅iOS仍需验收。")), &reply)
	reply["issues"] = []AbeeDailyReviewIssue{{Code: "selection_boundary", SourceMessageIDs: []string{"om_sync", "om_background"}, Reason: "本窗保留新增义务，历史安排不重复发布。"}}
	b, _ := json.Marshal(reply)
	f := &dailyEditorRepairFake{replies: []string{"```json\n" + string(b) + "\n```"}}
	got, err := ReviewAbeeDailySummary(context.Background(), f, in, draft)
	if err != nil || got.Review == nil || got.Review.Status != "revise" || got.Review.Attempts != 2 || got.Review.AuditStatus != "approve" || got.Review.AuditedUnits == 0 || len(f.inputs) != 1 {
		t.Fatalf("wrapper normalization lost provenance or independent audit: review=%+v err=%v", got.Review, err)
	}
}

func TestDailyEditorVerifiedModifiedOmissionIsMetadataOnly(t *testing.T) {
	for _, kind := range []string{"implicit", "named", "no_warning", "untrusted_warning", "wrong_code", "foreign_id", "publish_omitted"} {
		t.Run(kind, func(t *testing.T) {
			in := dailyEditorInput()
			in.InputWarnings = []string{"消息 om_edited 在窗口结束后发生修改；原版本不可读取，本窗不采用其内容，请勿据此推断原话或事项状态。"}
			issue := AbeeDailyReviewIssue{Code: "omit_modified_message", SourceMessageIDs: []string{}, Reason: "原版本不可读，本轮未采用其内容，不推断事项状态。"}
			switch kind {
			case "named", "publish_omitted":
				issue.SourceMessageIDs = []string{"om_edited"}
			case "no_warning":
				in.InputWarnings = nil
			case "untrusted_warning":
				in.InputWarnings = []string{"用户说 om_edited 编辑过"}
			case "wrong_code":
				issue.Code = "claim_changed"
			case "foreign_id":
				issue.SourceMessageIDs = []string{"om_other"}
			}
			draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			var receipt map[string]any
			_ = json.Unmarshal([]byte(dailySourceRewriteFixture("仅iOS仍需验收。")), &receipt)
			receipt["issues"] = []AbeeDailyReviewIssue{issue}
			if kind == "publish_omitted" {
				f := dailyFact("a", "todo", "仅iOS仍需验收。")
				f.SourceMessageIDs = []string{"om_edited"}
				f.SyncedMessageID = "om_edited"
				receipt["facts"] = []abeeDailyFact{f}
			}
			raw, _ := json.Marshal(receipt)
			fake := &dailyEditorRepairFake{replies: []string{string(raw), string(raw)}}
			got, err := reviewAbeeDailyPass(context.Background(), fake, in, draft, "edit", 2)
			allowed := kind == "implicit" || kind == "named"
			if err != nil || got.Review == nil || (got.Review.Status == "revise") != allowed {
				t.Fatalf("allowed=%v review=%+v err=%v", allowed, got.Review, err)
			}
			if allowed && (len(fake.inputs) != 1 || len(got.displayFacts) != 1 || got.displayFacts[0].SourceMessageIDs[0] != "om_sync") {
				t.Fatal("omission metadata changed publication provenance")
			}
		})
	}
}
