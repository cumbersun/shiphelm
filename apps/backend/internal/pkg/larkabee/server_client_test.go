package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerClientAskCallsLimenWithoutBrowserCookie(t *testing.T) {
	var sawThread, sawRun bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie := r.Header.Get("Cookie"); cookie != "" {
			t.Fatalf("server-side Limen request must not use browser cookie: %q", cookie)
		}
		if got := r.Header.Get("X-Limen-Codrive-Token"); got != "configured-by-yaml" {
			t.Fatalf("unexpected Limen token header: %q", got)
		}
		// GA-1887：业务接入令牌必须随 threads/runs 每个请求带上，否则 limen 403 model_token_denied。
		if got := r.Header.Get("X-Limen-Token"); got != "sk-limen-test" {
			t.Fatalf("unexpected X-Limen-Token header: %q", got)
		}
		if got := r.Header.Get("X-Gate-User-Id"); got != "user-local" {
			t.Fatalf("unexpected user header: %q", got)
		}
		if got := r.Header.Get("X-Gate-Ai-Source"); got != "codriver-lark-abee" {
			t.Fatalf("unexpected source header: %q", got)
		}
		if got := r.Header.Get("X-Limen-Codrive-Space-Id"); got != "6c6c376f-d0c1-49e3-a708-64c7b11f43fc" {
			t.Fatalf("unexpected space header: %q", got)
		}
		if strings.TrimSpace(r.Header.Get("X-Request-Id")) == "" {
			t.Fatal("server-side Limen request lacks request id")
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/limen/api/v1/threads":
			sawThread = true
			var body map[string]any
			decodeJSON(t, r, &body)
			metadata, _ := body["metadata"].(map[string]any)
			if metadata["create_source"] != "codrive-abee-lark" {
				t.Fatalf("unexpected thread metadata: %#v", metadata)
			}
			writeJSON(t, w, map[string]any{"thread_id": "thread-local"})
		case r.Method == http.MethodPost && r.URL.Path == "/limen/api/v1/threads/thread-local/runs/stream":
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
			if configurable["model_name"] != "model-local" {
				t.Fatalf("unexpected model_name: %#v", configurable["model_name"])
			}
			experts, _ := configurable["expert_mode"].([]any)
			if len(experts) != 1 || experts[0] != "codrive_abee" {
				t.Fatalf("unexpected expert_mode: %#v", configurable["expert_mode"])
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: values\n")
			fmt.Fprint(w, `data: {"messages":[{"type":"ai","content":"REQ-100 本地需求"}]}`)
			fmt.Fprint(w, "\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewServerClient(ServerClientConfig{
		BaseURL:     server.URL,
		AssistantID: "assistant-local",
		ModelName:   "model-local",
		ExpertKey:   "codrive_abee",
		AccessToken: "configured-by-yaml",
		LimenToken:  "  sk-limen-test  ",
		SpaceID:     "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
	}, server.Client())
	if err != nil {
		t.Fatalf("NewServerClient() error = %v", err)
	}

	reply, err := client.Ask(context.Background(), AskInput{Prompt: "query", UserID: "user-local"})
	if err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
	if reply != "REQ-100 本地需求" {
		t.Fatalf("Ask() reply = %q", reply)
	}
	if !sawThread || !sawRun {
		t.Fatalf("missing Limen calls: thread=%v run=%v", sawThread, sawRun)
	}
}

func TestNewServerClientRequiresEndpointAssistantAndValidSpace(t *testing.T) {
	tests := []struct {
		name   string
		config ServerClientConfig
		want   string
	}{
		{name: "base URL", config: ServerClientConfig{AssistantID: "a"}, want: "base URL"},
		{name: "assistant", config: ServerClientConfig{BaseURL: "https://limen.example"}, want: "assistant"},
		{name: "space", config: ServerClientConfig{BaseURL: "https://limen.example", AssistantID: "a", SpaceID: "not-a-uuid"}, want: "space"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewServerClient(tt.config, nil)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.want)) {
				t.Fatalf("NewServerClient() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestServerClientErrorDoesNotLeakLimenResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream secret details", http.StatusUnauthorized)
	}))
	defer server.Close()

	client, err := NewServerClient(ServerClientConfig{
		BaseURL:     server.URL,
		AssistantID: "assistant-local",
	}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Ask(context.Background(), AskInput{Prompt: "query", UserID: "user-local"})
	if err == nil {
		t.Fatal("Ask() error = nil, want non-nil")
	}
	if strings.Contains(err.Error(), "upstream secret details") {
		t.Fatalf("Ask() leaked response body: %v", err)
	}
}

