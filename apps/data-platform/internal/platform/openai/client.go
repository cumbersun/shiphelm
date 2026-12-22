package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	sdkopenai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
)

type Config struct {
	APIKey          string
	BaseURL         string
	Model           string
	Timeout         time.Duration
	MaxOutputTokens int64
	ResponseFormat  string
	Headers         map[string]string
	UseResponsesAPI bool
}

type AnalyzeRequest struct {
	Instructions string
	// SkillContext is an optional, already-loaded skill sent as a separate user
	// message before dynamic Input. Empty preserves the original request shape.
	SkillContext string
	Input        string
	Schema       map[string]any
	Headers      map[string]string
	// Stream selects the upstream transport; Analyze still returns the complete result.
	Stream bool
}

type Usage struct {
	InputTokens       int64           `json:"inputTokens"`
	CachedInputTokens int64           `json:"cachedInputTokens"`
	CacheWriteTokens  int64           `json:"cacheWriteTokens"`
	OutputTokens      int64           `json:"outputTokens"`
	ReasoningTokens   int64           `json:"reasoningTokens"`
	TotalTokens       int64           `json:"totalTokens"`
	CacheHit          bool            `json:"cacheHit"`
	CacheHitRatio     float64         `json:"cacheHitRatio"`
	Raw               json.RawMessage `json:"raw,omitempty"`
}

type AnalyzeResponse struct {
	ResponseID string          `json:"responseId"`
	Model      string          `json:"model"`
	Output     json.RawMessage `json:"output"`
	Usage      Usage           `json:"usage"`
}

type Client struct {
	sdk             sdkopenai.Client
	model           string
	timeout         time.Duration
	maxOutputTokens int64
	responseFormat  string
	useResponsesAPI bool
}

const (
	responseFormatJSONSchema = "json_schema"
	responseFormatJSONObject = "json_object"
	responseFormatNone       = "none"
)

func NewClient(config Config) (*Client, error) {
	if strings.TrimSpace(config.APIKey) == "" || strings.TrimSpace(config.Model) == "" {
		return nil, errors.New("openai api key and model are required")
	}
	if config.Timeout <= 0 {
		config.Timeout = 60 * time.Second
	}
	responseFormat := strings.ToLower(strings.TrimSpace(config.ResponseFormat))
	if responseFormat == "" {
		responseFormat = responseFormatJSONSchema
	}
	if responseFormat != responseFormatJSONSchema && responseFormat != responseFormatJSONObject && responseFormat != responseFormatNone {
		return nil, fmt.Errorf("openai response format %q is invalid: use json_schema, json_object, or none", config.ResponseFormat)
	}
	options := []option.RequestOption{option.WithAPIKey(config.APIKey), option.WithMaxRetries(0)}
	if strings.TrimSpace(config.BaseURL) != "" {
		options = append(options, option.WithBaseURL(strings.TrimRight(config.BaseURL, "/")))
	}
	for _, key := range sortedHeaderKeys(config.Headers) {
		options = append(options, option.WithHeader(key, config.Headers[key]))
	}
	return &Client{
		sdk:             sdkopenai.NewClient(options...),
		model:           config.Model,
		timeout:         config.Timeout,
		maxOutputTokens: config.MaxOutputTokens,
		responseFormat:  responseFormat,
		useResponsesAPI: config.UseResponsesAPI,
	}, nil
}

// Analyze 隔离网关协议差异：默认 Chat Completions，显式配置后才使用 Responses。
// 网关不支持 json_schema 时把 Schema 写入提示词；输出的业务校验仍由 TaskEngine 负责。
func (client *Client) Analyze(ctx context.Context, request AnalyzeRequest) (AnalyzeResponse, error) {
	if strings.TrimSpace(request.Input) == "" || len(request.Schema) == 0 {
		return AnalyzeResponse{}, errors.New("openai input and response schema are required")
	}
	if client.responseFormat != responseFormatJSONSchema {
		schema, err := json.Marshal(request.Schema)
		if err != nil {
			return AnalyzeResponse{}, fmt.Errorf("encode OpenAI response schema: %w", err)
		}
		request.Instructions = strings.TrimSpace(request.Instructions) +
			"\n\nReturn exactly one JSON object matching the following JSON Schema. Do not use Markdown fences or add explanatory text:\n" + string(schema)
	}
	ctx, cancel := context.WithTimeout(ctx, client.timeout)
	defer cancel()
	if client.useResponsesAPI {
		return client.analyzeResponses(ctx, request)
	}
	return client.analyzeChatCompletions(ctx, request)
}

