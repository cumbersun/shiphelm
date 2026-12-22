package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCursorACPHelper(t *testing.T) {
	if os.Getenv("CURSOR_ACP_TEST") != "1" {
		return
	}
	scenario := os.Getenv("CURSOR_ACP_SCENARIO")
	write := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	update := func(text string) {
		write(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "session-1", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}}})
	}
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(make([]byte, 4096), 2<<20)
	var promptID any
	for scan.Scan() {
		var m map[string]any
		_ = json.Unmarshal(scan.Bytes(), &m)
		result := map[string]any{}
		switch m["method"] {
		case "initialize":
			result["protocolVersion"] = 1
			result["agentCapabilities"] = map[string]any{"loadSession": true, "mcpCapabilities": map[string]any{"http": scenario != "nexus-unsupported"}}
		case "authenticate":
			if strings.HasPrefix(scenario, "background-") {
				_ = os.WriteFile(os.Getenv("CURSOR_LOGIN_MARKER"), []byte("browser login requested"), 0600)
				write(map[string]any{"id": m["id"], "error": map[string]any{"message": "interactive login invoked"}})
				continue
			}
		case "session/new", "session/load":
			if scenario == "nexus" || scenario == "workflow" {
				servers, _ := m["params"].(map[string]any)["mcpServers"].([]any)
				if len(servers) != 1 {
					os.Exit(40)
				}
				server := servers[0].(map[string]any)
				headers, _ := server["headers"].([]any)
				expectedName := "nexus"
				expectedURL := "https://nexus.example/mcp"
				if scenario == "workflow" {
					expectedName = "workflow"
					expectedURL = "http://backend.example/mcp"
				}
				if server["name"] != expectedName || server["type"] != "http" || server["url"] != expectedURL || len(headers) != 1 || headers[0].(map[string]any)["value"] != "Bearer fixture" {
					os.Exit(41)
				}
			}
			if scenario == "background-logged-out" {
				write(map[string]any{"id": m["id"], "error": map[string]any{"code": -32000, "message": "Authentication required. Please login first."}})
				continue
			}
			if scenario == "slow-load" {
				time.Sleep(200 * time.Millisecond)
			}
			if scenario == "resume-error" {
				write(map[string]any{"id": m["id"], "error": map[string]any{"message": "session not found"}})
				continue
			}
			if scenario == "resume-error-data" {
				var data any
				_ = json.Unmarshal([]byte(os.Getenv("CURSOR_ACP_ERROR_DATA")), &data)
				write(map[string]any{"id": m["id"], "error": map[string]any{"code": -32602, "message": "Invalid params", "data": data}})
				continue
			}
			update("old history")
			result["sessionId"] = "session-1"
			result["models"] = map[string]any{"currentModelId": "model-1", "availableModels": []any{map[string]any{"modelId": "model-1", "name": "Test model"}}}
		case "session/set_model":
			if m["params"].(map[string]any)["modelId"] != "model-1" {
				os.Exit(3)
			}
		case "session/prompt":
			promptID = m["id"]
			if scenario == "material" || scenario == "cleanup-exit" || scenario == "quota-text" {
				blocks := m["params"].(map[string]any)["prompt"].([]any)
				text := []rune(blocks[0].(map[string]any)["text"].(string))
				update(string(text[:len(text)/2]))
				update(string(text[len(text)/2:]))
				result["stopReason"] = "end_turn"
				break
			}
			if scenario == "auth-crash" {
				fmt.Fprintln(os.Stderr, "authentication failed: token=private-do-not-display")
				os.Exit(23)
			}
			if scenario == "file-approval" {
				write(map[string]any{"id": 0, "method": "session/request_permission", "params": map[string]any{"sessionId": "session-1", "toolCall": map[string]any{"title": "Edit file", "kind": "edit", "locations": []any{map[string]any{"path": "/workspace/readme.md"}}, "content": []any{map[string]any{"type": "diff", "path": "/workspace/readme.md", "oldText": "before", "newText": "after"}}}, "options": []any{map[string]any{"optionId": "yes", "kind": "allow_once"}, map[string]any{"optionId": "no", "kind": "reject_once"}}}})
				continue
			}
			if scenario == "tool" {
				update("Progress")
				write(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "session-1", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "tool\n1", "kind": "execute", "title": "pwd", "status": "pending"}}})
			}
			if scenario == "eof" {
				os.Exit(0)
			}
			if scenario == "large" {
				update(strings.Repeat("x", 2<<20))
				result["stopReason"] = "end_turn"
				break
			}
			write(map[string]any{"id": 0, "method": "session/request_permission", "params": map[string]any{"sessionId": "session-1", "toolCall": map[string]any{"toolCallId": "tool\n1", "title": "pwd", "kind": "execute"}, "options": []any{map[string]any{"optionId": "yes", "kind": "allow_once"}, map[string]any{"optionId": "no", "kind": "reject_once"}}}})
			continue
		case "session/cancel":
			write(map[string]any{"id": promptID, "result": map[string]any{"stopReason": "cancelled"}})
			continue
		case nil:
			outcome := m["result"].(map[string]any)["outcome"].(map[string]any)
			update(fmt.Sprint(outcome["optionId"]))
			write(map[string]any{"id": promptID, "result": map[string]any{"stopReason": "end_turn"}})
			continue
		default:
			os.Exit(4)
		}
		write(map[string]any{"id": m["id"], "result": result})
	}
	if scenario == "cleanup-exit" {
		os.Exit(143)
	}
	os.Exit(0)
}
func cursorTestAdapter(scenario string) *cursorAdapter {
	return newCursorAdapter(func(in RunInput) (Invocation, []string, error) {
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestCursorACPHelper$"}}, []string{"CURSOR_ACP_TEST=1", "CURSOR_ACP_SCENARIO=" + scenario}, nil
	})
}

