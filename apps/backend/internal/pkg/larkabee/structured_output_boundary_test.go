package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStructuredResponseBoundaryIsLastWithoutChangingOrdinaryChat(t *testing.T) {
	for _, structured := range []bool{false, true} {
		t.Run(fmt.Sprint(structured), func(t *testing.T) {
			const example = `{"schema_version":"2","coverage":[],"candidates":[]}`
			prompt := "业务证据及实际输出范围\n本轮附件/只读工具边界"
			got := ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/limen/api/v1/threads" {
					fmt.Fprint(w, `{"thread_id":"thread"}`)
					return
				}
				var body struct {
					Input struct {
						Messages []struct {
							Content string `json:"content"`
						} `json:"messages"`
					} `json:"input"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if len(body.Input.Messages) != 1 {
					t.Fatal("unexpected message count")
				}
				got = body.Input.Messages[0].Content
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, sse("values", `{"messages":[{"type":"ai","content":"{}"}]}`))
			}))
			defer server.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a"}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = client.AskWithSnapshot(context.Background(), AskInput{Prompt: prompt, StructuredOutput: structured, OutputExample: example})
			if err != nil {
				t.Fatal(err)
			}
			if !structured {
				if got != prompt {
					t.Fatal("ordinary conversation forced into JSON")
				}
				return
			}
			if !strings.HasPrefix(got, prompt) || !strings.HasSuffix(got, example) || strings.Count(got, "最终响应格式：") != 1 || !strings.Contains(got, "不要开场白") {
				t.Fatalf("output instruction/example drowned by later payload: %q", got)
			}
		})
	}
}
