package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

type metricsDiagnosisRequest struct {
	Filter         metricsFilterDTO    `json:"filter"`
	Overview       metricsOverviewResp `json:"overview"`
	MeegleBaseline json.RawMessage     `json:"meegleBaseline,omitempty"`
	Extra          map[string]any      `json:"extra,omitempty"`
}

type metricsDiagnosisResponse struct {
	Configured  bool   `json:"configured"`
	Analysis    string `json:"analysis"`
	Model       string `json:"model,omitempty"`
	GeneratedAt string `json:"generatedAt,omitempty"`
}

type metricsDiagnosisStreamEvent struct {
	Type        string `json:"type"`
	Configured  *bool  `json:"configured,omitempty"`
	Text        string `json:"text,omitempty"`
	Message     string `json:"message,omitempty"`
	Model       string `json:"model,omitempty"`
	GeneratedAt string `json:"generatedAt,omitempty"`
}

type chatCompletionRequest struct {
	Stream         bool                `json:"stream"`
	Model          string              `json:"model"`
	Messages       []chatMessage       `json:"messages"`
	MaxTokens      int                 `json:"max_tokens,omitempty"`
	Thinking       *chatThinking       `json:"thinking,omitempty"`
	ResponseFormat *chatResponseFormat `json:"response_format,omitempty"`
}

type chatResponseFormat struct {
	Type string `json:"type"`
}

type aiCompletion struct {
	Text         string
	FinishReason string
}

type chatThinking struct {
	Type string `json:"type"`
}

type chatMessage struct {
	Role    string        `json:"role"`
	Content []chatContent `json:"content"`
}

type chatContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func PostMetricsDiagnosisHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req metricsDiagnosisRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		cfg := svcCtx.Conf().MetricsAI
		if !cfg.Enabled() {
			writeLifecycleSuccess(r, w, http.StatusOK, metricsDiagnosisResponse{
				Configured: false,
				Analysis:   "AI 诊断未配置，请配置 MetricsAI.BaseURL/APIKey/Model 后重试。",
			})
			return
		}
		analysis, err := callMetricsAI(r.Context(), cfg, buildMetricsDiagnosisPrompt(req))
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadGateway, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, metricsDiagnosisResponse{
			Configured:  true,
			Analysis:    analysis,
			Model:       cfg.Model,
			GeneratedAt: time.Now().Format(time.RFC3339),
		})
	}
}

// PostMetricsDiagnosisStreamHandler streams normalized SSE events to the browser.
// It must be registered without request timeout or response-buffering middleware.
func PostMetricsDiagnosisStreamHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input metricsDiagnosisRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		cfg := svcCtx.Conf().MetricsAI
		configured := cfg.Enabled()
		writeMetricsDiagnosisStreamEvent(w, flusher, metricsDiagnosisStreamEvent{
			Type:       "connected",
			Configured: &configured,
			Model:      cfg.Model,
		})
		if !configured {
			writeMetricsDiagnosisStreamEvent(w, flusher, metricsDiagnosisStreamEvent{
				Type:    "error",
				Message: "AI 诊断未配置，请配置 MetricsAI.BaseURL/APIKey/Model 后重试。",
			})
			return
		}

		ctx := r.Context()
		deltas := make(chan string)
		result := make(chan error, 1)
		go func() {
			result <- streamMetricsAI(ctx, cfg, buildMetricsDiagnosisPrompt(input), func(delta string) error {
				select {
				case deltas <- delta:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		}()

		heartbeat := time.NewTicker(3 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case delta := <-deltas:
				writeMetricsDiagnosisStreamEvent(w, flusher, metricsDiagnosisStreamEvent{Type: "delta", Text: delta})
			case err := <-result:
				if err != nil {
					writeMetricsDiagnosisStreamEvent(w, flusher, metricsDiagnosisStreamEvent{Type: "error", Message: err.Error()})
					return
				}
				writeMetricsDiagnosisStreamEvent(w, flusher, metricsDiagnosisStreamEvent{
					Type:        "done",
					Model:       cfg.Model,
					GeneratedAt: time.Now().Format(time.RFC3339),
				})
				return
			case <-heartbeat.C:
				writeMetricsDiagnosisStreamEvent(w, flusher, metricsDiagnosisStreamEvent{Type: "ping"})
			}
		}
	}
}

