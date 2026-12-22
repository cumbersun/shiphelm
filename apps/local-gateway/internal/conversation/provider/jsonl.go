/**
 * @file apps/local-gateway/internal/conversation/provider/jsonl.go
 * @module local-gateway/conversation/provider
 * @description 并发排空 stdout/stderr，将已验证 JSONL Provider 事件规范化并回收进程。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"syscall"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

const maxProviderLineBytes = 1 << 20

func (a *JSONLAdapter) collect(ctx context.Context, stdout, stderr io.Reader, sink EventSink, state *processState, results chan<- RunResult, threadIDs chan<- string) {
	defer close(state.processDone)
	result := RunResult{}
	var stderrErr error
	var stderrWG sync.WaitGroup
	stderrWG.Add(1)
	go func() {
		defer stderrWG.Done()
		scanner := newProviderScanner(stderr)
		for scanner.Scan() {
			// Drain only. Raw stderr can contain secrets and is deliberately not logged.
		}
		stderrErr = scanner.Err()
	}()

	unknown := 0
	scanner := newProviderScanner(stdout)
	for scanner.Scan() {
		var raw map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
			result.Err = fmt.Errorf("provider invalid JSON: %w", err)
			break
		}
		kind, _ := raw["fixture_kind"].(string)
		if kind == "" {
			kind = classifyProviderEvent(a.provider, raw)
		}
		if kind == "completed" && raw["usage"] != nil {
			if err := emitMap(ctx, sink, protocol.EventUsage, protocol.EventUsageUpdated, raw); err != nil {
				result.Err = err
				break
			}
		}
		switch kind {
		case "session":
			result.ProviderSessionID = providerSessionID(raw)
			select {
			case threadIDs <- result.ProviderSessionID:
			default:
			}
			if err := emitMap(ctx, sink, protocol.EventProviderSession, protocol.EventProviderSessionUpdated, map[string]any{"session_id": result.ProviderSessionID}); err != nil {
				result.Err = err
			}
		case "text":
			result.SemanticActivity = true
			if err := emitMap(ctx, sink, protocol.EventText, protocol.EventTextDelta, map[string]any{"content": providerText(raw, false)}); err != nil {
				result.Err = err
			}
		case "thinking":
			result.SemanticActivity = true
			if err := emitMap(ctx, sink, protocol.EventThinking, protocol.EventThinkingDelta, map[string]any{"content": providerText(raw, true)}); err != nil {
				result.Err = err
			}
		case "tool_call":
			result.SemanticActivity = true
			if err := emitMap(ctx, sink, protocol.EventToolUse, protocol.EventToolUseStarted, raw); err != nil {
				result.Err = err
			}
		case "tool_result":
			result.SemanticActivity = true
			if err := emitMap(ctx, sink, protocol.EventToolResult, protocol.EventToolResultCompleted, raw); err != nil {
				result.Err = err
			}
		case "usage":
			if err := emitMap(ctx, sink, protocol.EventUsage, protocol.EventUsageUpdated, raw); err != nil {
				result.Err = err
			}
		case "completed":
			result.FinalText = providerFinalText(raw)
		case "resume_rejected":
			result.ResumeRejected = true
			message := providerErrorMessage(raw)
			result.Err = fmt.Errorf("provider session resume rejected: %s", message)
		case "error":
			message := providerErrorMessage(raw)
			_ = emitMap(ctx, sink, protocol.EventError, protocol.EventAdapterError, map[string]any{"code": "provider_error", "message": message, "fatal": true})
			result.Err = fmt.Errorf("provider error: %s", message)
		default:
			unknown++
			if err := emitMap(ctx, sink, protocol.EventDiagnostic, protocol.EventAdapterUnknown, map[string]any{"provider_event_type": kind, "count": unknown}); err != nil {
				result.Err = err
			}
		}
		if result.Err != nil {
			break
		}
	}
	if scanErr := scanner.Err(); scanErr != nil && result.Err == nil {
		result.Err = fmt.Errorf("provider stdout protocol: %w", scanErr)
	}
	if result.Err != nil {
		_ = syscall.Kill(-state.cmd.Process.Pid, syscall.SIGTERM)
	}
	stderrWG.Wait()
	waitErr := state.cmd.Wait()
	if stderrErr != nil && result.Err == nil {
		result.Err = fmt.Errorf("provider stderr protocol: %w", stderrErr)
	}
	if waitErr != nil && result.Err == nil {
		result.Err = waitErr
	}
	if state.cmd.ProcessState != nil {
		result.ExitCode = state.cmd.ProcessState.ExitCode()
	}
	results <- result
}

func classifyProviderEvent(name Name, raw map[string]any) string {
	messageType, _ := raw["type"].(string)
	subtype, _ := raw["subtype"].(string)
	method, _ := raw["method"].(string)
	if raw["error"] != nil {
		if isResumeRejection(providerErrorMessage(raw)) {
			return "resume_rejected"
		}
		return "error"
	}
	if name == Codex {
		switch method {
		case "item/agentMessage/delta":
			return "text"
		case "item/reasoning/delta":
			return "thinking"
		case "item/tool/call":
			return "tool_call"
		case "item/tool/callOutput":
			return "tool_result"
		case "thread/tokenUsage/updated":
			return "usage"
		case "turn/completed", "turn/failed", "turn/aborted":
			return "completed"
		}
		if result, ok := raw["result"].(map[string]any); ok && result["thread"] != nil {
			return "session"
		}
	}
	if messageType == "system" && subtype == "init" {
		return "session"
	}
	if messageType == "assistant" {
		if providerText(raw, true) != "" {
			return "thinking"
		}
		return "text"
	}
	if messageType == "tool_call" {
		return "tool_call"
	}
	if messageType == "tool_result" || messageType == "user" {
		return "tool_result"
	}
	if messageType == "result" {
		if subtype == "error" || raw["is_error"] == true {
			if isResumeRejection(providerErrorMessage(raw)) {
				return "resume_rejected"
			}
			return "error"
		}
		return "completed"
	}
	return ""
}

func providerErrorMessage(raw map[string]any) string {
	if value, _ := raw["message"].(string); value != "" {
		return value
	}
	if value, _ := raw["result"].(string); value != "" {
		return value
	}
	if value, _ := raw["error"].(string); value != "" {
		return value
	}
	if object, ok := raw["error"].(map[string]any); ok {
		value, _ := object["message"].(string)
		return value
	}
	return "provider returned an unspecified error"
}

func isResumeRejection(message string) bool {
	message = strings.ToLower(message)
	mentionsSession := strings.Contains(message, "session") || strings.Contains(message, "thread") || strings.Contains(message, "conversation") || strings.Contains(message, "chat")
	rejected := strings.Contains(message, "not found") || strings.Contains(message, "missing") || strings.Contains(message, "other account") || strings.Contains(message, "无法重放") || strings.Contains(message, "不存在")
	return mentionsSession && rejected
}

func providerSessionID(raw map[string]any) string {
	if value, _ := raw["session_id"].(string); value != "" {
		return value
	}
	if result, ok := raw["result"].(map[string]any); ok {
		if thread, ok := result["thread"].(map[string]any); ok {
			value, _ := thread["id"].(string)
			return value
		}
	}
	return ""
}

func providerText(raw map[string]any, thinking bool) string {
	if value, _ := raw["content"].(string); value != "" && !thinking {
		return value
	}
	if params, ok := raw["params"].(map[string]any); ok {
		value, _ := params["delta"].(string)
		return value
	}
	message, _ := raw["message"].(map[string]any)
	blocks, _ := message["content"].([]any)
	for _, candidate := range blocks {
		block, _ := candidate.(map[string]any)
		blockType, _ := block["type"].(string)
		if thinking && blockType == "thinking" {
			value, _ := block["thinking"].(string)
			return value
		}
		if !thinking && blockType == "text" {
			value, _ := block["text"].(string)
			return value
		}
	}
	return ""
}

func providerFinalText(raw map[string]any) string {
	if value, _ := raw["final_text"].(string); value != "" {
		return value
	}
	value, _ := raw["result"].(string)
	return value
}

func newProviderScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), maxProviderLineBytes)
	return scanner
}

func emitMap(ctx context.Context, sink EventSink, eventType protocol.EventType, name protocol.EventName, data map[string]any) error {
	if name == protocol.EventTextDelta || name == protocol.EventThinkingDelta {
		if content, ok := data["content"].(string); ok {
			_, truncated := boundedContent(content)
			if truncated {
				for len(content) > 0 {
					chunk, _ := boundedContent(content)
					part := make(map[string]any, len(data))
					for key, value := range data {
						part[key] = value
					}
					part["content"] = chunk
					if err := emitMap(ctx, sink, eventType, name, part); err != nil {
						return err
					}
					content = content[len(chunk):]
				}
				return nil
			}
		}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return sink.Emit(ctx, SinkEvent{EventType: eventType, Name: name, Data: payload, EmittedAt: time.Now().UTC()})
}

func (a *JSONLAdapter) Stop(ctx context.Context, handle ProcessHandle) error {
	if handle.state == nil || handle.PGID <= 0 {
		return errors.New("invalid process handle")
	}
	var signalErr error
	handle.state.stopOnce.Do(func() {
		signalErr = syscall.Kill(-handle.PGID, syscall.SIGTERM)
		if errors.Is(signalErr, syscall.ESRCH) {
			signalErr = nil
		}
	})
	if signalErr != nil {
		return signalErr
	}
	select {
	case <-handle.state.processDone:
		return waitForProcessGroupExit(ctx, handle.PGID, 2*time.Second)
	case <-time.After(5 * time.Second):
		if err := syscall.Kill(-handle.PGID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-handle.state.processDone:
		return waitForProcessGroupExit(ctx, handle.PGID, 2*time.Second)
	case <-time.After(2 * time.Second):
		return errors.New("provider process group was not reaped")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func waitForProcessGroupExit(ctx context.Context, pgid int, timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if !processGroupAlive(pgid) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			return errors.New("provider process group is still alive after reap")
		case <-ticker.C:
		}
	}
}

func processGroupAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
