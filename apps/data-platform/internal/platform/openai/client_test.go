package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	platformopenai "gateai_aicp/apps/data-platform/internal/platform/openai"
)

func TestAnalyzeUsesResponsesAPIWhenEnabled(t *testing.T) {
	t.Parallel()

	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("path = %q, want /v1/responses", r.URL.Path)
		}
		if got := r.Header.Get("X-Gateway-Route"); got != "task-engine" {
			t.Errorf("X-Gateway-Route = %q", got)
		}
		if got := r.Header.Get("traceparent"); got != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
			t.Errorf("traceparent = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"resp-1","object":"response","created_at":1,"status":"completed","model":"test-model",
			"output":[{"id":"msg-1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"schemaVersion\":\"ai-context.v1\",\"targetComment\":{\"commentId\":\"comment-1\",\"commentRevision\":2},\"affectedWorkItemIds\":[\"work-1\"],\"signals\":[],\"progress\":null,\"scheduleRequest\":null}","annotations":[],"logprobs":[]}]}],
			"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40,"cache_write_tokens":5},"output_tokens":20,"output_tokens_details":{"reasoning_tokens":3},"total_tokens":120}
		}`))
	}))
	defer server.Close()

	client, err := platformopenai.NewClient(platformopenai.Config{
		APIKey: "test-key", BaseURL: server.URL + "/v1", Model: "test-model",
		Timeout: time.Second, MaxOutputTokens: 512,
		Headers: map[string]string{"X-Gateway-Route": "task-engine"}, UseResponsesAPI: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{
		Instructions: "return indicators only",
		Input:        `{"target_comment":{"comment_id":"comment-1"}}`,
		Schema:       platformopenai.AIContextSchema(),
		Headers: map[string]string{
			"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		},
	})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.ResponseID != "resp-1" || result.Usage.CachedInputTokens != 40 || !result.Usage.CacheHit || result.Usage.CacheHitRatio != 0.4 {
		t.Fatalf("result = %#v", result)
	}
	if body["store"] != false || body["model"] != "test-model" || body["max_output_tokens"] != float64(512) {
		t.Fatalf("request body = %#v", body)
	}
	text, ok := body["text"].(map[string]any)
	if !ok {
		t.Fatalf("text = %#v", body["text"])
	}
	format, ok := text["format"].(map[string]any)
	if !ok || format["type"] != "json_schema" || format["strict"] != true {
		t.Fatalf("text.format = %#v", text["format"])
	}
	schema, ok := format["schema"].(map[string]any)
	if !ok {
		t.Fatalf("text.format.schema = %#v", format["schema"])
	}
	required, ok := schema["required"].([]any)
	if !ok || !contains(required, "affectedWorkItemIds") {
		t.Fatalf("schema.required = %#v", schema["required"])
	}
}

func TestAnalyzeUsesChatCompletionsByDefault(t *testing.T) {
	t.Parallel()

	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("X-Gateway-Route"); got != "task-engine" {
			t.Errorf("X-Gateway-Route = %q", got)
		}
		if got := r.Header.Get("traceparent"); got != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
			t.Errorf("traceparent = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"test-model",
			"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"schemaVersion\":\"ai-context.v1\",\"targetComment\":{\"commentId\":\"comment-1\",\"commentRevision\":2},\"affectedWorkItemIds\":[\"work-1\"],\"signals\":[],\"progress\":null,\"scheduleRequest\":null}"}}],
			"usage":{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":40},"completion_tokens":20,"completion_tokens_details":{"reasoning_tokens":3},"total_tokens":120}
		}`))
	}))
	defer server.Close()

	client, err := platformopenai.NewClient(platformopenai.Config{
		APIKey: "test-key", BaseURL: server.URL + "/v1", Model: "test-model",
		Timeout: time.Second, MaxOutputTokens: 512,
		Headers: map[string]string{"X-Gateway-Route": "task-engine"},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{
		Instructions: "return indicators only",
		Input:        `{"target_comment":{"comment_id":"comment-1"}}`,
		Schema:       platformopenai.AIContextSchema(),
		Headers: map[string]string{
			"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		},
	})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.ResponseID != "chatcmpl-1" || result.Usage.CachedInputTokens != 40 || !result.Usage.CacheHit || result.Usage.CacheHitRatio != 0.4 {
		t.Fatalf("result = %#v", result)
	}
	if body["store"] != false || body["model"] != "test-model" || body["max_tokens"] != float64(512) {
		t.Fatalf("request body = %#v", body)
	}
	if stream, exists := body["stream"]; !exists || stream != false {
		t.Fatalf("stream = %#v (present=%t), want explicit false", stream, exists)
	}
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %#v", body["messages"])
	}
	responseFormat, ok := body["response_format"].(map[string]any)
	if !ok || responseFormat["type"] != "json_schema" {
		t.Fatalf("response_format = %#v", body["response_format"])
	}
	jsonSchema, ok := responseFormat["json_schema"].(map[string]any)
	if !ok || jsonSchema["name"] != "task_engine_ai_context" || jsonSchema["strict"] != true {
		t.Fatalf("response_format.json_schema = %#v", responseFormat["json_schema"])
	}
}

