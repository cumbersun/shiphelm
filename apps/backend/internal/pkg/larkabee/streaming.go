package larkabee

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type streamedMessage struct {
	text              string
	blocked, complete bool
	order             int
}

const maxAssistantStreamStates = 4096

var (
	errAbeeStreamUpstream    = errors.New("Abee stream reported an upstream error")
	errAbeeStreamProtocol    = errors.New("Abee stream protocol invalid")
	errAbeeStreamInterrupted = errors.New("Abee stream interrupted")
)

// readAssistantStream consumes the same messages-tuple + values protocol as the
// Web SDK. Callbacks are replacement snapshots (including empty invalidations),
// not deltas. A partial result with an error must never be presented as complete.
func readAssistantStream(reader io.Reader, onText func(string)) (string, error) {
	return readAssistantStreamEvents(reader, onText, nil)
}

func readAssistantStreamEvents(reader io.Reader, onText func(string), onEvent func(string)) (string, error) {
	text, _, err := readAssistantStreamSnapshots(reader, onText, onEvent)
	return text, err
}

// readAssistantStreamSnapshots 额外返回最后一次 values 快照里的完整消息列表，
// 供调用方判断这一轮是不是停在澄清卡 / 写前确认上（Lark 没有卡片，要投影成文本）。
func readAssistantStreamSnapshots(reader io.Reader, onText func(string), onEvent func(string), guards ...func([]map[string]any) error) (string, []map[string]any, error) {
	var snapshot []map[string]any
	states := make(map[string]*streamedMessage)
	current := &streamedMessage{}
	order := 0
	get := func(id string) *streamedMessage {
		if states[id] == nil {
			order++
			states[id] = &streamedMessage{order: order}
		}
		return states[id]
	}
	clearSupersededText := func(keep *streamedMessage) {
		for _, state := range states {
			if state != keep {
				state.text = ""
			}
		}
	}
	latest, published := "", ""
	terminal := false
	runDone := false
	var event, eventID, lastID string
	var lines []string
	dataBytes := 0
	dispatch := func() error {
		defer func() { event, eventID = "", ""; lines = nil; dataBytes = 0 }()
		if len(lines) == 0 {
			return nil
		}
		if eventID != "" && eventID == lastID {
			return nil
		}
		lastID = eventID
		data := strings.Join(lines, "\n")
		isRunDone := data == "[DONE]" && !strings.Contains(event, "|")
		if onEvent != nil {
			kind := event
			if isRunDone {
				kind = "done"
			}
			onEvent(kind)
		}
		if event == "error" {
			return newAbeeStreamUpstreamError(data)
		}
		if isRunDone {
			terminal, runDone = true, true
			return nil
		}
		switch event {
		case "messages":
			var tuple []json.RawMessage
			if json.Unmarshal([]byte(data), &tuple) != nil || len(tuple) != 2 {
				return fmt.Errorf("%w: invalid Abee message event", errAbeeStreamProtocol)
			}
			var message, metadata map[string]any
			if json.Unmarshal(tuple[0], &message) != nil || json.Unmarshal(tuple[1], &metadata) != nil {
				return fmt.Errorf("%w: invalid Abee message payload", errAbeeStreamProtocol)
			}
			id, _ := message["id"].(string)
			if id == "" || !streamAssistant(message) {
				return nil
			}
			if len(states) >= maxAssistantStreamStates && states[id] == nil {
				return errors.New("Abee stream exceeded message limit")
			}
			// Do not project hidden model calls or nested agent output into the answer.
			if tags, _ := metadata["tags"].([]any); len(tags) > 0 {
				for _, tag := range tags {
					if tag == "langsmith:hidden" {
						get(id).blocked = true
						return nil
					}
				}
			}
			state := get(id)
			if state.complete {
				return nil
			}
			// 已被更新消息取代的未完成中间状态不能再成为答案，也不应继续占内存。
			if state.order < current.order {
				return nil
			}
			state.blocked = state.blocked || streamHasTools(message)
			state.text += streamContent(message["content"])
			if reason, _ := message["response_metadata"].(map[string]any); reason != nil {
				state.complete = reason["finish_reason"] == "stop"
				state.blocked = state.blocked || reason["finish_reason"] == "tool_calls"
			}
			if state.order >= current.order {
				current = state
				clearSupersededText(current)
				terminal = state.complete
			}
		case "values", "":
			var value struct {
				Messages []map[string]any `json:"messages"`
			}
			if json.Unmarshal([]byte(data), &value) != nil {
				return fmt.Errorf("%w: invalid Abee state event", errAbeeStreamProtocol)
			}
			if value.Messages == nil {
				return nil
			}
			snapshot = value.Messages
			for _, guard := range guards {
				if guard != nil {
					if err := guard(snapshot); err != nil {
						return err
					}
				}
			}
			if len(value.Messages) == 0 {
				order++
				current = &streamedMessage{order: order, complete: true}
				clearSupersededText(current)
				latest, terminal = "", true
				if published != "" && onText != nil {
					onText("")
				}
				published = ""
				return nil
			}
			// IDs before the current human turn are history, not new token streams.
			lastHuman := -1
			for i, message := range value.Messages {
				if message["type"] == "human" || message["role"] == "user" {
					lastHuman = i
				}
			}
			for i := 0; i < lastHuman; i++ {
				if id, _ := value.Messages[i]["id"].(string); id != "" {
					get(id).blocked = true
				}
			}
			message := value.Messages[len(value.Messages)-1]
			id, _ := message["id"].(string)
			if id == "" {
				order++
				current = &streamedMessage{order: order}
			} else {
				current = get(id)
			}
			current.text = streamContent(message["content"])
			current.blocked = current.blocked || !streamAssistant(message) || streamHasTools(message)
			current.complete, terminal = true, true
			clearSupersededText(current)
		default:
			return nil // metadata, tools, and subgraph events are not user answers.
		}
		if len(states) > maxAssistantStreamStates || len(current.text) > maxSSELineBytes {
			return errors.New("Abee stream exceeded message limit")
		}
		text, blocked := visibleStreamText(current.text)
		current.blocked = current.blocked || blocked
		if current.blocked {
			text = ""
		}
		latest = strings.TrimSpace(text)
		if latest != published {
			published = latest
			if onText != nil {
				onText(latest)
			}
		}
		return nil
	}
	// 一个事件里只要有一行超过传输上限，整个事件丢弃（不是整条流失败）：
	// 丢掉的多半是带着整张 base64 图的 values 快照，下一个快照会补上。
	eventOversized := false
	var dispatchErr error
	scanErr := scanSSELines(reader, sseTransportLineLimit, func(raw []byte, oversized bool) error {
		if oversized {
			eventOversized = true
			return nil
		}
		line := string(raw)
		if line == "" {
			if eventOversized {
				if onEvent != nil {
					onEvent("oversized")
				}
				event, eventID, lines, dataBytes, eventOversized = "", "", nil, 0, false
				return nil
			}
			if err := dispatch(); err != nil {
				dispatchErr = err
				return errStopSSEScan
			}
			// A run-level marker ends the stream even if transport stays open.
			// A values snapshot/model finish_reason alone does not end a run.
			if runDone {
				return errStopSSEScan
			}
		} else if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "id:") {
			eventID = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
		} else if strings.HasPrefix(line, "data:") {
			dataBytes += len(line)
			if dataBytes > sseTransportLineLimit {
				eventOversized, lines = true, nil
				return nil
			}
			lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
		return nil
	})
	if dispatchErr != nil {
		return latest, snapshot, dispatchErr
	}
	if errors.Is(scanErr, errStopSSEScan) {
		return latest, snapshot, nil
	}
	if scanErr != nil {
		// 原来这里把 err 吞掉只留一句「read interrupted」，结果群里回一句无从下手的兜底，
		// 我们也只能靠猜（2026-09-23 为此查了一早上）。底层原因必须带出来：
		// 网络层的 reset/EOF 与协议错误是两种完全不同的故障。
		return latest, snapshot, fmt.Errorf("%w: %w", errAbeeStreamInterrupted, scanErr)
	}
	if eventOversized {
		if onEvent != nil {
			onEvent("oversized")
		}
		event, lines = "", nil
	}
	if err := dispatch(); err != nil {
		return latest, snapshot, err
	}
	if !terminal && latest != "" {
		return latest, snapshot, fmt.Errorf("%w: Abee stream ended before answer completion", errAbeeStreamInterrupted)
	}
	return latest, snapshot, nil
}

