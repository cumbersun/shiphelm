package larkabee

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"strings"
	"sync"
	"time"
)

const conversationIdleTTL = 30 * time.Minute
const newConversationReply = "已开始新对话，后续消息不再沿用之前的上下文。"

type conversationKey struct{ chat, user string }

// split 把内存里的键拆成可入库的三段。chat 段本身是 chatID + "\x00" + LarkUserID，
// 而 Postgres 的 text/varchar 存不了 0x00 字节，所以持久化时必须拆开。
// 没有分隔符时（理论上不会，worker 总会拼）整段当 chatID，lark_user_id 留空，
// 这样即使上游改了拼法也只是少一个维度，不会写出畸形行。
func (k conversationKey) split() (chatID, larkUserID, userID string) {
	chatID, larkUserID = k.chat, ""
	if i := strings.IndexByte(k.chat, 0); i >= 0 {
		chatID, larkUserID = k.chat[:i], k.chat[i+1:]
		if end := strings.IndexByte(larkUserID, 0); end >= 0 {
			larkUserID = larkUserID[:end]
		}
	}
	return chatID, larkUserID, k.user
}

// Topic is an independent persistence dimension, never part of a real user ID.
func (k conversationKey) topicID() string {
	parts := strings.SplitN(k.chat, "\x00", 3)
	if len(parts) == 3 {
		return parts[2]
	}
	return ""
}

type TopicConversationRepository interface {
	ForTopic(string) ConversationRepository
}

func (s *conversationStore) repositoryFor(key conversationKey) ConversationRepository {
	if key.topicID() == "" {
		return s.repo
	}
	if scoped, ok := s.repo.(TopicConversationRepository); ok {
		return scoped.ForTopic(key.topicID())
	}
	// A legacy test adapter must never load/save another topic's confirmation.
	return nil
}

// ConversationRepository 把会话状态放到进程之外。**可选**：为 nil 时退回纯内存，
// 行为与从前完全一致（本地联调、单测都不必接库）。
//
// 为什么需要它：threadID 与写前确认票只在内存里时，换实例接管、发版重启、30 分钟 TTL、
// 1024 条 LRU 这四件事都会把一段对话整段抹掉，用户看到的就是「失忆」和「确认了却没写进去」。
type ConversationRepository interface {
	// Load 取回这条会话已保存的状态；没有记录时返回空 threadID 与 nil pending，不算错误。
	Load(ctx context.Context, chatID, larkUserID, userID string) (threadID string, pending *PendingInterrupt, err error)
	// Save 覆盖写这条会话的状态。threadID 为空串表示下一轮要新建线程。
	Save(ctx context.Context, chatID, larkUserID, userID, threadID string, pending *PendingInterrupt) error
}

// VersionedConversationRepository fences cleanup from an old instance against
// a newer turn, including newer state on the same remote thread.
type VersionedConversationRepository interface {
	ConversationRepository
	LoadVersion(context.Context, string, string, string) (string, *PendingInterrupt, string, error)
	SaveVersion(context.Context, string, string, string, string, *PendingInterrupt) (string, error)
	ClearInterruptedThread(context.Context, string, string, string, string, string) (bool, error)
}

type conversation struct {
	gate     chan struct{}
	threadID string // Protected by gate, not the store mutex.
	lastUsed time.Time
	refs     int
	// pending 是上一轮结束时仍在等用户回应的澄清卡 / 写前确认（Lark 无卡片，投影成文本）。
	// 由 store mutex 保护：Service 在拿 gate 之前要读它，决定怎么翻译用户这一轮的话。
	pending *PendingInterrupt
	// hydrated 与 pending 一起由 store mutex 发布；成功回填后才为 true。
	// 写入仍持有 gate，读取确认票可在进入 gate 前执行；失败回填保持可重试。
	version  string // Last server-side row version observed while holding gate.
	hydrated bool
}

// Only the mapping is local. Limen still owns the remote thread and its history.
type conversationStore struct {
	mu      sync.Mutex
	entries map[conversationKey]*conversation
	now     func() time.Time
	// repo 为 nil 时退回纯内存，与从前行为一致。
	repo ConversationRepository
}

func newConversationStore() *conversationStore {
	return &conversationStore{entries: make(map[conversationKey]*conversation), now: time.Now}
}

