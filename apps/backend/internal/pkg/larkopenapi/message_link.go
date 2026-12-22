package larkopenapi

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var larkMessagePosition = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

// TodoMessageSourceURL accepts only a Lark-provided message link or an exact
// chat/message position. A chat-only AppLink is never a source message link.
// The position form follows Lark CLI's message_app_link assembly and still
// needs a real-client click check in the target environment before rollout.
func TodoMessageSourceURL(message ChatMessage, chatID, appLinkHost string) (string, error) {
	if strings.TrimSpace(message.MessageID) == "" || strings.TrimSpace(chatID) == "" ||
		message.ChatID != chatID || message.Deleted ||
		(appLinkHost != "applink.feishu.cn" && appLinkHost != "applink.larksuite.com") {
		return "", fmt.Errorf("Lark TODO source link requires an exact live message and approved AppLink host")
	}
	if supplied := strings.TrimSpace(message.MessageAppLink); supplied != "" {
		link, err := url.Parse(supplied)
		if err != nil || link.Scheme != "https" || link.Host != appLinkHost || link.User != nil ||
			link.Path != "/client/chat/open" || link.Query().Get("openChatId") != chatID ||
			!validLarkMessagePosition(link.Query().Get("position")) {
			return "", fmt.Errorf("Lark message AppLink does not prove an exact source position")
		}
		return link.String(), nil
	}
	if message.ThreadID != "" {
		return "", fmt.Errorf("Lark thread source needs a verified message AppLink")
	}
	position := string(message.MessagePosition)
	if !validLarkMessagePosition(position) {
		return "", fmt.Errorf("Lark message response omitted an exact source position")
	}
	link := url.URL{Scheme: "https", Host: appLinkHost, Path: "/client/chat/open"}
	query := url.Values{}
	query.Set("openChatId", chatID)
	query.Set("position", position)
	link.RawQuery = query.Encode()
	return link.String(), nil
}

// TodoChatURL opens the group itself. Callers must say that it does not locate
// the source message.
func TodoChatURL(chatID, appLinkHost string) (string, error) {
	if !strings.HasPrefix(chatID, "oc_") || (appLinkHost != "applink.feishu.cn" && appLinkHost != "applink.larksuite.com") {
		return "", fmt.Errorf("Lark group link requires a group and an approved AppLink host")
	}
	return (&url.URL{Scheme: "https", Host: appLinkHost, Path: "/client/chat/open", RawQuery: url.Values{"openChatId": {chatID}}.Encode()}).String(), nil
}

func validLarkMessagePosition(position string) bool {
	if !larkMessagePosition.MatchString(position) {
		return false
	}
	for _, digit := range position {
		if digit >= '1' && digit <= '9' {
			return true
		}
	}
	return false
}