func (client *Client) analyzeResponses(ctx context.Context, request AnalyzeRequest) (AnalyzeResponse, error) {
	params := responses.ResponseNewParams{
		Input: responses.ResponseNewParamsInputUnion{OfString: sdkopenai.String(request.Input)},
		Model: client.model,
		Store: sdkopenai.Bool(false),
	}
	switch client.responseFormat {
	case responseFormatJSONSchema:
		params.Text = responses.ResponseTextConfigParam{
			Format: responses.ResponseFormatTextConfigUnionParam{
				OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
					Name:   "task_engine_ai_context",
					Schema: request.Schema,
					Strict: sdkopenai.Bool(true),
				},
			},
		}
	case responseFormatJSONObject:
		format := sdkopenai.ResponseFormatJSONObjectParam{Type: "json_object"}
		params.Text = responses.ResponseTextConfigParam{
			Format: responses.ResponseFormatTextConfigUnionParam{OfJSONObject: &format},
		}
	}
	if client.maxOutputTokens > 0 {
		params.MaxOutputTokens = sdkopenai.Int(client.maxOutputTokens)
	}
	if strings.TrimSpace(request.SkillContext) != "" {
		// Keep the same explicit system -> user skill -> user context history as
		// Chat Completions. Do not also send Instructions outside this history.
		messages := make(responses.ResponseInputParam, 0, 3)
		if strings.TrimSpace(request.Instructions) != "" {
			messages = append(messages, responses.ResponseInputItemParamOfMessage(request.Instructions, responses.EasyInputMessageRoleSystem))
		}
		messages = append(messages,
			responses.ResponseInputItemParamOfMessage(request.SkillContext, responses.EasyInputMessageRoleUser),
			responses.ResponseInputItemParamOfMessage(request.Input, responses.EasyInputMessageRoleUser))
		params.Input = responses.ResponseNewParamsInputUnion{OfInputItemList: messages}
	} else if strings.TrimSpace(request.Instructions) != "" {
		params.Instructions = sdkopenai.String(request.Instructions)
	}
	requestOptions := []option.RequestOption{
		option.WithRequestTimeout(client.timeout),
		option.WithJSONSet("stream", request.Stream),
	}
	for _, key := range sortedHeaderKeys(request.Headers) {
		requestOptions = append(requestOptions, option.WithHeader(key, request.Headers[key]))
	}
	var response *responses.Response
	var err error
	if request.Stream {
		stream := client.sdk.Responses.NewStreaming(ctx, params, requestOptions...)
		defer stream.Close()
		for stream.Next() {
			event := stream.Current()
			switch event.Type {
			case "response.completed", "response.failed", "response.incomplete":
				response = &event.Response
			case "error":
				return AnalyzeResponse{}, fmt.Errorf("OpenAI response stream error %s: %s", event.Code, event.Message)
			}
		}
		err = stream.Err()
	} else {
		response, err = client.sdk.Responses.New(ctx, params, requestOptions...)
	}
	if err != nil {
		return AnalyzeResponse{}, fmt.Errorf("create OpenAI response: %w", err)
	}
	if response == nil {
		return AnalyzeResponse{}, errors.New("OpenAI response stream ended without a terminal response")
	}
	result := analyzeResponseMetadata(response)
	if response.Status != responses.ResponseStatusCompleted {
		return result, fmt.Errorf("OpenAI response %s is not completed: %s", response.ID, response.Status)
	}
	output := []byte(response.OutputText())
	if !json.Valid(output) {
		return result, fmt.Errorf("OpenAI response %s contains invalid JSON", response.ID)
	}
	result.Output = append(json.RawMessage(nil), output...)
	return result, nil
}

