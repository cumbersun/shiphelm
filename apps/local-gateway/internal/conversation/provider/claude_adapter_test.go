package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// The test executable replaces only the external CLI, never the Adapter/broker.
func TestClaudeStreamHelper(t *testing.T) {
	if os.Getenv("CLAUDE_STREAM_TEST") != "1" {
		return
	}
	scenario := os.Getenv("CLAUDE_STREAM_SCENARIO")
	write := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	initialized := false
	for scanner.Scan() {
		var m map[string]any
		if json.Unmarshal(scanner.Bytes(), &m) != nil {
			os.Exit(10)
		}
		switch m["type"] {
		case "control_request":
			req, _ := m["request"].(map[string]any)
			if req["subtype"] == "interrupt" {
				if scenario == "running" {
					continue
				}
				write(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": "interrupted"})
				continue
			}
			if req["subtype"] != "initialize" {
				os.Exit(11)
			}
			initialized = true
			write(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": m["request_id"], "response": map[string]any{"current_permission_mode": func() string {
				if scenario == "wrong-mode" {
					return "bypassPermissions"
				}
				return "default"
			}(), "models": []any{map[string]any{"value": "default", "displayName": "Default"}, map[string]any{"value": "sonnet", "displayName": "Sonnet"}}}}})
			if scenario == "pressure" {
				write(map[string]any{"type": "system", "subtype": "status", "padding": strings.Repeat("x", 2<<20)})
			}
		case "control_response":
			response := m["response"].(map[string]any)
			decision := response["response"].(map[string]any)
			if response["request_id"] != "permission-1" || decision["updatedPermissions"] != nil {
				os.Exit(16)
			}
			if decision["behavior"] == "allow" {
				in := decision["updatedInput"].(map[string]any)
				if in["command"] != "printf approved" {
					os.Exit(17)
				}
			}
			write(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": decision["behavior"], "session_id": "native-session-1"})
		case "user":
			if scenario == "eof" {
				os.Exit(0)
			}
			if scenario == "malformed" {
				fmt.Println("not json")
				os.Exit(0)
			}
			if scenario == "models" {
				os.Exit(19)
			}
			if !initialized {
				os.Exit(12)
			}
			sid := os.Getenv("CLAUDE_STREAM_SESSION")
			if sid == "" {
				sid = "native-session-1"
			}
			write(map[string]any{"type": "system", "subtype": "init", "session_id": sid})
			if scenario == "approval" || scenario == "pending" || scenario == "background" || scenario == "nexus" || scenario == "workflow" {
				input := map[string]any{"command": "printf approved"}
				if scenario == "background" {
					input["run_in_background"] = true
				}
				write(map[string]any{"type": "control_request", "request_id": "permission-1", "request": map[string]any{"subtype": "can_use_tool", "tool_name": func() string {
					if scenario == "workflow" {
						return "mcp__workflow__platform.register_artifact"
					}
					if scenario == "nexus" {
						return "mcp__nexus__search"
					}
					return "Bash"
				}(), "tool_use_id": "tool-1", "input": input}})
				continue
			}
			msg := m["message"].(map[string]any)
			blocks := msg["content"].([]any)
			prompt := blocks[0].(map[string]any)["text"].(string)
			if strings.HasPrefix(scenario, "failure:") {
				write(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "errors": []string{strings.TrimPrefix(scenario, "failure:")}})
				continue
			}
			if scenario == "environment" {
				prompt = os.Getenv("CLAUDE_CODE_DISABLE_BACKGROUND_TASKS") + ":" + os.Getenv("CLAUDE_CODE_SESSION_ID") + ":" + os.Getenv("CLAUDECODE")
			}
			if scenario == "auth-result" || scenario == "auth-errors" || scenario == "auth-oauth-expired" {
				failure := map[string]any{"type": "result", "subtype": "success", "is_error": true}
				if scenario == "auth-oauth-expired" {
					failure["result"] = "Failed to authenticate: OAuth session expired and could not be refreshed"
				} else if scenario == "auth-result" {
					failure["result"] = "Login expired · Please run /login token=secret"
				} else {
					failure["subtype"] = "error_during_execution"
					failure["errors"] = []string{"authentication_error: invalid API key secret"}
				}
				write(failure)
				continue
			}
			if scenario == "resume-error" {
				write(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "errors": []string{"Session not found"}})
				continue
			}
			write(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "delta": map[string]any{"type": "text_delta", "text": prompt}}})
			if scenario == "running" {
				continue
			}
			write(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": prompt}}}})
			if scenario == "tools" {
				write(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "tool-edit", "name": "Edit", "input": map[string]any{"file_path": "notes.txt", "old_string": "before", "new_string": "after"}}}}})
				write(map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "tool-edit", "content": "operation denied", "is_error": true}}}})
			}
			write(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": prompt, "session_id": sid, "usage": map[string]any{"input_tokens": 3, "output_tokens": 2}})
		default:
			os.Exit(13)
		}
	}
	os.Exit(0)
}

