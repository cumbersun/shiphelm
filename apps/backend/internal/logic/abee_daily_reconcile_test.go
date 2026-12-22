package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strconv"
	"strings"
	"testing"
	"time"
)

type dailyReceiptStoreFake struct {
	receipt     repo.AbeeDailyUnknownReceipt
	confirmed   string
	confirmedAt time.Time
}

func (s *dailyReceiptStoreFake) LoadUnknown(context.Context, string, string, string, string) (repo.AbeeDailyUnknownReceipt, error) {
	return s.receipt, nil
}
func (s *dailyReceiptStoreFake) ConfirmUnknown(_ context.Context, r repo.AbeeDailyUnknownReceipt, id string, sentAt time.Time) error {
	s.confirmed = id
	s.confirmedAt = sentAt
	return nil
}

type dailyReceiptReaderFake struct {
	messages []larkopenapi.ChatMessage
	err      error
}

func (r *dailyReceiptReaderFake) ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error) {
	return r.messages, r.err
}

func TestDailyUnknownPositiveReconciliation(t *testing.T) {
	at := time.Now().Add(-3 * time.Minute).Truncate(time.Second)
	content := `{"config":{"wide_screen_mode":true},"header":{"title":{"tag":"plain_text","content":"讨论总结 · 07:00–07:10"},"template":"blue"},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"· **排期**：周五17点验收。 [07:03](https://example.test/source)"}}]}`
	remote := `{"title":"讨论总结 · 07:00–07:10","elements":[[{"tag":"text","text":"· "},{"tag":"text","text":"排期"},{"tag":"text","text":"：周五17点验收。 "},{"tag":"a","href":"https://example.test/source","text":"07:03"}]]}`
	for _, name := range []string{"exact", "missing", "wrong_app", "wrong_chat", "changed_text", "changed_link", "duplicate", "edited", "deleted", "outside_time", "read_error", "unsupported", "same_title_unsupported", "no_sources", "too_early", "unsettled"} {
		t.Run(name, func(t *testing.T) {
			s := &dailyReceiptStoreFake{receipt: repo.AbeeDailyUnknownReceipt{JobID: "job", Environment: "test", AppID: "app", ChatID: "chat", Content: content, AttemptedAt: at}}
			m := larkopenapi.ChatMessage{MessageID: "om_found", ChatID: "chat", MsgType: "interactive", CreateTime: strconv.FormatInt(at.Add(time.Second).UnixMilli(), 10)}
			m.Sender.ID = "app"
			m.Sender.SenderType = "app"
			m.Body.Content = remote
			r := &dailyReceiptReaderFake{messages: []larkopenapi.ChatMessage{m}}
			switch name {
			case "missing":
				r.messages = nil
			case "wrong_app":
				r.messages[0].Sender.ID = "other"
			case "wrong_chat":
				r.messages[0].ChatID = "other"
			case "changed_text":
				r.messages[0].Body.Content = strings.Replace(remote, "周五17点", "周六18点", 1)
			case "changed_link":
				r.messages[0].Body.Content = strings.Replace(remote, "/source", "/other", 1)
			case "duplicate":
				m.MessageID = "om_second"
				r.messages = append(r.messages, m)
			case "edited":
				r.messages[0].Updated = true
			case "deleted":
				r.messages[0].Deleted = true
			case "outside_time":
				r.messages[0].CreateTime = strconv.FormatInt(at.Add(-time.Minute).UnixMilli(), 10)
			case "read_error":
				r.err = errors.New("partial page or forbidden")
			case "same_title_unsupported":
				r.messages = append(r.messages, m)
				r.messages[1].MessageID = "om_unsupported"
				r.messages[1].Body.Content = strings.Replace(remote, `"tag":"a"`, `"tag":"button"`, 1)
			case "no_sources":
				s.receipt.Content = strings.Replace(content, " [07:03](https://example.test/source)", "", 1)
			case "unsettled":
				s.receipt.AttemptedAt = time.Now().Add(-time.Second)
			case "too_early":
				s.receipt.AttemptedAt = at.Add(800 * time.Millisecond)
				r.messages[0].CreateTime = strconv.FormatInt(at.Add(200*time.Millisecond).UnixMilli(), 10)
			case "unsupported":
				s.receipt.Content = `{"header":{"title":{"tag":"plain_text","content":"x"}},"elements":[{"tag":"img","img_key":"x"}]}`
			}
			id, e := ReconcileAbeeDailyUnknown(context.Background(), s, r, "job", "test", "app", "chat")
			if name == "exact" {
				if e != nil || id != "om_found" || s.confirmed != id || !s.confirmedAt.Equal(at.Add(time.Second)) {
					t.Fatalf("positive receipt not recovered: %q %v", id, e)
				}
			} else if e == nil || id != "" || s.confirmed != "" {
				t.Fatalf("unsafe confirmation %s: %q %v", name, id, e)
			}
		})
	}
}

