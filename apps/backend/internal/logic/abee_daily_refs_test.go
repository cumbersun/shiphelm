package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestExtractAbeeDailyAuthorRefsKeepsEachSourceAuthor(t *testing.T) {
	a := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 和 https://gate-codriver.gatexsecurity.com/project-space/bugs/b-1"}`)
	b := dailyRefMessage("om_b", "ou_b", `{"content":[[{"tag":"text","text":"BUG-3036、WI-22901"}]]}`)
	groups, err := ExtractAbeeDailyAuthorRefs([]larkopenapi.ChatMessage{a, b})
	if err != nil || len(groups) != 2 || groups[0].AuthorLarkID != "ou_a" || groups[1].AuthorLarkID != "ou_b" {
		t.Fatalf("groups=%+v err=%v", groups, err)
	}
	if len(groups[0].References) != 2 || len(groups[1].References) != 2 {
		t.Fatalf("references not extracted: %+v", groups)
	}
	for _, group := range groups {
		if err := validateAbeeDailyVerifyInput(group); err != nil {
			t.Fatalf("invalid author partition: %v", err)
		}
	}
}

func TestExtractAbeeDailyAuthorRefsAcceptsPlainTextBody(t *testing.T) {
	plain := dailyRefMessage("om_plain", "ou_a", "Message from Lark: REQ-5237")
	structured := dailyRefMessage("om_structured", "ou_b", `{"text":"BUG-3036"}`)
	groups, err := ExtractAbeeDailyAuthorRefs([]larkopenapi.ChatMessage{plain, structured})
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups=%+v err=%v", groups, err)
	}
	if groups[0].AuthorLarkID != "ou_a" || len(groups[0].References) != 1 || groups[0].References[0].Reference != "REQ-5237" {
		t.Fatalf("plain text reference not attributed to source author: %+v", groups[0])
	}
	if groups[1].AuthorLarkID != "ou_b" || len(groups[1].References) != 1 || groups[1].References[0].Reference != "BUG-3036" {
		t.Fatalf("structured reference lost: %+v", groups[1])
	}
}

func TestExtractAbeeDailyAuthorRefsSkipsDeletedBotsAndGenericLists(t *testing.T) {
	deleted := dailyRefMessage("om_deleted", "ou_a", `{"text":"REQ-1"}`)
	deleted.Deleted = true
	bot := dailyRefMessage("om_bot", "cli_app", `{"text":"BUG-2"}`)
	bot.Sender.SenderType = "app"
	list := dailyRefMessage("om_list", "ou_a", `{"text":"https://gate-codriver.gatexsecurity.com/project-space/requirements-v2?spaceId=s1"}`)
	groups, err := ExtractAbeeDailyAuthorRefs([]larkopenapi.ChatMessage{deleted, bot, list})
	if err != nil || len(groups) != 0 {
		t.Fatalf("groups=%+v err=%v", groups, err)
	}
}

func TestExtractAbeeDailyAuthorRefsFailsClosedForUnknownAuthor(t *testing.T) {
	message := dailyRefMessage("om", "", `{"text":"REQ-5237"}`)
	if _, err := ExtractAbeeDailyAuthorRefs([]larkopenapi.ChatMessage{message}); err == nil {
		t.Fatal("explicit reference with no author accepted")
	}
}

func TestExtractAbeeDailyAuthorRefsDeduplicatesAndBoundsInput(t *testing.T) {
	message := dailyRefMessage("om", "ou_a", `{"text":"REQ-5, req-5, REQ-5"}`)
	groups, err := ExtractAbeeDailyAuthorRefs([]larkopenapi.ChatMessage{message, message})
	if err != nil || len(groups) != 1 || len(groups[0].References) != 1 || groups[0].References[0].Reference != "REQ-5" {
		t.Fatalf("groups=%+v err=%v", groups, err)
	}
	message.Body.Content = `{"text":"` + strings.Repeat("x", 65537) + ` REQ-5"}`
	if _, err := ExtractAbeeDailyAuthorRefs([]larkopenapi.ChatMessage{message}); err == nil {
		t.Fatal("oversized source accepted")
	}
}

func dailyRefMessage(messageID, authorID, content string) larkopenapi.ChatMessage {
	message := larkopenapi.ChatMessage{MessageID: messageID, MsgType: "text"}
	message.Sender.ID, message.Sender.SenderType = authorID, "user"
	message.Body.Content = content
	return message
}