func streamAssistant(message map[string]any) bool {
	return isAssistantMessage(message) || message["type"] == "AIMessageChunk"
}

func streamHasTools(message map[string]any) bool {
	for _, field := range []string{"tool_calls", "tool_call_chunks", "invalid_tool_calls"} {
		if calls, _ := message[field].([]any); len(calls) > 0 {
			return true
		}
	}
	if extra, _ := message["additional_kwargs"].(map[string]any); extra != nil {
		if calls, _ := extra["tool_calls"].([]any); len(calls) > 0 {
			return true
		}
		if extra["function_call"] != nil {
			return true
		}
	}
	return false
}

func streamContent(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	var result strings.Builder
	if blocks, ok := content.([]any); ok {
		for _, block := range blocks {
			if value, ok := block.(map[string]any); ok && (value["type"] == "text" || value["type"] == "output_text") {
				if text, ok := value["text"].(string); ok {
					result.WriteString(text)
				}
			}
		}
	}
	return result.String()
}

func visibleStreamText(text string) (string, bool) {
	lower := strings.ToLower(text)
	tags := []string{"<tool_calls>", "<think>"}
	for _, tag := range tags {
		if strings.Contains(lower, tag) {
			return "", true
		}
	}
	for _, tag := range tags {
		// Hold a tag split across chunks until it can be classified safely.
		for n := len(tag) - 1; n > 0; n-- {
			if strings.HasSuffix(lower, tag[:n]) {
				return text[:len(text)-n], false
			}
		}
	}
	return text, false
}
