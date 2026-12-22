package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"

	"github.com/larksuite/oapi-sdk-go/v3/channel/normalize"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// RestrictedTodoReply is a Backend-owned read-only path; it receives transport
// coordinates only, never a platform session or unverified model arguments.
type RestrictedTodoReply func(context.Context, string, string, string) (string, error)

type seenMessage struct {
	at     time.Time
	active bool
}

// Worker owns message handling and the Lark channel lifecycle.
type Worker struct {
	channel             channeltypes.Channel
	service             *Service
	resolver            UserIdentityResolver
	messages            LarkMessageLookup
	topicHistory        TopicHistory
	resources           LarkResourceLookup
	restrictedTodoReply RestrictedTodoReply
	dailyQueries        DailyQueryQueue
	sessions            SessionIssuer
	// turnWrites 可选：接上之后，回复末尾会附本轮创建/修改对象的链接（REQ-5209 / 2.4）。
	// 为 nil 时行为与从前一致——不附链接，不影响回复本身。
	turnWrites             TurnWriteLookup
	boardBaseURL           string
	mu                     sync.Mutex
	ctx                    context.Context
	closed                 bool
	tails                  map[string]chan struct{}
	pending                map[string]int
	seen                   map[string]seenMessage
	lastQueueNotice        time.Time
	total                  int
	jobs                   sync.WaitGroup
	loadingInterval        time.Duration
	selfAppID              string
	silentObserver         func(context.Context, *channeltypes.NormalizedMessage) error
	dailySummaryLookup     func(context.Context, string, time.Time) (string, bool, error)
	groupScopeLookup       func(context.Context, string) (string, error)
	groupRequirementLookup func(context.Context, string) ([]GroupRequirement, error)
	now                    func() time.Time
}

// NewWorker registers the text-message bridge on an SDK channel.
func NewWorker(botChannel channeltypes.Channel, service *Service, resolver UserIdentityResolver) *Worker {
	worker := &Worker{channel: botChannel, service: service, resolver: resolver,
		ctx: context.Background(), tails: make(map[string]chan struct{}), pending: make(map[string]int),
		seen: make(map[string]seenMessage), loadingInterval: 2 * time.Second, now: time.Now}
	botChannel.OnMessage(worker.handleMessage)
	return worker
}

func (w *Worker) WithRestrictedTodoReply(reply RestrictedTodoReply) *Worker {
	w.restrictedTodoReply = reply
	return w
}

// WithDailySummaryLookup exposes only yesterday's already published card to a
// same-group interactive question. The caller scopes the lookup to env/AppID.
func (w *Worker) WithDailySummaryLookup(lookup func(context.Context, string, time.Time) (string, bool, error)) *Worker {
	w.dailySummaryLookup = lookup
	return w
}

func (w *Worker) WithGroupScopeLookup(lookup func(context.Context, string) (string, error)) *Worker {
	w.groupScopeLookup = lookup
	return w
}

func (w *Worker) WithGroupRequirementLookup(lookup func(context.Context, string) ([]GroupRequirement, error)) *Worker {
	w.groupRequirementLookup = lookup
	return w
}

// WithMessageLookup 启用「引用/回复消息带原文」：有 parent_id 时读回原消息交给 Abee。
func (w *Worker) WithMessageLookup(lookup LarkMessageLookup) *Worker {
	w.messages = lookup
	return w
}

// WithSilentObserver enables delivery of group messages without @Abee for
// passive indexing. Only mentioned messages enter the interactive reply queue.
func (w *Worker) WithSilentObserver(observer func(context.Context, *channeltypes.NormalizedMessage) error) *Worker {
	w.silentObserver = observer
	if observer != nil {
		policy := w.channel.GetPolicy()
		requireMention := false
		allowMentionAll := true
		policy.RequireMention = &requireMention
		policy.RespondToMentionAll = &allowMentionAll
		w.channel.UpdatePolicy(policy)
	}
	return w
}

// WithResourceLookup 启用「图片/文件随消息交给 Abee」：下载 Lark 消息资源后经 limen /uploads 提交。
func (w *Worker) WithResourceLookup(lookup LarkResourceLookup) *Worker {
	w.resources = lookup
	return w
}

// WithSelfAppID 告诉 worker 自己的 Lark app_id，用来把「引用的是 Abee 自己的回复」
// 与「引用的是群里别的机器人」区分开。不设置时一律沿用旧标注，不会误判。
func (w *Worker) WithSelfAppID(appID string) *Worker {
	w.selfAppID = strings.TrimSpace(appID)
	return w
}

// WithTurnWrites 启用「回复末尾附本轮改动链接」。
//
// baseURL 是前端基址（LarkNotify.BoardBaseURL）；为空时只列名字不给链接——
// 宁可少给一个链接，也不要拼一个打不开的。
func (w *Worker) WithTurnWrites(lookup TurnWriteLookup, baseURL string) *Worker {
	w.turnWrites = lookup
	w.boardBaseURL = baseURL
	return w
}

