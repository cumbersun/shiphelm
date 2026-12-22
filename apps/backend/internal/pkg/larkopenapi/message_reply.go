package larkopenapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ReplyMessageWithUUID uses the caller's frozen response intent. The Lark API
// de-duplicates this UUID for one hour; callers must retain that same content.
func (c *Client) ReplyMessageWithUUID(ctx context.Context, message, msgType, content, intent string) (string, error) {
	if !c.Ready() || message == "" || strings.TrimSpace(intent) == "" || msgType != "text" || content == "" {
		return "", fmt.Errorf("invalid durable reply scope")
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/messages/" + url.PathEscape(message) + "/reply"
	if err := c.doJSON(ctx, http.MethodPost, endpoint, map[string]any{"msg_type": msgType, "content": content, "uuid": intent}, &out); err != nil {
		return "", err
	}
	if out.Code != 0 || out.Data.MessageID == "" {
		return "", fmt.Errorf("durable Lark reply unavailable code=%d", out.Code)
	}
	return out.Data.MessageID, nil
}

// ReplyCardWithUUID replies to the original summary inside its thread. Callers
// persist and reuse the content and UUID, including after an uncertain send.
func (c *Client) ReplyCardWithUUID(ctx context.Context, message, content, intent string) (string, error) {
	if !c.Ready() || message == "" || strings.TrimSpace(intent) == "" || !json.Valid([]byte(content)) {
		return "", fmt.Errorf("invalid card reply scope")
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/messages/" + url.PathEscape(message) + "/reply"
	if err := c.doJSON(ctx, http.MethodPost, endpoint, map[string]any{"msg_type": "interactive", "content": content, "reply_in_thread": true, "uuid": intent}, &out); err != nil {
		var api *chatAPIError
		if errors.As(err, &api) && api.Code == 99991400 {
			return "", &MessageRateLimitError{RetryAfterSeconds: api.retryAfterSeconds}
		}
		return "", err
	}
	if out.Code == 99991400 {
		return "", &MessageRateLimitError{RetryAfterSeconds: 30}
	}
	if out.Code != 0 || out.Data.MessageID == "" {
		return "", fmt.Errorf("Lark card reply unavailable code=%d", out.Code)
	}
	return out.Data.MessageID, nil
}
