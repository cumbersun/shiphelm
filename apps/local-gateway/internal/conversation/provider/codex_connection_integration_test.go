package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Real CLI, fake model boundary: no account, external API or model usage.
// The model emits a file append once, then stalls AFTER receiving its result.
// Native stream recovery must retain that result instead of executing it again.
func TestCodexNativeStreamRetryKeepsCompletedCommand(t *testing.T) {
	t.Run("recovers", func(t *testing.T) { nativeStreamRetry(t, false) })
	t.Run("exhausts", func(t *testing.T) { nativeStreamRetry(t, true) })
}

func nativeStreamRetry(t *testing.T, exhaust bool) {
	binary := os.Getenv("CODEX_OFFLINE_TEST_BINARY")
	if binary == "" {
		t.Skip("set CODEX_OFFLINE_TEST_BINARY to validate the installed CLI against a local fake model")
	}
	workspace, home := t.TempDir(), t.TempDir()
	var requests atomic.Int32
	var sawResult atomic.Bool
	var toolName string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			http.Error(w, "not found", 404)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		n := requests.Add(1)
		input, _ := json.Marshal(body["input"])
		if strings.Contains(string(input), "function_call_output") {
			sawResult.Store(true)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flush := w.(http.Flusher)
		send := func(event string, data map[string]any) {
			data["type"] = event
			encoded, _ := json.Marshal(data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, encoded)
			flush.Flush()
		}
		send("response.created", map[string]any{"response": map[string]any{"id": fmt.Sprintf("resp-%d", n), "model": "gpt-5.4"}})
		if n == 2 || (exhaust && n > 1) {
			// A real idle stream, not an immediate HTTP failure.
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		var item map[string]any
		if n == 1 {
			toolName = "exec_command"
			var names []string
			if tools, ok := body["tools"].([]any); ok {
				for _, value := range tools {
					if tool, ok := value.(map[string]any); ok {
						if name, ok := tool["name"].(string); ok {
							names = append(names, name)
						}
					}
				}
			}
			if !strings.Contains(strings.Join(names, ","), toolName) {
				t.Errorf("missing exec_command tool: %v", names)
			}
			args, _ := json.Marshal(map[string]any{"cmd": "printf 'once\\n' >> retry-proof.txt", "workdir": workspace, "max_output_tokens": 20})
			item = map[string]any{"type": "function_call", "id": "fc-proof", "call_id": "call-proof", "name": toolName, "arguments": string(args)}
		} else {
			item = map[string]any{"type": "message", "id": "msg-final", "role": "assistant", "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": "recovered-ok", "annotations": []any{}}}}
		}
		send("response.output_item.added", map[string]any{"output_index": 0, "item": item})
		send("response.output_item.done", map[string]any{"output_index": 0, "item": item})
		send("response.completed", map[string]any{"response": map[string]any{"id": fmt.Sprintf("resp-%d", n), "status": "completed", "model": "gpt-5.4", "output": []any{item}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "total_tokens": 15}}})
	}))
	defer server.Close()
	config := fmt.Sprintf("model='gpt-5.4'\nmodel_provider='offline'\n[features]\ncode_mode_host=false\nmemories=false\napps=false\nplugins=false\nunbounded_connection_retries=false\n[model_providers.offline]\nname='Offline test'\nbase_url='%s'\nwire_api='responses'\nstream_idle_timeout_ms=200\nstream_max_retries=1\nrequest_max_retries=0\nsupports_websockets=false\n", server.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	adapter := newCodexAdapter(func(RunInput) (Invocation, []string, error) {
		return Invocation{Binary: binary, Args: []string{"app-server", "--listen", "stdio://"}}, nil, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	sink := &collectingSink{}
	started := time.Now()
	h, err := adapter.Start(ctx, RunInput{Provider: Codex, RunID: "offline-retry-proof", CodexHome: home, Workspace: workspace, Prompt: "Write one line once, then finish.", PermissionMode: "full"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	result := <-h.Done
	if (!exhaust && (result.Err != nil || !result.CompletionConfirmed || result.FinalText != "recovered-ok")) || (exhaust && result.Err == nil) {
		t.Fatalf("result=%+v requests=%d", result, requests.Load())
	}
	data, _ := os.ReadFile(filepath.Join(workspace, "retry-proof.txt"))
	if string(data) != "once\n" || requests.Load() != 3 || !sawResult.Load() {
		t.Fatalf("replayed command or lost result: file=%q requests=%d result=%v", data, requests.Load(), sawResult.Load())
	}
	found := false
	for _, e := range sink.events {
		if e.Name == "provider.connection.retrying" {
			found = true
		}
	}
	if !found {
		t.Fatal("native retry was not visible")
	}
	t.Logf("native idle recovery completed in %s; model requests=%d; command executions=1", time.Since(started), requests.Load())
}