// WithSessionIssuer 启用「以 @ 者本人身份调平台」：每条消息先为反查到的用户签发委托会话。
func (w *Worker) WithSessionIssuer(issuer SessionIssuer) *Worker {
	w.sessions = issuer
	return w
}

// The SDK's normalized time is the event header time. Windowed collectors need
// the message creation time; a delayed event may belong to an earlier window.
// Keep the original SDK event unchanged for interactive delivery.
func messageForPassiveObservation(message *channeltypes.NormalizedMessage) (*channeltypes.NormalizedMessage, error) {
	if message.RawEvent == nil {
		return message, nil
	}
	event, ok := message.RawEvent.(*larkim.P2MessageReceiveV1)
	if !ok || event == nil || event.Event == nil || event.Event.Message == nil {
		return nil, errors.New("passive message observation requires a receive event")
	}
	raw := event.Event.Message
	if raw.MessageId == nil || raw.ChatId == nil || *raw.MessageId != message.MessageID || *raw.ChatId != message.ChatID || raw.CreateTime == nil {
		return nil, errors.New("passive message observation requires matching message coordinates")
	}
	created, err := strconv.ParseInt(*raw.CreateTime, 10, 64)
	if err != nil || created <= 0 {
		return nil, errors.New("passive message observation requires message creation time")
	}
	observed := *message
	observed.CreateTimeMs = created
	return &observed, nil
}