func TestCursorQuotaTextIsFailure(t *testing.T) {
	for _, sessionID := range []string{"", "existing-session"} {
		for _, text := range []string{"Upgrade your plan to continue", "说明：Upgrade your plan to continue 表示需要升级套餐", "正常回复"} {
			t.Run(sessionID+"/"+text, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				h, err := cursorTestAdapter("quota-text").Resume(ctx, RunInput{Workspace: t.TempDir(), Prompt: text}, sessionID, &collectingSink{})
				if err != nil {
					t.Fatal(err)
				}
				r := <-h.Done
				if text == "Upgrade your plan to continue" {
					if r.Err == nil || r.FailureCode != "provider_quota_exhausted" || r.CompletionConfirmed || r.ResumeRejected {
						t.Fatalf("quota should fail without resume rejection: %+v", r)
					}
					if !strings.Contains(r.Err.Error(), text) {
						t.Fatalf("original diagnostic lost: %v", r.Err)
					}
				} else if r.Err != nil || !r.CompletionConfirmed {
					t.Fatalf("normal reply misclassified: %+v", r)
				}
				if r.FinalText != text {
					t.Fatalf("original text changed: %q", r.FinalText)
				}
			})
		}
	}
}

func TestCursorResumeErrorPreservesSanitizedData(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want []string
	}{
		{"object", `{"message":"Session audit-session not found","context":{"reason":"No persisted conversation","api_key":"private-key","credentials":{"value":"private-credential"},"Authorization":"Bearer private-bearer"}}`, []string{"Session audit-session not found", "No persisted conversation"}},
		{"string", `"Session audit-session not found; api_key=private-key https://private.example/path"`, []string{"Session audit-session not found"}},
		{"array", `[{"message":"Session audit-session not found"},{"details":"No persisted conversation","tokens":["private-token"]}]`, []string{"Session audit-session not found", "No persisted conversation"}},
		{"escaped-string", `{"message":"Session audit-session not found\nAuthorization: Bearer private-bearer\npassword=\"private-password\""}`, []string{"Session audit-session not found"}},
		{"bounded", fmt.Sprintf("%q", "Session audit-session not found "+strings.Repeat("原因", 2000)), []string{"Session audit-session not found", "已截断"}},
		{"null", `null`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newCursorAdapter(func(RunInput) (Invocation, []string, error) {
				return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestCursorACPHelper$"}}, []string{"CURSOR_ACP_TEST=1", "CURSOR_ACP_SCENARIO=resume-error-data", "CURSOR_ACP_ERROR_DATA=" + tc.data}, nil
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			h, err := a.Resume(ctx, RunInput{Workspace: t.TempDir(), PermissionMode: "ask"}, "audit-session", &collectingSink{})
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err == nil || r.CompletionConfirmed {
				t.Fatalf("expected failed resume: %+v", r)
			}
			message := r.Err.Error()
			for _, want := range append(tc.want, "Invalid params", "-32602", "恢复会话") {
				if !strings.Contains(message, want) {
					t.Errorf("missing %q in %s", want, message)
				}
			}
			if strings.Contains(message, "private-") || strings.Contains(message, "private.example") {
				t.Fatalf("credential leaked: %s", message)
			}
			if len([]rune(message)) > 2300 {
				t.Fatal("unbounded RPC diagnostic")
			}
		})
	}
}
func TestCursorACPFlows(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
		want  string
	}{{"allow", true, "yes"}, {"deny", false, "no"}, {"tool", false, "no"}, {"large", false, strings.Repeat("x", 2<<20)}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			a := cursorTestAdapter(tc.name)
			calls := 0
			sink := &collectingSink{}
			h, e := a.Resume(ctx, RunInput{Workspace: t.TempDir(), Model: "model-1", PermissionMode: "ask", RequestApproval: func(ctx context.Context, kind string, d map[string]any) (bool, error) { calls++; return tc.allow, nil }}, "session-1", sink)
			if e != nil {
				t.Fatal(e)
			}
			select {
			case r := <-h.Done:
				if r.Err != nil || r.FinalText != tc.want || r.ProviderSessionID != "session-1" {
					t.Fatalf("result err=%v text length=%d session=%s", r.Err, len(r.FinalText), r.ProviderSessionID)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			var text strings.Builder
			sessions := 0
			for _, event := range sink.events {
				var data map[string]any
				_ = json.Unmarshal(event.Data, &data)
				if event.Name == protocol.EventProviderSessionUpdated {
					sessions++
					if data["session_id"] != "session-1" {
						t.Fatal("wrong persisted session")
					}
				}
				if content, ok := data["content"].(string); ok {
					text.WriteString(content)
				}
			}
			if sessions != 1 {
				t.Fatalf("native session was not published for next dispatch: %d", sessions)
			}
			streamWant := tc.want
			if tc.name == "tool" {
				streamWant = "Progress" + tc.want
			}
			if text.String() != streamWant {
				t.Fatal("stream missing, duplicated history, or wrong payload shape")
			}
			if tc.name != "large" && calls != 1 {
				t.Fatalf("approvals %d", calls)
			}
		})
	}
}
func TestCursorACPStopPending(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	pending := make(chan struct{})
	a := cursorTestAdapter("pending")
	h, e := a.Start(ctx, RunInput{Workspace: t.TempDir(), RequestApproval: func(c context.Context, _ string, _ map[string]any) (bool, error) {
		close(pending)
		<-c.Done()
		return true, nil
	}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if e = a.Stop(ctx, h); e != nil {
		t.Fatal(e)
	}
	r := <-h.Done
	if r.FinalText != "" {
		t.Fatal("late approval executed")
	}
}

func TestCursorACPStartupTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{100 * time.Millisecond, 3 * time.Second} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		a := cursorTestAdapter("slow-load")
		a.startupTimeout = timeout
		h, err := a.Resume(ctx, RunInput{Workspace: t.TempDir()}, "session-1", nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		r := <-h.Done
		cancel()
		if timeout < time.Second && !errors.Is(r.Err, context.DeadlineExceeded) {
			t.Fatalf("timeout lost: %v", r.Err)
		}
		if timeout > time.Second && (r.Err != nil || r.FinalText != "no") {
			t.Fatalf("slow restore failed: %+v", r)
		}
	}
}
func TestCursorACPRejectUnsupported(t *testing.T) {
	for _, mode := range []string{"invalid"} {
		if _, e := cursorTestAdapter("").Start(context.Background(), RunInput{PermissionMode: mode}, nil); e == nil {
			t.Fatal(mode)
		}
	}
	for _, scenario := range []string{"eof", "resume-error"} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		h, e := cursorTestAdapter(scenario).Resume(ctx, RunInput{Workspace: t.TempDir()}, "session-1", nil)
		if e != nil {
			t.Fatal(e)
		}
		r := <-h.Done
		if r.Err == nil {
			t.Fatal(scenario)
		}
	}
}