func TestServerClientAllowsEmptyLimenTokenForValidationStage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Limen-Codrive-Token"); got != "" {
			t.Fatalf("unexpected Limen token: %q", got)
		}
		if _, present := r.Header["X-Limen-Token"]; present {
			t.Fatalf("empty Limen.Token must not send X-Limen-Token header: %q", r.Header.Get("X-Limen-Token"))
		}
		if r.URL.Path == "/limen/api/v1/threads" {
			writeJSON(t, w, map[string]any{"thread_id": "thread-local"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
	}))
	defer server.Close()

	client, err := NewServerClient(ServerClientConfig{
		BaseURL:     server.URL,
		AssistantID: "assistant-local",
	}, server.Client())
	if err != nil {
		t.Fatalf("NewServerClient() error = %v", err)
	}
	if _, err := client.Ask(context.Background(), AskInput{Prompt: "query", UserID: "user-local"}); err != nil {
		t.Fatalf("Ask() error = %v", err)
	}
}

func TestServerClientThinkingSwitchOnlyWhenDisabled(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		for _, files := range [][]map[string]any{nil, {{"file_id": "fid-1"}}} {
			name := fmt.Sprintf("disabled=%v/files=%d", disabled, len(files))
			t.Run(name, func(t *testing.T) {
				var sawRun bool
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/limen/api/v1/threads":
						writeJSON(t, w, map[string]any{"thread_id": "thread-thinking"})
					case "/limen/api/v1/threads/thread-thinking/runs/stream":
						sawRun = true
						var body map[string]any
						decodeJSON(t, r, &body)
						config, _ := body["config"].(map[string]any)
						configurable, _ := config["configurable"].(map[string]any)
						value, present := configurable["thinking_enabled"]
						if disabled && (!present || value != false) {
							t.Errorf("thinking_enabled must be explicit false, got %#v present=%v", value, present)
						}
						if !disabled && present {
							t.Errorf("thinking_enabled must be absent by default, got %#v", value)
						}
						wantExpert := "text-expert"
						if len(files) > 0 {
							wantExpert = "multimodal-expert"
						}
						experts, _ := configurable["expert_mode"].([]any)
						if len(experts) != 1 || experts[0] != wantExpert {
							t.Errorf("unexpected expert_mode: %#v", configurable["expert_mode"])
						}
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"{}\"}]}\n\n")
					default:
						http.NotFound(w, r)
					}
				}))
				defer server.Close()
				client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "assistant", ExpertKey: "multimodal-expert", TextExpertKey: "text-expert", LimenToken: "token", DisableThinking: disabled}, server.Client())
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := client.AskWithSnapshot(context.Background(), AskInput{Prompt: "contract", Files: files}); err != nil {
					t.Fatal(err)
				}
				if !sawRun {
					t.Fatal("run request was not sent")
				}
			})
		}
	}
}

