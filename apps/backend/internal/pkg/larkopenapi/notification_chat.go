package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// CanNotifyChat verifies the sending bot's existing access to an internal group.
// It never joins a chat or changes permissions. Unknown metadata fails closed.
func (c *Client) CanNotifyChat(ctx context.Context, chatID string) (bool, error) {
	if !c.Ready() {
		return false, fmt.Errorf("Lark notification identity unavailable")
	}
	path := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/chats/" + url.PathEscape(chatID)
	var chat struct {
		Code int `json:"code"`
		Data *struct {
			External *bool  `json:"external"`
			Mode     string `json:"chat_mode"`
			Status   string `json:"chat_status"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &chat); err != nil {
		return false, err
	}
	if chat.Code != 0 {
		return false, fmt.Errorf("Lark notification chat lookup code=%d", chat.Code)
	}
	if chat.Data == nil || chat.Data.External == nil || *chat.Data.External || chat.Data.Status != "normal" || (chat.Data.Mode != "group" && chat.Data.Mode != "topic") {
		return false, nil
	}
	var membership struct {
		Code int `json:"code"`
		Data *struct {
			IsInChat *bool `json:"is_in_chat"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path+"/members/is_in_chat", nil, &membership); err != nil {
		return false, err
	}
	if membership.Code != 0 {
		return false, fmt.Errorf("Lark notification membership lookup code=%d", membership.Code)
	}
	return membership.Data != nil && membership.Data.IsInChat != nil && *membership.Data.IsInChat, nil
}
