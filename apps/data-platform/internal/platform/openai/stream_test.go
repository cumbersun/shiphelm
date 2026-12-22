package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	platformopenai "gateai_aicp/apps/data-platform/internal/platform/openai"
)

func TestAnalyzeStreamControlledByCaller(t *testing.T) {
	for _, responsesAPI := range []bool{false, true} {
		for _, streaming := range []bool{false, true} {
			t.Run(fmt.Sprintf("responses=%t/stream=%t", responsesAPI, streaming), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if got, exists := body["stream"]; !exists || got != streaming {
						t.Errorf("stream = %v (present=%t), want %t", got, exists, streaming)
					}
					response := `{"id":"result-1","model":"test-model","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{}"}]}],"usage":{"input_tokens":2,"output_tokens":1,"total_tokens":3}}`
					if !streaming {
						w.Header().Set("Content-Type", "application/json")
						if !responsesAPI {
							response = `{"id":"result-1","model":"test-model","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`
						}
						fmt.Fprint(w, response)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					if responsesAPI {
						fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", response)
						return
					}
					for _, chunk := range []string{
						`{"id":"result-1","object":"chat.completion.chunk","model":"test-model","choices":[{"index":0,"delta":{"role":"assistant","content":"{"}}]}`,
						`{"id":"result-1","object":"chat.completion.chunk","model":"test-model","choices":[{"index":0,"delta":{"content":"}"},"finish_reason":"stop"}]}`,
						`{"id":"result-1","object":"chat.completion.chunk","model":"test-model","choices":[],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`,
						`[DONE]`,
					} {
						fmt.Fprintf(w, "data: %s\n\n", chunk)
					}
				}))
				defer server.Close()
				client, err := platformopenai.NewClient(platformopenai.Config{APIKey: "test-key", BaseURL: server.URL, Model: "test-model", UseResponsesAPI: responsesAPI})
				if err != nil {
					t.Fatal(err)
				}
				result, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema(), Stream: streaming})
				if err != nil {
					t.Fatal(err)
				}
				if string(result.Output) != "{}" || result.ResponseID != "result-1" || result.Model != "test-model" || result.Usage.TotalTokens != 3 {
					t.Fatalf("result = %#v", result)
				}
			})
		}
	}
}

func TestAnalyzeRejectsFailedOrIncompleteStreams(t *testing.T) {
	for _, tc := range []struct {
		name         string
		responsesAPI bool
		body         string
	}{
		{"chat error", false, "data: {\"error\":{\"message\":\"upstream failed\",\"type\":\"server_error\"}}\n\n"},
		{"chat incomplete", false, "data: {\"id\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"{}\"}}]}\n\n"},
		{"responses error", true, "event: error\ndata: {\"type\":\"error\",\"message\":\"upstream failed\",\"code\":\"server_error\"}\n\n"},
		{"responses incomplete", true, "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"id\":\"resp-1\",\"status\":\"incomplete\"}}\n\n"},
		{"responses missing terminal event", true, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-1\",\"status\":\"in_progress\"}}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := platformopenai.NewClient(platformopenai.Config{APIKey: "test-key", BaseURL: server.URL, Model: "test-model", UseResponsesAPI: tc.responsesAPI})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{Input: "{}", Schema: platformopenai.AIContextSchema(), Stream: true}); err == nil {
				t.Fatal("Analyze() accepted failed or incomplete stream")
			}
		})
	}
}