func (w *Worker) handleMessage(ctx context.Context, message *channeltypes.NormalizedMessage) error {
	if message != nil && message.ChatType == "group" && w.silentObserver != nil {
		observed, err := messageForPassiveObservation(message)
		if err == nil {
			err = w.silentObserver(ctx, observed)
		}
		if err != nil {
			log.Printf("Lark passive message observation failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
			if !message.MentionedBot {
				return err
			}
		}
	}
	if w.silentObserver != nil && message != nil && message.ChatType == "group" && !message.MentionedBot {
		return nil
	}
	if message == nil || strings.TrimSpace(message.Content) == "" {
		return nil
	}
	if message.MessageID == "" || message.ChatID == "" || message.UserID == "" {
		return errors.New("Lark message is missing message/chat/user identity")
	}
	if w.dailyQueries != nil && message.ChatType == "group" {
		text, attachments := messageContent(message)
		if len(attachments) == 0 {
			for _, mention := range message.Mentions {
				if mention.IsBot && mention.Key != "" {
					text = strings.ReplaceAll(text, mention.Key, "")
				}
			}
			acceptCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			handled, err := w.dailyQueries.Accept(acceptCtx, message.MessageID, message.ChatID, message.UserID, strings.TrimSpace(text))
			cancel()
			if handled {
				if err != nil {
					log.Printf("Lark daily query acceptance unconfirmed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
					notice := "本次只读查询的接收状态未确认；如未收到回复请稍后再查，勿连续重复提交。"
					if errors.Is(err, ErrDailyQueryQueueFull) {
						notice = "当前只读查询队列已满，本条未被接收。请等待已接收的查询完成后再试。"
					}
					w.sendReply(ctx, message, notice)
				}
				return err
			}
		}
	}
	// Do not keep the SDK callback open for LLM execution (or use its short-lived context).
	key := message.ChatID + "\x00" + message.UserID
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.ctx.Err() != nil {
		return errors.New("Lark worker is stopping")
	}
	now := time.Now()
	for id, timestamp := range w.seen {
		if !timestamp.active && now.Sub(timestamp.at) >= time.Hour {
			delete(w.seen, id)
		}
	}
	if _, duplicate := w.seen[message.MessageID]; duplicate {
		return nil
	}
	if w.total >= 128 || w.pending[key] >= 8 {
		log.Printf("Lark message queue full: message_id=%s", message.MessageID)
		// The SDK currently ignores OnMessage errors. Notify explicitly, but throttle
		// overflow notices so a full queue cannot spawn unbounded notification work.
		if now.Sub(w.lastQueueNotice) >= time.Second {
			w.lastQueueNotice = now
			copy := *message
			parentCtx := w.ctx
			w.jobs.Add(1)
			go func() {
				defer w.jobs.Done()
				ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
				defer cancel()
				w.sendReply(ctx, &copy, "当前消息较多，本条未进入处理队列。请等待已接收的消息完成后，再重新发送本条消息。")
			}()
		}
		return errors.New("Lark message queue is full")
	}
	if len(w.seen) >= 4096 {
		var oldestID string
		var oldest time.Time
		for id, timestamp := range w.seen {
			if !timestamp.active && (oldestID == "" || timestamp.at.Before(oldest)) {
				oldestID, oldest = id, timestamp.at
			}
		}
		delete(w.seen, oldestID)
	}
	w.seen[message.MessageID] = seenMessage{at: now, active: true}
	previous := w.tails[key]
	done := make(chan struct{})
	w.tails[key] = done
	w.pending[key]++
	w.total++
	w.jobs.Add(1)
	log.Printf("Lark message accepted: message_id=%s queue_depth=%d", message.MessageID, w.pending[key])
	metrics.IncAbeeLarkMessage()
	copy := *message
	go w.processQueued(w.ctx, &copy, key, previous, done)
	return nil
}

func (w *Worker) processQueued(ctx context.Context, message *channeltypes.NormalizedMessage, key string, previous, done chan struct{}) {
	started := time.Now()
	defer w.jobs.Done()
	// 本轮锚点（REQ-5209 / 2.1）：在这里生成一次，之后出站请求头与各处日志都取它。
	// 这是整轮的入口，挂在这里才能保证流诊断行与失败兜底行拿到的是同一个值。
	ctx = WithTurnContext(ctx, NewTurnContext(message.MessageID, message.ChatID))
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		close(done)
		w.seen[message.MessageID] = seenMessage{at: time.Now()}
		w.total--
		w.pending[key]--
		if w.pending[key] == 0 {
			delete(w.pending, key)
		}
		if w.tails[key] == done {
			delete(w.tails, key)
		}
	}()
	loading := loadingFrame(0)
	if previous != nil {
		loading = "⏳ 已收到，正在排队等待上一条消息完成…"
	}
	cardCtx, cancelCard := context.WithTimeout(ctx, 10*time.Second)
	stream, err := w.channel.Stream(cardCtx, &channeltypes.SendInput{ChatID: message.ChatID, ReplyMessageID: message.MessageID, Card: replyCard(loading)})
	cancelCard()
	if err != nil {
		log.Printf("Lark loading card failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
		stream = nil
	}
	if stream != nil {
		defer stream.Close(context.Background())
	}
	if previous != nil {
		select {
		case <-previous:
		case <-ctx.Done():
		}
	}
	if ctx.Err() != nil {
		w.finishReply(message, stream, "服务已停止，本次请求未完整返回结果。涉及创建或修改时，请先核对执行结果，勿直接重复提交。")
		metrics.ObserveAbeeLarkTurn("stopped", time.Since(started))
		return
	}
	if previous != nil && stream != nil {
		updateCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := stream.UpdateCard(updateCtx, replyCard(loadingFrame(0))); err != nil {
			log.Printf("Lark processing card update failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
		}
		cancel()
	}
	// Long-running Limen streams have no local total deadline. Shutdown still
	// cancels the query; card operations retain their own short deadlines.
	queryCtx, cancel := context.WithCancel(ctx)
	queryCtx, turnMark := withLarkTurnMark(queryCtx)
	progress := &replyProgress{}
	stopLoading := w.animateLoading(queryCtx, stream, message.MessageID, progress)
	defer stopLoading()
	reply, err := w.replyFor(queryCtx, message, key, func(text string) {
		progress.publish(renderLarkInterruptedReply(text, ""))
	})
	cancel()
	// Join any in-flight update before publishing the terminal card.
	stopLoading()
	if err != nil {
		// 结构化输出，与 lark_abee_stream 诊断行共用同一组坐标键（REQ-5209 / 2.1）。
		// 改造前这里只有 message_id，诊断行只有 request_id/thread_id，两族日志没有任何
		// 共同字段——2026-09-24 生产两次失败就卡在"拿着群里的消息找不到对应的那一轮"。
		logTurnEvent(queryCtx, "lark_abee_query_failed", map[string]any{"error": err})
		// 这条是"其他错误"的兜底，群里的人看得到。原文让用户"检查服务日志"——
		// 他们没有日志权限，也不该由他们去查；真实原因在上面那行日志里，归我们排查。
		// 失败、超时和停止都不能证明远端写入未发生。统一说明未完整返回，
		// 保留先核对的条件提示，不笼统要求用户重发，也不自动重放潜在写入。
		// 保留三种终态关键词（失败/超时/已停止）及已有部分输出的不完整标记。
		reply = "Abee 这次处理失败，未能完整返回结果。涉及创建或修改时，请先核对执行结果，勿直接重复提交。"
		if explained := failureReply(err); explained != "" {
			reply = explained
		}
		if errors.Is(err, ErrEmptyMessage) {
			// 只 @ 了机器人没写内容，不是故障，别吓唬用户。
			reply = "请在 @ 我的同时把问题或要做的事写出来，例如「@Abee 我有哪些待办」。"
		}
		if errors.Is(err, context.DeadlineExceeded) {
			reply = "Abee 处理超时，未能完整返回结果；远端操作可能仍在执行。涉及创建或修改时，请先核对结果，勿直接重复提交。"
		}
		if errors.Is(err, context.Canceled) {
			reply = "服务已停止，本次请求未完整返回结果。涉及创建或修改时，请先核对执行结果，勿直接重复提交。"
		}
		if partial, _ := progress.snapshot(); partial != "" {
			reply = partial + "\n\n---\n输出中断，以上内容不完整。" + reply
		}
	}
	// 成功时在末尾附本轮创建/修改对象的链接（REQ-5209 / 2.4）。
	// 只在 err == nil 时做：失败那条是兜底文案，后面挂一串链接会让人以为写成功了。
	if err == nil {
		if isLimenInterruptedReply(strings.TrimSuffix(reply, approvalNotExecutedNotice)) {
			logTurnEvent(queryCtx, "lark_abee_model_interrupted", nil)
		}
		reply = renderLarkInterruptedReply(reply, w.turnWriteLinks(queryCtx))
	}
	partial, _ := progress.snapshot()
	w.finishReply(message, stream, reply)
	metrics.ObserveAbeeLarkTurn(larkTurnResult(turnMark.result, err, partial != ""), time.Since(started))
}

func loadingFrame(frame int) string {
	icons := [...]string{"◐", "◓", "◑", "◒"}
	return icons[frame%len(icons)] + " Abee 正在处理中，请稍候" + strings.Repeat(".", frame%3+1)
}

// replyProgress is a single latest-value mailbox. SSE parsing never waits for
// Lark I/O, and intermediate drafts cannot build up an unbounded update queue.
type replyProgress struct {
	mu      sync.Mutex
	text    string
	started bool
}

func (p *replyProgress) publish(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text = text
	p.started = p.started || text != ""
}

func (p *replyProgress) snapshot() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text, p.started
}

func (w *Worker) animateLoading(ctx context.Context, stream channeltypes.StreamController, messageID string, progress *replyProgress) func() {
	if stream == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(w.loadingInterval)
		defer ticker.Stop()
		lastText := ""
		draftShown := false
		for frame := 1; ; frame++ {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if ctx.Err() != nil {
				return
			}
			text, started := progress.snapshot()
			card := ""
			if started {
				if draftShown && text == lastText {
					continue
				}
				lastText, draftShown = text, true
				card = draftReplyCard(text)
			} else {
				card = replyCard(loadingFrame(frame))
			}
			updateCtx, cancelUpdate := context.WithTimeout(ctx, 2*time.Second)
			err := stream.UpdateCard(updateCtx, card)
			cancelUpdate()
			if err != nil {
				// Animation is optional: retain the last frame and avoid retry storms.
				if ctx.Err() == nil {
					log.Printf("Lark intermediate card updates stopped: message_id=%s: %v", messageID, dependencyErrorClass(err))
				}
				return
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (w *Worker) replyFor(ctx context.Context, message *channeltypes.NormalizedMessage, key string, onText func(string)) (string, error) {
	log.Printf("Lark message received: message_id=%s chat_type=%s content_type=%s mentioned_bot=%v mentions=%s",
		message.MessageID, message.ChatType, message.RawContentType, message.MentionedBot, describeMentions(message.Mentions))
	identity := UserIdentity{}
	if w.resolver != nil {
		// 通讯录接口不可达时不能无限等：2026-09-18 本机断网实测，这一步挂了 4 分钟，
		// 用户只看到一张一直转的卡片。超时后按「暂时查不到」处理，不诬指对方不是 Codrive 用户。
		resolveCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		var err error
		identity, err = w.resolver.Resolve(resolveCtx, message.UserID)
		cancel()
		if err != nil {
			log.Printf("Lark user mapping failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if !errors.Is(err, ErrLarkUserNotMapped) {
				// 网络/接口故障与「查无此人」是两回事，措辞不能混——后者会让人以为自己没账号。
				markLarkTurn(ctx, "identity_unavailable")
				return "暂时查不到你的 Codrive 身份（通讯录接口不可用），请稍后再试一次。", nil
			}
			if w.restrictedTodoReply != nil {
				return w.restrictedTodoReply(ctx, message.MessageID, message.ChatID, message.UserID)
			}
			markLarkTurn(ctx, "identity_unmapped")
			return "未找到与您的 Lark 邮箱匹配的 Codrive 用户，请确认邮箱 @ 前的账号与 AICP user_key 一致。", nil
		}
	}
	sessionToken := ""
	if w.sessions != nil && identity.UserID != "" {
		token, err := w.sessions.IssueSession(ctx, identity)
		if err != nil {
			log.Printf("Lark delegated session failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			markLarkTurn(ctx, "identity_session")
			return "无法为你签发 Codrive 会话，请稍后重试；若持续失败请联系管理员。", nil
		}
		sessionToken = token
	}
	botKeys, mentions := w.resolveMentions(ctx, message)
	content, attachments := messageContent(message)
	groupScope := ""
	var groupRequirement *GroupRequirement
	if message.ChatType == "group" && w.groupScopeLookup != nil {
		var scopeErr error
		groupScope, scopeErr = w.groupScopeLookup(ctx, message.ChatID)
		if scopeErr != nil {
			log.Printf("Lark group scope lookup failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(scopeErr))
			groupScope = ""
		}
	}
	if message.ChatType == "group" && groupScope == "auto_requirement" && w.groupRequirementLookup != nil {
		rows, err := w.groupRequirementLookup(ctx, message.ChatID)
		if err != nil {
			log.Printf("Lark group requirement lookup failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
		} else if len(rows) == 1 {
			groupRequirement = &rows[0]
		}
	}
	askedAt, askedAtSource := w.now(), "processing_clock_fallback"
	if message.CreateTimeMs > 0 {
		askedAt, askedAtSource = time.UnixMilli(message.CreateTimeMs), "message_created_at"
	}
	var publishedSummary *PublishedDailySummary
	if message.ChatType == "group" && w.dailySummaryLookup != nil && asksYesterdaySummary(content) {
		local := askedAt.In(larkBusinessTimeZone).AddDate(0, 0, -1)
		publishedSummary = &PublishedDailySummary{LocalDate: local.Format("2006-01-02"), Status: "not_published"}
		card, found, err := w.dailySummaryLookup(ctx, message.ChatID, local)
		if err != nil {
			log.Printf("Lark published daily summary lookup failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
			publishedSummary.Status = "unavailable"
		} else if found && (strings.TrimSpace(card) == "" || len(card) > 65536) {
			log.Printf("Lark published daily summary exceeds prompt limit: message_id=%s bytes=%d", message.MessageID, len(card))
			publishedSummary.Status = "unavailable"
		} else if found {
			publishedSummary.Status, publishedSummary.Content = "published", card
		}
	}
	topic, topicAttachments, topicErr := w.topicContext(ctx, message)
	if topicErr != nil {
		logTurnEvent(ctx, "lark_abee_topic_unavailable", map[string]any{"error": topicErr})
		return topicUnavailableReply, nil
	}
	if topic != nil && !topic.Complete {
		logTurnEvent(ctx, "lark_abee_topic_degraded", map[string]any{"omitted": topic.Omitted, "kept": len(topic.Messages)})
	}
	conversationID := key
	if topic != nil {
		conversationID += "\x00" + topic.ThreadID
	}
	files, failed, issues := w.downloadAttachments(ctx, message.MessageID, attachments)
	alreadyRead := map[string]bool{message.MessageID: true}
	quoted, quotedAttachments := w.quotedMessage(ctx, message)
	// 群里**文件消息带不了 @**，所以「先发文件、再回复它 @Abee」是把文件交给 Abee 的唯一通路
	//（2026-09-19 实测：引用一份 PDF 提问，Abee 只拿到文件名，答「文件本身没有传到我可读取的范围」，
	// 而它建议的「直接发给我」在群里根本做不到）。本条消息自己带了附件时以本条为准，
	// 避免一次回复里既传新文件又把历史文件重新灌进来。
	if len(files) == 0 && len(quotedAttachments) > 0 {
		quotedFiles, quotedFailed, quotedIssues := w.downloadAttachments(ctx, parentMessageID(message), quotedAttachments)
		files = quotedFiles
		failed += quotedFailed
		issues = append(issues, quotedIssues...)
		alreadyRead[parentMessageID(message)] = true
	}
	topicFiles, topicFailed, topicIssues := w.downloadTopicAttachments(ctx, topicAttachments, len(files), alreadyRead)
	files = append(files, topicFiles...)
	failed += topicFailed
	issues = append(issues, topicIssues...)
	return w.service.ReplyForStream(ctx, Message{
		ConversationID:        conversationID,
		MessageID:             message.MessageID,
		ChatID:                message.ChatID,
		ChatType:              message.ChatType,
		GroupScope:            groupScope,
		GroupRequirement:      groupRequirement,
		Content:               content,
		AskedAt:               askedAt,
		AskedAtSource:         askedAtSource,
		UserID:                identity.UserID,
		UserName:              identity.UserName,
		UserKey:               identity.UserKey,
		SessionToken:          sessionToken,
		PublishedDailySummary: publishedSummary,
		BotMentionKeys:        botKeys,
		Mentions:              mentions,
		Quoted:                quoted,
		Topic:                 topic,
		Files:                 files,
		AttachmentsFailed:     failed,
		AttachmentIssues:      issues,
	}, onText)
}

func asksYesterdaySummary(text string) bool {
	yesterday := strings.Contains(text, "昨天") || strings.Contains(text, "昨日") || strings.Contains(text, "前一天")
	summary := strings.Contains(text, "总结") || strings.Contains(text, "日报") || strings.Contains(text, "汇总")
	return yesterday && summary
}

// messageContent 取正文与附件：post（富文本/带图）按事件原文自行解析（SDK 对事件格式的 post
// 只给占位符），image/file 类型整条就是一个附件，其余用 SDK 规范化后的正文。
func messageContent(message *channeltypes.NormalizedMessage) (string, []LarkAttachment) {
	raw, msgType := rawMessageContent(message)
	switch msgType {
	case "post":
		if raw == "" {
			return message.Content, nil
		}
		// 机器人自身的全部标识：两种 id 形态 + 显示名，都来自事件自带的 mentions。
		bot := make(map[string]struct{})
		for _, m := range message.Mentions {
			if !m.IsBot {
				continue
			}
			for _, key := range []string{m.OpenID, m.UserID, m.Name} {
				if strings.TrimSpace(key) != "" {
					bot[strings.TrimSpace(key)] = struct{}{}
				}
			}
		}
		parsed := parsePostContent(raw, bot)
		if parsed.Text == "" && len(parsed.Attachments) == 0 {
			return message.Content, nil
		}
		return parsed.Text, parsed.Attachments
	case "image", "file", "media", "audio", "video":
		return "", parseSingleAttachment(msgType, raw)
	default:
		return message.Content, nil
	}
}

func rawMessageContent(message *channeltypes.NormalizedMessage) (string, string) {
	msgType := strings.TrimSpace(message.RawContentType)
	event, ok := message.RawEvent.(*larkim.P2MessageReceiveV1)
	if !ok || event == nil || event.Event == nil || event.Event.Message == nil {
		return "", msgType
	}
	if msgType == "" {
		msgType = valueOrEmpty(event.Event.Message.MessageType)
	}
	return valueOrEmpty(event.Event.Message.Content), msgType
}

// maxAttachmentsPerMessage 与悬浮窗一致，单条消息最多带这么多附件给 Abee。
const maxAttachmentsPerMessage = 5

// downloadAttachments 把消息里的图片/文件从 Lark 下载到内存。单个失败只计数，不阻塞主流程。
func (w *Worker) downloadAttachments(ctx context.Context, messageID string, attachments []LarkAttachment) ([]UploadFile, int, []string) {
	if len(attachments) == 0 {
		return nil, 0, nil
	}
	if w.resources == nil {
		log.Printf("Lark attachments skipped (no resource lookup): message_id=%s count=%d", messageID, len(attachments))
		return nil, len(attachments), []string{"服务端没有配附件下载能力"}
	}
	failed := 0
	var files []UploadFile
	var issues []string
	for i, attachment := range attachments {
		if i >= maxAttachmentsPerMessage {
			failed += len(attachments) - i
			issues = append(issues, fmt.Sprintf("一条消息最多处理 %d 个附件，多出来的没处理", maxAttachmentsPerMessage))
			break
		}
		downloadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		file, err := w.resources.GetMessageResource(downloadCtx, messageID, attachment)
		cancel()
		if err != nil {
			failed++
			// 格式不支持、超过大小上限是「用户能自己解决」的两类，把原因原样带给用户；其余只记日志。
			if reason, ok := userFacingAttachmentIssue(err); ok {
				issues = append(issues, reason)
			}
			log.Printf("Lark attachment download failed: message_id=%s type=%s: %v", messageID, attachment.Type, dependencyErrorClass(err))
			continue
		}
		files = append(files, file)
	}
	return files, failed, issues
}

// describeMentions records only counts; names and user identifiers are not log data.
func describeMentions(mentions []channeltypes.Mention) string {
	bots := 0
	for _, mention := range mentions {
		if mention.IsBot {
			bots++
		}
	}
	return fmt.Sprintf("{total=%d bots=%d}", len(mentions), bots)
}

// resolveMentions 把事件里的 mentions 分成「机器人自己」和「其他人」，其他人尽量反查成 Codrive 用户。
// 反查失败只是少一个 id，不影响本条消息处理。
func (w *Worker) resolveMentions(ctx context.Context, message *channeltypes.NormalizedMessage) ([]string, []MentionedUser) {
	var botKeys []string
	var mentions []MentionedUser
	for _, m := range message.Mentions {
		if m.IsBot {
			botKeys = append(botKeys, m.Key)
			continue
		}
		if m.Key == "@_all" || m.Key == "@all" {
			continue
		}
		mention := MentionedUser{Key: m.Key, Name: m.Name, OpenID: m.OpenID}
		if mention.OpenID == "" {
			mention.OpenID = m.UserID
		}
		if w.resolver != nil && mention.OpenID != "" {
			if identity, err := w.resolver.Resolve(ctx, mention.OpenID); err == nil {
				mention.UserID = identity.UserID
				mention.UserKey = identity.UserKey
				if mention.Name == "" {
					mention.Name = identity.UserName
				}
			} else {
				log.Printf("Lark mention mapping skipped: message_id=%s key=%s: %v", message.MessageID, m.Key, dependencyErrorClass(err))
			}
		}
		mentions = append(mentions, mention)
	}
	return botKeys, mentions
}

// quotedMessage 在用户「回复/引用」某条消息时读回原文。读不到就当没引用，不阻塞主流程。
func (w *Worker) quotedMessage(ctx context.Context, message *channeltypes.NormalizedMessage) (*QuotedMessage, []LarkAttachment) {
	if w.messages == nil {
		return nil, nil
	}
	parentID := parentMessageID(message)
	if parentID == "" {
		return nil, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := w.messages.GetMessage(lookupCtx, parentID)
	if err != nil {
		log.Printf("Lark quoted message lookup failed: message_id=%s parent_id=%s: %v", message.MessageID, parentID, dependencyErrorClass(err))
		return nil, nil
	}
	text, attachments := quotedContent(raw.MsgType, raw.Content)
	if strings.Contains(text, "[interactive card]") || strings.Contains(text, "[rich text message]") {
		log.Printf("Lark quoted message parsed as placeholder: message_id=%s parent_id=%s msg_type=%s content_bytes=%d",
			message.MessageID, parentID, raw.MsgType, len(raw.Content))
	}
	if text == "" {
		return nil, attachments
	}
	quoted := &QuotedMessage{Text: text, FromBot: raw.SenderType == "app"}
	quoted.OtherBot = quoted.FromBot && w.quotedIsOtherBot(raw)
	if !quoted.FromBot && raw.SenderID != "" && w.resolver != nil {
		if identity, err := w.resolver.Resolve(lookupCtx, raw.SenderID); err == nil {
			quoted.SenderName = identity.UserName
			quoted.SenderUserID = identity.UserID
		}
	}
	if quoted.SenderName == "" && !quoted.FromBot {
		quoted.SenderName = "群成员"
	}
	return quoted, attachments
}

// quotedIsOtherBot 判断这条机器人消息是不是**别的**机器人发的。
//
// 只在 Lark 明确以 app_id 形态给出发送方、且我们知道自己的 app_id 时才下结论；
// 任何一个条件不满足就返回 false，退回旧标注——宁可少标一次，也不要把 Abee 自己的回复
// 误标成别人的（那会让「把上面那条改一下」这类指代失灵）。
func (w *Worker) quotedIsOtherBot(raw LarkMessage) bool {
	self := strings.TrimSpace(w.selfAppID)
	sender := strings.TrimSpace(raw.SenderID)
	if self == "" || sender == "" || !strings.EqualFold(strings.TrimSpace(raw.SenderIDType), "app_id") {
		return false
	}
	return !strings.EqualFold(sender, self)
}

// quotedContent 把被引用那条消息读成「一句人话 + 它带的附件」。
//
// 不能直接用 normalize.ParseContent：im/v1 messages.get 回来的 post 正文是
// {"title":..,"content":[[...]]} 这种**不带语言层的裸形状**，SDK 只认包了 zh_cn 的那种，
// 裸形状直接退化成 "[rich text message]"（同一份内容包上 zh_cn 它就解析得动，实测对比过）。
// 2026-09-19 Jory 在群里引用一条消息实测，Abee 收到的就是这个占位符，只好回
// 「引用内容显示为「[rich text message]」…我这边读不到具体的文字内容」。
// 群里但凡 @ 过人的消息都是 post，这条路等于对最常见的引用场景全盲。
// 正文解析走我们自己的 parsePostContent（两种形状它都认）。
//
// 图片/文件消息也不当"读不到"丢掉：引用一张图问"这个怎么回事"是真实用法。
// 除了给一句说得清是什么的描述，附件键也一并交出去——调用方要拿它把文件真正取下来，
// 因为群里文件消息带不了 @，引用是把文件交给 Abee 的唯一通路。
func quotedContent(msgType, content string) (string, []LarkAttachment) {
	switch strings.TrimSpace(msgType) {
	case "interactive":
		return VisibleCardText(content), nil
	case "post":
		// bot 传 nil：这是别人的历史消息，正文里的 @机器人 原样保留才看得懂上下文。
		parsed := parsePostContent(content, nil)
		desc := attachmentSummary(parsed.Attachments)
		if text := strings.TrimSpace(parsed.Text); text != "" {
			if desc != "" {
				return text + " " + desc, parsed.Attachments
			}
			return text, parsed.Attachments
		}
		return desc, parsed.Attachments
	case "image", "file", "media", "audio", "video":
		attachments := parseSingleAttachment(msgType, content)
		return attachmentSummary(attachments), attachments
	}
	// Lark's get-message response can label a quoted card with a transport-specific
	// type while still returning the card JSON body. Prefer the visible card text
	// shape before falling back to the generic SDK parser.
	if cardText := VisibleCardText(content); cardText != "" {
		return cardText, nil
	}
	// 其余类型（text 等）SDK 解析得动。"[rich text message]" 那个占位符只出自它的 post
	// 分支，而 post 在上面就被截走了，这里不会再见到。
	parsed, _ := normalize.ParseContent(msgType, content)
	return strings.TrimSpace(parsed), nil
}

// VisibleCardText keeps only text that Lark rendered on an interactive card.
// The model needs the body of a quoted daily card, not its action/config JSON.
func VisibleCardText(content string) string {
	if len(content) > 128*1024 {
		return ""
	}
	var readBack struct {
		Title    string `json:"title"`
		Elements [][]struct {
			Tag  string `json:"tag"`
			Text string `json:"text"`
			Href string `json:"href"`
		} `json:"elements"`
	}
	if json.Unmarshal([]byte(content), &readBack) == nil && readBack.Title != "" {
		lines := []string{strings.TrimSpace(readBack.Title)}
		for _, line := range readBack.Elements {
			var parts []string
			for _, span := range line {
				switch span.Tag {
				case "text":
					parts = append(parts, span.Text)
				case "a":
					if strings.HasPrefix(span.Href, "https://") || strings.HasPrefix(span.Href, "http://") {
						parts = append(parts, "["+span.Text+"]("+span.Href+")")
					} else {
						parts = append(parts, span.Text)
					}
				}
			}
			if text := strings.TrimSpace(strings.Join(parts, "")); text != "" {
				lines = append(lines, text)
			}
		}
		return limitVisibleCardText(strings.Join(lines, "\n"))
	}
	var card struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Elements []struct {
			Tag  string `json:"tag"`
			Text struct {
				Content string `json:"content"`
			} `json:"text"`
		} `json:"elements"`
	}
	if json.Unmarshal([]byte(content), &card) != nil {
		return ""
	}
	parts := make([]string, 0, len(card.Elements)+1)
	if title := strings.TrimSpace(card.Header.Title.Content); title != "" {
		parts = append(parts, title)
	}
	for _, element := range card.Elements {
		if element.Tag == "div" {
			if body := strings.TrimSpace(element.Text.Content); body != "" {
				parts = append(parts, body)
			}
		}
	}
	return limitVisibleCardText(strings.Join(parts, "\n"))
}

func limitVisibleCardText(text string) string {
	result := []rune(text)
	if len(result) > 8000 {
		result = result[:8000]
	}
	return string(result)
}

// attachmentSummary 把引用到的图片/文件说成一句人话，没有附件就返回空串。
func attachmentSummary(attachments []LarkAttachment) string {
	if len(attachments) == 0 {
		return ""
	}
	parts := make([]string, 0, len(attachments))
	for _, a := range attachments {
		if a.Type == "image" {
			parts = append(parts, "[图片]")
			continue
		}
		if name := strings.TrimSpace(a.Name); name != "" {
			parts = append(parts, "[文件："+name+"]")
			continue
		}
		parts = append(parts, "[文件]")
	}
	return strings.Join(parts, " ")
}

// parentMessageID 从原始事件里取 parent_id（仅回复/引用场景有值）。
func parentMessageID(message *channeltypes.NormalizedMessage) string {
	event, ok := message.RawEvent.(*larkim.P2MessageReceiveV1)
	if !ok || event == nil || event.Event == nil || event.Event.Message == nil {
		return ""
	}
	return strings.TrimSpace(valueOrEmpty(event.Event.Message.ParentId))
}

func (w *Worker) finishReply(message *channeltypes.NormalizedMessage, stream channeltypes.StreamController, reply string) {
	reply = compactCodriveLinks(reply, w.service.config.BoardBaseURL)
	// Mention the original Lark sender only in the final group answer.
	mention := ""
	if message.ChatType == "group" && message.UserID != "all" {
		mention = message.UserID
	}
	// A timeout/cancellation must still be able to replace the loading placeholder.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if stream != nil {
		if err := stream.UpdateCard(ctx, replyCardWithMention(reply, mention)); err == nil {
			log.Printf("Lark reply updated: source_message_id=%s", message.MessageID)
			return
		} else {
			log.Printf("Lark final card update failed: message_id=%s: %v", message.MessageID, dependencyErrorClass(err))
		}
	}
	// Updating failed or card creation was unavailable: retain the final answer as a normal reply.
	fallbackCtx, cancelFallback := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelFallback()
	if mention == "" {
		w.sendReply(fallbackCtx, message, fallbackMarkdown(reply))
		return
	}
	_, err := w.channel.Send(fallbackCtx, &channeltypes.SendInput{
		ChatID: message.ChatID, ReplyMessageID: message.MessageID,
		Post: fallbackPostWithMention(reply, mention),
	})
	if err != nil {
		log.Printf("reply to Lark failed: %v", dependencyErrorClass(err))
		return
	}
	log.Printf("Lark reply sent: source_message_id=%s", message.MessageID)
}

func (w *Worker) sendReply(ctx context.Context, message *channeltypes.NormalizedMessage, reply string) bool {
	_, sendErr := w.channel.Send(ctx, &channeltypes.SendInput{
		ChatID:         message.ChatID,
		Markdown:       reply,
		ReplyMessageID: message.MessageID,
	})
	if sendErr != nil {
		log.Printf("reply to Lark failed: %v", dependencyErrorClass(sendErr))
		return false
	}
	log.Printf("Lark reply sent: source_message_id=%s", message.MessageID)
	return true
}

// Run blocks until the SDK channel exits or Backend cancellation triggers a graceful stop.
func (w *Worker) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	w.mu.Lock()
	w.ctx = ctx
	w.mu.Unlock()
	if w.dailyQueries != nil {
		w.jobs.Add(1)
		go func() { defer w.jobs.Done(); w.dailyQueries.Run(ctx) }()
	}
	defer func() {
		w.mu.Lock()
		w.closed = true
		cancel()
		w.mu.Unlock()
		w.jobs.Wait()
	}()
	startResult := make(chan error, 1)
	go func() {
		startResult <- w.channel.Start(ctx)
	}()

	select {
	case err := <-startResult:
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	case <-ctx.Done():
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.channel.Stop(stopCtx); err != nil {
			return fmt.Errorf("stop Lark channel: %w", err)
		}
		if err := <-startResult; err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	}
}

// userFacingAttachmentIssue 把值得告诉用户的附件失败原因剥出来（去掉 sentinel 前缀）。
// 网络/权限这类用户无能为力的错误返回 false，只进日志。
func userFacingAttachmentIssue(err error) (string, bool) {
	for _, sentinel := range []error{ErrUnsupportedAttachment, ErrAttachmentTooLarge} {
		if errors.Is(err, sentinel) {
			return strings.TrimPrefix(err.Error(), sentinel.Error()+": "), true
		}
	}
	return "", false
}
