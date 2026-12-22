package larknotify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/zeromicro/go-zero/core/logx"
)

// PreparedMessage 构建好的消息，Webhook 和 DM 共用同一份内容。
//
// Content 存储的是「内部内容 JSON」，不含外层 msg_type 包装：
//   - interactive: 卡片 map JSON，等同 buildRequirementStatusCard 的返回值
//   - post: zh_cn 语言对象 JSON，等同 {"title":..., "content":[...]}
//   - text: 文本对象 JSON，等同 {"text":"..."}
//
// DM 投递时将 Content 作为 content 字段原样透传；
// Webhook 投递时由 Dispatcher 自动补充外层 msg_type 包装。
//
// DMContent 为 DM 专用内容（仅 interactive 卡片需要，因为 DM API 不认 <at> 标签中的 DB UUID）。
// 非空时 DM 使用 DMContent，否则使用 Content。
type PreparedMessage struct {
	MsgType   string // "interactive" | "post" | "text"
	Content   string // Webhook 使用的内部内容 JSON 字符串
	DMContent string // DM 专用内容（可选；interactive 卡片场景需要，其他类型可留空）
	Title     string // post 消息标题（Webhook post 场景需要，DM 不需要）
}

// OpenAPIMessenger 私信发送能力接口，解耦 larkopenapi 包。
// larkopenapi.Client 的 Ready() + SendMessage() 自然满足此接口。
type OpenAPIMessenger interface {
	Ready() bool
	SendMessage(ctx context.Context, receiveID, receiveIDType, msgType, content string) error
}

// Dispatcher 编排消息到多个投递通道（DM + Webhook）。
type Dispatcher struct {
	cli        *Client          // Webhook 客户端
	openAPICli OpenAPIMessenger // DM 客户端；nil 时静默跳过 DM
}

// Dispatch 并发投递：DM 和 Webhook 各自独立 goroutine，互不等待。
// dmTargets 为空或 openAPICli 不可用时，DM 通道自动跳过。
func (d *Dispatcher) Dispatch(ctx context.Context, msg *PreparedMessage, scene string, dmTargets []string) {
	var wg sync.WaitGroup

	logx.Infof("[larknotify] Dispatch scene=%s dm_targets=%d webhook_enabled=%v dm_enabled=%v",
		scene, len(dmTargets), d.cli != nil && d.cli.enabled, d.openAPICli != nil && d.openAPICli.Ready())

	// DM 通道
	if d.openAPICli != nil && d.openAPICli.Ready() && len(dmTargets) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.sendDM(ctx, msg, dmTargets)
		}()
	}

	// Webhook 通道
	wg.Add(1)
	go func() {
		defer wg.Done()
		d.sendWebhook(ctx, msg, scene)
	}()

	wg.Wait()
}

// dmConcurrencyLimit 同时向飞书 Open API 发送私信的最大并发数。
// 飞书 API 有频率限制，不宜过高；3~5 人级别的项目通知足够。
const dmConcurrencyLimit = 5

// sendDM 并发发送私信，通过信号量限制并发数避免打爆 Lark Open API。
// 单人失败仅 log，不影响其他人投递。
// 优先使用 DMContent（interactive 卡片场景，避免 <at> 标签中的 DB UUID 导致 DM API 报错）。
func (d *Dispatcher) sendDM(ctx context.Context, msg *PreparedMessage, targets []string) {
	content := msg.Content
	if msg.DMContent != "" {
		content = msg.DMContent
	}

	sem := make(chan struct{}, dmConcurrencyLimit)
	var wg sync.WaitGroup

	for _, uk := range targets {
		uk = strings.TrimSpace(uk)
		if uk == "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{} // 获取信号量
		go func(userID string) {
			defer wg.Done()
			defer func() { <-sem }() // 释放信号量
			if err := d.openAPICli.SendMessage(ctx, userID, "user_id", msg.MsgType, content); err != nil {
				logx.Errorf("[larknotify] DM user=%s msg_type=%s failed: %v", userID, msg.MsgType, err)
			}
		}(uk)
	}

	wg.Wait()
}