func claudeTestAdapter(scenario string) ProviderAdapter {
	return newClaudeAdapter(func(in RunInput) (Invocation, []string, error) {
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestClaudeStreamHelper$"}}, []string{"CLAUDE_STREAM_TEST=1", "CLAUDE_STREAM_SCENARIO=" + scenario, "CLAUDE_STREAM_SESSION=" + in.SessionID}, nil
	})
}

func TestClaudeStartAndResumeStreamsOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a := claudeTestAdapter("")
	session := ""
	for _, prompt := range []string{"first turn", "second turn"} {
		sink := &collectingSink{}
		input := RunInput{Workspace: t.TempDir(), Prompt: prompt, PermissionMode: "ask"}
		var h ProcessHandle
		var err error
		if session == "" {
			h, err = a.Start(ctx, input, sink)
		} else {
			h, err = a.Resume(ctx, input, session, sink)
		}
		if err != nil {
			t.Fatal(err)
		}
		r := <-h.Done
		if r.Err != nil || !r.CompletionConfirmed || r.FinalText != prompt || r.ProviderSessionID != "native-session-1" {
			t.Fatalf("%+v", r)
		}
		session = r.ProviderSessionID
		var text strings.Builder
		for _, e := range sink.events {
			if e.Name == protocol.EventTextDelta {
				var d map[string]any
				_ = json.Unmarshal(e.Data, &d)
				text.WriteString(d["content"].(string))
			}
		}
		if text.String() != prompt {
			t.Fatalf("duplicated or missing stream: %q", text.String())
		}
	}
}

func TestClaudeApprovalAllowDenyAndUnavailable(t *testing.T) {
	for _, choice := range []string{"allow", "deny", "unavailable", "background"} {
		t.Run(choice, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			scenario := "approval"
			if choice == "background" {
				scenario = choice
			}
			a := claudeTestAdapter(scenario)
			calls := 0
			input := RunInput{Workspace: t.TempDir(), PermissionMode: "ask"}
			if choice != "unavailable" {
				input.RequestApproval = func(c context.Context, kind string, d map[string]any) (bool, error) {
					calls++
					if kind != "claude/can_use_tool" || d["command"] != "printf approved" || d["cwd"] != input.Workspace {
						return false, fmt.Errorf("incorrect approval details")
					}
					return choice == "allow", nil
				}
			}
			h, err := a.Start(ctx, input, nil)
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			want := "deny"
			if choice == "allow" {
				want = "allow"
			}
			if r.Err != nil || r.FinalText != want {
				t.Fatalf("%+v", r)
			}
			expected := 1
			if choice == "unavailable" || choice == "background" {
				expected = 0
			}
			if calls != expected {
				t.Fatalf("approval calls %d", calls)
			}
		})
	}
}
func TestClaudeStopCancelsPendingApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pending := make(chan struct{})
	cancelled := make(chan struct{})
	a := claudeTestAdapter("pending")
	h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), RequestApproval: func(c context.Context, _ string, _ map[string]any) (bool, error) {
		close(pending)
		<-c.Done()
		close(cancelled)
		return true, nil
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal("no approval request")
	}
	if err = a.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err == nil || r.CompletionConfirmed || r.FinalText == "allow" {
		t.Fatalf("stop accepted a late approval: %+v", r)
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("approval still pending")
	}
}

func TestClaudeModelDiscoveryNeedsNoPrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	catalog, err := claudeTestAdapter("models").ListModels(ctx)
	if err != nil || catalog.Source != "provider" || len(catalog.Models) != 2 {
		t.Fatalf("catalog=%+v err=%v", catalog, err)
	}
	if catalog.Models[0].ID != "default" || !catalog.Models[0].IsDefault || catalog.Models[1].ID != "sonnet" {
		t.Fatal(catalog)
	}
}

func TestClaudeToolsAndUsagePreserveContract(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sink := &collectingSink{}
	h, err := claudeTestAdapter("tools").Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "answer"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if r := <-h.Done; r.Err != nil {
		t.Fatal(r.Err)
	}
	starts, ends, usages := 0, 0, 0
	for _, e := range sink.events {
		var d map[string]any
		_ = json.Unmarshal(e.Data, &d)
		if e.Name == protocol.EventUsageUpdated {
			usages++
			if d["input_tokens"] != float64(3) || d["output_tokens"] != float64(2) || d["cache_read_tokens"] != float64(0) || d["cache_write_tokens"] != float64(0) {
				t.Fatalf("invalid normalized usage: %v", d)
			}
		}
		if e.Name == protocol.EventToolUseStarted {
			starts++
			if d["call_id"] != "tool-edit" || d["tool_name"] != "Edit" || d["input"] == nil {
				t.Fatal(d)
			}
		}
		if e.Name == protocol.EventToolResultCompleted {
			ends++
			if d["call_id"] != "tool-edit" || d["is_error"] != true || d["output"] != "operation denied" {
				t.Fatal(d)
			}
		}
	}
	if starts != 1 || ends != 1 || usages != 1 {
		t.Fatalf("tools missing %d/%d", starts, ends)
	}
}
func TestClaudeFailureIsNotCompletion(t *testing.T) {
	for _, scenario := range []string{"resume-error", "eof", "malformed", "wrong-mode"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			h, err := claudeTestAdapter(scenario).Resume(ctx, RunInput{Workspace: t.TempDir()}, "native-session-1", nil)
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err == nil || r.CompletionConfirmed || r.ResumeRejected != (scenario == "resume-error") {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestClaudeLargePromptAndEnvironment(t *testing.T) {
	for _, scenario := range []string{"pressure", "environment"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			t.Setenv("CLAUDE_CODE_SESSION_ID", "parent-session")
			t.Setenv("CLAUDECODE", "1")
			t.Setenv("CLAUDE_CODE_DISABLE_BACKGROUND_TASKS", "0")
			prompt := strings.Repeat("大消息", 40000)
			want := prompt
			if scenario == "environment" {
				want = "1::"
			}
			h, err := claudeTestAdapter(scenario).Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: prompt}, nil)
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err != nil || r.FinalText != want {
				t.Fatalf("err=%v length=%d", r.Err, len(r.FinalText))
			}
		})
	}
}