func (client *Client) analyzeChatCompletions(ctx context.Context, request AnalyzeRequest) (AnalyzeResponse, error) {
	messages := make([]sdkopenai.ChatCompletionMessageParamUnion, 0, 3)
	if strings.TrimSpace(request.Instructions) != "" {
		messages = append(messages, sdkopenai.SystemMessage(request.Instructions))
	}
	if strings.TrimSpace(request.SkillContext) != "" {
		messages = append(messages, sdkopenai.UserMessage(request.SkillContext))
	}
	messages = append(messages, sdkopenai.UserMessage(request.Input))
	params := sdkopenai.ChatCompletionNewParams{
		Messages: messages,
		Model:    client.model,
		Store:    sdkopenai.Bool(false),
	}
	switch client.responseFormat {
	case responseFormatJSONSchema:
		params.ResponseFormat = sdkopenai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &sdkopenai.ResponseFormatJSONSchemaParam{
				JSONSchema: sdkopenai.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   "task_engine_ai_context",
					Schema: request.Schema,
					Strict: sdkopenai.Bool(true),
				},
			},
		}
	case responseFormatJSONObject:
		format := sdkopenai.ResponseFormatJSONObjectParam{Type: "json_object"}
		params.ResponseFormat = sdkopenai.ChatCompletionNewParamsResponseFormatUnion{OfJSONObject: &format}
	}
	// <= 0 时省略请求字段，表示客户端不设上限；模型或网关自身仍可能有输出限制。
	if client.maxOutputTokens > 0 {
		params.MaxTokens = sdkopenai.Int(client.maxOutputTokens)
	}
	requestOptions := []option.RequestOption{
		option.WithRequestTimeout(client.timeout),
		option.WithJSONSet("stream", request.Stream),
	}
	for _, key := range sortedHeaderKeys(request.Headers) {
		requestOptions = append(requestOptions, option.WithHeader(key, request.Headers[key]))
	}
	var completion *sdkopenai.ChatCompletion
	var err error
	if request.Stream {
		params.StreamOptions = sdkopenai.ChatCompletionStreamOptionsParam{IncludeUsage: sdkopenai.Bool(true)}
		stream := client.sdk.Chat.Completions.NewStreaming(ctx, params, requestOptions...)
		defer stream.Close()
		var accumulated sdkopenai.ChatCompletionAccumulator
		for stream.Next() {
			if !accumulated.AddChunk(stream.Current()) {
				return AnalyzeResponse{}, errors.New("OpenAI chat completion stream contains an invalid chunk")
			}
		}
		err = stream.Err()
		completion = &accumulated.ChatCompletion
	} else {
		// The gateway can return a JSON body labelled text/event-stream.
		// Read the bytes and decode the actual payload rather than the header.
		var body []byte
		requestOptions = append(requestOptions, option.WithResponseBodyInto(&body))
		completion, err = client.sdk.Chat.Completions.New(ctx, params, requestOptions...)
		if err == nil {
			if decodeErr := json.Unmarshal(body, &completion); decodeErr != nil {
				return AnalyzeResponse{}, fmt.Errorf("decode OpenAI chat completion: %w", decodeErr)
			}
		}
	}
	if err != nil {
		return AnalyzeResponse{}, fmt.Errorf("create OpenAI chat completion: %w", err)
	}
	// 先保留调用标识和用量，后续截断或 JSON 校验失败仍可记录真实请求成本。
	result := analyzeChatCompletionMetadata(completion)
	if len(completion.Choices) == 0 {
		return result, fmt.Errorf("OpenAI chat completion %s contains no choices", completion.ID)
	}
	choice := completion.Choices[0]
	if choice.FinishReason != "stop" {
		return result, fmt.Errorf("OpenAI chat completion %s is not completed: %s", completion.ID, choice.FinishReason)
	}
	output := []byte(choice.Message.Content)
	if !json.Valid(output) {
		return result, fmt.Errorf("OpenAI chat completion %s contains invalid JSON", completion.ID)
	}
	result.Output = append(json.RawMessage(nil), output...)
	return result, nil
}

func analyzeResponseMetadata(response *responses.Response) AnalyzeResponse {
	usage := response.Usage
	cacheRatio := float64(0)
	if usage.InputTokens > 0 {
		cacheRatio = float64(usage.InputTokensDetails.CachedTokens) / float64(usage.InputTokens)
		cacheRatio = math.Round(cacheRatio*10000) / 10000
	}
	return AnalyzeResponse{
		ResponseID: response.ID,
		Model:      response.Model,
		Usage: Usage{
			InputTokens:       usage.InputTokens,
			CachedInputTokens: usage.InputTokensDetails.CachedTokens,
			CacheWriteTokens:  usage.InputTokensDetails.CacheWriteTokens,
			OutputTokens:      usage.OutputTokens,
			ReasoningTokens:   usage.OutputTokensDetails.ReasoningTokens,
			TotalTokens:       usage.TotalTokens,
			CacheHit:          usage.InputTokensDetails.CachedTokens > 0,
			CacheHitRatio:     cacheRatio,
			Raw:               json.RawMessage(usage.RawJSON()),
		},
	}
}

