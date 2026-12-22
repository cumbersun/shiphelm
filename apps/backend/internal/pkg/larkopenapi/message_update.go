package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// UpdateCard replaces the content of a card this app sent.
func (c *Client) UpdateCard(ctx context.Context, messageID, content string) error {
	if !json.Valid([]byte(content)) {
		return fmt.Errorf("lark update card requires valid content")
	}
	return c.changeOwnMessage(ctx, http.MethodPatch, messageID, map[string]any{"content": content})
}

// RecallMessage withdraws a message this app sent.
func (c *Client) RecallMessage(ctx context.Context, messageID string) error {
	return c.changeOwnMessage(ctx, http.MethodDelete, messageID, nil)
}

func (c *Client) changeOwnMessage(ctx context.Context, method, messageID string, payload any) error {
	if !c.Ready() || !strings.HasPrefix(messageID, "om_") {
		return fmt.Errorf("lark message change requires ready client and message ID")
	}
	var out struct {
		Code int `json:"code"`
	}
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/messages/" + url.PathEscape(messageID)
	if err := c.doJSON(ctx, method, endpoint, payload, &out); err != nil {
		return fmt.Errorf("lark change message: %w", err)
	}
	if out.Code != 0 {
		return fmt.Errorf("lark change message: %w", &chatAPIError{Code: out.Code, text: fmt.Sprintf("code=%d", out.Code)})
	}
	return nil
}
