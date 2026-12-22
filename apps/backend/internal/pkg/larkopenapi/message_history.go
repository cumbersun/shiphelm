package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ChatMessage 是群历史接口返回的证据坐标和原始内容。
// create_time/update_time 是 Lark 的毫秒时间戳字符串，不在协议层改写。
type ChatMessage struct {
	MessageID             string      `json:"message_id"`
	MessagePosition       json.Number `json:"message_position"`
	ThreadMessagePosition json.Number `json:"thread_message_position"`
	MessageAppLink        string      `json:"message_app_link"`
	UpperMessageID        string      `json:"upper_message_id,omitempty"`
	ChatID                string      `json:"chat_id"`
	RootID                string      `json:"root_id"`
	ParentID              string      `json:"parent_id"`
	ThreadID              string      `json:"thread_id"`
	MsgType               string      `json:"msg_type"`
	CreateTime            string      `json:"create_time"`
	UpdateTime            string      `json:"update_time"`
	Updated               bool        `json:"updated"`
	Deleted               bool        `json:"deleted"`
	Sender                struct {
		ID         string `json:"id"`
		SenderType string `json:"sender_type"`
	} `json:"sender"`
	Body struct {
		Content string `json:"content"`
	} `json:"body"`
	Mentions []json.RawMessage `json:"mentions"`
}

type ChatMessagesPage struct {
	Items     []ChatMessage
	PageToken string
	HasMore   bool
}

// ListChatMessagesPage 读取一个群在 [start, end) 窗口内的一页历史。
// Lark 查询参数是秒，响应消息时间是毫秒；调用方负责持续翻页并记录完整覆盖水位。
func (c *Client) ListChatMessagesPage(ctx context.Context, chatID string, start, end time.Time, pageToken string) (ChatMessagesPage, error) {
	return c.listMessagesPage(ctx, "chat", chatID, start, end, pageToken)
}

// ListThreadMessagesPage 读取话题线程的一页历史。线程列表不支持按时间过滤。
func (c *Client) ListThreadMessagesPage(ctx context.Context, threadID, pageToken string) (ChatMessagesPage, error) {
	return c.listMessagesPage(ctx, "thread", threadID, time.Time{}, time.Time{}, pageToken)
}

func (c *Client) listMessagesPage(ctx context.Context, containerType, containerID string, start, end time.Time, pageToken string) (ChatMessagesPage, error) {
	var empty ChatMessagesPage
	if !c.Ready() {
		return empty, fmt.Errorf("lark open api client not ready")
	}
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return empty, fmt.Errorf("lark list %s messages: container_id is required", containerType)
	}
	if containerType == "chat" && (start.IsZero() || end.IsZero() || start.Unix() >= end.Unix()) {
		return empty, fmt.Errorf("lark list chat messages: invalid time window")
	}
	params := url.Values{}
	params.Set("container_id_type", containerType)
	params.Set("container_id", containerID)
	if containerType == "chat" {
		params.Set("start_time", strconv.FormatInt(start.Unix(), 10))
		params.Set("end_time", strconv.FormatInt(end.Unix(), 10))
	}
	params.Set("page_size", "50")
	if pageToken = strings.TrimSpace(pageToken); pageToken != "" {
		params.Set("page_token", pageToken)
	}
	reqURL := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/messages?" + params.Encode()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	// Share only an outstanding read of this exact container/window/cursor.
	// Completed pages and errors are never cached: a later source recheck must
	// observe edits, recalls and newly added replies from Lark again.
	result := c.historyReads.DoChan(reqURL, func() (any, error) {
		return c.requestMessagesPage(ctx, containerType, reqURL)
	})
	select {
	case <-ctx.Done():
		return empty, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return empty, r.Err
		}
		page := r.Val.(ChatMessagesPage)
		page.Items = cloneChatMessages(page.Items)
		return page, nil
	}
}

