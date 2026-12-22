package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Claude uses the official CLI's bidirectional control protocol. Production
// capability remains gated until authenticated resume/approval/stop acceptance passes.
type claudeProcess struct {
	stopped atomic.Bool
	cancel  context.CancelFunc
}

type claudeAdapter struct {
	factory        CommandFactory
	startupTimeout time.Duration
}

func newClaudeAdapter(factory CommandFactory) *claudeAdapter { return &claudeAdapter{factory: factory} }
func (a *claudeAdapter) Probe(ctx context.Context) (Capability, error) {
	return probeInstallation(ctx, Claude, "stream-json")
}

func (a *claudeAdapter) ListModels(ctx context.Context) (ModelCatalog, error) {
	workspace, err := os.MkdirTemp("", "codriver-claude-models-")
	if err != nil {
		return ModelCatalog{}, err
	}
	defer os.RemoveAll(workspace)
	models := make(chan ModelCatalog, 1)
	h, err := a.start(ctx, RunInput{Workspace: workspace}, nil, models)
	if err != nil {
		return ModelCatalog{}, err
	}
	result := <-h.Done
	if result.Err != nil {
		return ModelCatalog{}, result.Err
	}
	select {
	case catalog := <-models:
		return catalog, nil
	default:
		return ModelCatalog{}, errors.New("Claude Code 模型目录为空")
	}
}
func (a *claudeAdapter) Start(ctx context.Context, in RunInput, sink EventSink) (ProcessHandle, error) {
	in.SessionID = ""
	return a.start(ctx, in, sink, nil)
}
func (a *claudeAdapter) Resume(ctx context.Context, in RunInput, id string, sink EventSink) (ProcessHandle, error) {
	if strings.TrimSpace(id) == "" {
		return ProcessHandle{}, errors.New("Claude Code 续聊缺少会话 ID")
	}
	in.SessionID = id
	return a.start(ctx, in, sink, nil)
}
func (a *claudeAdapter) start(ctx context.Context, in RunInput, sink EventSink, models chan<- ModelCatalog) (ProcessHandle, error) {
	if in.PermissionMode != "" && in.PermissionMode != "ask" {
		return ProcessHandle{}, errors.New("Claude Code 目前仅支持请求批准")
	}
	if len(in.Skills) > 0 || len(in.ImagePaths) > 0 {
		return ProcessHandle{}, errors.New("Claude Code 首版暂不支持技能和图片")
	}
	cleanup := func() {}
	handedOff := false
	defer func() {
		if !handedOff {
			cleanup()
		}
	}()
	if in.Nexus != nil {
		if err := in.Nexus.Validate(); err != nil {
			return ProcessHandle{}, err
		}
		path, err := claudeNexusFile(in.Nexus)
		if err != nil {
			return ProcessHandle{}, errors.New("无法准备 Nexus 私有配置")
		}
		in.NexusConfigPath = path
		cleanup = func() { _ = os.Remove(path) }
	} else if models == nil {
		path, names, err := claudeManualMCPFile(in.Workspace)
		if err != nil {
			return ProcessHandle{}, err
		}
		in.ManualMCPPath, in.ManualMCPNames = path, names
		if path != "" {
			cleanup = func() { _ = os.Remove(path) }
		}
	}
	if in.Workflow != nil {
		if err := in.Workflow.Validate(); err != nil {
			return ProcessHandle{}, err
		}
		source := in.ManualMCPPath
		if in.NexusConfigPath != "" {
			source = in.NexusConfigPath
		}
		path, err := claudeWorkflowFile(source, in.Workflow)
		if err != nil {
			return ProcessHandle{}, err
		}
		previousCleanup := cleanup
		cleanup = func() { previousCleanup(); _ = os.Remove(path) }
		in.ManualMCPPath = path
		in.NexusConfigPath = path
	}
	in.Provider = Claude
	inv, env, err := a.factory(in)
	if err != nil {
		return ProcessHandle{}, err
	}
	path, err := exec.LookPath(inv.Binary)
	if inv.Binary == "claude" {
		path, err = resolveProviderExecutable(ctx, Claude)
	}
	if err != nil {
		return ProcessHandle{}, err
	}
	identity, err := executableIdentity(path)
	if err != nil {
		return ProcessHandle{}, err
	}
	cmd := exec.CommandContext(ctx, path, inv.Args...)
	cmd.Dir = in.Workspace
	cmd.Env = providerEnvironment(Claude, env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		e := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(e, syscall.ESRCH) {
			return nil
		}
		return e
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return ProcessHandle{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return ProcessHandle{}, err
	}
	if err = cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		return ProcessHandle{}, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	state := &processState{cmd: cmd, stdin: stdin, processDone: make(chan struct{}), claude: &claudeProcess{cancel: cancel}}
	results := make(chan RunResult, 1)
	h := ProcessHandle{PID: cmd.Process.Pid, PGID: cmd.Process.Pid, StartedAt: time.Now().UTC(), ExecutableIdentity: identity, Done: results, state: state}
	handedOff = true
	go func() {
		inner := make(chan RunResult, 1)
		a.run(runCtx, in, sink, stdout, stderr, state, inner, models)
		cleanup()
		results <- <-inner
		close(results)
	}()
	return h, nil
}
func claudeControl(state *processState, id, subtype string) error {
	return codexWrite(state, map[string]any{"type": "control_request", "request_id": id, "request": map[string]any{"subtype": subtype}})
}
func (a *claudeAdapter) run(ctx context.Context, in RunInput, sink EventSink, stdout, stderr io.Reader, state *processState, results chan<- RunResult, models chan<- ModelCatalog) {
	defer state.claude.cancel()
	var workers sync.WaitGroup
	pending := map[string]context.CancelFunc{}
	promptWrite := make(chan error, 1)
	result := RunResult{}
	var drains sync.WaitGroup
	drains.Add(1)
	go func() { defer drains.Done(); _, _ = io.Copy(io.Discard, stderr) }()
	timeout := a.startupTimeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	expired := make(chan struct{})
	timer := time.AfterFunc(timeout, func() { close(expired); _ = syscall.Kill(-state.cmd.Process.Pid, syscall.SIGKILL) })
	result.Err = claudeControl(state, "initialize", "initialize")
	initialized, terminal, streamed := false, false, false
	thinkingStreamed := false
	toolNames := map[string]string{}
	emit := func(kind protocol.EventType, name protocol.EventName, data map[string]any) {
		if sink != nil && result.Err == nil {
			result.Err = emitMap(ctx, sink, kind, name, data)
		}
	}
	scanner := newCodexFrameReader(stdout)
	for result.Err == nil && !terminal && scanner.Scan() {
		var raw map[string]any
		if json.Unmarshal(scanner.Bytes(), &raw) != nil {
			result.Err = errors.New("Claude Code stream-json 无效")
			break
		}
		switch raw["type"] {
		case "control_cancel_request":
			id, _ := raw["request_id"].(string)
			if cancel := pending[id]; cancel != nil {
				cancel()
			}
		case "control_request":
			id, _ := raw["request_id"].(string)
			request, _ := raw["request"].(map[string]any)
			if id == "" || pending[id] != nil || len(pending) >= 1024 {
				result.Err = errors.New("Claude Code 审批请求 ID 无效或重复")
				break
			}
			if request["subtype"] != "can_use_tool" || !initialized || result.ProviderSessionID == "" {
				result.Err = codexWrite(state, map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": id, "error": "unsupported control request"}})
				if result.Err == nil {
					result.Err = errors.New("Claude Code 请求了不支持的交互")
				}
				break
			}
			approvalCtx, cancel := context.WithCancel(ctx)
			pending[id] = cancel
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer cancel()
				if err := claudeApproval(approvalCtx, in, state, id, request); err != nil {
					_ = syscall.Kill(-state.cmd.Process.Pid, syscall.SIGKILL)
				}
			}()
		case "control_response":
			response, _ := raw["response"].(map[string]any)
			if response["request_id"] != "initialize" || initialized {
				continue
			}
			if response["subtype"] != "success" {
				result.Err = errors.New("Claude Code 初始化被拒绝")
				break
			}
			data, _ := response["response"].(map[string]any)
			// CLI 2.1.296 normalizes the public manual flag to default on the wire.
			if data["current_permission_mode"] != "default" && data["current_permission_mode"] != "manual" {
				result.Err = errors.New("Claude Code 未确认手动审批模式")
				break
			}
			initialized = true
			if models != nil {
				rows, _ := data["models"].([]any)
				catalog := ModelCatalog{Source: "provider", Models: []protocol.Model{}}
				for _, v := range rows {
					row, _ := v.(map[string]any)
					id, _ := row["value"].(string)
					label, _ := row["displayName"].(string)
					if id != "" {
						catalog.Models = append(catalog.Models, protocol.Model{ID: id, Label: label, IsDefault: id == "default"})
					}
				}
				if len(catalog.Models) == 0 {
					result.Err = errors.New("Claude Code 模型目录为空")
				} else {
					models <- catalog
				}
				terminal = true
				break
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				err := codexWrite(state, map[string]any{"type": "user", "session_id": in.SessionID, "parent_tool_use_id": nil, "message": map[string]any{"role": "user", "content": []map[string]string{{"type": "text", "text": in.Prompt}}}})
				promptWrite <- err
				if err != nil {
					_ = syscall.Kill(-state.cmd.Process.Pid, syscall.SIGKILL)
				}
			}()
		case "system":
			if raw["subtype"] != "init" {
				continue
			}
			sid := providerSessionID(raw)
			if !initialized || sid == "" || (in.SessionID != "" && sid != in.SessionID) {
				result.Err = errors.New("Claude Code 会话 ID 不匹配")
				break
			}
			result.ProviderSessionID = sid
			timer.Stop()
			emit(protocol.EventProviderSession, protocol.EventProviderSessionUpdated, map[string]any{"session_id": sid})
		case "stream_event":
			event, _ := raw["event"].(map[string]any)
			if event["type"] == "message_start" {
				streamed = false
				thinkingStreamed = false
			}
			delta, _ := event["delta"].(map[string]any)
			if event["type"] == "content_block_delta" {
				if delta["type"] == "text_delta" {
					text, _ := delta["text"].(string)
					streamed = true
					result.SemanticActivity = true
					emit(protocol.EventText, protocol.EventTextDelta, map[string]any{"content": text})
				}
				if delta["type"] == "thinking_delta" {
					text, _ := delta["thinking"].(string)
					thinkingStreamed = true
					result.SemanticActivity = true
					emit(protocol.EventThinking, protocol.EventThinkingDelta, map[string]any{"content": text})
				}
			}
		case "assistant", "user":
			message, _ := raw["message"].(map[string]any)
			blocks, _ := message["content"].([]any)
			for _, value := range blocks {
				block, _ := value.(map[string]any)
				switch block["type"] {
				case "text":
					if raw["type"] == "assistant" && !streamed {
						text, _ := block["text"].(string)
						result.SemanticActivity = true
						emit(protocol.EventText, protocol.EventTextDelta, map[string]any{"content": text})
					}
				case "thinking":
					if !thinkingStreamed {
						text, _ := block["thinking"].(string)
						result.SemanticActivity = true
						emit(protocol.EventThinking, protocol.EventThinkingDelta, map[string]any{"content": text})
					}
				case "tool_use":
					id, _ := block["id"].(string)
					name, _ := block["name"].(string)
					if id == "" || name == "" || toolNames[id] != "" {
						continue
					}
					toolNames[id] = name
					result.SemanticActivity = true
					input, _ := block["input"].(map[string]any)
					data := map[string]any{"call_id": id, "tool_name": name, "input": input, "summary": name}
					encoded, _ := json.Marshal(input)
					if len(encoded) > maxContentBytes {
						preview, _ := boundedContent(string(encoded))
						data["input"] = map[string]any{"preview": preview, "truncated": true}
					}
					emit(protocol.EventToolUse, protocol.EventToolUseStarted, data)
				case "tool_result":
					id, _ := block["tool_use_id"].(string)
					output, ok := block["content"].(string)
					if !ok {
						encoded, _ := json.Marshal(block["content"])
						output = string(encoded)
					}
					output, truncated := boundedContent(output)
					result.SemanticActivity = true
					emit(protocol.EventToolResult, protocol.EventToolResultCompleted, map[string]any{"call_id": id, "tool_name": toolNames[id], "output": output, "truncated": truncated, "is_error": block["is_error"] == true})
				}
			}
		case "result":
			terminal = true
			if raw["subtype"] != "success" || raw["is_error"] != false {
				result.Err = errors.New("Claude Code 执行失败")
				diagnostic, _ := json.Marshal([]any{raw["result"], raw["errors"], raw["error"]})
				if category := providerFailureCategory(string(diagnostic)); category != "" {
					result.FailureCode = category
				} else if claudeAuthenticationFailure(string(diagnostic)) {
					result.FailureCode = "provider_authentication_required"
					result.Err = errors.New("Claude Code 未登录、登录已过期或凭据无效，请在本机 Claude Code 中运行 /login，或执行 claude auth login 后重试")
				}
				message, _ := json.Marshal(raw["errors"])
				result.ResumeRejected = in.SessionID != "" && !result.SemanticActivity && (isResumeRejection(string(message)) || isResumeRejection(providerErrorMessage(raw)))
			} else if !initialized || result.ProviderSessionID == "" || (providerSessionID(raw) != "" && providerSessionID(raw) != result.ProviderSessionID) {
				result.Err = errors.New("Claude Code 完成事件缺少会话初始化")
			} else {
				result.FinalText = providerFinalText(raw)
				result.CompletionConfirmed = true
				if usage, ok := raw["usage"].(map[string]any); ok {
					data := codexUsage(usage)
					data["model"] = in.Model
					if value := usage["cache_read_input_tokens"]; value != nil {
						data["cache_read_tokens"] = value
					}
					if value := usage["cache_creation_input_tokens"]; value != nil {
						data["cache_write_tokens"] = value
					}
					emit(protocol.EventUsage, protocol.EventUsageUpdated, data)
				}
			}
		}
	}
	timer.Stop()
	wasCancelled := ctx.Err() != nil || state.claude.stopped.Load()
	state.claude.cancel()
	if wasCancelled {
		result.Err = context.Canceled
		if ctx.Err() == context.DeadlineExceeded {
			result.Err = ctx.Err()
		}
		result.CompletionConfirmed = false
		result.FinalText = ""
	}
	select {
	case <-expired:
		result.Err = context.DeadlineExceeded
	default:
	}
	if result.Err == nil && !terminal {
		result.Err = scanner.Err()
		if result.Err == nil {
			result.Err = errors.New("Claude Code 在结果确认前退出")
			result.FailureCode = "provider_process_interrupted"
		}
	}
	state.stdinOnce.Do(func() { _ = state.stdin.Close() })
	// Keep stdout draining while reaping; a final usage/system frame may follow result.
	drains.Add(1)
	go func() { defer drains.Done(); _, _ = io.Copy(io.Discard, stdout) }()
	waitErr := waitCodexProcess(state.cmd, state.cmd.Process.Pid)
	drains.Wait()
	workers.Wait()
	select {
	case err := <-promptWrite:
		if err != nil && result.Err == nil {
			result.Err = errors.New("Claude Code 提示词写入失败")
			result.CompletionConfirmed = false
		}
	default:
	}
	if state.cmd.ProcessState != nil {
		result.ExitCode = state.cmd.ProcessState.ExitCode()
	}
	if result.Err == nil && (result.CompletionConfirmed || (models != nil && terminal)) {
		result.ExitCode = 0
		if waitErr != nil {
			result.CleanupError = waitErr.Error()
		}
	} else if result.Err == nil {
		result.Err = waitErr
	}
	if result.Err != nil {
		result.CompletionConfirmed = false
	}
	close(state.processDone)
	results <- result
	close(results)
}
func (a *claudeAdapter) Stop(ctx context.Context, h ProcessHandle) error {
	if h.state == nil || h.state.claude == nil || h.PGID <= 0 {
		return fmt.Errorf("invalid Claude Code process handle")
	}
	h.state.claude.stopped.Store(true)
	h.state.claude.cancel()
	h.state.stopOnce.Do(func() { go func() { _ = claudeControl(h.state, "interrupt", "interrupt") }() })
	return stopProcessGroup(ctx, h)
}

// Return only the original input and a one-operation decision. Permission
// suggestions are never persisted, and unknown/background interactions fail closed.
func claudeApproval(ctx context.Context, in RunInput, state *processState, id string, request map[string]any) error {
	tool, _ := request["tool_name"].(string)
	input, ok := request["input"].(map[string]any)
	supported := (in.Workflow != nil && tool == "mcp__workflow__platform.register_artifact") || manualMCPTool(tool, in.ManualMCPNames) || (in.Nexus != nil && strings.HasPrefix(tool, "mcp__nexus__") && len(tool) > len("mcp__nexus__")) || tool == "Bash" || tool == "Read" || tool == "Write" || tool == "Edit" || tool == "Glob" || tool == "Grep"
	details := map[string]any{"provider": "claude", "action": tool, "cwd": in.Workspace, "input": input}
	if tool == "Bash" {
		details["command"] = input["command"]
	}
	if path, ok := input["file_path"].(string); ok {
		details["locations"] = []string{path}
	}
	data, _ := json.Marshal(details)
	allow := false
	if ok && supported && input["run_in_background"] != true && len(data) <= 32*1024 && ctx.Err() == nil && in.RequestApproval != nil {
		allowed, err := in.RequestApproval(ctx, "claude/can_use_tool", details)
		allow = allowed && err == nil
	}
	// Serialize the final cancellation check with all outgoing protocol frames.
	state.stdinMu.Lock()
	defer state.stdinMu.Unlock()
	if ctx.Err() != nil || state.claude.stopped.Load() {
		return nil
	}
	response := map[string]any{"behavior": "deny", "message": "This operation was not approved. Do not retry or bypass the denial."}
	if allow {
		response = map[string]any{"behavior": "allow", "updatedInput": input}
	}
	payload := map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": response}}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(state.stdin, "%s\n", data)
	return err
}

// Classify only failure diagnostics; never expose raw CLI messages or credentials.
func claudeAuthenticationFailure(message string) bool {
	message = strings.ToLower(message)
	for _, marker := range []string{"login expired", "not logged in", "please run /login", "authentication_error", "authentication failed", "failed to authenticate", "oauth session expired", "invalid api key", "invalid_api_key", "unauthorized"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}