func TestClaudeUsesExistingApprovalBroker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	broker := NewApprovalBroker()
	input := RunInput{Workspace: t.TempDir(), RequestApproval: func(c context.Context, kind string, d map[string]any) (bool, error) {
		return broker.Request(c, "claude-run", kind, d)
	}}
	h, err := claudeTestAdapter("approval").Start(ctx, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows []ApprovalRequest
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for len(rows) == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("approval not published")
		case <-ticker.C:
			rows = broker.Pending("claude-run")
		}
	}
	if len(rows) != 1 || rows[0].Kind != "claude/can_use_tool" {
		t.Fatal(rows)
	}
	if err := broker.Decide("other-run", rows[0].ID, true); err == nil {
		t.Fatal("cross-run approval accepted")
	}
	if err := broker.Decide("claude-run", rows[0].ID, true); err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err != nil || r.FinalText != "allow" || len(broker.Pending("claude-run")) != 0 {
		t.Fatalf("%+v", r)
	}
	if err := broker.Decide("claude-run", rows[0].ID, true); err == nil {
		t.Fatal("approval replay accepted")
	}
}

type claudeStartedSink struct {
	started chan struct{}
	once    sync.Once
}

func (s *claudeStartedSink) Emit(_ context.Context, e SinkEvent) error {
	if e.Name == protocol.EventTextDelta {
		s.once.Do(func() { close(s.started) })
	}
	return nil
}
func TestClaudeStopUnresponsiveRunningProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sink := &claudeStartedSink{started: make(chan struct{})}
	a := claudeTestAdapter("running")
	h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "running"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-sink.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = a.Stop(ctx, h); err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err == nil || r.CompletionConfirmed || processGroupAlive(h.PGID) {
		t.Fatalf("stop did not reap process: %+v", r)
	}
}

func TestClaudeProbeIgnoresAuthenticationAndMinimumVersion(t *testing.T) {
	for _, tc := range []struct {
		name, version, status string
		wantError             bool
	}{
		{"ready", "2.1.296 (Claude Code)", `{"loggedIn":true}`, false},
		{"login", "2.1.296 (Claude Code)", `{"loggedIn":false,"private":"secret-marker"}`, false},
		{"old", "2.1.220 (Claude Code)", `{"loggedIn":true}`, false},
		{"invalid", "2.1.296 (Claude Code)", `secret-marker`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "claude")
			script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\n--version) printf '%%s\\n' '%s';;\nauth) printf '%%s\\n' '%s';;\nesac\n", tc.version, tc.status)
			if err := os.WriteFile(path, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CODRIVER_CLAUDE_PATH", path)
			a, err := NewAdapter(Claude)
			if err != nil {
				t.Fatal(err)
			}
			cap, err := a.Probe(context.Background())
			if !cap.Installed || cap.Version != tc.version || (err != nil) != tc.wantError {
				t.Fatalf("cap=%+v error=%v", cap, err)
			}
			if err != nil && strings.Contains(err.Error(), "secret-marker") {
				t.Fatal("raw CLI output leaked")
			}
		})
	}
}

func TestClaudeAuthenticationFailureIsActionableAndSanitized(t *testing.T) {
	for _, scenario := range []string{"auth-result", "auth-errors", "auth-oauth-expired"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			h, err := claudeTestAdapter(scenario).Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "hello", PermissionMode: "ask"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err == nil || r.FailureCode != "provider_authentication_required" || !strings.Contains(r.Err.Error(), "登录") || strings.Contains(r.Err.Error(), "secret") || r.CompletionConfirmed {
				t.Fatalf("wrong auth failure: %+v", r)
			}
		})
	}
}

func TestClaudeFailureCategoriesReachRunResult(t *testing.T) {
	for _, message := range []string{"insufficient_quota", "credit balance is too low", "rate_limit_error", "model_not_found"} {
		t.Run(message, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			h, err := claudeTestAdapter("failure:"+message).Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "hello", PermissionMode: "ask"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err == nil || r.FailureCode != providerFailureCategory(message) || r.CompletionConfirmed {
				t.Fatalf("lost failure category: %+v", r)
			}
		})
	}
}
