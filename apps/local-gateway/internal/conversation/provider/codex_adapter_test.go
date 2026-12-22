/**
 * @file apps/local-gateway/internal/conversation/provider/codex_adapter_test.go
 * @module local-gateway/conversation/provider
 * @description TDD 验证 Codex app-server JSON-RPC 握手、事件过滤、最终答复、Resume 拒绝和 Stop。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestCodexAppServerHelperProcess(t *testing.T) {
	if os.Getenv("GO_CODEX_APP_SERVER_HELPER") != "1" {
		return
	}
	if expected := os.Getenv("GO_CODEX_EXPECT_HOME"); expected != "" && (os.Getenv("CODEX_HOME") != expected || os.Getenv("CODEX_SQLITE_HOME") != "") {
		os.Exit(9)
	}
	scenario := os.Getenv("GO_CODEX_APP_SERVER_SCENARIO")
	if scenario == "workflow" {
		if os.Getenv("CODRIVER_WORKFLOW_HEADER_0") != "Bearer fixture" || strings.Contains(strings.Join(os.Args, " "), "Bearer fixture") || !strings.Contains(strings.Join(os.Args, " "), "mcp_servers.workflow") {
			os.Exit(42)
		}
	}
	if scenario == "nexus" {
		if os.Getenv("CODRIVER_NEXUS_HEADER_0") != "Bearer fixture" || strings.Contains(strings.Join(os.Args, " "), "Bearer fixture") || !strings.Contains(strings.Join(os.Args, " "), "env_http_headers") {
			os.Exit(42)
		}
	}
	mcpReady := false
	mcpPages := 0
	skillRootsReady := false
	metadataOnlyResume := false
	scanner := bufio.NewScanner(os.Stdin)
	write := func(value any) {
		data, _ := json.Marshal(value)
		_, _ = fmt.Fprintf(os.Stdout, "%s\n", data)
	}
	for scanner.Scan() {
		var message map[string]any
		if json.Unmarshal(scanner.Bytes(), &message) != nil {
			os.Exit(2)
		}
		method, _ := message["method"].(string)
		id := message["id"]
		switch method {
		case "initialize":
			if scenario == "silent" {
				continue
			}
			write(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"serverInfo": map[string]any{"name": "fake-codex"}}})
		case "initialized":
			if id != nil {
				os.Exit(3)
			}
		case "skills/extraRoots/set":
			params, _ := message["params"].(map[string]any)
			roots, _ := params["extraRoots"].([]any)
			if len(roots) != 1 || roots[0] != "/isolated/selected" {
				os.Exit(11)
			}
			skillRootsReady = true
			write(map[string]any{"id": id, "result": map[string]any{}})
		case "thread/resume":
			if scenario == "resume-error-data" {
				write(map[string]any{"id": id, "error": map[string]any{"code": -32602, "message": "Invalid params", "additionalDetails": "Resume rejected by CLI", "data": map[string]any{"message": "thread not found", "api_key": "private-key"}}})
				continue
			}
			if scenario == "nexus" || scenario == "workflow" {
				scenario = "resume"
			}
			if scenario == "long-resume" {
				params, _ := message["params"].(map[string]any)
				metadataOnlyResume = params["excludeTurns"] == true
				thread := map[string]any{"id": "thread-resumed"}
				if !metadataOnlyResume {
					thread["turns"] = []any{map[string]any{"items": []any{map[string]any{"type": "agentMessage", "text": strings.Repeat("old history", 200000)}}}}
				}
				write(map[string]any{"id": id, "result": map[string]any{"thread": thread}})
				continue
			}
			if scenario == "active-writer" {
				write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32001, "message": "thread already has an active writer"}})
				continue
			}
			if scenario == "resume-rejected" {
				write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32001, "message": "thread not found"}})
				continue
			}
			resumeID := "thread-resumed"
			if strings.HasPrefix(scenario, "mcp-") {
				resumeID = "thread-main"
			}
			write(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"thread": map[string]any{"id": resumeID}}})
			if scenario == "resume-replay" {
				write(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "thread-resumed", "turn": map[string]any{"id": "turn-old", "status": "completed"}}})
			}
		case "thread/start":
			if strings.HasPrefix(scenario, "approval-") {
				p, _ := message["params"].(map[string]any)
				if p["approvalPolicy"] != "on-request" || p["sandbox"] != "workspace-write" {
					os.Exit(20)
				}
			}
			write(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"thread": map[string]any{"id": "thread-main"}}})
		case "mcpServerStatus/list":
			params, _ := message["params"].(map[string]any)
			if params["threadId"] == nil || params["detail"] != "toolsAndAuthOnly" {
				os.Exit(43)
			}
			if scenario == "mcp-timeout" {
				continue
			}
			if scenario == "mcp-error" {
				write(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "unsupported"}})
				continue
			}
			if (scenario == "mcp-pages" && mcpPages == 0) || scenario == "mcp-repeat" {
				mcpPages++
				write(map[string]any{"id": id, "result": map[string]any{"data": []any{}, "nextCursor": "page2"}})
				continue
			}
			if scenario == "mcp-pages" && params["cursor"] != "page2" {
				os.Exit(44)
			}
			if scenario == "mcp-malformed" {
				write(map[string]any{"id": id, "result": map[string]any{}})
				continue
			}
			if scenario == "mcp-optional-failure" {
				mcpReady = true
				write(map[string]any{"id": id, "result": map[string]any{"data": []any{map[string]any{"name": "offline", "runtimeStatus": "failed", "toolsError": "Bearer secret-fixture"}, map[string]any{"name": "nexus", "runtimeStatus": "connected", "tools": map[string]any{"search": map[string]any{}}}}, "nextCursor": nil}})
				continue
			}
			mcpReady = true
			write(map[string]any{"id": id, "result": map[string]any{"data": []any{}, "nextCursor": nil}})
		case "turn/start":
			if strings.HasPrefix(scenario, "mcp-") && !mcpReady {
				write(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "Nexus tools missing: turn started before discovery"}})
				continue
			}
			if scenario == "auth-crash" {
				fmt.Fprintln(os.Stderr, "authentication failed token=private-do-not-display")
				os.Exit(23)
			}
			if scenario == "long-resume" && !metadataOnlyResume {
				write(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "resume must exclude returned history"}})
				continue
			}
			if scenario == "selected-skill" {
				params, _ := message["params"].(map[string]any)
				items, _ := params["input"].([]any)
				if !skillRootsReady || len(items) != 2 {
					write(map[string]any{"id": id, "error": map[string]any{"code": -32001, "message": "selected skill not registered"}})
					continue
				}
				item, _ := items[1].(map[string]any)
				if item["type"] != "skill" || item["path"] != "/isolated/selected/SKILL.md" || item["name"] != "demo" {
					os.Exit(12)
				}
			}
			write(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"turn": map[string]any{"id": "turn-main"}}})
			write(map[string]any{"jsonrpc": "2.0", "method": "turn/started", "params": map[string]any{"threadId": "thread-other", "turn": map[string]any{"id": "turn-other"}}})
			write(map[string]any{"jsonrpc": "2.0", "method": "item/completed", "params": map[string]any{"threadId": "thread-other", "turnId": "turn-other", "item": map[string]any{"id": "other-message", "type": "agentMessage", "text": "must be ignored", "phase": "final_answer"}}})
			write(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": "thread-other", "turn": map[string]any{"id": "turn-other", "status": "completed"}}})
			write(map[string]any{"jsonrpc": "2.0", "method": "turn/started", "params": map[string]any{"threadId": threadForScenario(scenario), "turn": map[string]any{"id": "turn-main"}}})
			if strings.HasPrefix(scenario, "input-") {
				write(map[string]any{"id": "input-id", "method": "item/tool/requestUserInput", "params": map[string]any{"threadId": "thread-main", "turnId": "turn-main", "itemId": "question-item", "questions": []any{map[string]any{"id": "q", "header": "Environment", "question": "Choose", "options": []any{map[string]any{"label": "Test", "description": "Run checks"}}}}}})
				if scenario == "input-resolved" {
					time.Sleep(50 * time.Millisecond)
					write(map[string]any{"method": "serverRequest/resolved", "params": map[string]any{"threadId": "thread-main", "requestId": "input-id"}})
					emitCodexSuccess(write, scenario)
				}
				continue
			}
			if strings.HasPrefix(scenario, "approval-") {
				p, _ := message["params"].(map[string]any)
				policy, _ := p["sandboxPolicy"].(map[string]any)
				if policy["type"] != "workspaceWrite" || policy["networkAccess"] != false {
					os.Exit(21)
				}
				if strings.HasPrefix(scenario, "approval-mcp-") {
					write(map[string]any{"id": "approval-string-id", "method": "mcpServer/elicitation/request", "params": map[string]any{"threadId": "thread-main", "turnId": "turn-main", "serverName": "nexus", "mode": "form", "message": "Allow project_search?", "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{}}}})
					continue
				}
				if scenario == "approval-file" {
					write(map[string]any{"method": "item/started", "params": map[string]any{"threadId": "thread-main", "turnId": "turn-main", "item": map[string]any{"id": "patch", "type": "fileChange", "changes": []any{map[string]any{"path": "/outside/demo.txt", "diff": "+demo"}}}}})
					write(map[string]any{"id": "approval-string-id", "method": "item/fileChange/requestApproval", "params": map[string]any{"threadId": "thread-main", "turnId": "turn-main", "itemId": "patch"}})
					continue
				}
				write(map[string]any{"id": "approval-string-id", "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": "thread-main", "turnId": "turn-main", "command": "curl example.invalid", "reason": "network"}})
				continue
			}
			if scenario == "stop" {
				continue
			}
			if scenario == "exit-before-complete" {
				write(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "thread-main", "turnId": "turn-main", "item": map[string]any{"id": "answer", "type": "agentMessage", "text": "partial answer", "phase": "final_answer"}}})
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
				time.Sleep(time.Second)
			}
			emitCodexSuccess(write, scenario)
			if scenario == "success-slow-exit" {
				time.Sleep(30 * time.Second)
			}
		case "":
			if scenario == "input-answer" {
				result, _ := message["result"].(map[string]any)
				data, _ := json.Marshal(result)
				if id != "input-id" || string(data) != `{"answers":{"q":{"answers":["Test"]}}}` {
					os.Exit(25)
				}
				emitCodexSuccess(write, scenario)
				continue
			}
			if strings.HasPrefix(scenario, "approval-") {
				r, _ := message["result"].(map[string]any)
				if strings.HasPrefix(scenario, "approval-mcp-") {
					want := "decline"
					if scenario == "approval-mcp-allow" {
						want = "accept"
					}
					if id != "approval-string-id" || r["action"] != want {
						os.Exit(23)
					}
					if want == "accept" {
						content, ok := r["content"].(map[string]any)
						if !ok || len(content) != 0 {
							os.Exit(24)
						}
					}
				} else if id != "approval-string-id" || r["decision"] != "decline" {
					os.Exit(22)
				}
				emitCodexSuccess(write, scenario)
			}
		case "turn/interrupt":
			write(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
			write(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": threadForScenario(scenario), "turn": map[string]any{"id": "turn-main", "status": "cancelled"}}})
		}
	}
	if err := scanner.Err(); err != nil {
		os.Exit(4)
	}
	os.Exit(0)
}

func threadForScenario(scenario string) string {
	if scenario == "long-resume" || scenario == "resume" || scenario == "resume-replay" || scenario == "stop-resume" {
		return "thread-resumed"
	}
	return "thread-main"
}

func emitCodexSuccess(write func(any), scenario string) {
	threadID := threadForScenario(scenario)
	if scenario == "large-tool" || scenario == "oversized-frame" {
		output := strings.Repeat("你\n", 600000)
		if scenario == "oversized-frame" {
			output = strings.Repeat("x", 33<<20)
		}
		write(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "large-tool", "type": "commandExecution", "aggregatedOutput": output, "status": "completed"}}})
	}
	if scenario == "large-content" {
		write(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "answer", "type": "agentMessage", "text": strings.Repeat("你", 100000)}}})
		write(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "tool", "type": "commandExecution", "aggregatedOutput": strings.Repeat("你", 100000)}}})
		write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": threadID, "turn": map[string]any{"id": "turn-main", "status": "completed"}}})
		return
	}
	write(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "itemId": "answer", "delta": "final "}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/agentMessage/delta", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "itemId": "answer", "delta": "answer"}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "narration", "type": "agentMessage", "text": "Let me inspect it."}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/reasoning/summaryTextDelta", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "itemId": "reasoning", "summaryIndex": 0, "delta": "summary delta"}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "reasoning", "type": "reasoning", "text": "short reasoning"}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/started", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "tool-1", "type": "commandExecution", "command": "pwd"}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "tool-1", "type": "commandExecution", "aggregatedOutput": "/tmp/project"}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "item/completed", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "item": map[string]any{"id": "answer", "type": "agentMessage", "text": "final answer", "phase": "final_answer"}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "unknown/future", "params": map[string]any{"threadId": threadID, "turnId": "turn-main"}})
	write(map[string]any{"method": "thread/tokenUsage/updated", "params": map[string]any{"threadId": threadID, "turnId": "turn-main", "tokenUsage": map[string]any{"last": map[string]any{"inputTokens": 10, "outputTokens": 2, "cachedInputTokens": 3}, "total": map[string]any{"inputTokens": 999}}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "turn/completed", "params": map[string]any{"threadId": threadID, "turn": map[string]any{"id": "turn-main", "status": "completed", "usage": map[string]any{"input_tokens": 10, "output_tokens": 2}}}})
}

func TestCodexRPCErrorDataDoesNotChangeResumePolicy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a := newCodexAdapter(codexHelperFactory("resume-error-data"))
	h, err := a.Resume(ctx, RunInput{Workspace: t.TempDir(), PermissionMode: "ask"}, "thread-old", &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err == nil {
		t.Fatal("expected resume error")
	}
	for _, want := range []string{"Invalid params", "-32602", "Resume rejected by CLI", "thread not found"} {
		if !strings.Contains(r.Err.Error(), want) {
			t.Errorf("missing %q: %v", want, r.Err)
		}
	}
	if strings.Contains(r.Err.Error(), "private-key") || r.ResumeRejected {
		t.Fatalf("error.data leaked credentials or changed recovery policy: %+v", r)
	}
}

func codexHelperFactory(scenario string) CommandFactory {
	return func(RunInput) (Invocation, []string, error) {
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=TestCodexAppServerHelperProcess", "--"}}, []string{
			"GO_CODEX_APP_SERVER_HELPER=1",
			"GO_CODEX_APP_SERVER_SCENARIO=" + scenario,
		}, nil
	}
}

func TestCodexAdapterRunsAppServerAndSelectsFinalAnswer(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("success"))
	sink := &collectingSink{}
	handle, err := adapter.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "hello"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if result.Err != nil || result.FinalText != "final answer" || result.ProviderSessionID != "thread-main" || !result.SemanticActivity {
		t.Fatalf("result=%+v", result)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	var names []protocol.EventName
	var text []string
	for _, event := range sink.events {
		names = append(names, event.Name)
		var data map[string]any
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatal(err)
		}
		if event.Name == protocol.EventToolUseStarted && (data["call_id"] != "tool-1" || data["tool_name"] != "commandExecution" || data["input"] == nil) {
			t.Fatalf("tool input violates contract: %s", event.Data)
		}
		if event.Name == protocol.EventUsageUpdated && (data["input_tokens"] != float64(10) || data["output_tokens"] != float64(2)) {
			t.Fatalf("usage violates per-turn contract: %s", event.Data)
		}
		if event.Name == protocol.EventToolResultCompleted && (data["call_id"] != "tool-1" || data["output"] != "/tmp/project" || data["is_error"] != false || data["truncated"] != false) {
			t.Fatalf("tool output violates contract: %s", event.Data)
		}
		if event.Name == protocol.EventTextDelta {
			var payload struct {
				Content string `json:"content"`
			}
			_ = json.Unmarshal(event.Data, &payload)
			text = append(text, payload.Content)
		}
	}
	for _, want := range []protocol.EventName{
		protocol.EventProviderSessionUpdated,
		protocol.EventTextDelta,
		protocol.EventThinkingDelta,
		protocol.EventToolUseStarted,
		protocol.EventToolResultCompleted,
		protocol.EventTextDelta,
		protocol.EventAdapterUnknown,
		protocol.EventUsageUpdated,
	} {
		if !containsEventName(names, want) {
			t.Fatalf("events %v missing %s", names, want)
		}
	}
	if strings.Join(text, "|") != "final |answer|Let me inspect it." {
		t.Fatalf("unexpected streamed text: %q", text)
	}
}

func TestCodexAdapterBoundsLargeUTF8Content(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("large-content"))
	sink := &collectingSink{}
	handle, err := adapter.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "hello"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	var text strings.Builder
	toolSeen := false
	for _, event := range sink.events {
		var data map[string]any
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatal(err)
		}
		if event.Name == protocol.EventTextDelta {
			content, _ := data["content"].(string)
			if len(content) > 256<<10 {
				t.Fatalf("oversized text event: %d", len(content))
			}
			text.WriteString(content)
		}
		if event.Name == protocol.EventToolResultCompleted {
			toolSeen = true
			output, _ := data["output"].(string)
			if len(output) > 256<<10 || data["truncated"] != true {
				t.Fatalf("unbounded tool output: %d", len(output))
			}
		}
	}
	if text.String() != strings.Repeat("你", 100000) || !toolSeen {
		t.Fatal("content was lost or corrupted")
	}
}

func TestCodexAdapterResumeUsesExistingThread(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("resume"))
	handle, err := adapter.Resume(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "next"}, "thread-resumed", &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if result.Err != nil || result.ProviderSessionID != "thread-resumed" || result.FinalText != "final answer" {
		t.Fatalf("result=%+v", result)
	}
}

func TestCodexAdapterIgnoresReplayedCompletedTurnOnResume(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("resume-replay"))
	handle, err := adapter.Resume(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "next"}, "thread-resumed", &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if result.Err != nil || result.FinalText != "final answer" {
		t.Fatalf("stale turn ended resumed run: %+v", result)
	}
}

func TestCodexAdapterClassifiesExplicitResumeRejection(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("resume-rejected"))
	handle, err := adapter.Resume(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "next"}, "missing-thread", &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if !result.ResumeRejected || result.SemanticActivity || result.Err == nil {
		t.Fatalf("result=%+v", result)
	}
}

func TestCodexAdapterStopInterruptsAndReapsProcessGroup(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("stop"))
	handle, err := adapter.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "wait"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := adapter.Stop(context.Background(), handle); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handle.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("codex process was not reaped")
	}
	if processGroupAlive(handle.PGID) {
		t.Fatalf("process group %d still alive", handle.PGID)
	}
}

func TestCodexAdapterHandshakeTimeoutReapsProcess(t *testing.T) {
	previous := codexHandshakeTimeout
	codexHandshakeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { codexHandshakeTimeout = previous })
	adapter := newCodexAdapter(codexHelperFactory("silent"))
	handle, err := adapter.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "wait"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-handle.Done:
		if result.Err == nil || !strings.Contains(result.Err.Error(), "handshake timed out") {
			t.Fatalf("result=%+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handshake timeout did not reap codex")
	}
}

func containsEventName(values []protocol.EventName, want protocol.EventName) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestCodexAdapterWaitsForApprovalAndPreservesRPCID(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("approval-deny"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	requested := make(chan struct{})
	answer := make(chan bool)
	handle, err := adapter.Start(ctx, RunInput{Provider: Codex, Workspace: t.TempDir(), PermissionMode: "ask", Prompt: "test", RequestApproval: func(ctx context.Context, kind string, details map[string]any) (bool, error) {
		close(requested)
		select {
		case ok := <-answer:
			return ok, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-requested:
	case <-ctx.Done():
		t.Fatal("no approval")
	}
	select {
	case <-handle.Done:
		t.Fatal("completed before approval")
	default:
	}
	answer <- false
	select {
	case result := <-handle.Done:
		if result.Err != nil {
			t.Fatal(result.Err)
		}
	case <-ctx.Done():
		t.Fatal("approval failed to resume")
	}
}

func TestCodexStopWhileWaitingForApproval(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("approval-deny"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	requested := make(chan struct{})
	cancelled := make(chan struct{})
	handle, err := adapter.Start(ctx, RunInput{Provider: Codex, Workspace: t.TempDir(), PermissionMode: "ask", Prompt: "test", RequestApproval: func(ctx context.Context, _ string, _ map[string]any) (bool, error) {
		close(requested)
		<-ctx.Done()
		close(cancelled)
		return false, ctx.Err()
	}}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-requested:
	case <-ctx.Done():
		t.Fatal("no approval")
	}
	if err := adapter.Stop(ctx, handle); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-ctx.Done():
		t.Fatal("approval leaked after stop")
	}
}

func TestFileApprovalIncludesRequestedDiff(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("approval-file"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	details := make(chan map[string]any, 1)
	handle, err := adapter.Start(ctx, RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "test", RequestApproval: func(_ context.Context, _ string, p map[string]any) (bool, error) { details <- p; return false, nil }}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-details:
		if p["changes"] == nil {
			t.Error("approval missing file changes")
		}
	case <-ctx.Done():
		t.Fatal("no file approval")
	}
	select {
	case <-handle.Done:
	case <-ctx.Done():
		t.Fatal("did not complete")
	}
}

func TestCodexLongResumeAndLargeOutput(t *testing.T) {
	for _, scenario := range []string{"long-resume", "large-tool", "oversized-frame"} {
		t.Run(scenario, func(t *testing.T) {
			adapter := newCodexAdapter(codexHelperFactory(scenario))
			sink := &collectingSink{}
			input := RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "continue"}
			if scenario == "long-resume" {
				input.SessionID = "existing-thread"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			var handle ProcessHandle
			var err error
			if scenario == "long-resume" {
				handle, err = adapter.Resume(ctx, input, input.SessionID, sink)
			} else {
				handle, err = adapter.Start(ctx, input, sink)
			}
			if err != nil {
				t.Fatal(err)
			}
			result := <-handle.Done
			if scenario == "oversized-frame" {
				if result.Err == nil || !strings.Contains(result.Err.Error(), "32 MiB") {
					t.Fatalf("want explicit bounded-frame error, got %v", result.Err)
				}
				return
			}
			if result.Err != nil || result.FinalText != "final answer" {
				t.Fatalf("result error=%v final=%q", result.Err, result.FinalText)
			}
			if scenario == "long-resume" && result.ProviderSessionID != "thread-resumed" {
				t.Fatal("lost original session")
			}
			if scenario == "large-tool" {
				found := false
				for _, e := range sink.events {
					if e.Name == protocol.EventToolResultCompleted {
						var d map[string]any
						json.Unmarshal(e.Data, &d)
						if d["call_id"] == "large-tool" {
							found = true
							out, _ := d["output"].(string)
							if len(out) > 256<<10 || d["truncated"] != true {
								t.Fatal("large output was not bounded for delivery")
							}
						}
					}
				}
				if !found {
					t.Fatal("large output lost")
				}
			}
		})
	}
}

func TestCodexCompletionSurvivesCleanupTermination(t *testing.T) {
	a := newCodexAdapter(codexHelperFactory("success-slow-exit"))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h, err := a.Start(ctx, RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "hi"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err != nil || r.FinalText != "final answer" || !r.CompletionConfirmed || r.CleanupError == "" {
		t.Fatalf("completed answer lost to cleanup: %+v", r)
	}
}
func TestCodexExitBeforeCompletionIsNotSuccess(t *testing.T) {
	a := newCodexAdapter(codexHelperFactory("exit-before-complete"))
	h, err := a.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "hi"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err == nil || r.FinalText != "partial answer" || r.CompletionConfirmed || r.FailureCode != "provider_process_interrupted" {
		t.Fatalf("unconfirmed outcome: %+v", r)
	}
}

func TestCodexMCPApprovalRoundTrip(t *testing.T) {
	for _, allow := range []bool{false, true} {
		name := "approval-mcp-deny"
		if allow {
			name = "approval-mcp-allow"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			requested, answer := make(chan struct{}), make(chan bool)
			a := newCodexAdapter(codexHelperFactory(name))
			h, err := a.Start(ctx, RunInput{Provider: Codex, Workspace: t.TempDir(), PermissionMode: "ask", Prompt: "search",
				RequestApproval: func(ctx context.Context, method string, details map[string]any) (bool, error) {
					if method != "mcpServer/elicitation/request" || details["serverName"] != "nexus" || details["message"] != "Allow project_search?" {
						t.Error("lost MCP approval details", method, details)
					}
					close(requested)
					select {
					case v := <-answer:
						return v, nil
					case <-ctx.Done():
						return false, ctx.Err()
					}
				}}, &collectingSink{})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-requested:
			case <-ctx.Done():
				t.Fatal("MCP approval not forwarded to UI")
			}
			select {
			case <-h.Done:
				t.Fatal("tool proceeded before user decision")
			default:
			}
			answer <- allow
			select {
			case r := <-h.Done:
				if r.Err != nil {
					t.Fatal(r.Err)
				}
			case <-ctx.Done():
				t.Fatal("MCP decision did not resume tool")
			}
		})
	}
}

type codexApprovalWriter struct{ bytes.Buffer }

func (*codexApprovalWriter) Close() error { return nil }

func TestCodexMCPApprovalBoundaries(t *testing.T) {
	for _, name := range []string{"required-field", "url", "unknown-schema", "missing-schema", "wrong-thread", "wrong-turn", "callback-error", "no-handler", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			params := map[string]any{"threadId": "thread", "turnId": "turn", "mode": "form", "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
			switch name {
			case "required-field":
				params["requestedSchema"] = map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}}
			case "url":
				params["mode"] = "url"
			case "unknown-schema":
				params["requestedSchema"] = map[string]any{"type": "object", "minProperties": 1}
			case "missing-schema":
				delete(params, "requestedSchema")
			case "wrong-thread":
				params["threadId"] = "other"
			case "wrong-turn":
				params["turnId"] = "other"
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			input := RunInput{RequestApproval: func(context.Context, string, map[string]any) (bool, error) {
				called = true
				if name == "cancelled" {
					cancel()
					return false, context.Canceled
				}
				return true, errors.New("approval unavailable")
			}}
			if name == "no-handler" {
				input.RequestApproval = nil
			}
			writer := &codexApprovalWriter{}
			state := &processState{stdin: writer, threadID: "thread", turnID: "turn"}
			err := handleCodexApprovalRequest(ctx, input, &collectingSink{}, state, map[string]any{"id": "mcp-id", "method": "mcpServer/elicitation/request", "params": params})
			if name == "cancelled" {
				if !errors.Is(err, context.Canceled) || writer.Len() != 0 {
					t.Fatalf("cancelled approval responded: %v %s", err, writer.String())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var response map[string]any
			if err := json.Unmarshal(writer.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response["id"] != "mcp-id" {
				t.Fatal(response)
			}
			if name == "callback-error" || name == "no-handler" {
				result, _ := response["result"].(map[string]any)
				if result["action"] != "decline" {
					t.Fatal(response)
				}
			} else if called || response["error"] == nil {
				t.Fatalf("invalid request reached approval: %v", response)
			}
		})
	}
}

func TestCodexMCPDiscoveryBeforeTurn(t *testing.T) {
	for _, scenario := range []string{"mcp-ready", "mcp-pages", "mcp-error", "mcp-timeout", "mcp-malformed", "mcp-repeat", "mcp-optional-failure"} {
		for _, resume := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/resume=%v", scenario, resume), func(t *testing.T) {
				if scenario == "mcp-timeout" {
					previous := codexHandshakeTimeout
					codexHandshakeTimeout = 100 * time.Millisecond
					defer func() { codexHandshakeTimeout = previous }()
				}
				a := newCodexAdapter(codexHelperFactory(scenario))
				sink := &collectingSink{}
				input := RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "list Nexus tools"}
				var h ProcessHandle
				var err error
				if resume {
					h, err = a.Resume(context.Background(), input, "thread-resumed", sink)
				} else {
					h, err = a.Start(context.Background(), input, sink)
				}
				if err != nil {
					t.Fatal(err)
				}
				select {
				case result := <-h.Done:
					if scenario == "mcp-error" || scenario == "mcp-timeout" || scenario == "mcp-malformed" || scenario == "mcp-repeat" {
						if result.Err == nil || !strings.Contains(result.Err.Error(), "MCP") || result.FinalText != "" || result.ResumeRejected {
							t.Fatalf("unexpected discovery failure: %+v", result)
						}
					} else if result.Err != nil || result.FinalText != "final answer" {
						t.Fatalf("tools unavailable at turn: %+v", result)
					}
					if scenario == "mcp-optional-failure" {
						found := false
						for _, event := range sink.events {
							if strings.Contains(string(event.Data), "secret-fixture") {
								t.Fatal("MCP error leaked credentials")
							}
							if event.Name == "provider.mcp.discovery_failed" {
								found = true
							}
						}
						if !found {
							t.Fatal("missing optional MCP diagnostic")
						}
					}
				case <-time.After(3 * time.Second):
					t.Fatal("discovery did not terminate")
				}
			})
		}
	}
}
