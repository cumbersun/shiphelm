// Package larknotify 飞书自定义机器人 webhook（群消息）。支持 Nacos 关闭推送与正文环境前缀。
package larknotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

const defaultHTTPTimeout = 5 * time.Second

type textMessage struct {
	MsgType string `json:"msg_type"`
	Content struct {
		Text string `json:"text"`
	} `json:"content"`
}

type feishuResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

// Client 无状态 HTTP 客户端；Enabled=false 时 Send 系列为 no-op 且返回 nil。
type Client struct {
	enabled        bool
	webhookEnabled *bool // Webhook 子开关；nil=未配置=默认true
	dmEnabled      *bool // DM 子开关；nil=未配置=默认true
	textPrefix     string
	webhooks       map[string]string
	httpClient     *http.Client
}

// NewClient 根据配置构造客户端。appMode 一般为 RestConf.Mode，用于 EnvLabel 为空时的环境推断。
func NewClient(notify config.LarkNotifyConf, appMode string) *Client {
	timeout := time.Duration(notify.TimeoutSeconds) * time.Second
	if notify.TimeoutSeconds <= 0 {
		timeout = defaultHTTPTimeout
	}
	wh := make(map[string]string)
	for k, v := range notify.WebHooks {
		kk, vv := strings.TrimSpace(k), strings.TrimSpace(v)
		if kk == "" || vv == "" {
			continue
		}
		wh[kk] = vv
	}
	display := ResolveEnvDisplay(notify.EnvLabel, appMode)
	prefix := ""
	if strings.TrimSpace(display) != "" {
		prefix = "【环境：" + display + "】\n\n"
	}
	return &Client{
		enabled:        notify.Enabled,
		webhookEnabled: notify.WebhookEnabled, // *bool：nil=未配置=默认true
		dmEnabled:      notify.DMEnabled,      // *bool：nil=未配置=默认true
		textPrefix:     prefix,
		webhooks:       wh,
		httpClient:     &http.Client{Timeout: timeout},
	}
}

// NewFromConfig 使用完整应用配置构造（含 Mode、LarkNotify）。
func NewFromConfig(c *config.Config) *Client {
	if c == nil {
		return &Client{httpClient: &http.Client{Timeout: defaultHTTPTimeout}}
	}
	return NewClient(c.LarkNotify, strings.TrimSpace(c.Mode))
}

// PushEnabled 总开关是否开启（Nacos / 本地 YAML 中 Enabled=true）。
func (c *Client) PushEnabled() bool {
	return c != nil && c.enabled
}

// IsWebhookEnabled Webhook 通道是否可用（总开关 + Webhook 子开关）。
// 子开关为 *bool：nil（未配置）视为 true，只有显式设为 false 才会关闭。
func (c *Client) IsWebhookEnabled() bool {
	if !c.PushEnabled() {
		return false
	}
	// nil = 未配置 = 默认开启；非 nil 时取实际值
	return c.webhookEnabled == nil || *c.webhookEnabled
}

// IsDMEnabled DM 私信通道是否可用（总开关 + DM 子开关）。
// 子开关为 *bool：nil（未配置）视为 true，只有显式设为 false 才会关闭。
func (c *Client) IsDMEnabled() bool {
	if !c.PushEnabled() {
		return false
	}
	return c.dmEnabled == nil || *c.dmEnabled
}

// WebhookForScene 返回非空 URL 表示该场景已配置。
func (c *Client) WebhookForScene(scene string) string {
	if c == nil {
		return ""
	}
	return c.webhooks[strings.TrimSpace(scene)]
}

// SendText 向指定场景的 webhook 发送文本；正文前自动附加环境前缀。未开启推送时返回 nil。
func (c *Client) SendText(ctx context.Context, scene, text string) error {
	if c == nil || !c.enabled {
		return nil
	}
	scene = strings.TrimSpace(scene)
	if scene == "" {
		return fmt.Errorf("larknotify: scene is required")
	}
	url := c.webhooks[scene]
	if url == "" {
		return fmt.Errorf("larknotify: webhook for scene %q is not configured", scene)
	}
	body := strings.TrimSpace(text)
	if body == "" {
		return fmt.Errorf("larknotify: text is empty")
	}
	full := c.textPrefix + body

	var msg textMessage
	msg.MsgType = "text"
	msg.Content.Text = full

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("larknotify: marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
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
		return fmt.Errorf("larknotify: code=%d msg=%s", api.Code, api.Msg)
	}
	return nil
}

// SendTextWithoutEnvPrefix 发送 text，不追加环境前缀（供已在正文内自行展示环境的场景）。
func (c *Client) SendTextWithoutEnvPrefix(ctx context.Context, scene, text string) error {
	if c == nil || !c.enabled {
		return nil
	}
	scene = strings.TrimSpace(scene)
	if scene == "" {
		return fmt.Errorf("larknotify: scene is required")
	}
	url := c.webhooks[scene]
	if url == "" {
		return fmt.Errorf("larknotify: webhook for scene %q is not configured", scene)
	}
	body := strings.TrimSpace(text)
	if body == "" {
		return fmt.Errorf("larknotify: text is empty")
	}

	var msg textMessage
	msg.MsgType = "text"
	msg.Content.Text = body

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("larknotify: marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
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
		return fmt.Errorf("larknotify: code=%d msg=%s", api.Code, api.Msg)
	}
	return nil
}