func (c *Client) requestMessagesPage(ctx context.Context, containerType, reqURL string) (ChatMessagesPage, error) {
	var empty ChatMessagesPage
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			Items     []ChatMessage `json:"items"`
			PageToken string        `json:"page_token"`
			HasMore   bool          `json:"has_more"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, reqURL, nil, &out); err != nil {
		return empty, fmt.Errorf("lark list %s messages: %w", containerType, err)
	}
	if out.Code != 0 {
		return empty, fmt.Errorf("lark list %s messages code=%d", containerType, out.Code)
	}
	if out.Data == nil {
		return empty, fmt.Errorf("lark list %s messages: missing data", containerType)
	}
	if out.Data.HasMore && strings.TrimSpace(out.Data.PageToken) == "" {
		return empty, fmt.Errorf("lark list %s messages: has_more without page_token", containerType)
	}
	return ChatMessagesPage{Items: out.Data.Items, PageToken: out.Data.PageToken, HasMore: out.Data.HasMore}, nil
}

// ListChatMessages 读取窗口内全部 chat 根消息；任一页失败时不返回部分结果。
// 线程回复需按 thread 容器另行补拉，不能由此函数宣称群历史已完整覆盖。
func (c *Client) ListChatMessages(ctx context.Context, chatID string, start, end time.Time) ([]ChatMessage, error) {
	return c.listAllMessages(ctx, "chat", chatID, start, end)
}

// ListThreadMessages 读取线程内全部回复。接口不接受时间窗口，调用方需根据消息时间筛选。
func (c *Client) ListThreadMessages(ctx context.Context, threadID string) ([]ChatMessage, error) {
	return c.listAllMessages(ctx, "thread", threadID, time.Time{}, time.Time{})
}

func (c *Client) listAllMessages(ctx context.Context, containerType, containerID string, start, end time.Time) ([]ChatMessage, error) {
	var items []ChatMessage
	pageToken := ""
	seen := map[string]bool{"": true}
	for {
		page, err := c.listMessagesPage(ctx, containerType, containerID, start, end, pageToken)
		if err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
		if !page.HasMore {
			return items, nil
		}
		if seen[page.PageToken] {
			return nil, fmt.Errorf("lark list %s messages: repeated page_token", containerType)
		}
		seen[page.PageToken] = true
		pageToken = page.PageToken
	}
}

// GetMessageContents returns the requested message and, for merge_forward,
// its embedded children. It does not enumerate the source chat.
func (c *Client) GetMessageContents(ctx context.Context, messageID string) ([]ChatMessage, error) {
	if !c.Ready() || strings.TrimSpace(messageID) == "" {
		return nil, fmt.Errorf("lark get message requires ready client and message ID")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Parallel creation preflights often re-read the same whole window. Share
	// only an outstanding HTTP read, never a completed snapshot or error. Every
	// later freshness gate still goes back to Lark and can observe edits/recalls.
	result := c.messageReads.DoChan(messageID, func() (any, error) { return c.getMessageContents(ctx, messageID) })
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return nil, r.Err
		}
		return cloneChatMessages(r.Val.([]ChatMessage)), nil
	}
}

// Preserve the original JSON mention bytes and nil/empty shapes while keeping
// concurrently shared HTTP evidence immutable to every individual caller.
func cloneChatMessages(items []ChatMessage) []ChatMessage {
	if items == nil {
		return nil
	}
	out := make([]ChatMessage, len(items))
	for i, m := range items {
		out[i] = m
		if m.Mentions != nil {
			out[i].Mentions = make([]json.RawMessage, len(m.Mentions))
			for j, v := range m.Mentions {
				out[i].Mentions[j] = append(json.RawMessage(nil), v...)
			}
		}
	}
	return out
}

func (c *Client) getMessageContents(ctx context.Context, messageID string) ([]ChatMessage, error) {
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			Items []ChatMessage `json:"items"`
		} `json:"data"`
	}
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/open-apis/im/v1/messages/" + url.PathEscape(messageID)
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
		return nil, fmt.Errorf("lark get message: %w", err)
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("lark get message: %w", &chatAPIError{Code: out.Code, text: fmt.Sprintf("code=%d", out.Code)})
	}
	if out.Data == nil || len(out.Data.Items) == 0 {
		return nil, fmt.Errorf("lark get message: missing items")
	}
	return out.Data.Items, nil
}