func TestAnalyzeChatCompletionsDecodesJSONWithMislabelledContentType(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if stream, exists := body["stream"]; !exists || stream != false {
			t.Errorf("stream = %#v (present=%t), want explicit false", stream, exists)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-json","object":"chat.completion","created":1,"model":"test-model","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	}))
	defer server.Close()
	client, err := platformopenai.NewClient(platformopenai.Config{APIKey: "test-key", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema(), Stream: false})
	if err != nil {
		t.Fatal(err)
	}
	if result.ResponseID != "chatcmpl-json" || result.Model != "test-model" || string(result.Output) != `{"ok":true}` || result.Usage.TotalTokens != 5 {
		t.Fatalf("result = %#v", result)
	}
}

func TestAnalyzeSupportsResponseFormatCompatibilityModes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		responseFormat  string
		useResponsesAPI bool
		path            string
		responseBody    string
		assertBody      func(*testing.T, map[string]any)
	}{
		{
			name:           "chat completions omits unsupported response format",
			responseFormat: "none",
			path:           "/v1/chat/completions",
			responseBody: `{
				"id":"chatcmpl-none","object":"chat.completion","created":1,"model":"test-model",
				"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],
				"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}
			}`,
			assertBody: func(t *testing.T, body map[string]any) {
				t.Helper()
				if _, exists := body["response_format"]; exists {
					t.Fatalf("response_format = %#v, want omitted", body["response_format"])
				}
				messages, ok := body["messages"].([]any)
				if !ok || len(messages) < 1 {
					t.Fatalf("messages = %#v", body["messages"])
				}
				systemMessage, ok := messages[0].(map[string]any)
				if !ok || !strings.Contains(fmt.Sprint(systemMessage["content"]), `"schemaVersion"`) {
					t.Fatalf("system message does not contain JSON Schema: %#v", systemMessage)
				}
			},
		},
		{
			name:            "responses uses legacy json object mode",
			responseFormat:  "json_object",
			useResponsesAPI: true,
			path:            "/v1/responses",
			responseBody: `{
				"id":"resp-json-object","object":"response","created_at":1,"status":"completed","model":"test-model",
				"output":[{"id":"msg-1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{}","annotations":[],"logprobs":[]}]}],
				"usage":{"input_tokens":1,"input_tokens_details":{},"output_tokens":1,"output_tokens_details":{},"total_tokens":2}
			}`,
			assertBody: func(t *testing.T, body map[string]any) {
				t.Helper()
				textConfig, ok := body["text"].(map[string]any)
				format, formatOK := textConfig["format"].(map[string]any)
				if !ok || !formatOK || format["type"] != "json_object" {
					t.Fatalf("text.format = %#v", textConfig["format"])
				}
				if !strings.Contains(fmt.Sprint(body["instructions"]), `"schemaVersion"`) {
					t.Fatalf("instructions do not contain JSON Schema: %#v", body["instructions"])
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var body map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("path = %q, want %s", r.URL.Path, tc.path)
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.responseBody))
			}))
			defer server.Close()

			client, err := platformopenai.NewClient(platformopenai.Config{
				APIKey:          "test-key",
				BaseURL:         server.URL + "/v1",
				Model:           "test-model",
				Timeout:         time.Second,
				ResponseFormat:  tc.responseFormat,
				UseResponsesAPI: tc.useResponsesAPI,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Instructions: "return JSON", Input: "{}", Schema: platformopenai.AIContextSchema()}); err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			tc.assertBody(t, body)
		})
	}
}

