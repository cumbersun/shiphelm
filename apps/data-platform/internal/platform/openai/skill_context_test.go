package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	platformopenai "gateai_aicp/apps/data-platform/internal/platform/openai"
)

// Inspect the actual SDK wire payload, including compatibility modes where the
// schema is added to the system message. No real model or credentials are used.
func TestAnalyzeSkillContextMessageOrder(t *testing.T) {
	for _, responsesAPI := range []bool{false, true} {
		for _, format := range []string{"json_schema", "json_object", "none"} {
			for _, skill := range []string{"", "---\nname: test-skill\n---\nLoaded skill instructions"} {
				t.Run(fmt.Sprintf("responses=%t/format=%s/skill=%t", responsesAPI, format, skill != ""), func(t *testing.T) {
					var bodies []map[string]any
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var body map[string]any
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							t.Error(err)
						}
						bodies = append(bodies, body)
						if r.Header.Get("X-Test-Route") != "task-engine" {
							t.Error("request header was not preserved")
						}
						w.Header().Set("Content-Type", "application/json")
						if responsesAPI {
							fmt.Fprint(w, `{"id":"resp-1","status":"completed","model":"test-model","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{}"}]}]}`)
						} else {
							fmt.Fprint(w, `{"id":"chat-1","model":"test-model","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}]}`)
						}
					}))
					defer server.Close()
					client, err := platformopenai.NewClient(platformopenai.Config{
						APIKey: "test-key", BaseURL: server.URL, Model: "test-model",
						UseResponsesAPI: responsesAPI, ResponseFormat: format,
					})
					if err != nil {
						t.Fatal(err)
					}
					for _, input := range []string{`{"commentId":"a"}`, `{"commentId":"b"}`} {
						_, err := client.Analyze(context.Background(), platformopenai.AnalyzeRequest{
							Instructions: "Return indicators only", SkillContext: skill, Input: input,
							Schema: platformopenai.AIContextSchema(), Headers: map[string]string{"X-Test-Route": "task-engine"},
						})
						if err != nil {
							t.Fatal(err)
						}
						body := bodies[len(bodies)-1]
						if responsesAPI && skill == "" {
							// Other businesses keep the original instructions + string input.
							if body["input"] != input || !strings.HasPrefix(body["instructions"].(string), "Return indicators only") {
								t.Fatalf("legacy request changed: %#v", body)
							}
							continue
						}
						key := "messages"
						if responsesAPI {
							key = "input"
							if _, exists := body["instructions"]; exists {
								t.Fatal("system instructions duplicated outside three-part history")
							}
						}
						messages := body[key].([]any)
						roles := []string{"system", "user"}
						contents := []string{"Return indicators only", input}
						if skill != "" {
							roles = []string{"system", "user", "user"}
							contents = []string{"Return indicators only", skill, input}
						}
						if len(messages) != len(roles) {
							t.Fatalf("messages = %#v", messages)
						}
						for i, raw := range messages {
							message := raw.(map[string]any)
							if message["role"] != roles[i] {
								t.Fatalf("message %d role = %v", i, message["role"])
							}
							if i == 0 && format != "json_schema" {
								if !strings.Contains(message["content"].(string), `"schemaVersion"`) {
									t.Fatal("compatibility schema missing from system")
								}
							} else if message["content"] != contents[i] {
								t.Fatalf("message %d content changed", i)
							}
						}
						if len(bodies) == 2 && skill != "" && !reflect.DeepEqual(bodies[0][key].([]any)[:2], messages[:2]) {
							t.Fatal("static prefix changed with dynamic context")
						}
					}
				})
			}
		}
	}
}