func TestCursorToolEventsPreserveIDsAndBoundOutput(t *testing.T) {
	item := map[string]any{"toolCallId": "tool\nopaque", "kind": "execute", "title": "pwd", "rawInput": map[string]any{"command": "pwd"}, "status": "failed", "rawOutput": map[string]any{"stdout": strings.Repeat("x", 2<<20), "exitCode": float64(1)}}
	start := cursorToolEvent(item, false)
	if start["call_id"] != "tool\nopaque" || start["tool_name"] != "commandExecution" || start["summary"] != "pwd" {
		t.Fatal(start)
	}
	end := cursorToolEvent(item, true)
	if end["is_error"] != true || end["truncated"] != true {
		t.Fatal("output not bounded or failure lost")
	}
}

func TestCursorCrashReportsPhaseExitCodeAndSafeRemedy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h, err := cursorTestAdapter("auth-crash").Start(ctx, RunInput{Workspace: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.ExitCode != 23 || r.Err == nil || !strings.Contains(r.Err.Error(), "登录") || strings.Contains(r.Err.Error(), "private-do-not-display") {
		t.Fatalf("missing or unsafe diagnosis: %+v", r)
	}
}
func TestCursorFileApprovalIncludesPathAndDiff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	details := make(chan map[string]any, 1)
	input := RunInput{Workspace: t.TempDir(), RequestApproval: func(_ context.Context, _ string, d map[string]any) (bool, error) { details <- d; return false, nil }}
	h, err := cursorTestAdapter("file-approval").Start(ctx, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	d := <-details
	encoded, _ := json.Marshal(d)
	if !strings.Contains(string(encoded), "/workspace/readme.md") || !strings.Contains(string(encoded), "after") {
		t.Fatalf("file details missing: %s", encoded)
	}
}

func TestCursorACPTextMaterialPrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	prompt := "任务参考资料（JSON）：\n" + strings.Repeat("资料正文", 20000) + "\n用户请求：总结资料"
	a := cursorTestAdapter("material")
	for _, id := range []string{"", "session-1"} {
		h, err := a.Resume(ctx, RunInput{Workspace: t.TempDir(), Prompt: prompt, PermissionMode: "ask"}, id, nil)
		if err != nil {
			t.Fatal(err)
		}
		r := <-h.Done
		if r.Err != nil || r.FinalText != prompt {
			t.Fatalf("material lost or replayed: length=%d err=%v", len(r.FinalText), r.Err)
		}
	}
}

