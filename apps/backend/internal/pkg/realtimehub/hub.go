// Package realtimehub 把"某个对象变了"的信号扇出给正在看页面的浏览器（REQ-3774 C-3）。
//
// 它与 topichub 只差一件事，而那件事正是本包存在的全部理由：**跨副本**。
// topichub 是纯进程内的——发布方与订阅方在同一个进程里（编排回调与 SSE 都在 backend）。
// 实时信号的发布方是 event-consumer，另一个进程、另一个 Pod；backend 自己还有多个副本，
// 浏览器连的是哪一个不确定。所以这里在进程内 Hub 之外多一个 Redis PSUBSCRIBE 协程，
// 把跨副本的消息灌进本地 Hub——除此之外的扇出语义与 topichub 完全一致。
//
// 设计上刻意保守的两点：
//   - 只推信号不推数据。载荷就是"什么对象变了"，浏览器自己去重新拉。
//     推数据要在这条链路上再实现一遍权限投影，等于把授权面复制一份。
//   - Redis 不可用时降级而不是报错。订阅协程会一直重连；这期间同副本内的信号照常送达，
//     跨副本的靠前端 30 秒探针（C-2）兜底。实时性降级，功能不塌。
package realtimehub

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
)

// ChannelPrefix 必须与 event-consumer 的 realtime.ChannelPrefix 一致。
// 两边各写一份常量而不是共享包：它们是两个 Go module，为一个字符串引一条模块依赖不划算；
// 代价是改名要同时改两处，因此两边注释里互相点名。
const ChannelPrefix = "codrive:rt:"

const (
	subscriberBuffer = 64
	reconnectMin     = time.Second
	reconnectMax     = 30 * time.Second
)

// Subscriber 是一条 SSE 连接的信箱。
type Subscriber struct {
	ch      chan []byte
	done    chan struct{}
	objects map[string]struct{}
}

// C 返回帧的只读通道。
func (s *Subscriber) C() <-chan []byte { return s.ch }

// Hub 按 "<objectType>:<objectID>" 分组扇出。
type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[*Subscriber]struct{}
	// perUser 记录每个用户开了几条连接，用来挡住"一个页面漏关连接就把副本连接数吃光"。
	perUser map[string]int
}

// NewHub 构造一个空的 Hub。
func NewHub() *Hub {
	return &Hub{
		subs:    make(map[string]map[*Subscriber]struct{}),
		perUser: make(map[string]int),
	}
}

// ObjectKey 拼分组键。
func ObjectKey(objectType, objectID string) string {
	return strings.TrimSpace(objectType) + ":" + strings.TrimSpace(objectID)
}