// keyFingerprint 把会话键压成 8 位十六进制，用于日志比对「存」和「取」是不是同一个键。
// 不打原文：键里含群 ID 与用户 ID。
func keyFingerprint(key conversationKey) string {
	sum := sha256.Sum256([]byte(key.chat + "\x00" + key.user))
	return hex.EncodeToString(sum[:4])
}

// pendingFor 读取某个会话的待处理状态；会话不存在时返回 nil。
//
// 这里带一行日志：2026-09-22 实测「出卡那一轮票存进去了、下一轮取不到」，
// 而键、进程、副本数都对得上，静态读四遍没找到，只能让它自己说话。
// entry_missing 与 pending_nil 是两种完全不同的故障，必须分开看。
func (s *conversationStore) pendingFor(key conversationKey) *PendingInterrupt {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[key]
	if entry == nil {
		log.Printf("lark pending get: key=%s result=entry_missing entries=%d", keyFingerprint(key), len(s.entries))
		return nil
	}
	if entry.pending == nil {
		log.Printf("lark pending get: key=%s result=pending_nil entries=%d", keyFingerprint(key), len(s.entries))
		return nil
	}
	log.Printf("lark pending get: key=%s result=hit kind=%v tickets=%d", keyFingerprint(key), entry.pending.Kind, len(entry.pending.Confirmations))
	return entry.pending
}

// pendingForResolved 在内存读不到时回落到库里查一次。
//
// 为什么必须有这条回落：Service 是在**拿 gate 之前**读 pending 的（它要先把用户这句
// 「确认」翻译成带 confirm_token 的重调），而把库里状态回填进内存的 hydrate 跑在 ask()
// 里、拿到 gate**之后**。两者差了一步，于是只要本实例内存里没有这条会话
// （换实例接管、发版重启、30 分钟 TTL、1024 条 LRU 都会造成），这一轮就读到 nil，
// 用户明明有票在库里，却被告知「当前没有待确认的操作」——2026-09-22 群里实测到的就是这个。
//
// 这里只读不写：不去碰 entry，避免与拿着 gate 的写者打架。权威回填仍由 hydrate 负责。
func (s *conversationStore) pendingForResolved(ctx context.Context, key conversationKey) *PendingInterrupt {
	s.mu.Lock()
	entry := s.entries[key]
	// 没接库时内存就是唯一真相，照旧直接返回；接了库则只有回填过的内存才算数。
	if entry != nil && (entry.hydrated || s.repo == nil) {
		pending := entry.pending
		n := 0
		if pending != nil {
			n = len(pending.Confirmations)
		}
		s.mu.Unlock()
		log.Printf("lark pending get: key=%s source=memory result=%v tickets=%d", keyFingerprint(key), pending != nil, n)
		return pending
	}
	s.mu.Unlock()

	if s.repo == nil {
		log.Printf("lark pending get: key=%s source=memory result=false reason=no_repo", keyFingerprint(key))
		return nil
	}
	chatID, larkUserID, userID := key.split()
	_, pending, err := s.repo.Load(ctx, chatID, larkUserID, userID)
	if err != nil {
		// 库不可用时按「没有待确认」走：宁可让用户重说一次，也不要整轮报错。
		log.Printf("lark pending get: key=%s source=db result=error: %v", keyFingerprint(key), err)
		return nil
	}
	n := 0
	if pending != nil {
		n = len(pending.Confirmations)
	}
	log.Printf("lark pending get: key=%s source=db result=%v tickets=%d", keyFingerprint(key), pending != nil, n)
	return pending
}

// setPending 记录（或清除）某个会话的待处理状态。
func (s *conversationStore) setPending(key conversationKey, pending *PendingInterrupt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[key]
	if entry == nil {
		log.Printf("lark pending set: key=%s result=entry_missing", keyFingerprint(key))
		return
	}
	entry.pending = pending
	n := 0
	if pending != nil {
		n = len(pending.Confirmations)
	}
	log.Printf("lark pending set: key=%s pending=%v tickets=%d entries=%d", keyFingerprint(key), pending != nil, n, len(s.entries))
}

