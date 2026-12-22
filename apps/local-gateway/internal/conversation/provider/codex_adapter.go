/**
 * @file apps/local-gateway/internal/conversation/provider/codex_adapter.go
 * @module local-gateway/conversation/provider
 * @description Codex app-server JSON-RPC Adapter，隔离握手、Session、当前 Turn 事件和进程组生命周期。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Includes MCP discovery before the first turn. Never wait indefinitely.
var codexHandshakeTimeout = 60 * time.Second

type codexAdapter struct {
	factory CommandFactory
}

func newCodexAdapter(factory CommandFactory) *codexAdapter {
	return &codexAdapter{factory: factory}
}

func (a *codexAdapter) Probe(ctx context.Context) (Capability, error) {
	return probeInstallation(ctx, Codex, "app_server_stdio")
}

func (a *codexAdapter) ListModels(ctx context.Context) (ModelCatalog, error) {
	return ProbeModels(ctx, Codex)
}

func (a *codexAdapter) Start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	input.SessionID = ""
	return a.start(ctx, input, sink)
}

func (a *codexAdapter) Resume(ctx context.Context, input RunInput, sessionID string, sink EventSink) (ProcessHandle, error) {
	input.SessionID = sessionID
	return a.start(ctx, input, sink)
}

func (a *codexAdapter) start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	if _, err := codexPermissionParams(input.PermissionMode); err != nil {
		return ProcessHandle{}, err
	}
	invocation, extraEnv, err := a.factory(input)
	if err != nil {
		return ProcessHandle{}, err
	}
	path, err := resolveCodexInvocationExecutable(ctx, invocation.Binary)
	if err != nil {
		return ProcessHandle{}, err
	}
	cmd := exec.CommandContext(ctx, path, invocation.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if input.Nexus != nil {
		_, nexusEnv := codexNexusConfig(input.Nexus)
		extraEnv = append(extraEnv, nexusEnv...)
	}
	if input.Workflow != nil {
		_, env := codexWorkflowConfig(input.Workflow)
		extraEnv = append(extraEnv, env...)
	}
	cmd.Env = providerEnvironment(Codex, extraEnv)
	if input.CodexHome != "" {
		filtered := cmd.Env[:0]
		for _, item := range cmd.Env {
			if !strings.HasPrefix(item, "CODEX_HOME=") && !strings.HasPrefix(item, "CODEX_SQLITE_HOME=") {
				filtered = append(filtered, item)
			}
		}
		cmd.Env = append(filtered, "CODEX_HOME="+input.CodexHome)
	}
	if input.Workspace != "" {
		cmd.Dir = input.Workspace
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return ProcessHandle{}, err
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	if err := cmd.Start(); err != nil {
		return ProcessHandle{}, err
	}
	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return ProcessHandle{}, err
	}
	identity, err := executableIdentity(path)
	if err != nil {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		_ = cmd.Wait()
		return ProcessHandle{}, err
	}
	state := &processState{cmd: cmd, processDone: make(chan struct{}), stdin: stdin, workspace: input.Workspace}
	resultCh := make(chan RunResult, 1)
	handle := ProcessHandle{
		PID:                cmd.Process.Pid,
		PGID:               pgid,
		StartedAt:          time.Now().UTC(),
		ExecutableIdentity: identity,
		Done:               resultCh,
		state:              state,
	}
	go a.run(ctx, input, sink, stdout, stderr, state, resultCh, codexHandshakeTimeout)
	return handle, nil
}

func (a *codexAdapter) run(ctx context.Context, input RunInput, sink EventSink, stdout, stderr io.Reader, state *processState, results chan<- RunResult, handshakeTimeout time.Duration) {
	ctx, cancelApprovals := context.WithCancel(ctx)
	var approvalWorkers sync.WaitGroup
	defer func() { cancelApprovals(); approvalWorkers.Wait() }()
	result := RunResult{}
	observer := newCodexConnectionObserver(sink, input)
	observer.execution = state
	sink = observer
	defer func() { observer.finish(result) }()
	stderrDone := make(chan struct{})
	stderrTail := &cursorStderrTail{}
	go func() {
		defer close(stderrDone)
		observer.drainStderr(ctx, io.TeeReader(stderr, stderrTail))
	}()

	scanner := newCodexFrameReader(stdout)
	phase := "initialize"
	mcpCursors := map[string]bool{}
	terminal := false
	lastAgentMessage := ""
	finalAnswer := ""
	unknownCount := 0
	pendingFileChanges := map[string]any{}
	pendingInteractions := map[string]context.CancelFunc{}
	var handshakeTimedOut atomic.Bool
	var handshakeDoneOnce sync.Once
	handshakeDone := make(chan struct{})
	finishHandshake := func() { handshakeDoneOnce.Do(func() { close(handshakeDone) }) }
	defer finishHandshake()
	go func() {
		timer := time.NewTimer(handshakeTimeout)
		defer timer.Stop()
		select {
		case <-timer.C:
			handshakeTimedOut.Store(true)
			_ = syscall.Kill(-state.cmd.Process.Pid, syscall.SIGKILL)
		case <-handshakeDone:
		}
	}()

	if err := codexWriteRPC(state, 1, "initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "gate-codriver", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true},
	}); err != nil {
		result.Err = err
		terminal = true
	}

	for !terminal && scanner.Scan() {
		var raw map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
			result.Err = fmt.Errorf("codex app-server invalid JSON: %w", err)
			break
		}
		if method, _ := raw["method"].(string); raw["id"] != nil && method != "" {
			if method == "item/fileChange/requestApproval" {
				params, _ := raw["params"].(map[string]any)
				itemID, _ := params["itemId"].(string)
				if changes, ok := pendingFileChanges[itemID]; ok {
					params["changes"] = changes
					delete(pendingFileChanges, itemID)
				}
			}
			requestCtx := ctx
			if method == "item/tool/requestUserInput" {
				key := fmt.Sprint(raw["id"])
				if cancel := pendingInteractions[key]; cancel != nil {
					cancel()
				}
				var cancel context.CancelFunc
				requestCtx, cancel = context.WithCancel(ctx)
				pendingInteractions[key] = cancel
			}
			approvalWorkers.Add(1)
			go func(requestCtx context.Context, request map[string]any) {
				defer approvalWorkers.Done()
				_ = handleCodexApprovalRequest(requestCtx, input, sink, state, request)
			}(requestCtx, raw)
			continue
		}
		if raw["id"] != nil {
			id := rpcID(raw["id"])
			rpcErr := codexRPCError(raw)
			switch {
			case phase == "initialize" && id == 1:
				if rpcErr != nil {
					result.Err = fmt.Errorf("codex initialize: %w", rpcErr)
					terminal = true
					continue
				}
				if err := codexNotify(state, "initialized", map[string]any{}); err != nil {
					result.Err = err
					terminal = true
					continue
				}
				if len(input.Skills) > 0 {
					roots := make([]string, 0, len(input.Skills))
					for _, skill := range input.Skills {
						roots = append(roots, filepath.Dir(skill.Path))
					}
					if err := codexWriteRPC(state, 4, "skills/extraRoots/set", map[string]any{"extraRoots": roots}); err != nil {
						result.Err = err
						terminal = true
						continue
					}
					phase = "skills"
					continue
				}
				fallthrough
			case phase == "skills" && id == 4:
				if rpcErr != nil {
					result.Err = fmt.Errorf("Codex 无法加载所选 Skill，请更新支持 skills/extraRoots/set 的 Codex CLI: %w", rpcErr)
					terminal = true
					continue
				}
				method := "thread/start"
				params, _ := codexPermissionParams(input.PermissionMode)
				params["cwd"] = input.Workspace
				params["model"] = nilIfEmpty(input.Model)
				params["developerInstructions"] = nil
				params["config"] = map[string]any{"sandbox_workspace_write.network_access": false}
				if input.SessionID != "" {
					method = "thread/resume"
					params["threadId"] = input.SessionID
					// We persist our own UI history; keep model history server-side.
					params["excludeTurns"] = true
				}
				if err := codexWriteRPC(state, 2, method, params); err != nil {
					result.Err = err
					terminal = true
					continue
				}
				phase = "thread"
			case phase == "thread" && id == 2:
				if rpcErr != nil {
					// Additional diagnostics must not expand the existing automatic
					// session-rebuild policy, which only inspected the legacy fields.
					recoveryMessage := parseProviderRPCError(raw, false).Error()
					result.ResumeRejected = input.SessionID != "" && isResumeRejection(recoveryMessage)
					result.Err = fmt.Errorf("codex thread setup: %w", rpcErr)
					if strings.Contains(strings.ToLower(recoveryMessage), "active writer") {
						result.ResumeRejected = false
						result.Err = errors.New("此 Codex 会话正在被其他客户端使用，请关闭对应会话后重试")
					}
					terminal = true
					continue
				}
				threadID := extractCodexResponseID(raw, "thread")
				if threadID == "" {
					result.Err = errors.New("codex thread setup returned no thread id")
					terminal = true
					continue
				}
				state.stdinMu.Lock()
				state.threadID = threadID
				state.stdinMu.Unlock()
				result.ProviderSessionID = threadID
				if err := emitMap(ctx, sink, protocol.EventProviderSession, protocol.EventProviderSessionUpdated, map[string]any{"session_id": threadID}); err != nil {
					result.Err = err
					terminal = true
					continue
				}
				// Thread creation/resume does not await optional MCP startup.
				// Discover on this thread's connections before capturing a turn's tools.
				if err := codexWriteRPC(state, 5, "mcpServerStatus/list", map[string]any{"threadId": threadID, "detail": "toolsAndAuthOnly"}); err != nil {
					result.Err = err
					terminal = true
					continue
				}
				phase = "mcp"
			case phase == "mcp" && id == 5:
				if rpcErr != nil {
					result.Err = fmt.Errorf("Codex MCP 工具发现失败: %w", rpcErr)
					terminal = true
					continue
				}
				response, ok := raw["result"].(map[string]any)
				servers, valid := response["data"].([]any)
				if !ok || !valid {
					result.Err = errors.New("Codex MCP 工具发现返回无效结果")
					terminal = true
					continue
				}
				for _, entry := range servers {
					server, _ := entry.(map[string]any)
					// Failed optional servers must not hide healthy ones. Do not
					// forward raw CLI errors, which may contain credentials.
					if server["toolsError"] != nil {
						if err := emitMap(ctx, sink, protocol.EventDiagnostic, "provider.mcp.discovery_failed", map[string]any{"server": server["name"], "message": "MCP 工具加载失败，请检查该服务的连接与认证"}); err != nil {
							result.Err = err
							terminal = true
							break
						}
					}
				}
				if terminal {
					continue
				}
				if cursor, _ := response["nextCursor"].(string); cursor != "" {
					if mcpCursors[cursor] {
						result.Err = errors.New("Codex MCP 工具发现返回重复分页游标")
						terminal = true
						continue
					}
					mcpCursors[cursor] = true
					if err := codexWriteRPC(state, 5, "mcpServerStatus/list", map[string]any{"threadId": result.ProviderSessionID, "detail": "toolsAndAuthOnly", "cursor": cursor}); err != nil {
						result.Err = err
						terminal = true
					}
					continue
				}
				threadID := result.ProviderSessionID
				if err := codexWriteRPC(state, 3, "turn/start", map[string]any{
					"threadId":          threadID,
					"input":             codexTurnInput(input),
					"approvalPolicy":    permissionTurnParams(input)["approvalPolicy"],
					"approvalsReviewer": permissionTurnParams(input)["approvalsReviewer"],
					"sandboxPolicy":     permissionTurnParams(input)["sandboxPolicy"],
				}); err != nil {
					result.Err = err
					terminal = true
					continue
				}
				phase = "turn"
			case phase == "turn" && id == 3:
				if rpcErr != nil {
					result.Err = fmt.Errorf("codex turn/start: %w", rpcErr)
					terminal = true
					continue
				}
				turnID := extractCodexResponseID(raw, "turn")
				state.stdinMu.Lock()
				state.turnID = turnID
				state.stdinMu.Unlock()
				phase = "running"
				finishHandshake()
			}
			continue
		}

		method, _ := raw["method"].(string)
		params, _ := raw["params"].(map[string]any)
		if method == "" || params == nil || codexOtherExecution(state, params) {
			continue
		}
		if method == "serverRequest/resolved" {
			key := fmt.Sprint(params["requestId"])
			if cancel := pendingInteractions[key]; cancel != nil {
				cancel()
				delete(pendingInteractions, key)
			}
			continue
		}
		if item, ok := params["item"].(map[string]any); ok {
			itemID, _ := item["id"].(string)
			if method == "item/started" && item["type"] == "fileChange" {
				pendingFileChanges[itemID] = item["changes"]
			}
			if method == "item/completed" {
				delete(pendingFileChanges, itemID)
			}
		}
		known, done, err := handleCodexNotification(ctx, sink, state, method, params, &result, &lastAgentMessage, &finalAnswer)
		if err != nil {
			result.Err = err
			terminal = true
			continue
		}
		if !known {
			unknownCount++
			if err := emitMap(ctx, sink, protocol.EventDiagnostic, protocol.EventAdapterUnknown, map[string]any{"provider_event_type": method, "count": unknownCount}); err != nil {
				result.Err = err
				terminal = true
			}
		}
		terminal = done
	}
	if scanErr := scanner.Err(); scanErr != nil && result.Err == nil {
		result.Err = fmt.Errorf("codex stdout protocol: %w", scanErr)
	}
	if !terminal && result.Err == nil {
		if handshakeTimedOut.Load() {
			result.FailureCode = "provider_start_timeout"
			result.Err = errors.New("codex app-server handshake timed out")
		} else {
			result.FailureCode = "provider_process_interrupted"
			result.Err = errors.New("codex app-server exited before turn completed")
		}
	}
	if finalAnswer != "" {
		result.FinalText = finalAnswer
	} else {
		result.FinalText = lastAgentMessage
	}

	cancelApprovals()
	approvalWorkers.Wait()
	state.stdinOnce.Do(func() { _ = state.stdin.Close() })
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for scanner.Scan() {
		}
	}()
	waitErr := waitCodexProcess(state.cmd, state.cmd.Process.Pid)
	<-drainDone
	<-stderrDone
	close(state.processDone)
	if state.cmd.ProcessState != nil {
		result.ExitCode = state.cmd.ProcessState.ExitCode()
	}
	if waitErr != nil {
		if result.CompletionConfirmed && result.Err == nil {
			// turn/completed is the task outcome; app-server teardown is separate.
			result.CleanupError = waitErr.Error()
		} else if result.Err == nil {
			result.Err = waitErr
		}
	}
	if result.Err != nil && !errors.Is(result.Err, context.Canceled) {
		if category := providerExecutionFailureCategory(result.Err.Error()); category != "" {
			result.FailureCode = category
		} else if category, summary := stderrFailureSummary(stderrTail.data); category != "" {
			result.FailureCode = category
			result.Err = fmt.Errorf("%w；%s", result.Err, summary)
		}
		stages := map[string]string{"initialize": "初始化", "skills": "加载 Skills", "thread": "创建或恢复会话", "mcp": "等待 MCP 工具发现", "turn": "提交请求", "running": "执行"}
		result.Err = fmt.Errorf("Codex 在%s阶段失败（%s，已观测重试 %d 次）：%s", stages[phase], providerExitDetail(state.cmd.ProcessState), observer.retries, sanitizeProviderDiagnostic(result.Err.Error()))
	}
	results <- result
}

func handleCodexNotification(ctx context.Context, sink EventSink, state *processState, method string, params map[string]any, result *RunResult, lastAgentMessage, finalAnswer *string) (known, terminal bool, err error) {
	item, _ := params["item"].(map[string]any)
	itemType, _ := item["type"].(string)
	state.stdinMu.Lock()
	currentTurnID := state.turnID
	state.stdinMu.Unlock()
	if currentTurnID == "" && method != "turn/started" && (method == "turn/completed" || strings.HasPrefix(method, "item/")) {
		// thread/resume can replay prior items and terminal notifications before
		// the newly requested turn is established. They are history, not this Run.
		return true, false, nil
	}
	if currentTurnID != "" && !codexOtherExecution(state, params) {
		if known, err := codexExtensionNotification(ctx, sink, state, method, params); known {
			result.SemanticActivity = true
			return true, false, err
		}
	}
	switch method {
	case "turn/started", "thread/started", "thread/status/changed":
		if method == "turn/started" {
			if turn, _ := params["turn"].(map[string]any); turn != nil {
				if id, _ := turn["id"].(string); id != "" {
					state.stdinMu.Lock()
					state.turnID = id
					state.stdinMu.Unlock()
				}
			}
		}
		return true, false, nil
	case "item/agentMessage/delta":
		text, _ := params["delta"].(string)
		if text != "" {
			result.SemanticActivity = true
			itemID, _ := params["itemId"].(string)
			if state.textItems == nil {
				state.textItems = make(map[string]string)
			}
			state.textItems[itemID] += text
			*lastAgentMessage = state.textItems[itemID]
			err = emitMap(ctx, sink, protocol.EventText, protocol.EventTextDelta, map[string]any{"content": text})
		}
		return true, false, err
	case "item/reasoning/delta", "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		text, _ := params["delta"].(string)
		if text != "" {
			result.SemanticActivity = true
			err = emitMap(ctx, sink, protocol.EventThinking, protocol.EventThinkingDelta, map[string]any{"content": text})
		}
		return true, false, err
	case "item/reasoning/summaryPartAdded":
		return true, false, nil
	case "item/autoApprovalReview/started", "item/autoApprovalReview/completed":
		name := protocol.EventName("approval.auto_review.started")
		if method == "item/autoApprovalReview/completed" {
			name = "approval.auto_review.completed"
		}
		// Preserve the native review outcome; never infer or grant permission here.
		return true, false, emitMap(ctx, sink, protocol.EventDiagnostic, name, params)
	case "item/started":
		if itemType == "commandExecution" || itemType == "fileChange" {
			result.SemanticActivity = true
			err = emitMap(ctx, sink, protocol.EventToolUse, protocol.EventToolUseStarted, codexToolEvent(item, false))
		}
		return true, false, err
	case "item/completed":
		switch itemType {
		case "agentMessage":
			text, _ := item["text"].(string)
			if text != "" {
				result.SemanticActivity = true
				*lastAgentMessage = text
				if phase, _ := item["phase"].(string); phase == "final_answer" {
					*finalAnswer = text
				}
				itemID, _ := item["id"].(string)
				streamed := state.textItems[itemID]
				// Completed carries the full item. Only emit text not already
				// delivered by deltas; final-answer selection still uses the full text.
				if strings.HasPrefix(text, streamed) && len(text) > len(streamed) {
					err = emitMap(ctx, sink, protocol.EventText, protocol.EventTextDelta, map[string]any{"content": text[len(streamed):]})
				}
				if state.textItems == nil {
					state.textItems = make(map[string]string)
				}
				state.textItems[itemID] = text
			}
		case "reasoning":
			text := firstCodexString(item, "text", "summary", "content")
			if text != "" {
				result.SemanticActivity = true
				err = emitMap(ctx, sink, protocol.EventThinking, protocol.EventThinkingDelta, map[string]any{"content": text})
			}
		case "commandExecution", "fileChange":
			result.SemanticActivity = true
			err = emitMap(ctx, sink, protocol.EventToolResult, protocol.EventToolResultCompleted, codexToolEvent(item, true))
		}
		return true, false, err
	case "thread/tokenUsage/updated":
		return true, false, emitMap(ctx, sink, protocol.EventUsage, protocol.EventUsageUpdated, codexUsage(params))
	case "turn/completed":
		turn, _ := params["turn"].(map[string]any)
		if usage, ok := turn["usage"].(map[string]any); ok {
			if err := emitMap(ctx, sink, protocol.EventUsage, protocol.EventUsageUpdated, codexUsage(usage)); err != nil {
				return true, true, err
			}
		}
		status, _ := turn["status"].(string)
		switch status {
		case "completed":
			result.CompletionConfirmed = true
			return true, true, nil
		case "cancelled", "canceled", "aborted", "interrupted":
			result.Err = fmt.Errorf("codex turn %s: %w", status, context.Canceled)
			return true, true, nil
		case "failed":
			message := nestedCodexError(turn)
			result.Err = fmt.Errorf("codex turn failed: %s", message)
			result.FailureCode = providerExecutionFailureCategory(message)
			return true, true, nil
		default:
			result.Err = fmt.Errorf("codex turn ended with status %q", status)
			return true, true, nil
		}
	case "error":
		willRetry, _ := params["willRetry"].(bool)
		if willRetry {
			// Codex retries its model request inside the existing turn. Do not
			// restart the process or submit turn/start again after tool side effects.
			detail, _ := params["error"].(map[string]any)
			return true, false, emitMap(ctx, sink, protocol.EventDiagnostic, "provider.connection.retrying", map[string]any{"reason": codexConnectionReason(nestedCodexError(params) + " " + firstCodexString(detail, "additionalDetails")), "source": "rpc"})
		}
		message := nestedCodexError(params)
		result.Err = fmt.Errorf("codex error: %s", message)
		result.FailureCode = providerExecutionFailureCategory(message)
		_ = emitMap(ctx, sink, protocol.EventError, protocol.EventAdapterError, map[string]any{"code": "provider_error", "message": message, "fatal": true})
		return true, true, nil
	default:
		return false, false, nil
	}
}

func handleCodexApprovalRequest(ctx context.Context, input RunInput, sink EventSink, state *processState, raw map[string]any) error {
	method, _ := raw["method"].(string)
	params, _ := raw["params"].(map[string]any)
	if method == "item/tool/requestUserInput" {
		return codexUserInput(ctx, input, state, raw)
	}
	switch method {
	case "item/commandExecution/requestApproval", "execCommandApproval", "item/fileChange/requestApproval", "applyPatchApproval", "item/permissions/requestApproval", "mcpServer/elicitation/request":
	default:
		return codexWriteError(state, raw["id"], -32601, "unsupported codex app-server request: "+method)
	}
	state.stdinMu.Lock()
	threadID, turnID := state.threadID, state.turnID
	state.stdinMu.Unlock()
	if thread, ok := params["threadId"].(string); ok && thread != threadID {
		return codexWriteError(state, raw["id"], -32602, "approval thread mismatch")
	}
	if turn, ok := params["turnId"].(string); ok && turnID != "" && turn != turnID {
		return codexWriteError(state, raw["id"], -32602, "approval turn mismatch")
	}
	if method == "mcpServer/elicitation/request" && !codexConfirmationOnly(params) {
		return codexWriteError(state, raw["id"], -32602, "Gateway only supports confirmation-only MCP forms; structured forms and external verification are not supported")
	}
	allow := false
	if input.RequestApproval != nil {
		decision, err := input.RequestApproval(ctx, method, params)
		allow = decision && err == nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return codexWriteResponse(state, raw["id"], codexApprovalResult(method, params, allow))
}

func (a *codexAdapter) Stop(ctx context.Context, handle ProcessHandle) error {
	if handle.state != nil {
		handle.state.codexStopped.Store(true)
	}
	if handle.state == nil || handle.PGID <= 0 {
		return errors.New("invalid process handle")
	}
	state := handle.state
	state.stopOnce.Do(func() {
		go func() {
			state.stdinMu.Lock()
			threadID, turnID := state.threadID, state.turnID
			state.stdinMu.Unlock()
			if threadID != "" && turnID != "" {
				_ = codexWriteRPC(state, 1000, "turn/interrupt", map[string]any{"threadId": threadID, "turnId": turnID})
			}
		}()
	})
	return stopProcessGroup(ctx, handle)
}

// Protocol writes may be blocked by an unresponsive CLI. Reaping never waits
// for its stdin mutex or a successful interrupt notification.
func stopProcessGroup(ctx context.Context, handle ProcessHandle) error {
	state := handle.state
	force := func() error { _ = syscall.Kill(-handle.PGID, syscall.SIGKILL); return ctx.Err() }

	select {
	case <-state.processDone:
		return waitForProcessGroupExit(ctx, handle.PGID, 2*time.Second)
	case <-time.After(2 * time.Second):
	case <-ctx.Done():
		return force()
	}
	if err := syscall.Kill(-handle.PGID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	select {
	case <-state.processDone:
		return waitForProcessGroupExit(ctx, handle.PGID, 2*time.Second)
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
		return force()
	}
	if err := syscall.Kill(-handle.PGID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	select {
	case <-state.processDone:
		return waitForProcessGroupExit(ctx, handle.PGID, 2*time.Second)
	case <-time.After(2 * time.Second):
		return errors.New("codex process group was not reaped")
	case <-ctx.Done():
		return force()
	}
}

func codexWriteRPC(state *processState, id int, method string, params any) error {
	return codexWrite(state, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
}

func codexNotify(state *processState, method string, params any) error {
	return codexWrite(state, map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func codexWriteResponse(state *processState, id any, result any) error {
	return codexWrite(state, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func codexWriteError(state *processState, id any, code int, message string) error {
	return codexWrite(state, map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

func codexWrite(state *processState, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	state.stdinMu.Lock()
	defer state.stdinMu.Unlock()
	if state.stdin == nil {
		return errors.New("codex stdin is closed")
	}
	_, err = fmt.Fprintf(state.stdin, "%s\n", data)
	return err
}

func codexRPCError(raw map[string]any) error {
	return parseProviderRPCError(raw, true)
}

func parseProviderRPCError(raw map[string]any, includeData bool) error {
	value := raw["error"]
	if value == nil {
		return nil
	}
	if object, ok := value.(map[string]any); ok {
		message, _ := object["message"].(string)
		if code := object["code"]; code != nil {
			message += fmt.Sprintf("\nRPC 错误码：%v", code)
		}
		if details, _ := object["additionalDetails"].(string); details != "" {
			message += "\n" + details
		}
		if data := object["data"]; includeData && data != nil {
			clean := sanitizeProviderErrorData(data)
			if detail, ok := clean.(string); ok {
				if detail != "" {
					message += "\nRPC 错误详情：" + detail
				}
			} else if encoded, err := json.Marshal(clean); err == nil {
				message += "\nRPC 错误详情：" + string(encoded)
			}
		}
		return errors.New(sanitizeProviderDiagnostic(message))
	}
	return fmt.Errorf("%s", sanitizeProviderDiagnostic(fmt.Sprint(value)))
}

func rpcID(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case json.Number:
		parsed, _ := strconv.Atoi(string(typed))
		return parsed
	}
	return 0
}

func extractCodexResponseID(raw map[string]any, key string) string {
	result, _ := raw["result"].(map[string]any)
	object, _ := result[key].(map[string]any)
	id, _ := object["id"].(string)
	return id
}

func codexOtherExecution(state *processState, params map[string]any) bool {
	state.stdinMu.Lock()
	threadID, turnID := state.threadID, state.turnID
	state.stdinMu.Unlock()
	if got, _ := params["threadId"].(string); got != "" && threadID != "" && got != threadID {
		return true
	}
	if got, _ := params["turnId"].(string); got != "" && turnID != "" && got != turnID {
		return true
	}
	if turn, _ := params["turn"].(map[string]any); turn != nil {
		if got, _ := turn["id"].(string); got != "" && turnID != "" && got != turnID {
			return true
		}
	}
	return false
}

func firstCodexString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, _ := values[key].(string); value != "" {
			return value
		}
	}
	return ""
}

func nestedCodexError(values map[string]any) string {
	if object, _ := values["error"].(map[string]any); object != nil {
		if message, _ := object["message"].(string); message != "" {
			if details, _ := object["additionalDetails"].(string); details != "" {
				message += "\n" + details
			}
			return sanitizeProviderDiagnostic(message)
		}
	}
	if message, _ := values["message"].(string); message != "" {
		return sanitizeProviderDiagnostic(message)
	}
	return "provider returned an unspecified error"
}

func nilIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func waitCodexProcess(cmd *exec.Cmd, pgid int) error {
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case err := <-waitCh:
		return err
	case <-time.After(2 * time.Second):
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
	select {
	case err := <-waitCh:
		return err
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return <-waitCh
	}
}

func codexVersionAtLeast(raw string, wantMajor, wantMinor, wantPatch int) bool {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r < '0' || r > '9' })
	if len(fields) < 3 {
		return false
	}
	major, err1 := strconv.Atoi(fields[0])
	minor, err2 := strconv.Atoi(fields[1])
	patch, err3 := strconv.Atoi(fields[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	if major != wantMajor {
		return major > wantMajor
	}
	if minor != wantMinor {
		return minor > wantMinor
	}
	return patch >= wantPatch
}

func resolveExecutable(ctx context.Context, binary string) (string, error) {
	if strings.ContainsAny(binary, "/\\") {
		return exec.LookPath(binary)
	}
	if path, err := exec.LookPath(binary); err == nil {
		return path, nil
	}
	return resolveViaLoginShell(ctx, binary)
}

func resolveCodexInvocationExecutable(ctx context.Context, binary string) (string, error) {
	if binary == "codex" {
		return resolveProviderExecutable(ctx, Codex)
	}
	return resolveExecutable(ctx, binary)
}

func resolveProviderExecutable(ctx context.Context, name Name) (string, error) {
	spec, err := Spec(name)
	if err != nil {
		return "", err
	}
	if envName := providerPathEnvironment(name); envName != "" {
		if configured := strings.TrimSpace(os.Getenv(envName)); configured != "" {
			path, pathErr := executableCandidate(configured)
			if pathErr != nil {
				return "", fmt.Errorf("configured %s is not executable: %w", envName, pathErr)
			}
			return path, nil
		}
	}
	for _, candidate := range commonProviderPaths(name) {
		if path, candidateErr := executableCandidate(candidate); candidateErr == nil {
			return path, nil
		}
	}
	return resolveExecutable(ctx, spec.Binary)
}

func providerPathEnvironment(name Name) string {
	switch name {
	case Codex:
		return "CODRIVER_CODEX_PATH"
	case Cursor:
		return "CODRIVER_CURSOR_PATH"
	case Claude:
		return "CODRIVER_CLAUDE_PATH"
	default:
		return ""
	}
}

func commonProviderPaths(name Name) []string {
	spec, err := Spec(name)
	if err != nil {
		return nil
	}
	paths := []string{
		filepath.Join("/opt/homebrew/bin", spec.Binary),
		filepath.Join("/usr/local/bin", spec.Binary),
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil && home != "" {
		paths = append(paths,
			filepath.Join(home, ".local", "bin", spec.Binary),
			filepath.Join(home, ".npm-global", "bin", spec.Binary),
			filepath.Join(home, ".volta", "bin", spec.Binary),
		)
	}
	if name == Codex {
		roots := []string{"/Applications"}
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, "Applications"))
		}
		for _, root := range roots {
			for _, app := range []string{"ChatGPT.app", "Codex.app"} {
				paths = append(paths,
					filepath.Join(root, app, "Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"),
					filepath.Join(root, app, "Contents/Resources/codex"))
			}
		}
	}
	return paths
}

func executableCandidate(candidate string) (string, error) {
	path, err := exec.LookPath(candidate)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if real, realErr := filepath.EvalSymlinks(abs); realErr == nil {
		abs = real
	}
	return abs, nil
}

func resolveViaLoginShell(ctx context.Context, binary string) (string, error) {
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	var err error
	if shell != "" {
		shell, err = exec.LookPath(shell)
	}
	if shell == "" || err != nil {
		shell, err = exec.LookPath("zsh")
	}
	if err != nil {
		shell, err = exec.LookPath("bash")
		if err != nil {
			return "", fmt.Errorf("provider executable %q not found", binary)
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, shell, "-ilc", `command -v -- "$CODRIVER_PROVIDER_BINARY"`)
	cmd.Env = append(providerEnvironment(Codex, nil), "CODRIVER_PROVIDER_BINARY="+binary)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("provider executable %q not found: %w", binary, err)
	}
	path := strings.TrimSpace(string(out))
	if path == "" || !strings.ContainsAny(path, "/\\") {
		return "", fmt.Errorf("provider executable %q resolved to invalid path %q", binary, path)
	}
	return executableCandidate(path)
}

// The approval UI collects a boolean only. Never accept an elicitation that
// requires structured input, external verification, or unknown schema constraints.
func codexConfirmationOnly(params map[string]any) bool {
	mode, _ := params["mode"].(string)
	if mode != "form" {
		return false
	}
	schema, ok := params["requestedSchema"].(map[string]any)
	if !ok || schema["type"] != "object" {
		return false
	}
	for key, value := range schema {
		switch key {
		case "type", "title", "description":
		case "properties":
			fields, ok := value.(map[string]any)
			if !ok || len(fields) != 0 {
				return false
			}
		case "required":
			fields, ok := value.([]any)
			if !ok || len(fields) != 0 {
				return false
			}
		case "additionalProperties":
			if value != false {
				return false
			}
		default:
			return false
		}
	}
	return true
}