// sendWebhook 根据 MsgType 将 PreparedMessage 包装为 Webhook payload 并投递。
// interactive / post / text 三种格式统一走 rawWebhookPost；
// post 失败时降级为 text，与现有 fallback 链行为保持一致。
func (d *Dispatcher) sendWebhook(ctx context.Context, msg *PreparedMessage, scene string) {
	switch msg.MsgType {
	case "interactive":
		payload := map[string]json.RawMessage{
			"msg_type": json.RawMessage(`"interactive"`),
			"card":     json.RawMessage(msg.Content),
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			logx.Errorf("[larknotify] marshal interactive webhook payload: %v", err)
			return
		}
		if err := d.rawWebhookPost(ctx, scene, raw); err != nil {
			logx.Errorf("[larknotify] webhook interactive failed: %v", err)
			// 降级：尝试 text fallback
			fb := buildInteractiveFallbackText(msg.Content)
			if fb != "" {
				if err2 := d.cli.SendTextWithoutEnvPrefix(ctx, scene, fb); err2 != nil {
					logx.Errorf("[larknotify] webhook interactive text fallback failed: %v", err2)
				}
			}
		}

	case "post":
		// msg.Content = zh_cn 语言对象 JSON；外层需要 {"msg_type":"post","content":{"post":{"zh_cn":...}}}
		postContent := json.RawMessage(msg.Content)
		payload := map[string]interface{}{
			"msg_type": "post",
			"content": map[string]json.RawMessage{
				"post": mustJSONMarshal(map[string]json.RawMessage{
					"zh_cn": postContent,
				}),
			},
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			logx.Errorf("[larknotify] marshal post webhook payload: %v", err)
			return
		}
		if err := d.rawWebhookPost(ctx, scene, raw); err != nil {
			logx.Errorf("[larknotify] webhook post failed: %v", err)
			// 降级：尝试从 content 提取纯文本
			fb := buildPostFallbackText(msg.Content)
			if fb != "" {
				if err2 := d.cli.SendTextWithoutEnvPrefix(ctx, scene, fb); err2 != nil {
					logx.Errorf("[larknotify] webhook post text fallback failed: %v", err2)
				}
			}
		}

	case "text":
		// msg.Content = {"text":"..."}
		payload := map[string]json.RawMessage{
			"msg_type": json.RawMessage(`"text"`),
			"content":  json.RawMessage(msg.Content),
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			logx.Errorf("[larknotify] marshal text webhook payload: %v", err)
			return
		}
		if err := d.rawWebhookPost(ctx, scene, raw); err != nil {
			logx.Errorf("[larknotify] webhook text failed: %v", err)
		}

	default:
		logx.Errorf("[larknotify] unknown msg_type=%s", msg.MsgType)
	}
}

// rawWebhookPost 向指定场景的 Webhook URL 发送预构建的 JSON payload。
// 不附加环境前缀（消息体已在 PreparedMessage 中包含完整内容）。
func (d *Dispatcher) rawWebhookPost(ctx context.Context, scene string, payload []byte) error {
	if d.cli == nil || !d.cli.enabled {
		return nil
	}
	scene = strings.TrimSpace(scene)
	if scene == "" {
		return fmt.Errorf("larknotify: scene is required")
	}
	hook := d.cli.webhooks[scene]
	if hook == "" {
		return fmt.Errorf("larknotify: webhook for scene %q is not configured", scene)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("larknotify: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.cli.httpClient.Do(req)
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

// mustJSONMarshal 序列化；失败时 panic（仅限内部静态数据使用）。
func mustJSONMarshal(v interface{}) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// buildInteractiveFallbackText 从 interactive 卡片 JSON 提取简单文本，用于 text 降级。
// 解析失败返回空字符串。
func buildInteractiveFallbackText(cardJSON string) string {
	var card struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
	}
	if err := json.Unmarshal([]byte(cardJSON), &card); err != nil {
		return ""
	}
	return strings.TrimSpace(card.Header.Title.Content)
}

// buildPostFallbackText 从 post zh_cn 对象 JSON 提取纯文本，用于 text 降级。
// 解析失败返回空字符串。
func buildPostFallbackText(postContentJSON string) string {
	var obj struct {
		Title   string             `json:"title"`
		Content [][]postItemJSON   `json:"content"`
	}
	if err := json.Unmarshal([]byte(postContentJSON), &obj); err != nil {
		return ""
	}
	var b strings.Builder
	if obj.Title != "" {
		b.WriteString(obj.Title)
	}
	for _, row := range obj.Content {
		for _, item := range row {
			if t := strings.TrimSpace(item.Text); t != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(t)
			}
		}
	}
	return strings.TrimSpace(b.String())
}
