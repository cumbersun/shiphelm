package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestCodexConnectionObserverRecoveryAndSanitizedLogs(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	sink := &collectingSink{}
	o := newCodexConnectionObserver(sink, RunInput{RunID: "run-test", ConversationID: "conversation-test"})
	ctx := context.Background()
	emitMap(ctx, o, "tool_result", "tool_result.completed", map[string]any{"call_id": "once", "output": "secret contents"})
	emitMap(ctx, o, "diagnostic", "provider.connection.retrying", map[string]any{"reason": "idle_timeout"})
	emitMap(ctx, o, "diagnostic", "adapter.unknown_event", map[string]any{})
	if !o.retrying {
		t.Fatal("unrelated event cleared retry")
	}
	emitMap(ctx, o, "text", "text.delta", map[string]any{"content": "final answer"})
	if o.retrying || o.retries != 1 || len(o.tools) != 1 {
		t.Fatal("recovery lost execution state")
	}
	if sink.events[3].Name != "provider.connection.recovered" {
		t.Fatal("missing recovery event")
	}
	o.drainStderr(ctx, strings.NewReader("WARN idle timeout token=secret\n"+strings.Repeat("x", 10000)+"\nERROR network https://private.example/?key=secret\n"))
	o.finish(RunResult{CompletionConfirmed: true})
	if strings.Contains(logs.String(), "secret") || strings.Contains(logs.String(), "private.example") {
		t.Fatal("raw stderr leaked")
	}
	for _, label := range []string{"run=run-test", "phase=retrying", "phase=recovered", "phase=completed", "retries=1", "completed_tools=1"} {
		if !strings.Contains(logs.String(), label) {
			t.Fatalf("missing diagnostic %s", label)
		}
	}
}

func TestScopedCodexTransportDefaultsAndPersonalConfigPreserved(t *testing.T) {
	for _, config := range []string{"model = 'chosen'\n", "profile = 'work'\n[profiles.work]\nmodel_provider = 'openai'\n"} {
		source, home := t.TempDir(), t.TempDir()
		os.WriteFile(filepath.Join(source, "config.toml"), []byte(config), 0600)
		if err := refreshScopedCodexConfig(home, source); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(home, "config.toml"))
		var parsed map[string]any
		if err := toml.Unmarshal(data, &parsed); err != nil {
			t.Fatal(err)
		}
		providers, _ := parsed["model_providers"].(map[string]any)
		p, _ := providers["codriver-openai"].(map[string]any)
		if p["stream_idle_timeout_ms"] != int64(90000) || p["stream_max_retries"] != int64(3) || p["requires_openai_auth"] != true || p["supports_websockets"] != true || p["name"] != "OpenAI" {
			t.Fatalf("transport defaults missing: %v", p)
		}
		selected := parsed["model_provider"]
		if profiles, ok := parsed["profiles"].(map[string]any); ok {
			selected = profiles["work"].(map[string]any)["model_provider"]
		}
		if selected != "codriver-openai" {
			t.Fatalf("inactive transport profile: %v", selected)
		}
		original, _ := os.ReadFile(filepath.Join(source, "config.toml"))
		if string(original) != config {
			t.Fatal("personal config changed")
		}
	}
}

func TestScopedCodexTransportPreservesCustomProvider(t *testing.T) {
	source, home := t.TempDir(), t.TempDir()
	config := "model_provider = 'custom'\n[model_providers.custom]\nname='Custom'\nbase_url='http://localhost:1234'\nstream_idle_timeout_ms=180000\nstream_max_retries=1\n"
	os.WriteFile(filepath.Join(source, "config.toml"), []byte(config), 0600)
	if err := refreshScopedCodexConfig(home, source); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	var parsed map[string]any
	toml.Unmarshal(data, &parsed)
	p := parsed["model_providers"].(map[string]any)["custom"].(map[string]any)
	if parsed["model_provider"] != "custom" || p["stream_idle_timeout_ms"] != int64(180000) || p["stream_max_retries"] != int64(1) {
		t.Fatal("custom provider overridden")
	}
}

func TestCodexRetryIsNonfatalAndDoesNotExposeRawError(t *testing.T) {
	sink := &collectingSink{}
	state := &processState{threadID: "thread", turnID: "turn"}
	result := RunResult{SemanticActivity: true}
	last, final := "", ""
	known, terminal, err := handleCodexNotification(context.Background(), sink, state, "error", map[string]any{"willRetry": true, "error": map[string]any{"message": "idle timeout waiting for websocket token=secret"}}, &result, &last, &final)
	if !known || terminal || err != nil || result.Err != nil || result.ResumeRejected {
		t.Fatalf("retry became terminal: %+v", result)
	}
	if len(sink.events) != 1 || sink.events[0].Name != "provider.connection.retrying" {
		t.Fatal("retry was hidden")
	}
	var data map[string]any
	json.Unmarshal(sink.events[0].Data, &data)
	if data["reason"] != "idle_timeout" || strings.Contains(string(sink.events[0].Data), "secret") {
		t.Fatalf("unsafe error: %s", sink.events[0].Data)
	}
}

func TestCodexFirstRetryOnStderrIsScopedAndDeduplicated(t *testing.T) {
	sink := &collectingSink{}
	o := newCodexConnectionObserver(sink, RunInput{})
	o.execution = &processState{threadID: "thread-main", turnID: "turn-main"}
	ctx := context.Background()
	o.drainStderr(ctx, strings.NewReader("WARN codex_core::responses_retry thread_id=thread-other turn_id=turn-other stream disconnected - retrying idle timeout\n"))
	if len(sink.events) != 0 {
		t.Fatal("another thread changed this run")
	}
	o.drainStderr(ctx, strings.NewReader("WARN codex_core::responses_retry thread_id=thread-main turn_id=turn-main stream disconnected - retrying idle timeout token=secret\n"))
	if len(sink.events) != 1 {
		t.Fatal("first websocket retry hidden")
	}
	emitMap(ctx, o, "diagnostic", "provider.connection.retrying", map[string]any{"source": "rpc", "reason": "idle_timeout"})
	if len(sink.events) != 1 || o.retries != 1 {
		t.Fatal("retry counted twice")
	}
}

func TestCodexTransportPreservesOpenAIEndpointAndProfileOverrides(t *testing.T) {
	c := map[string]any{"openai_base_url": "https://example.invalid/v1", "profile": "work", "profiles": map[string]any{"work": map[string]any{"model": "chosen"}}}
	configureCodexTransport(c)
	p := c["model_providers"].(map[string]any)["codriver-openai"].(map[string]any)
	if p["base_url"] != "https://example.invalid/v1" {
		t.Fatal("endpoint replaced")
	}
	profile := c["profiles"].(map[string]any)["work"].(map[string]any)
	if profile["features"].(map[string]any)["unbounded_connection_retries"] != false {
		t.Fatal("unbounded retries retained")
	}
}
