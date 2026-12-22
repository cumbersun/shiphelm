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

func TestClientAskCreatesThreadAndReturnsLatestAssistantText(t *testing.T) {
	t.Helper()

	var sawConfig, sawThread, sawRun bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie("aicp_token"); err != nil || cookie.Value != "session-local" {
			t.Fatalf("request lacks Abee session cookie: cookie=%#v err=%v", cookie, err)
		}
		if r.Header.Get("X-Limen-Codrive-Space-Id") != "6c6c376f-d0c1-49e3-a708-64c7b11f43fc" {
			t.Fatalf("request lacks space header: %q", r.Header.Get("X-Limen-Codrive-Space-Id"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/abee/config":
			sawConfig = true
			writeJSON(t, w, map[string]any{
				"code": 200,
				"data": map[string]any{
					"limen": map[string]any{"assistant_id": "assistant-local"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/abee/limen/threads":
			sawThread = true
			var body map[string]any
			decodeJSON(t, r, &body)
			metadata, _ := body["metadata"].(map[string]any)
			if metadata["create_source"] != "codrive-abee-lark" {
				t.Fatalf("unexpected thread metadata: %#v", metadata)
			}
			writeJSON(t, w, map[string]any{"thread_id": "thread-local"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/abee/limen/threads/thread-local/runs/stream":
			sawRun = true
			var body map[string]any
			decodeJSON(t, r, &body)
			if body["assistant_id"] != "assistant-local" {
				t.Fatalf("unexpected assistant_id: %#v", body["assistant_id"])
			}
			config, _ := body["config"].(map[string]any)
			configurable, _ := config["configurable"].(map[string]any)
			for _, key := range []string{"title_enabled", "suggestions_enabled"} {
				if configurable[key] != false {
					t.Errorf("%s must be explicitly false, got %#v", key, configurable[key])
				}
			}
			if configurable["model_name"] != defaultModelName {
				t.Fatalf("unexpected model_name: %#v", configurable["model_name"])
			}
			if body["stream_resumable"] != true || body["on_disconnect"] != "continue" {
				t.Fatalf("run is not resumable: %#v", body)
			}

			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\n")
			fmt.Fprint(w, `data: {"messages":[{"type":"human","content":"query"},{"type":"ai","content":[{"type":"text","text":"REQ-100 "},{"type":"text","text":"本地需求"}]}]}`)
			fmt.Fprint(w, "\n\n")
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BackendURL:   server.URL,
		SessionToken: "session-local",
		SpaceID:      "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
	}, server.Client())
	reply, err := client.Ask(context.Background(), AskInput{Prompt: "query"})
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if reply != "REQ-100 本地需求" {
		t.Fatalf("Ask() reply = %q", reply)
	}
	if !sawConfig || !sawThread || !sawRun {
		t.Fatalf("missing calls: config=%v thread=%v run=%v", sawConfig, sawThread, sawRun)
	}
}

func TestClientAskSurfacesBackendErrorWithoutLeakingBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/abee/limen/threads" {
			http.Error(w, "sensitive upstream details", http.StatusBadGateway)
			return
		}
		writeJSON(t, w, map[string]any{
			"code": 200,
			"data": map[string]any{"limen": map[string]any{"assistant_id": "assistant-local"}},
		})
	}))
	defer server.Close()

	client := NewClient(ClientConfig{BackendURL: server.URL}, server.Client())
	_, err := client.Ask(context.Background(), AskInput{Prompt: "query"})
	if err == nil {
		t.Fatal("Ask() error = nil, want non-nil")
	}
	if strings.Contains(err.Error(), "sensitive upstream details") {
		t.Fatalf("Ask() leaked response body: %v", err)
	}
}

func TestClientPreflightStillChecksBackendWhenAssistantIDIsOverridden(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{BackendURL: server.URL, AssistantID: "assistant-local"}, server.Client())
	_, err := client.Preflight(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("Preflight() error = %v, want backend HTTP 503", err)
	}
}

func decodeJSON(t *testing.T, r *http.Request, target any) {
	t.Helper()
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		t.Fatalf("decode request: %v", err)
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}