func TestAnalyzeOmitsOutputTokenLimitWhenNonPositive(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		useResponsesAPI  bool
		maxOutputTokens  int64
		path             string
		outputLimitField string
		responseBody     string
	}{
		{
			name:             "chat completions zero",
			maxOutputTokens:  0,
			path:             "/v1/chat/completions",
			outputLimitField: "max_tokens",
			responseBody: `{
				"id":"chatcmpl-unlimited","object":"chat.completion","created":1,"model":"test-model",
				"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],
				"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}
			}`,
		},
		{
			name:             "responses negative",
			useResponsesAPI:  true,
			maxOutputTokens:  -1,
			path:             "/v1/responses",
			outputLimitField: "max_output_tokens",
			responseBody: `{
				"id":"resp-unlimited","object":"response","created_at":1,"status":"completed","model":"test-model",
				"output":[{"id":"msg-1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{}","annotations":[],"logprobs":[]}]}],
				"usage":{"input_tokens":1,"input_tokens_details":{},"output_tokens":1,"output_tokens_details":{},"total_tokens":2}
			}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var body map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("path = %q, want %s", r.URL.Path, tc.path)
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.responseBody))
			}))
			defer server.Close()

			client, err := platformopenai.NewClient(platformopenai.Config{
				APIKey:          "test-key",
				BaseURL:         server.URL + "/v1",
				Model:           "test-model",
				Timeout:         time.Second,
				MaxOutputTokens: tc.maxOutputTokens,
				UseResponsesAPI: tc.useResponsesAPI,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema()}); err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if _, exists := body[tc.outputLimitField]; exists {
				t.Fatalf("request body contains %q: %#v", tc.outputLimitField, body)
			}
		})
	}
}

func TestAnalyzeChatCompletionsRejectsIncompleteAndInvalidJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "length finish reason", body: `{
			"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"test-model",
			"choices":[{"index":0,"finish_reason":"length","message":{"role":"assistant","content":"{}"}}],
			"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}
		}`},
		{name: "invalid json output", body: `{
			"id":"chatcmpl-2","object":"chat.completion","created":1,"model":"test-model",
			"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"not-json"}}],
			"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}
		}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := platformopenai.NewClient(platformopenai.Config{APIKey: "key", BaseURL: server.URL, Model: "test-model", Timeout: time.Second})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema()}); err == nil {
				t.Fatal("Analyze() error = nil")
			}
		})
	}
}

func contains(values []any, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestAnalyzeRejectsNonCompletedAndInvalidJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "incomplete", body: `{"id":"resp-1","status":"incomplete","model":"test-model","output":[],"usage":{"input_tokens":1,"input_tokens_details":{},"output_tokens":0,"output_tokens_details":{},"total_tokens":1}}`},
		{name: "invalid json output", body: `{"id":"resp-2","status":"completed","model":"test-model","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"not-json"}]}],"usage":{"input_tokens":1,"input_tokens_details":{},"output_tokens":1,"output_tokens_details":{},"total_tokens":2}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := platformopenai.NewClient(platformopenai.Config{APIKey: "key", BaseURL: server.URL, Model: "test-model", Timeout: time.Second, UseResponsesAPI: true})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema()}); err == nil {
				t.Fatal("Analyze() error = nil")
			}
		})
	}
}

func TestAnalyzeReturnsUsageForNonCompletedResponse(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"resp-incomplete","status":"incomplete","model":"test-model","output":[],
			"usage":{"input_tokens":17,"input_tokens_details":{"cached_tokens":7},"output_tokens":3,"output_tokens_details":{"reasoning_tokens":2},"total_tokens":20}
		}`))
	}))
	defer server.Close()

	client, err := platformopenai.NewClient(platformopenai.Config{APIKey: "key", BaseURL: server.URL, Model: "test-model", Timeout: time.Second, UseResponsesAPI: true})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema()})
	if err == nil {
		t.Fatal("Analyze() error = nil")
	}
	if result.ResponseID != "resp-incomplete" || result.Model != "test-model" || result.Usage.TotalTokens != 20 || result.Usage.CachedInputTokens != 7 {
		t.Fatalf("result = %#v", result)
	}
}

func TestNewClientRejectsInvalidConfig(t *testing.T) {
	t.Parallel()
	if _, err := platformopenai.NewClient(platformopenai.Config{}); err == nil {
		t.Fatal("NewClient() error = nil")
	}
	if _, err := platformopenai.NewClient(platformopenai.Config{APIKey: "key", Model: "model", ResponseFormat: "xml"}); err == nil {
		t.Fatal("NewClient() response format error = nil")
	}
}