func TestDailyUnknownMentionIdentityReconciliation(t *testing.T) {
	const userID = "ou_11111111111111111111111111111111"
	content := `{"config":{"wide_screen_mode":true},"header":{"title":{"tag":"plain_text","content":"讨论总结"},"template":"blue"},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"负责人<at id=\"ou_11111111111111111111111111111111\">Rina-Codrive-QC-RDJ</at>确认。 [来源](https://example.test/source)"}}]}`
	remote := `{"title":"讨论总结","elements":[[{"tag":"text","text":"负责人"},{"tag":"at","user_id":"@_user_1","user_name":"rina-QC"},{"tag":"text","text":"确认。 "},{"tag":"a","href":"https://example.test/source","text":"来源"}]]}`
	meta := json.RawMessage(`{"id":"` + userID + `","id_type":"open_id","key":"@_user_1","name":"rina-QC","tenant_key":"tenant"}`)
	for _, name := range []string{"exact_identity_renamed_display", "empty_frozen_label", "empty_label_wrong_identity", "empty_label_missing_metadata", "changed_identity", "missing_metadata", "caption_mismatch", "duplicate_key", "unresolved_placeholder", "unsupported_metadata", "frozen_extra_attribute"} {
		t.Run(name, func(t *testing.T) {
			at := time.Now().Add(-3 * time.Minute).Truncate(time.Second)
			s := &dailyReceiptStoreFake{receipt: repo.AbeeDailyUnknownReceipt{JobID: "job", Environment: "test", AppID: "app", ChatID: "chat", Content: content, AttemptedAt: at}}
			m := larkopenapi.ChatMessage{MessageID: "om_found", ChatID: "chat", MsgType: "interactive", CreateTime: strconv.FormatInt(at.Add(time.Second).UnixMilli(), 10)}
			m.Sender.ID = "app"
			m.Sender.SenderType = "app"
			m.Body.Content = remote
			m.Mentions = []json.RawMessage{meta}
			if strings.HasPrefix(name, "empty_") {
				s.receipt.Content = strings.Replace(content, "Rina-Codrive-QC-RDJ</at>", "</at>", 1)
			}
			switch name {
			case "changed_identity", "empty_label_wrong_identity":
				m.Mentions[0] = json.RawMessage(strings.ReplaceAll(string(meta), userID, "ou_22222222222222222222222222222222"))
			case "missing_metadata", "empty_label_missing_metadata":
				m.Mentions = nil
			case "caption_mismatch":
				m.Body.Content = strings.ReplaceAll(remote, "rina-QC", "other")
			case "duplicate_key":
				m.Mentions = append(m.Mentions, meta)
			case "unresolved_placeholder":
				m.Body.Content = strings.ReplaceAll(remote, "@_user_1", "@_user_2")
			case "unsupported_metadata":
				m.Mentions[0] = json.RawMessage(strings.ReplaceAll(string(meta), `"id_type":"open_id"`, `"id_type":"user_id"`))
			case "frozen_extra_attribute":
				s.receipt.Content = strings.ReplaceAll(content, `<at id=`, `<at style=\"unsafe\" id=`)
			}
			id, e := ReconcileAbeeDailyUnknown(context.Background(), s, &dailyReceiptReaderFake{messages: []larkopenapi.ChatMessage{m}}, "job", "test", "app", "chat")
			if name == "exact_identity_renamed_display" || name == "empty_frozen_label" {
				if e != nil || id != "om_found" || s.confirmed != id {
					t.Fatalf("valid canonical mention rejected: %s %v", id, e)
				}
			} else if e == nil || s.confirmed != "" {
				t.Fatal("unverified mention confirmed")
			}
		})
	}
}