// Subscribe 为一组对象注册订阅者。objects 已经由调用方做过可见性过滤——
// 本包不做权限判断，它只管扇出。
func (h *Hub) Subscribe(objects []string) *Subscriber {
	sub := &Subscriber{
		ch:      make(chan []byte, subscriberBuffer),
		done:    make(chan struct{}),
		objects: make(map[string]struct{}, len(objects)),
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, key := range objects {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		sub.objects[key] = struct{}{}
		set := h.subs[key]
		if set == nil {
			set = make(map[*Subscriber]struct{})
			h.subs[key] = set
		}
		set[sub] = struct{}{}
	}
	return sub
}

// Unsubscribe 摘掉订阅者。只关 done 不关 ch——扇出协程可能仍持有该 sub 引用，
// 关 ch 会 panic（与 topichub 同一条教训）。
func (h *Hub) Unsubscribe(sub *Subscriber) {
	if sub == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for key := range sub.objects {
		set := h.subs[key]
		if set == nil {
			continue
		}
		delete(set, sub)
		if len(set) == 0 {
			delete(h.subs, key)
		}
	}
	select {
	case <-sub.done:
	default:
		close(sub.done)
	}
}

// Publish 把一帧扇给某个对象的全部订阅者。
//
// 缓冲满即丢，不做阻塞投递：这里的帧是"去重新拉一次"的提示，不是数据本身。
// 丢一帧的后果是这一次少刷一下，下一帧或 30 秒探针会补上；而阻塞扇出会把
// Redis 订阅协程卡住，代价大得多。这一点与 topichub 的"关键帧必达"是相反的取舍，
// 因为两者投递的东西性质不同。
func (h *Hub) Publish(objectType, objectID string, frame []byte) {
	key := ObjectKey(objectType, objectID)
	h.mu.RLock()
	targets := make([]*Subscriber, 0, len(h.subs[key]))
	for sub := range h.subs[key] {
		targets = append(targets, sub)
	}
	h.mu.RUnlock()
	for _, sub := range targets {
		select {
		case sub.ch <- frame:
		case <-sub.done:
		default:
		}
	}
}

// AcquireUserSlot 占一个用户连接名额；超过上限返回 false。
func (h *Hub) AcquireUserSlot(userID string, limit int) bool {
	userID = strings.TrimSpace(userID)
	if userID == "" || limit <= 0 {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.perUser[userID] >= limit {
		return false
	}
	h.perUser[userID]++
	return true
}

// ReleaseUserSlot 归还名额。
func (h *Hub) ReleaseUserSlot(userID string) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.perUser[userID] <= 1 {
		delete(h.perUser, userID)
		return
	}
	h.perUser[userID]--
}

// StartRedisBridge 起一个协程，把 Redis 上的跨副本信号灌进本地 Hub。
// client 为 nil 时直接返回——那表示只在单副本内工作，功能不塌，实时性靠探针兜底。
//
// 取 redis.UniversalClient 而不是 *redis.Client：pre/prod 的 Redis 是集群
// （*redis.ClusterClient），单机与集群是两个不同实现、都满足这个接口，
// 由构造方按配置选一个，这里不必分叉。
func (h *Hub) StartRedisBridge(ctx context.Context, client redis.UniversalClient) {
	// 注意 nil 判断：调用方传进来的可能是"类型非空但值为 nil"的接口，
	// 所以构造方在未启用时必须返回真正的 nil 接口（见 newRealtimeBridgeClient）。
	if h == nil || client == nil {
		logx.Info("[realtime] redis bridge disabled; cross-replica signals will fall back to the client-side probe")
		return
	}
	go h.runRedisBridge(ctx, client)
}

func (h *Hub) runRedisBridge(ctx context.Context, client redis.UniversalClient) {
	backoff := reconnectMin
	for {
		if ctx.Err() != nil {
			return
		}
		pubsub := client.PSubscribe(ctx, ChannelPrefix+"*")
		channel := pubsub.Channel()
		logx.Infof("[realtime] redis bridge subscribed to %s*", ChannelPrefix)
		backoff = reconnectMin
	receive:
		for {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return
			case message, ok := <-channel:
				if !ok {
					break receive
				}
				objectType, objectID, valid := ParseChannel(message.Channel)
				if !valid {
					continue
				}
				h.Publish(objectType, objectID, []byte(message.Payload))
			}
		}
		_ = pubsub.Close()
		// 断开就退避重连。这里不 return——Redis 重启是常态，
		// 桥断了就再也接不上的话，多副本下会表现为"有的人页面会自动刷、有的人不会"。
		logx.Errorf("[realtime] redis bridge disconnected; retrying in %s", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > reconnectMax {
			backoff = reconnectMax
		}
	}
}

// ParseChannel 从频道名反解对象类型与 id。
// 对象 id 里可能含冒号，所以只在第一个冒号处切开。
func ParseChannel(channel string) (objectType, objectID string, ok bool) {
	if !strings.HasPrefix(channel, ChannelPrefix) {
		return "", "", false
	}
	objectType, objectID, found := strings.Cut(strings.TrimPrefix(channel, ChannelPrefix), ":")
	if !found || strings.TrimSpace(objectType) == "" || strings.TrimSpace(objectID) == "" {
		return "", "", false
	}
	return objectType, objectID, true
}
