package larkabee

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
)

// Allowlisted metadata only: never retain SSE payloads, prompts or credentials.
// All methods are called synchronously by the request/reader goroutine.
type streamDiagnostics struct {
	requestID, threadID string
	// Lark 侧坐标：没有它们，这条诊断行就无法与群里那条消息对上（REQ-5209 / 2.1）。
	messageID, chatID string
	started           time.Time
	counts            map[string]int
	answered          bool
	status            int
	failureCode       string
	upstreamFailure   string
}

func newStreamDiagnostics(requestID, threadID string, turn TurnContext) *streamDiagnostics {
	d := &streamDiagnostics{
		requestID: requestID, threadID: threadID,
		messageID: turn.MessageID, chatID: turn.ChatID,
		started: time.Now(), counts: make(map[string]int),
	}
	d.emit("request_started")
	return d
}

func (d *streamDiagnostics) event(kind string) {
	if strings.Contains(kind, "|") {
		kind = "subgraph"
	}
	switch kind {
	case "messages", "values", "metadata", "error", "done", "end", "subgraph", "oversized":
	case "":
		kind = "unnamed"
	default:
		kind = "other"
	}
	d.counts[kind]++
	metrics.IncAbeeLarkStreamEvent(kind)
	if d.counts[kind] == 1 {
		d.emit("first_" + kind + "_event")
	}
}

func (d *streamDiagnostics) answer(text string) {
	if !d.answered && strings.TrimSpace(text) != "" {
		d.answered = true
		metrics.ObserveAbeeLarkFirstReply(time.Since(d.started))
		d.emit("first_answer")
	}
}

func (d *streamDiagnostics) finish(err error) {
	if err != nil {
		d.failureCode = dependencyErrorClass(err)
		var upstream *abeeStreamUpstreamError
		if errors.As(err, &upstream) {
			d.upstreamFailure = upstream.summary()
		}
		d.emit("failed")
	} else {
		d.emit("completed")
	}
}

func (d *streamDiagnostics) emit(stage string) {
	payload := map[string]any{
		"event": "lark_abee_stream", "stage": stage,
		"request_id": d.requestID, "thread_id": d.threadID,
		"elapsed_ms": time.Since(d.started).Milliseconds(), "http_status": d.status,
		"event_counts": d.counts, "answer_seen": d.answered,
	}
	if d.failureCode != "" {
		payload["error_code"] = d.failureCode
	}
	if d.upstreamFailure != "" {
		payload["upstream_failure"] = d.upstreamFailure
	}
	// 与 limen 日志同名，方便两边对着同一个值搜。
	if d.requestID != "" {
		payload["trace_id"] = d.requestID
	}
	if d.messageID != "" {
		payload["message_id"] = d.messageID
	}
	if d.chatID != "" {
		payload["chat_id"] = d.chatID
	}
	data, _ := json.Marshal(payload)
	log.Print(string(data))
}