func TestCursorACPCompletedTurnIgnoresCleanupExit(t *testing.T) {
	a := cursorTestAdapter("cleanup-exit")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h, err := a.Start(ctx, RunInput{Workspace: t.TempDir(), Prompt: "completed answer"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err != nil || r.ExitCode != 0 || r.FinalText != "completed answer" {
		t.Fatalf("completed turn misclassified after cleanup: %+v", r)
	}
}

// Explicit model discovery must still never trigger interactive login.
type cursorBackgroundProbe struct{ *cursorAdapter }

func (cursorBackgroundProbe) Probe(context.Context) (Capability, error) {
	return Capability{Installed: true}, nil
}
func TestCursorBackgroundDetectionNeverRequestsLogin(t *testing.T) {
	for _, scenario := range []string{"background-logged-in", "background-logged-out"} {
		t.Run(scenario, func(t *testing.T) {
			marker := t.TempDir() + "/login"
			a := newCursorAdapter(func(RunInput) (Invocation, []string, error) {
				return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestCursorACPHelper$"}}, []string{"CURSOR_ACP_TEST=1", "CURSOR_ACP_SCENARIO=" + scenario, "CURSOR_LOGIN_MARKER=" + marker}, nil
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			catalog, probeErr := a.ListModels(ctx)
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("background detection requested interactive browser login")
			}
			if scenario == "background-logged-in" {
				if probeErr != nil || len(catalog.Models) != 1 {
					t.Fatalf("lost authenticated model discovery: %v", probeErr)
				}
			} else if probeErr == nil || cursorProbeCode(probeErr, "") != "login_required" {
				t.Fatalf("expected login_required: %v", probeErr)
			}
		})
	}
}

func TestCursorSelectedSkillsAndAgentPrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a := cursorTestAdapter("material")
	input := RunInput{Workspace: t.TempDir(), PermissionMode: "ask", Prompt: "Selected Agent: reviewer\nReview this change", Skills: []SkillInput{{Name: "review", Path: "/authorized/package/SKILL.md"}}}
	h, err := a.Start(ctx, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err != nil || !strings.Contains(r.FinalText, input.Prompt) || !strings.Contains(r.FinalText, "/authorized/package/SKILL.md") {
		t.Fatalf("selected context not delivered: %+v", r)
	}
}

func TestCursorNativeModesStillForwardRemainingApprovals(t *testing.T) {
	for _, mode := range []string{"auto", "full"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			calls := 0
			h, err := cursorTestAdapter("deny").Start(ctx, RunInput{Workspace: t.TempDir(), PermissionMode: mode, RequestApproval: func(context.Context, string, map[string]any) (bool, error) { calls++; return false, nil }}, nil)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case result := <-h.Done:
				if result.Err != nil || calls != 1 {
					t.Fatalf("result=%+v calls=%d", result, calls)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}

func TestCursorMissingSessionIsExplicitResumeRejection(t *testing.T) {
	for _, tc := range []struct {
		name, data, session string
		want                bool
	}{
		{"missing", `{"message":"Session \"audit-session\" not found"}`, "audit-session", true},
		{"different-id", `{"message":"Session \"another-session\" not found"}`, "audit-session", false},
		{"generic", `{"message":"Invalid params"}`, "audit-session", false},
		{"quota", `{"message":"You've hit your usage limit"}`, "audit-session", false},
		{"new-session", `{"message":"Session \"audit-session\" not found"}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newCursorAdapter(func(RunInput) (Invocation, []string, error) {
				return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestCursorACPHelper$"}}, []string{"CURSOR_ACP_TEST=1", "CURSOR_ACP_SCENARIO=resume-error-data", "CURSOR_ACP_ERROR_DATA=" + tc.data}, nil
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			h, err := a.Resume(ctx, RunInput{Workspace: t.TempDir(), PermissionMode: "ask"}, tc.session, &collectingSink{})
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err == nil || r.ResumeRejected != tc.want || r.SemanticActivity {
				t.Fatalf("result=%+v want rejection=%v", r, tc.want)
			}
		})
	}
}