// ISH/Limen 的明确拒绝以 {"error":"CODE"} 返回；调用方要能据此区分身份、发布、停用等原因，
// 但响应体其余内容可能夹带上游文本，绝不能进错误信息。
func TestServerClientSurfacesValidatedLimenErrorCode(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		wantText string
		wantCode string
	}{
		{name: "actor or space denied", status: http.StatusForbidden, body: `{"error":"ACTOR_OR_SPACE_DENIED"}`, wantText: "create Abee thread: HTTP 403 ACTOR_OR_SPACE_DENIED", wantCode: "ACTOR_OR_SPACE_DENIED"},
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":"UNAUTHORIZED"}`, wantText: "create Abee thread: HTTP 401 UNAUTHORIZED", wantCode: "UNAUTHORIZED"},
		{name: "malformed json", status: http.StatusForbidden, body: `{"error":"ACTOR_OR`, wantText: "create Abee thread: HTTP 403"},
		{name: "plain text body", status: http.StatusForbidden, body: "upstream secret details", wantText: "create Abee thread: HTTP 403"},
		{name: "empty body", status: http.StatusForbidden, body: "", wantText: "create Abee thread: HTTP 403"},
		{name: "lowercase code", status: http.StatusForbidden, body: `{"error":"denied by upstream"}`, wantText: "create Abee thread: HTTP 403"},
		{name: "oversized code", status: http.StatusForbidden, body: `{"error":"` + "A" + strings.Repeat("B", 64) + `"}`, wantText: "create Abee thread: HTTP 403"},
		{name: "injected code", status: http.StatusForbidden, body: `{"error":"DENIED\nsecret"}`, wantText: "create Abee thread: HTTP 403"},
		{name: "non string code", status: http.StatusForbidden, body: `{"error":{"code":"DENIED"}}`, wantText: "create Abee thread: HTTP 403"},
		{name: "code beyond read limit", status: http.StatusForbidden, body: `{"pad":"` + strings.Repeat("x", 8<<10) + `","error":"ACTOR_OR_SPACE_DENIED"}`, wantText: "create Abee thread: HTTP 403"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "assistant-local"}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Ask(context.Background(), AskInput{Prompt: "query", UserID: "user-local"})
			if err == nil || err.Error() != tt.wantText {
				t.Fatalf("Ask() error = %v, want %q", err, tt.wantText)
			}
			var httpErr *LimenHTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("Ask() error = %v, want *LimenHTTPError", err)
			}
			if httpErr.Status != tt.status || httpErr.Code != tt.wantCode {
				t.Fatalf("LimenHTTPError = %+v, want status %d code %q", httpErr, tt.status, tt.wantCode)
			}
		})
	}
}

func TestServerClientRunStreamSurfacesLimenErrorCode(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		code         string
		wantText     string
		wantInFlight bool
	}{
		{name: "release unavailable", status: http.StatusUnprocessableEntity, code: "EXPERT_RELEASE_UNAVAILABLE", wantText: "call Abee run stream: HTTP 422 EXPERT_RELEASE_UNAVAILABLE"},
		{name: "expert disabled", status: http.StatusConflict, code: "EXPERT_DISABLED", wantText: "call Abee run stream: HTTP 409 EXPERT_DISABLED"},
		{name: "gateway failure stays in flight", status: http.StatusServiceUnavailable, code: "SHUTTING_DOWN", wantInFlight: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/limen/api/v1/threads" {
					writeJSON(t, w, map[string]any{"thread_id": "thread-local"})
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				fmt.Fprintf(w, `{"error":%q}`, tt.code)
			}))
			defer server.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "assistant-local"}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = client.AskWithSnapshot(context.Background(), AskInput{Prompt: "query", UserID: "user-local"})
			if err == nil {
				t.Fatal("AskWithSnapshot() error = nil")
			}
			if tt.wantText != "" && err.Error() != tt.wantText {
				t.Fatalf("AskWithSnapshot() error = %q, want %q", err, tt.wantText)
			}
			if got := errors.Is(err, errRunMayBeInFlight); got != tt.wantInFlight {
				t.Fatalf("errors.Is(errRunMayBeInFlight) = %v, want %v (err %v)", got, tt.wantInFlight, err)
			}
			wantSuffix := fmt.Sprintf("HTTP %d %s", tt.status, tt.code)
			if !strings.HasSuffix(err.Error(), wantSuffix) {
				t.Fatalf("AskWithSnapshot() error = %q, want suffix %q", err, wantSuffix)
			}
			var httpErr *LimenHTTPError
			if !errors.As(err, &httpErr) || httpErr.Status != tt.status || httpErr.Code != tt.code {
				t.Fatalf("errors.As LimenHTTPError = %+v (err %v)", httpErr, err)
			}
		})
	}
}
