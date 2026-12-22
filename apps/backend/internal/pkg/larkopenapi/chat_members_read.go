package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// IsInChat checks the tenant bot's current membership of one chat.
func (c *Client) IsInChat(ctx context.Context, chatID string) (bool, error) {
	if !c.Ready() || !strings.HasPrefix(chatID, "oc_") || len(chatID) <= 3 || strings.ContainsAny(chatID, "/?#") || strings.TrimSpace(chatID) != chatID {
		return false, fmt.Errorf("Lark bot membership requires exact chat scope")
	}
	var out struct {
		Code *int `json:"code"`
		Data struct {
			IsInChat *bool `json:"is_in_chat"`
		} `json:"data"`
	}
	path := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/chats/" + url.PathEscape(chatID) + "/members/is_in_chat"
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if apiErr, ok := err.(*chatAPIError); ok {
			if apiErr.Code == 99991672 {
				return c.isInJoinedChatList(ctx, chatID)
			}
			return false, fmt.Errorf("Lark bot membership: status=%d code=%d", apiErr.statusCode, apiErr.Code)
		}
		return false, fmt.Errorf("Lark bot membership request failed (%T)", err)
	}
	if out.Code != nil && *out.Code == 99991672 {
		return c.isInJoinedChatList(ctx, chatID)
	}
	if out.Code != nil && *out.Code != 0 {
		return false, fmt.Errorf("Lark bot membership unavailable: code=%d", *out.Code)
	}
	if out.Code == nil || out.Data.IsInChat == nil {
		return false, fmt.Errorf("Lark bot membership response incomplete")
	}
	return *out.Data.IsInChat, nil
}

// Older applications may have chat-list scope without the single-chat scope.
// This fallback still requires a complete, live list under the same identity.
func (c *Client) isInJoinedChatList(ctx context.Context, chatID string) (bool, error) {
	chats, err := c.ListChats(ctx)
	if err != nil {
		return false, err
	}
	for _, chat := range chats {
		if chat.ChatID == chatID {
			return true, nil
		}
	}
	return false, nil
}

// ListChatMemberOpenIDs returns a complete current human-member list, never a
// partial authorization snapshot. SDK v3.11.0 GetChatMembers uses this endpoint
// and exposes security-policy truncation separately from normal pagination.
func (c *Client) ListChatMemberOpenIDs(ctx context.Context, chatID string) ([]string, error) {
	if !c.Ready() || !strings.HasPrefix(chatID, "oc_") || chatID != strings.TrimSpace(chatID) {
		return nil, fmt.Errorf("Lark chat members require exact chat scope")
	}
	ids := []string{}
	seenIDs := map[string]bool{}
	seenPages := map[string]bool{}
	token := ""
	for page := 0; page < 100; page++ {
		q := url.Values{"member_id_type": {"open_id"}, "page_size": {"100"}}
		if token != "" {
			q.Set("page_token", token)
		}
		var out struct {
			Code int `json:"code"`
			Data *struct {
				Items []struct {
					ID   string `json:"member_id"`
					Type string `json:"member_id_type"`
				} `json:"items"`
				HasMore         *bool  `json:"has_more"`
				PageToken       string `json:"page_token"`
				SecurityLimited bool   `json:"trigger_security_conf_limit"`
			} `json:"data"`
		}
		path := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/chats/" + url.PathEscape(chatID) + "/members?" + q.Encode()
		if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
			return nil, fmt.Errorf("read Lark chat members: %w", err)
		}
		if out.Code != 0 || out.Data == nil || out.Data.HasMore == nil || out.Data.SecurityLimited {
			return nil, fmt.Errorf("Lark chat membership unavailable or incomplete: code=%d", out.Code)
		}
		for _, item := range out.Data.Items {
			if item.Type != "open_id" || !strings.HasPrefix(item.ID, "ou_") {
				return nil, fmt.Errorf("Lark chat membership returned incompatible identity")
			}
			if !seenIDs[item.ID] {
				ids = append(ids, item.ID)
				seenIDs[item.ID] = true
			}
		}
		if !*out.Data.HasMore {
			return ids, nil
		}
		token = out.Data.PageToken
		if token == "" || seenPages[token] {
			return nil, fmt.Errorf("Lark chat membership pagination did not progress")
		}
		seenPages[token] = true
	}
	return nil, fmt.Errorf("Lark chat membership pagination budget exceeded")
}

// GetChatMode uses chat_mode (group/topic/p2p), never chat_type=private,
// which also describes a private group and cannot authorize a direct message.
func (c *Client) GetChatMode(ctx context.Context, chatID string) (string, error) {
	if !c.Ready() || !strings.HasPrefix(chatID, "oc_") || chatID != strings.TrimSpace(chatID) {
		return "", fmt.Errorf("Lark chat mode requires exact chat scope")
	}
	var out struct {
		Code int `json:"code"`
		Data *struct {
			Mode string `json:"chat_mode"`
		} `json:"data"`
	}
	path := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/chats/" + url.PathEscape(chatID)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return "", fmt.Errorf("read Lark chat mode: %w", err)
	}
	if out.Code != 0 || out.Data == nil {
		return "", fmt.Errorf("Lark chat mode unavailable: code=%d", out.Code)
	}
	switch out.Data.Mode {
	case "group", "topic", "p2p":
		return out.Data.Mode, nil
	}
	return "", fmt.Errorf("Lark chat mode is unknown")
}