// hydrate 在本实例第一次碰这条会话时，把库里已有的状态回填进内存。
// 必须在**拿到 gate 之后**调用：那时本实例是这条会话的唯一写者，回填不会和写入打架。
// 库不可用时只记一笔就放行——宁可这一轮当作新会话，也不要让用户完全收不到回复。
func (s *conversationStore) hydrate(ctx context.Context, key conversationKey, entry *conversation) {
	repo := s.repositoryFor(key)
	if repo == nil || entry == nil || entry.hydrated {
		return
	}
	chatID, larkUserID, userID := key.split()
	var threadID, version string
	var pending *PendingInterrupt
	var err error
	if repository, ok := repo.(VersionedConversationRepository); ok {
		threadID, pending, version, err = repository.LoadVersion(ctx, chatID, larkUserID, userID)
	} else {
		threadID, pending, err = repo.Load(ctx, chatID, larkUserID, userID)
	}
	if err != nil {
		log.Printf("lark conversation load failed: key=%s: %v", keyFingerprint(key), err)
		return
	}
	entry.threadID = threadID
	entry.version = version
	s.mu.Lock()
	entry.pending = pending
	entry.hydrated = true
	s.mu.Unlock()
	log.Printf("lark conversation loaded: key=%s thread=%v pending=%v", keyFingerprint(key), threadID != "", pending != nil)
}

// persist 把这一轮的结果写回库。同样要在持有 gate 时调用。
// 写失败不影响这一轮给用户的答复——内存里还是对的，只是下次换实例接管会丢。
func (s *conversationStore) persist(ctx context.Context, key conversationKey, entry *conversation) {
	repo := s.repositoryFor(key)
	if repo == nil || entry == nil {
		return
	}
	chatID, larkUserID, userID := key.split()
	s.mu.Lock()
	pending := entry.pending
	s.mu.Unlock()
	var err error
	if repository, ok := repo.(VersionedConversationRepository); ok {
		var version string
		version, err = repository.SaveVersion(ctx, chatID, larkUserID, userID, entry.threadID, pending)
		if err == nil {
			entry.version = version
		}
	} else {
		err = repo.Save(ctx, chatID, larkUserID, userID, entry.threadID, pending)
	}
	if err != nil {
		log.Printf("lark conversation save failed: key=%s: %v", keyFingerprint(key), err)
	}
}

// An interrupted remote run may continue. Clear only the persisted mapping we
// observed, with a short cancellation-independent budget; never replay its run
// or overwrite a successor's mapping/ticket with an unconditional Save.
func (s *conversationStore) clearInterrupted(ctx context.Context, key conversationKey, entry *conversation, thread string) bool {
	repository, ok := s.repositoryFor(key).(VersionedConversationRepository)
	if !ok {
		return false
	}
	chat, user, platform := key.split()
	persistCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	cleared, err := repository.ClearInterruptedThread(persistCtx, chat, user, platform, thread, entry.version)
	if err != nil {
		log.Printf("lark interrupted conversation cleanup failed: key=%s class=%s", keyFingerprint(key), dependencyErrorClass(err))
	}
	if err != nil || !cleared {
		s.mu.Lock()
		entry.hydrated = false
		s.mu.Unlock()
	}
	entry.version = ""
	return true
}

func (s *conversationStore) acquire(ctx context.Context, key conversationKey) (*conversation, func(), error) {
	s.mu.Lock()
	now := s.now()
	for k, entry := range s.entries {
		if entry.refs == 0 && now.Sub(entry.lastUsed) >= conversationIdleTTL {
			delete(s.entries, k)
		}
	}
	entry := s.entries[key]
	if entry == nil {
		// Bound idle memory even when a bot is invited into many chats.
		if len(s.entries) >= 1024 {
			var oldestKey conversationKey
			var oldest *conversation
			for k, candidate := range s.entries {
				if candidate.refs == 0 && (oldest == nil || candidate.lastUsed.Before(oldest.lastUsed)) {
					oldestKey, oldest = k, candidate
				}
			}
			if oldest == nil {
				s.mu.Unlock()
				return nil, nil, errors.New("too many active Lark conversations")
			}
			delete(s.entries, oldestKey)
		}
		entry = &conversation{gate: make(chan struct{}, 1)}
		s.entries[key] = entry
	}
	entry.refs++
	s.mu.Unlock()
	releaseRef := func() { s.mu.Lock(); entry.refs--; entry.lastUsed = s.now(); s.mu.Unlock() }
	select {
	case entry.gate <- struct{}{}:
		return entry, func() { <-entry.gate; releaseRef() }, nil
	case <-ctx.Done():
		releaseRef()
		return nil, nil, ctx.Err()
	}
}