func writeMetricsDiagnosisStreamEvent(w http.ResponseWriter, flusher http.Flusher, event metricsDiagnosisStreamEvent) {
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}
	writeFrame(w, payload)
	flusher.Flush()
}

func buildMetricsDiagnosisPrompt(req metricsDiagnosisRequest) string {
	payload := map[string]any{
		"filter":   req.Filter,
		"overview": req.Overview,
	}
	if len(req.MeegleBaseline) > 0 && string(req.MeegleBaseline) != "null" {
		payload["meegleBaseline"] = json.RawMessage(req.MeegleBaseline)
	}
	if len(req.Extra) > 0 {
		payload["extra"] = req.Extra
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return `你是 Gate Codrive 平台的数据分析 Agent。请基于以下指标数据，给出面向管理汇报和产品优化的诊断。

要求：
1. 用中文输出，结构固定为「关键结论」「主要瓶颈」「优化建议」「建议跟进数据」四段。
2. 不要泛泛而谈，每条建议都要引用数据中的具体指标或分层。
3. 区分短期可做的运营/流程动作，以及中长期产品能力建设。
4. 如果样本量偏小，要明确提醒，不要过度解读。
5. 输出控制在 800 字以内。

必须遵守的指标口径：
- 产品需求交付周期 = 需求完成时间 - 需求设计节点开始时间；快速优化交付周期 = 需求完成时间 - 需求开发节点开始时间。缺少起点或完成时间早于起点的需求不计入有效样本。
- deliveryCycleComplexitySegments 的 L1–L4 复杂度等级来自信息审查确认后写入 requirements.info_review_complexity 的需求复杂度；只统计已完成、复杂度值为 L1/L2/L3/L4 且交付周期有效的需求，未设置复杂度或其他值不进入该分组；交付周期终点和异常样本排除规则与总体交付周期一致。
- 节点停留时长（总耗时）= 当前节点完成时间 - 上一节点完成时间；nodeDwell 中 avgExecutionSeconds 为实际执行时长，avgWaitingSeconds 为等待时长，三者使用同一批样本且总耗时 = 实际执行 + 等待。
- nodeDwellLegacy 是对照用旧口径：当前节点完成时间 - 当前节点开始时间，不含开始前等待；瓶颈判断和管理结论以 nodeDwell 新口径为准。
- Agent 执行成功率和失败率的分母是已结束任务（成功+失败+取消）；取消率分母是任务总数。
- Agent 需求覆盖率按产出 FINAL active 产物的需求数 / 需求总数计算。
- 平台暂无独立采纳事件；产物采纳率是以 FINAL active 产物数 / 全部 active 产物数近似。
- PRD 质量审查节点耗时 = 质量审查工作项完成时间 - 开始时间，包含平均值、P50 和 P95。
- PRD 质量审查 AI 建议采纳率 = 所选时间范围内全部审查轮次的 applied 建议数 / 有效建议数；不适用和误报不计入有效建议，检查项占比也以有效建议为分母。
- 开启排除异常时，按 filter.deliveryCycleMinDays、filter.deliveryCycleMaxDays 和 filter.deliveryStageWaitMaxDays 排除样本，边界值保留。使用响应中回显的实际阈值，不假设固定阈值。
- Codrive 与 Meegle 的周期起点口径不同，只能作参考对比，不得宣称为完全同口径。

指标数据：
` + string(b)
}

func callMetricsAI(ctx context.Context, cfg config.MetricsAIConf, prompt string) (string, error) {
	return callAICompletion(ctx, cfg, chatCompletionRequest{
		Stream:   false,
		Model:    strings.TrimSpace(cfg.Model),
		Messages: metricsAIChatMessages(prompt),
	})
}

// aiCompletionResponseError distinguishes retryable upstream responses from
// request construction and transport errors without inspecting error strings.
type aiCompletionResponseError struct {
	statusCode int // zero means an invalid successful response
	err        error
}

func (e *aiCompletionResponseError) Error() string { return e.err.Error() }
func (e *aiCompletionResponseError) Unwrap() error { return e.err }

func callAICompletion(ctx context.Context, cfg config.MetricsAIConf, payload chatCompletionRequest) (string, error) {
	completion, err := callAICompletionWithMetadata(ctx, cfg, payload)
	return strings.TrimSpace(completion.Text), err
}

func callAICompletionWithMetadata(ctx context.Context, cfg config.MetricsAIConf, payload chatCompletionRequest) (aiCompletion, error) {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return aiCompletion{}, fmt.Errorf("build ai request failed: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, metricsAIEndpoint(cfg.BaseURL), bytes.NewReader(body))
	if err != nil {
		return aiCompletion{}, fmt.Errorf("build ai request failed: %w", err)
	}
	setMetricsAIHeaders(req, cfg)
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return aiCompletion{}, fmt.Errorf("call metrics ai failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return aiCompletion{}, &aiCompletionResponseError{statusCode: resp.StatusCode, err: fmt.Errorf("metrics ai returned %d: %s", resp.StatusCode, string(respBody))}
	}
	completion, err := extractChatCompletion(respBody)
	if err != nil {
		return completion, &aiCompletionResponseError{err: err}
	}
	return completion, nil
}

func metricsAIChatMessages(prompt string) []chatMessage {
	return []chatMessage{
		{
			Role: "system",
			Content: []chatContent{{
				Type: "text",
				Text: "你是严谨的数据分析 Agent，擅长从研发效能指标中发现瓶颈并给出建设性建议。",
			}},
		},
		{
			Role: "user",
			Content: []chatContent{{
				Type: "text",
				Text: prompt,
			}},
		},
	}
}

func setMetricsAIHeaders(req *http.Request, cfg config.MetricsAIConf) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
	if strings.TrimSpace(cfg.Rule) != "" {
		req.Header.Set("Rule", strings.TrimSpace(cfg.Rule))
	}
	if strings.TrimSpace(cfg.AppID) != "" {
		req.Header.Set("app-id", strings.TrimSpace(cfg.AppID))
	}
}

func streamMetricsAI(ctx context.Context, cfg config.MetricsAIConf, prompt string, onDelta func(string) error) error {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	body, err := json.Marshal(chatCompletionRequest{
		Stream:   true,
		Model:    strings.TrimSpace(cfg.Model),
		Messages: metricsAIChatMessages(prompt),
	})
	if err != nil {
		return fmt.Errorf("build ai request failed: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, metricsAIEndpoint(cfg.BaseURL), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build ai request failed: %w", err)
	}
	setMetricsAIHeaders(req, cfg)
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return fmt.Errorf("call metrics ai failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return fmt.Errorf("metrics ai returned %d: %s", resp.StatusCode, string(respBody))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1024<<10)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			return nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content any `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chatContentText(chunk.Choices[0].Delta.Content)
		if delta != "" {
			if err := onDelta(delta); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read metrics ai stream failed: %w", err)
	}
	return nil
}

func metricsAIEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	if strings.HasSuffix(base, "/v1") {
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

func extractChatCompletion(body []byte) (aiCompletion, error) {
	var raw struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return aiCompletion{}, fmt.Errorf("decode metrics ai response failed: %w", err)
	}
	if len(raw.Choices) == 0 {
		return aiCompletion{}, errors.New("metrics ai response has no choices")
	}
	completion := aiCompletion{Text: chatContentText(raw.Choices[0].Message.Content), FinishReason: raw.Choices[0].FinishReason}
	if strings.TrimSpace(completion.Text) == "" {
		return completion, errors.New("metrics ai response is empty")
	}
	return completion, nil
}

func chatContentText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := m["text"].(string); ok {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}
