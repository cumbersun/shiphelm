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

// postPayload 飞书自定义机器人 post 消息（与文档 msg_type=post 一致）。
type postPayload struct {
	MsgType string `json:"msg_type"`
	Content struct {
		Post map[string]postLang `json:"post"`
	} `json:"content"`
}

type postLang struct {
	Title   string           `json:"title"`
	Content [][]postItemJSON `json:"content"`
}

type postItemJSON struct {
	Tag  string `json:"tag"`
	Text string `json:"text,omitempty"`
	Href string `json:"href,omitempty"`
}

// SendPostZhCN 发送中文富文本 post；title 为帖子标题，rows 为段落（每段一行，可多元素）。
func (c *Client) SendPostZhCN(ctx context.Context, scene, title string, rows [][]postItemJSON) error {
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
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("larknotify: post title is empty")
	}
	if len(rows) == 0 {
		return fmt.Errorf("larknotify: post content is empty")
	}

	var p postPayload
	p.MsgType = "post"
	p.Content.Post = map[string]postLang{
		"zh_cn": {
			Title:   title,
			Content: rows,
		},
	}

	raw, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("larknotify: marshal post: %w", err)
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
