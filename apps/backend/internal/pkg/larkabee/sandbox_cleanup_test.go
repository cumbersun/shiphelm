package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAskReleasesExpertSandboxAfterStream(t *testing.T) {
	for _, expert := range []string{"codrive_abee_daily_editor", "codrive_abee_todo_extract", "codrive_abee_todo_review", "codrive_abee_lark_todo_query", "codrive_abee_daily_ordinary_summary", "codrive_abee", "codrive_abee_daily_summary", "codrive_abee_daily_verify"} {
		t.Run(expert, func(t *testing.T) {
			streamed := false
			cleaned := false
			sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !streamed {
					t.Error("closed before stream completed")
				}
				var body struct {
					Session struct {
						UserID   string `json:"user_id"`
						ThreadID string `json:"thread_id"`
					} `json:"session"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Session.UserID != "owner" || body.Session.ThreadID != "thread" {
					t.Errorf("wrong identity: %+v", body)
				}
				cleaned = true
				// Failed cleanup must never replace the answer.
				w.WriteHeader(503)
			}))
			defer sandbox.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/limen/api/v1/threads":
					fmt.Fprint(w, `{"thread_id":"thread"}`)
				case "/limen/api/v1/threads/thread/runs/stream":
					streamed = true
					fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"done\"}]}\n\n")
				default:
					t.Errorf("unexpected route: %s", r.URL.Path)
				}
			}))
			defer upstream.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: upstream.URL, AssistantID: "a", ExpertKey: expert, SandboxBaseURL: sandbox.URL}, upstream.Client())
			if err != nil {
				t.Fatal(err)
			}
			answer, err := client.Ask(context.Background(), AskInput{UserID: "owner", Prompt: "hello"})
			if err != nil || answer != "done" || !cleaned {
				t.Fatalf("answer=%q err=%v cleaned=%v", answer, err, cleaned)
			}
		})
	}
}
