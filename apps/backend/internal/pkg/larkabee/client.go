package larkabee

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultBackendURL = "http://127.0.0.1:3460"
	// 与悬浮窗 getLimenModelName() 保持一致。limen 不看这个值——实际模型由 limen 侧
	// codrive_abee 专家的配置决定；写 -pro 只会让线程 metadata 与实际跑的模型对不上。
	defaultModelName = "gateway-codriveAbee-deepseek-v4-flash"
	maxSSELineBytes  = 2 << 20
)

var ErrEmptyAbeeReply = errors.New("abee returned no assistant text")

type ClientConfig struct {
	BackendURL   string
	AssistantID  string
	ModelName    string
	ExpertKey    string
	SessionToken string
	CookieName   string
	SpaceID      string
}

type Client struct {
	config ClientConfig
	http   *http.Client
}

func NewClient(config ClientConfig, httpClient *http.Client) *Client {
	config.BackendURL = strings.TrimRight(strings.TrimSpace(config.BackendURL), "/")
	if config.BackendURL == "" {
		config.BackendURL = defaultBackendURL
	}
	config.AssistantID = strings.TrimSpace(config.AssistantID)
	config.ModelName = strings.TrimSpace(config.ModelName)
	if config.ModelName == "" {
		config.ModelName = defaultModelName
	}
	config.ExpertKey = strings.TrimSpace(config.ExpertKey)
	config.SessionToken = strings.TrimSpace(config.SessionToken)
	config.CookieName = strings.TrimSpace(config.CookieName)
	if config.CookieName == "" {
		config.CookieName = "aicp_token"
	}
	config.SpaceID = strings.TrimSpace(config.SpaceID)
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2 * time.Minute}
	}
	return &Client{config: config, http: httpClient}
}

type PreflightResult struct {
	BackendURL  string
	AssistantID string
}

func (c *Client) Preflight(ctx context.Context) (PreflightResult, error) {
	if _, err := url.ParseRequestURI(c.config.BackendURL); err != nil {
		return PreflightResult{}, fmt.Errorf("invalid ABEE_BACKEND_URL: %w", err)
	}
	if err := c.doJSON(ctx, http.MethodGet, "/ping", nil, nil); err != nil {
		return PreflightResult{}, fmt.Errorf("check Abee backend health: %w", err)
	}
	assistantID, err := c.resolveAssistantID(ctx)
	if err != nil {
		return PreflightResult{}, err
	}
	return PreflightResult{BackendURL: c.config.BackendURL, AssistantID: assistantID}, nil
}

func (c *Client) Ask(ctx context.Context, input AskInput) (string, error) {
	if input.Reset {
		return newConversationReply, nil
	}
	assistantID, err := c.resolveAssistantID(ctx)
	if err != nil {
		return "", err
	}
	threadID, err := c.createThread(ctx)
	if err != nil {
		return "", err
	}
	return c.run(ctx, threadID, assistantID, input.Prompt)
}

