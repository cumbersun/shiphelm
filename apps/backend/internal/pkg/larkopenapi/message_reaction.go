package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// MessageReaction preserves Lark's actor, emoji identifier and millisecond action time.
// Emoji semantics and task authorization belong to the caller, not the transport.
type MessageReaction struct {
	ReactionID string `json:"reaction_id"`
	Operator   struct {
		OperatorID   string `json:"operator_id"`
		OperatorType string `json:"operator_type"`
	} `json:"operator"`
	ActionTime   string `json:"action_time"`
	ReactionType struct {
		EmojiType string `json:"emoji_type"`
	} `json:"reaction_type"`
}

// ListMessageReactions reads the complete current reaction set, using this app's
// open_id namespace. Failed, cyclic or over-budget pagination returns no partial
// evidence. A successful empty set is distinct from an error. Callers must still
// verify the original message's chat and user authorization before using it.
func (c *Client) ListMessageReactions(ctx context.Context, messageID string, maxItems int) ([]MessageReaction, error) {
	messageID = strings.TrimSpace(messageID)
	if !c.Ready() || messageID == "" || maxItems < 1 || maxItems > 1000 {
		return nil, fmt.Errorf("lark reactions require ready client, message ID and item budget 1..1000")
	}
	items := make([]MessageReaction, 0)
	seenTokens := map[string]bool{"": true}
	seenIDs := map[string]bool{}
	token := ""
	// Bound even a provider returning empty pages with endlessly changing cursors.
	for page := 0; page <= (maxItems+49)/50; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		params := url.Values{"user_id_type": {"open_id"}, "page_size": {"50"}}
		if token != "" {
			params.Set("page_token", token)
		}
		endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reactions?" + params.Encode()
		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data *struct {
				Items     []MessageReaction `json:"items"`
				HasMore   bool              `json:"has_more"`
				PageToken string            `json:"page_token"`
			} `json:"data"`
		}
		if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
			return nil, fmt.Errorf("lark list reactions: %w", err)
		}
		if out.Code != 0 {
			return nil, fmt.Errorf("lark list reactions code=%d", out.Code)
		}
		if out.Data == nil {
			return nil, fmt.Errorf("lark list reactions: missing data")
		}
		if len(items)+len(out.Data.Items) > maxItems {
			return nil, fmt.Errorf("lark list reactions: item budget exceeded")
		}
		for _, item := range out.Data.Items {
			if item.ReactionID == "" || seenIDs[item.ReactionID] {
				return nil, fmt.Errorf("lark list reactions: missing or duplicate reaction ID")
			}
			seenIDs[item.ReactionID] = true
			items = append(items, item)
		}
		if !out.Data.HasMore {
			return items, nil
		}
		token = strings.TrimSpace(out.Data.PageToken)
		if token == "" || seenTokens[token] {
			return nil, fmt.Errorf("lark list reactions: missing or repeated page_token")
		}
		seenTokens[token] = true
	}
	return nil, fmt.Errorf("lark list reactions: page budget exceeded")
}
