package larkopenapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTodoMessageSourceURLRequiresExactPosition(t *testing.T) {
	var message ChatMessage
	if err := json.Unmarshal([]byte(`{"message_id":"om_one","chat_id":"oc_group","message_position":12.5}`), &message); err != nil {
		t.Fatal(err)
	}
	link, err := TodoMessageSourceURL(message, "oc_group", "applink.feishu.cn")
	if err != nil || link != "https://applink.feishu.cn/client/chat/open?openChatId=oc_group&position=12.5" {
		t.Fatalf("position link=%q err=%v", link, err)
	}
	message.MessagePosition = ""
	if _, err := TodoMessageSourceURL(message, "oc_group", "applink.feishu.cn"); err == nil {
		t.Fatal("chat-only URL was accepted")
	}
	message.MessageAppLink = "https://applink.feishu.cn/client/chat/open?openChatId=oc_group"
	if _, err := TodoMessageSourceURL(message, "oc_group", "applink.feishu.cn"); err == nil {
		t.Fatal("API-provided chat-only URL was accepted")
	}
	message.MessageAppLink += "&position=12.5"
	if link, err := TodoMessageSourceURL(message, "oc_group", "applink.feishu.cn"); err != nil || !strings.Contains(link, "position=12.5") {
		t.Fatalf("API-provided exact URL=%q err=%v", link, err)
	}
	message.MessageAppLink = ""
	message.MessagePosition = "12.5"
	message.ThreadID = "omt_thread"
	if _, err := TodoMessageSourceURL(message, "oc_group", "applink.feishu.cn"); err == nil {
		t.Fatal("thread position was guessed as a normal chat link")
	}
	message.ThreadID = ""
	message.MessageAppLink = "https://applink.feishu.cn/client/chat/open?openChatId=oc_group&position=12.5"
	for name, mutate := range map[string]func(*ChatMessage){
		"recalled":   func(m *ChatMessage) { m.Deleted = true },
		"other_chat": func(m *ChatMessage) { m.ChatID = "oc_other" },
		"wrong_host": func(m *ChatMessage) {
			m.MessageAppLink = "https://example.com/client/chat/open?openChatId=oc_group&position=12.5"
		},
		"wrong_anchor": func(m *ChatMessage) {
			m.MessageAppLink = "https://applink.feishu.cn/client/chat/open?openChatId=oc_other&position=12.5"
		},
		"thread_only": func(m *ChatMessage) {
			m.MessageAppLink = "https://applink.feishu.cn/client/thread/open?openchatid=oc_group&thread_position=12.5"
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := message
			mutate(&changed)
			if _, err := TodoMessageSourceURL(changed, "oc_group", "applink.feishu.cn"); err == nil {
				t.Fatal("unverified or wrong source URL accepted")
			}
		})
	}
}
