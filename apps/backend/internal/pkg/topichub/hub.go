// Package topichub is an in-memory pub/sub fan-out for Topic(协作) SSE, keyed by
// topicId. It mirrors Pilot's event-bus.ts: each browser SSE connection subscribes
// to a topic and receives a snapshot ("connected") + incremental events; orchestration
// ingest re-broadcasts agent deltas to every subscriber of the same topic.
package topichub

import (
	"encoding/json"
	"sync"
	"time"
)

// criticalDeliveryTimeout 关键帧在订阅者缓冲满时的最长阻塞等待。
// 超过则放弃（订阅者大概率已死），避免广播协程被卡死。
const criticalDeliveryTimeout = 5 * time.Second

// Subscriber is a single SSE connection's mailbox. Frames are pre-serialized JSON.
type Subscriber struct {
	ch   chan []byte
	done chan struct{}
}

// C returns the read channel of serialized frames.
func (s *Subscriber) C() <-chan []byte { return s.ch }

// Hub fans out events to subscribers grouped by topicId.
type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[*Subscriber]struct{}
}

// NewHub constructs an empty hub.
func NewHub() *Hub {
	return &Hub{subs: make(map[string]map[*Subscriber]struct{})}
}

// Subscribe registers a new subscriber for a topic and returns it.
func (h *Hub) Subscribe(topicID string) *Subscriber {
	// 缓冲放宽：突发流式 delta 不至于瞬间填满；关键帧另有阻塞兜底。
	sub := &Subscriber{ch: make(chan []byte, 1024), done: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.subs[topicID]
	if set == nil {
		set = make(map[*Subscriber]struct{})
		h.subs[topicID] = set
	}
	set[sub] = struct{}{}
	return sub
}

// Unsubscribe removes a subscriber. It closes only `done` (a sentinel), never
// `ch` —— 广播协程可能仍持有该 sub 引用并在向 ch 发送，关闭 ch 会 panic。
// 读取方（stream handler）依赖 ctx.Done() 退出，不依赖 ch 关闭。
func (h *Hub) Unsubscribe(topicID string, sub *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.subs[topicID]
	if set == nil {
		return
	}
	if _, ok := set[sub]; ok {
		delete(set, sub)
		select {
		case <-sub.done:
		default:
			close(sub.done)
		}
	}
	if len(set) == 0 {
		delete(h.subs, topicID)
	}
}

// isCritical 判定一个事件是否「不可丢」：除了高频且可自愈的 delta/thinking/心跳，
// 其余（appended/tool_use/tool_result/complete/failed/reaction/round.complete/plan…）
// 一旦丢失会导致 UI 卡在 streaming 或缺结构，必须保证投递。
func isCritical(t string) bool {
	switch t {
	case "message.delta", "message.thinking_delta", "heartbeat", "ping":
		return false
	default:
		return true
	}
}

// Publish marshals evt once and fans it out to every subscriber of topicID.
func (h *Hub) Publish(topicID string, evt any) {
	frame, err := json.Marshal(evt)
	if err != nil {
		return
	}
	critical := true
	if m, ok := evt.(map[string]any); ok {
		if t, ok := m["type"].(string); ok {
			critical = isCritical(t)
		}
	}
	h.publishFrame(topicID, frame, critical)
}

// PublishRaw fans out a pre-serialized frame (treated as critical).
func (h *Hub) PublishRaw(topicID string, frame []byte) {
	h.publishFrame(topicID, frame, true)
}

// publishFrame 扇出一帧。非关键帧：缓冲满即丢（delta 由后续 complete 的全量 content 自愈）。
// 关键帧：缓冲满时另起协程阻塞投递（带超时与 done 兜底），保证不丢且不卡住广播。
func (h *Hub) publishFrame(topicID string, frame []byte, critical bool) {
	h.mu.RLock()
	targets := make([]*Subscriber, 0, len(h.subs[topicID]))
	for sub := range h.subs[topicID] {
		targets = append(targets, sub)
	}
	h.mu.RUnlock()

	for _, sub := range targets {
		select {
		case sub.ch <- frame:
			continue
		case <-sub.done:
			continue
		default:
		}
		if !critical {
			continue // 高频可自愈帧：丢弃
		}
		// 关键帧：异步阻塞投递，避免持锁/卡住其它订阅者。
		go func(s *Subscriber) {
			select {
			case s.ch <- frame:
			case <-s.done:
			case <-time.After(criticalDeliveryTimeout):
			}
		}(sub)
	}
}

// HasSubscribers reports whether anyone is listening on a topic.
func (h *Hub) HasSubscribers(topicID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[topicID]) > 0
}