func (c *Client) resolveAssistantID(ctx context.Context) (string, error) {
	if c.config.AssistantID != "" {
		return c.config.AssistantID, nil
	}

	var response struct {
		Limen struct {
			AssistantID string `json:"assistant_id"`
		} `json:"limen"`
		Data struct {
			Limen struct {
				AssistantID string `json:"assistant_id"`
			} `json:"limen"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/abee/config", nil, &response); err != nil {
		return "", fmt.Errorf("read Abee runtime config: %w", err)
	}
	assistantID := strings.TrimSpace(response.Limen.AssistantID)
	if assistantID == "" {
		assistantID = strings.TrimSpace(response.Data.Limen.AssistantID)
	}
	if assistantID == "" {
		return "", errors.New("Abee assistant_id is empty; configure Limen.AssistantID or ABEE_ASSISTANT_ID")
	}
	return assistantID, nil
}

func (c *Client) createThread(ctx context.Context) (string, error) {
	body := map[string]any{
		"metadata": map[string]any{
			"source":        "abee",
			"entry":         "lark",
			"create_source": "codrive-abee-lark",
		},
	}
	var response struct {
		ThreadID string `json:"thread_id"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/abee/limen/threads", body, &response); err != nil {
		return "", fmt.Errorf("create Abee thread: %w", err)
	}
	if strings.TrimSpace(response.ThreadID) == "" {
		return "", errors.New("create Abee thread: response has no thread_id")
	}
	return response.ThreadID, nil
}

func (c *Client) run(ctx context.Context, threadID, assistantID, prompt string) (string, error) {
	configurable := map[string]any{
		"model_name":          c.config.ModelName,
		"title_enabled":       false,
		"suggestions_enabled": false,
	}
	if c.config.ExpertKey != "" {
		configurable["expert_mode"] = []string{c.config.ExpertKey}
	}
	body := map[string]any{
		"assistant_id": assistantID,
		"input": map[string]any{
			"messages": []map[string]any{{"type": "human", "content": prompt}},
		},
		"config":           map[string]any{"configurable": configurable},
		"stream_mode":      []string{"values"},
		"stream_resumable": true,
		"on_disconnect":    "continue",
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("encode Abee run request: %w", err)
	}
	path := "/api/abee/limen/threads/" + url.PathEscape(threadID) + "/runs/stream"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.BackendURL+path, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create Abee run request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	c.applyRequestIdentity(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("call Abee run stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("call Abee run stream: HTTP %d", resp.StatusCode)
	}
	reply, err := readLatestAssistantText(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read Abee run stream: %w", err)
	}
	if strings.TrimSpace(reply) == "" {
		return "", ErrEmptyAbeeReply
	}
	return strings.TrimSpace(reply), nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, requestBody, responseBody any) error {
	var body io.Reader
	if requestBody != nil {
		payload, err := json.Marshal(requestBody)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.config.BackendURL+path, body)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	c.applyRequestIdentity(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if responseBody == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(responseBody); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *Client) applyRequestIdentity(req *http.Request) {
	if c.config.SessionToken != "" {
		req.AddCookie(&http.Cookie{Name: c.config.CookieName, Value: c.config.SessionToken})
	}
	if c.config.SpaceID != "" {
		req.Header.Set("X-Limen-Codrive-Space-Id", c.config.SpaceID)
	}
}

func readLatestAssistantText(reader io.Reader) (string, error) {
	var eventName string
	var dataLines []string
	var latest string
	var streamErr error
	dispatch := func() {
		if eventName == "error" {
			streamErr = errors.New("Abee stream reported an upstream error")
		}
		if len(dataLines) == 0 {
			eventName = ""
			return
		}
		data := strings.Join(dataLines, "\n")
		if (eventName == "" || eventName == "values") && data != "[DONE]" {
			// A newer snapshot with a human/tool tail invalidates any earlier answer.
			latest = assistantTextFromJSON([]byte(data))
		}
		eventName = ""
		dataLines = dataLines[:0]
	}
	eventOversized := false
	scanErr := scanSSELines(reader, sseTransportLineLimit, func(raw []byte, oversized bool) error {
		if oversized {
			eventOversized = true
			return nil
		}
		line := string(raw)
		if line == "" {
			if eventOversized {
				eventName, dataLines, eventOversized = "", dataLines[:0], false
				return nil
			}
			dispatch()
			if streamErr != nil {
				return errStopSSEScan
			}
			return nil
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			return nil
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
		return nil
	})
	if streamErr != nil {
		return "", streamErr
	}
	if scanErr != nil {
		return "", scanErr
	}
	if eventOversized {
		eventName, dataLines = "", dataLines[:0]
	}
	dispatch()
	if streamErr != nil {
		return "", streamErr
	}
	return latest, nil
}

func assistantTextFromJSON(data []byte) string {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return ""
	}
	return findLatestAssistantText(value)
}

func findLatestAssistantText(value any) string {
	switch typed := value.(type) {
	case map[string]any:
		if messages, ok := typed["messages"].([]any); ok {
			if len(messages) == 0 {
				return ""
			}
			message, ok := messages[len(messages)-1].(map[string]any)
			if !ok || !isAssistantMessage(message) {
				return ""
			}
			if calls, _ := message["tool_calls"].([]any); len(calls) > 0 {
				return ""
			}
			if extra, _ := message["additional_kwargs"].(map[string]any); extra != nil {
				if calls, _ := extra["tool_calls"].([]any); len(calls) > 0 {
					return ""
				}
			}
			text := messageContentText(message["content"])
			if strings.Contains(strings.ToLower(text), "<tool_calls>") {
				return ""
			}
			return text
		}
		for _, child := range typed {
			if text := findLatestAssistantText(child); text != "" {
				return text
			}
		}
	case []any:
		for i := len(typed) - 1; i >= 0; i-- {
			if text := findLatestAssistantText(typed[i]); text != "" {
				return text
			}
		}
	}
	return ""
}

func isAssistantMessage(message map[string]any) bool {
	messageType, _ := message["type"].(string)
	role, _ := message["role"].(string)
	return messageType == "ai" || messageType == "assistant" || role == "assistant"
}

func messageContentText(content any) string {
	switch typed := content.(type) {
	case string:
		return typed
	case []any:
		var builder strings.Builder
		for _, block := range typed {
			switch value := block.(type) {
			case string:
				builder.WriteString(value)
			case map[string]any:
				if text, ok := value["text"].(string); ok {
					builder.WriteString(text)
				}
			}
		}
		return builder.String()
	default:
		return ""
	}
}
