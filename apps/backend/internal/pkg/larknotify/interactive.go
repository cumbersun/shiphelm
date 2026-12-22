package larknotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// interactivePayload 飞书 interactive 卡片消息
type interactivePayload struct {
	MsgType string          `json:"msg_type"`
	Content json.RawMessage `json:"content"`
}

// interactiveCard 交互式卡片结构
type interactiveCard struct {
	Config   interactiveConfig `json:"config"`
	Header   interactiveHeader `json:"header"`
	Elements []json.RawMessage `json:"elements"`
	CardLink *interactiveLink  `json:"card_link,omitempty"`
}

type interactiveConfig struct {
	WideScreenMode bool `json:"wide_screen_mode,omitempty"`
}

type interactiveHeader struct {
	Title    interactiveText `json:"title"`
	Template string          `json:"template,omitempty"`
}

type interactiveText struct {
	Content string `json:"content"`
	Tag     string `json:"tag"`
}

// interactiveElement 元素类型
type interactiveElement struct {
	Type      string              `json:"type"`
	Text      *interactiveText    `json:"text,omitempty"`
	Fields    []*interactiveField `json:"fields,omitempty"`
	Actions   []json.RawMessage   `json:"actions,omitempty"`
	Tag       string              `json:"tag,omitempty"`
	UserID    string              `json:"user_id,omitempty"`
	URL       string              `json:"url,omitempty"`
	Type_name string              `json:"type_name,omitempty"`
}

type interactiveField struct {
	IsShort bool            `json:"is_short"`
	Text    interactiveText `json:"text"`
}

type interactiveLink struct {
	URL string `json:"url"`
}

// SendInteractiveCard 发送 interactive 卡片消息
func (c *Client) SendInteractiveCard(ctx context.Context, scene string, card *interactiveCard) error {
	return c.SendInteractiveCardMap(ctx, scene, cardToMap(card))
}

// SendInteractiveCardMap 发送 interactive 卡片消息（使用 map 结构）
func (c *Client) SendInteractiveCardMap(ctx context.Context, scene string, card map[string]interface{}) error {
	if c == nil || !c.enabled {
		return nil
	}
	scene = strings.TrimSpace(scene)
	if scene == "" {
		return fmt.Errorf("larknotify: scene is required")
	}
	hook := c.webhooks[scene]
	if hook == "" {
		return fmt.Errorf("larknotify: webhook for scene %q is not configured", scene)
	}

	// 根据飞书官方文档，interactive 卡片使用 "card" 字段而不是 "content"
	payload := map[string]interface{}{
		"msg_type": "interactive",
		"card":     card,
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("larknotify: marshal interactive: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("larknotify: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("larknotify: http: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("larknotify: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("larknotify: status=%d body=%s", resp.StatusCode, string(respBody))
	}

	var api feishuResponse
	if json.Unmarshal(respBody, &api) != nil {
		return nil
	}
	if api.Code != 0 {
		return fmt.Errorf("larknotify: code=%d msg=%s raw=%s", api.Code, api.Msg, string(respBody))
	}
	return nil
}

// cardToMap 将 interactiveCard 转换为 map（兼容旧代码）
func cardToMap(card *interactiveCard) map[string]interface{} {
	if card == nil {
		return nil
	}
	return map[string]interface{}{
		"config": map[string]interface{}{
			"wide_screen_mode": card.Config.WideScreenMode,
		},
		"header": map[string]interface{}{
			"title": map[string]interface{}{
				"content": card.Header.Title.Content,
				"tag":     card.Header.Title.Tag,
			},
			"template": card.Header.Template,
		},
		"elements": card.Elements,
	}
}

func mustJSON(v interface{}) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}