func analyzeChatCompletionMetadata(completion *sdkopenai.ChatCompletion) AnalyzeResponse {
	usage := completion.Usage
	cacheRatio := float64(0)
	if usage.PromptTokens > 0 {
		cacheRatio = float64(usage.PromptTokensDetails.CachedTokens) / float64(usage.PromptTokens)
		cacheRatio = math.Round(cacheRatio*10000) / 10000
	}
	return AnalyzeResponse{
		ResponseID: completion.ID,
		Model:      completion.Model,
		Usage: Usage{
			InputTokens:       usage.PromptTokens,
			CachedInputTokens: usage.PromptTokensDetails.CachedTokens,
			OutputTokens:      usage.CompletionTokens,
			ReasoningTokens:   usage.CompletionTokensDetails.ReasoningTokens,
			TotalTokens:       usage.TotalTokens,
			CacheHit:          usage.PromptTokensDetails.CachedTokens > 0,
			CacheHitRatio:     cacheRatio,
			Raw:               json.RawMessage(usage.RawJSON()),
		},
	}
}

func sortedHeaderKeys(headers map[string]string) []string {
	keys := make([]string, 0, len(headers))
	for key, value := range headers {
		if strings.TrimSpace(key) != "" && value != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func AIContextSchema() map[string]any {
	stringOrNull := map[string]any{"type": []string{"string", "null"}}
	confidence := map[string]any{"type": "string", "enum": []string{"HIGH", "MEDIUM", "LOW"}}
	evidence := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"sourceType", "referenceId", "quote"},
		"properties": map[string]any{
			"sourceType":  map[string]any{"type": "string", "enum": []string{"WORK_ITEM_COMMENT", "REQUIREMENT_COMMENT", "ABEE_REPLY"}},
			"referenceId": map[string]any{"type": "string"},
			"quote":       map[string]any{"type": "string"},
		},
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"schemaVersion", "analysisReason", "targetComment", "affectedWorkItemIds", "signals", "progress", "scheduleRequest"},
		"properties": map[string]any{
			"schemaVersion": map[string]any{"type": "string", "const": "ai-context.v1"},
			"analysisReason": map[string]any{
				"type":        "string",
				"description": "基于评论证据简要说明信号分类和影响范围的判定依据；无信号时说明原因。非空字符串，只给出结论依据摘要，不输出内部推理过程。",
			},
			"targetComment": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"commentId", "commentRevision"},
				"properties": map[string]any{
					"commentId":       map[string]any{"type": "string"},
					"commentRevision": map[string]any{"type": "integer", "minimum": 1},
				},
			},
			"affectedWorkItemIds": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
			"signals": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"type", "state", "subject", "relatedPerson", "expectedDate", "confidence", "evidence"},
					"properties": map[string]any{
						"type":          map[string]any{"type": "string", "enum": []string{"EXPLICIT_BLOCKER", "POSSIBLE_BLOCKER", "BLOCKER_RESOLVED", "PROGRESS_UPDATE", "CLAIMED_COMPLETE", "SCHEDULE_CHANGE_REQUEST", "REQUIREMENT_IMPACT"}},
						"state":         map[string]any{"type": "string", "enum": []string{"ACTIVE", "RESOLVED"}},
						"subject":       map[string]any{"type": "string"},
						"relatedPerson": map[string]any{"type": "string"},
						"expectedDate":  stringOrNull,
						"confidence":    confidence,
						"evidence":      map[string]any{"type": "array", "items": evidence},
					},
				},
			},
			"progress": map[string]any{
				"anyOf": []any{
					map[string]any{"type": "null"},
					map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"required":             []string{"state", "remainingWork"},
						"properties": map[string]any{
							"state":         map[string]any{"type": "string", "enum": []string{"NOT_STARTED", "PARTIAL", "NEAR_COMPLETE", "COMPLETE", "UNKNOWN"}},
							"remainingWork": map[string]any{"type": "string"},
						},
					},
				},
			},
			"scheduleRequest": map[string]any{
				"anyOf": []any{
					map[string]any{"type": "null"},
					map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"required":             []string{"requestedStartAt", "requestedEndAt", "reason", "confidence", "evidence"},
						"properties": map[string]any{
							"requestedStartAt": stringOrNull,
							"requestedEndAt":   stringOrNull,
							"reason":           map[string]any{"type": "string"},
							"confidence":       confidence,
							"evidence":         map[string]any{"type": "array", "items": evidence},
						},
					},
				},
			},
		},
	}
}
