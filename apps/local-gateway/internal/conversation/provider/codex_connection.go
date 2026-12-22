package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func codexConnectionReason(message string) string {
	text := strings.ToLower(message)
	switch {
	case strings.Contains(text, "idle timeout"):
		return "idle_timeout"
	case strings.Contains(text, "429"), strings.Contains(text, "rate limit"):
		return "rate_limit"
	case strings.Contains(text, "timeout"), strings.Contains(text, "timed out"):
		return "timeout"
	case strings.Contains(text, "connect"), strings.Contains(text, "stream"), strings.Contains(text, "network"):
		return "connection_error"
	default:
		return "provider_error"
	}
}

// One observer per run. Only enum reasons, IDs, counters and timings are logged;
// raw provider stderr can contain tokens, prompts, URLs and local file contents.
type codexConnectionObserver struct {
	mu                    sync.Mutex
	sink                  EventSink
	runID, conversationID string
	started, lastProgress time.Time
	retries               int
	retrying              bool
	progressSeen          bool
	lastRetry             time.Time
	lastRetrySource       string
	execution             *processState
	tools                 map[string]bool
}

func newCodexConnectionObserver(sink EventSink, input RunInput) *codexConnectionObserver {
	now := time.Now()
	o := &codexConnectionObserver{sink: sink, runID: input.RunID, conversationID: input.ConversationID, started: now, lastProgress: now, tools: map[string]bool{}}
	o.log("started", "", 0)
	return o
}

func (o *codexConnectionObserver) Emit(ctx context.Context, event SinkEvent) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	progress := event.EventType == protocol.EventText || event.EventType == protocol.EventThinking || event.EventType == protocol.EventToolUse || event.EventType == protocol.EventToolResult
	if event.Name == "provider.connection.retrying" {
		var data map[string]any
		_ = json.Unmarshal(event.Data, &data)
		if data == nil {
			data = map[string]any{}
		}
		source, _ := data["source"].(string)
		// The CLI may report the same retry both on stderr and JSON-RPC.
		if o.retrying && source != o.lastRetrySource && time.Since(o.lastRetry) < 2*time.Second {
			return nil
		}
		o.lastRetry, o.lastRetrySource = time.Now(), source
		o.retries++
		o.retrying = true
		data["attempt"] = o.retries
		data["idle_ms"] = time.Since(o.lastProgress).Milliseconds()
		data["completed_tools"] = len(o.tools)
		event.Data, _ = json.Marshal(data)
		o.log("retrying", codexConnectionReasonFromData(data), time.Since(o.lastProgress))
	} else if progress {
		if !o.progressSeen {
			o.progressSeen = true
			o.log("first_progress", "", time.Since(o.started))
		}
		if o.retrying {
			o.log("recovered", "", time.Since(o.lastProgress))
			if err := emitMap(ctx, o.sink, protocol.EventDiagnostic, "provider.connection.recovered", map[string]any{"attempt": o.retries}); err != nil {
				return err
			}
			o.retrying = false
		}
		o.lastProgress = time.Now()
		if event.EventType == protocol.EventToolResult {
			var data map[string]any
			_ = json.Unmarshal(event.Data, &data)
			if id, ok := data["call_id"].(string); ok && id != "" {
				o.tools[id] = true
			}
			o.log("tool_finished", "", 0)
		}
	}
	return o.sink.Emit(ctx, event)
}

func codexConnectionReasonFromData(data map[string]any) string {
	reason, _ := data["reason"].(string)
	switch reason {
	case "idle_timeout", "rate_limit", "timeout", "connection_error":
		return reason
	default:
		return "provider_error"
	}
}

func (o *codexConnectionObserver) log(phase, reason string, idle time.Duration) {
	log.Printf("[codex-connection] run=%s conversation=%s phase=%s reason=%s elapsed_ms=%d idle_ms=%d retries=%d completed_tools=%d", o.runID, o.conversationID, phase, reason, time.Since(o.started).Milliseconds(), idle.Milliseconds(), o.retries, len(o.tools))
}

func (o *codexConnectionObserver) finish(result RunResult) {
	o.mu.Lock()
	defer o.mu.Unlock()
	phase := "completed"
	if result.Err != nil {
		phase = "failed"
	}
	o.log(phase, result.FailureCode, time.Since(o.lastProgress))
}

func (o *codexConnectionObserver) drainStderr(ctx context.Context, reader io.Reader) {
	// ReadSlice drains even arbitrarily large lines without unbounded allocation.
	r := bufio.NewReaderSize(reader, 4096)
	counts := map[string]int{}
	for {
		line, err := r.ReadSlice('\n')
		text := strings.ToLower(string(line))
		// Release Codex builds suppress the first websocket retry RPC event.
		// Only accept its specific diagnostic for THIS thread and turn, not
		// internal memory jobs, other sessions, or arbitrary command output.
		if o.execution != nil && strings.Contains(text, "codex_core::responses_retry") &&
			(strings.Contains(text, "stream disconnected - retrying") || strings.Contains(text, "stream connection failed; waiting to retry")) {
			o.execution.stdinMu.Lock()
			thread, turn := o.execution.threadID, o.execution.turnID
			o.execution.stdinMu.Unlock()
			if thread != "" && turn != "" && strings.Contains(text, "thread_id="+thread) && strings.Contains(text, turn) {
				_ = emitMap(ctx, o, protocol.EventDiagnostic, "provider.connection.retrying", map[string]any{"reason": codexConnectionReason(text), "source": "stderr"})
			}
		}
		if strings.Contains(text, "warn") || strings.Contains(text, "error") {
			reason := codexConnectionReason(text)
			counts[reason]++
			if counts[reason] <= 3 {
				o.mu.Lock()
				o.log("stderr", reason, time.Since(o.lastProgress))
				o.mu.Unlock()
			}
		}
		if err != nil && err != bufio.ErrBufferFull {
			return
		}
	}
}
