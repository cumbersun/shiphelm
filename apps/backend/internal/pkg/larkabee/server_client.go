package larkabee

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/pkg/limensandbox"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"gateai_aicp/apps/backend/internal/pkg/tracing"
)

const limenAPIPrefix = "/limen/api/v1"

// ErrUserSessionRequired 表示本渠道要求以 @ 者本人身份调平台，但这一轮没拿到委托会话。
// 宁可整条失败，也不拿共享凭证顶上——那等于用别人的身份读写。
var ErrUserSessionRequired = errors.New("Lark channel requires a per-user delegated session")

// larkSourceHeaderValue 是 Lark 渠道的 X-Gate-Ai-Source 来源标识（Jory 2026-09-18 拍板），
// 与浏览器代理的 limenproxy.SourceHeaderValue（codriver-abee）区分，便于 limen 侧按入口归因。
const larkSourceHeaderValue = "codriver-lark-abee"

// ServerClientConfig configures the Backend-owned Limen client used by the Lark channel.
type ServerClientConfig struct {
	// Optional current configuration evidence only, never Task authorization.
	DoneReactionConfigured func(context.Context) bool `json:"-"`

	// Optional read-only refresh of selected frozen cards. The implementation
	// must revalidate this turn's actor/message/group; it may never send or write.
	PublishedCardReplay func(context.Context, AskInput, []string) (map[string]string, error) `json:"-"`
	// CancelOnDisconnect stops disposable read-only jobs when their caller leaves.
	// Interactive/write-capable conversations retain the default continue policy.
	CancelOnDisconnect bool
	RunBudget          RunBudget
	// DisableThinking sends configurable.thinking_enabled=false on every run.
	// Limen accepts only false for this key, so false here omits it entirely.
	DisableThinking bool

	SandboxBaseURL string
	BaseURL        string
	AssistantID    string
	ModelName      string
	TextExpertKey  string
	ExpertKey      string
	AccessToken    string
	// LimenToken 是 limen 平台给「Codriver Abee」这条业务发放的接入令牌（GA-1887，Nacos `Limen.Token`），
	// 以 X-Limen-Token 头随每个请求带上；limen 自 2026-09-10 起校验，缺了 runs/stream 直接 403 model_token_denied。
	// 与 AccessToken（X-Limen-Codrive-Token，agent-mcp 的用户凭证）是两把不同的令牌，不能混用。
	LimenToken string
	SpaceID    string
	// RequireUserSession 表示本渠道以「@ 者本人」的身份调平台。置位后 AccessToken 这把
	// 共享凭证只能当启动期配置校验用，绝不在缺少委托会话时顶上——接线出错就该整条失败，
	// 而不是安静地用别人的身份去读写。
	RequireUserSession bool
	// Conversations 把会话状态（limen 线程 + 写前确认票）放到进程之外。**可选**：
	// 为 nil 时退回纯内存，行为与从前一致（本地联调、单测都不必接库）。
	// 接上之后，换实例接管 / 发版重启 / 空闲 TTL / LRU 淘汰都不再抹掉用户的上下文。
	Conversations ConversationRepository
}

// ServerClient invokes Limen directly from Backend without routing through the browser proxy.
type ServerClient struct {
	config        ServerClientConfig
	http          *http.Client
	conversations *conversationStore
}

// NewServerClient validates the server-side identity boundary and creates a Limen client.
func NewServerClient(config ServerClientConfig, httpClient *http.Client) (*ServerClient, error) {
	if config.RunBudget != (RunBudget{}) && !config.CancelOnDisconnect {
		return nil, errors.New("run budget requires disposable cancellation")
	}
	config.BaseURL = strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	config.AssistantID = strings.TrimSpace(config.AssistantID)
	config.ModelName = strings.TrimSpace(config.ModelName)
	config.ExpertKey = strings.TrimSpace(config.ExpertKey)
	config.AccessToken = strings.TrimSpace(config.AccessToken)
	config.LimenToken = strings.TrimSpace(config.LimenToken)
	config.SpaceID = strings.TrimSpace(config.SpaceID)

	parsed, err := url.ParseRequestURI(config.BaseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("Limen base URL is required and must be absolute")
	}
	if config.AssistantID == "" {
		return nil, errors.New("Limen assistant ID is required")
	}
	if config.SpaceID != "" {
		if _, err := uuid.Parse(config.SpaceID); err != nil {
			return nil, errors.New("Codrive space ID must be a valid UUID")
		}
	}
	if config.ModelName == "" {
		config.ModelName = defaultModelName
	}
	if httpClient == nil {
		// SSE may remain active while the agent executes tools. Its lifetime is
		// controlled by the caller context, not a total HTTP timeout.
		httpClient = &http.Client{}
	}
	store := newConversationStore()
	store.repo = config.Conversations
	return &ServerClient{config: config, http: httpClient, conversations: store}, nil
}

// Ask reuses a process-local conversation mapping; callers without a key remain isolated.
func (c *ServerClient) Ask(ctx context.Context, input AskInput) (string, error) {
	return c.ask(ctx, input, nil)
}

// AskWithSnapshot is for isolated verification runs that must inspect actual
// tool calls. It never resumes an interactive conversation or persists a
// snapshot; callers must treat tool contents as sensitive transient data.
func (c *ServerClient) AskWithSnapshot(ctx context.Context, input AskInput) (string, []map[string]any, error) {
	if strings.TrimSpace(input.ConversationID) != "" || input.Reset {
		return "", nil, errors.New("tool evidence requires a one-shot Limen run")
	}
	threadID, err := c.createThread(ctx, input.UserID, input.SessionToken)
	if err != nil {
		return "", nil, err
	}
	return c.run(ctx, threadID, input, nil)
}

// AskStream emits replacement answer snapshots without changing legacy Ask callers.
// onText must be non-blocking; an empty snapshot invalidates the previous draft.
func (c *ServerClient) AskStream(ctx context.Context, input AskInput, onText func(string)) (string, error) {
	return c.ask(ctx, input, onText)
}

// PendingInterruptFor 返回某个会话上一轮遗留的澄清 / 待确认状态，供 Service 翻译用户这一轮的话。
// 内存里没有就查库——票是落了库的，不能因为换了实例或重启就当它不存在。
func (c *ServerClient) PendingInterruptFor(ctx context.Context, conversationID, userID string) *PendingInterrupt {
	if conversationID == "" {
		return nil
	}
	return c.conversations.pendingForResolved(ctx, conversationKey{conversationID, userID})
}

// errRunMayBeInFlight 标记「这一轮的 run 可能仍在 limen 侧继续执行」。run 请求带
// on_disconnect=continue，断流后远端不会停，所以这类错误必须丢弃线程映射，避免下一轮与它重叠。
// 反过来，请求根本没发出去、limen 用 4xx 明确拒绝、或流正常结束只是没有正文（ErrEmptyAbeeReply）
// 这三类远端都没有活着的 run，丢线程只会白白抹掉这个人在这个群里的全部聊天记录。
var errRunMayBeInFlight = errors.New("Abee run may still be executing remotely")

func (c *ServerClient) ask(ctx context.Context, input AskInput, onText func(string)) (string, error) {
	if input.ConversationID != "" {
		key := conversationKey{input.ConversationID, input.UserID}
		entry, release, err := c.conversations.acquire(ctx, key)
		if err != nil {
			return "", err
		}
		defer release()
		// 拿到 gate 之后再回填：此刻本实例是这条会话的唯一写者。
		// 有了它，换实例接管 / 发版重启 / TTL 淘汰之后，用户仍能接着上一轮说下去。
		c.conversations.hydrate(ctx, key, entry)
		if input.Reset {
			entry.threadID = ""
			c.conversations.setPending(key, nil)
			c.conversations.persist(ctx, key, entry)
			return newConversationReply, nil
		}
		if entry.threadID == "" {
			entry.threadID, err = c.createThread(ctx, input.UserID, input.SessionToken)
			if err != nil {
				return "", err
			}
		}
		reply, pending, snapshot, err := c.runWithPending(ctx, entry.threadID, input, onText)
		firstErr := err
		if err == nil {
			reply, pending, err = c.ensureApprovalsExecuted(ctx, entry.threadID, input, reply, pending, snapshot, onText)
		}
		if httpErr, rejected := rejectedBeforeRun(firstErr); rejected {
			err = fmt.Errorf("%w: %w", errTurnRejected, firstErr)
			if httpErr.Guidance.Action != upstreamActionReset {
				// 请求没被接受，这一轮什么都没发生：线程和待确认票原样留着，用户稍后再发一次即可。
				return reply, err
			}
			// ISH 明确说这条会话不能再用：换一条新会话。带着批准的那一轮不重发——票属于旧会话。
			entry.threadID = ""
			c.conversations.setPending(key, nil)
			pending = nil
			log.Printf("lark thread reset by upstream: key=%s code=%s", keyFingerprint(key), httpErr.Code)
			if len(input.Approvals) == 0 {
				if entry.threadID, err = c.createThread(ctx, input.UserID, input.SessionToken); err == nil {
					reply, pending, _, err = c.runWithPending(ctx, entry.threadID, input, onText)
				}
			}
		}
		c.conversations.setPending(key, pending)
		// A disconnected run may still execute remotely. Never overlap it with a new turn.
		// 只对「可能还在跑」的错误丢线程；其余错误保留，否则一次空回复就抹掉整段聊天记录。
		if errors.Is(err, errRunMayBeInFlight) {
			interruptedThread := entry.threadID
			entry.threadID = ""
			c.conversations.setPending(key, nil)
			if c.conversations.clearInterrupted(ctx, key, entry, interruptedThread) {
				return reply, err
			}
		}
		// 线程与票都可能在这一轮变过，统一在这里落库，别散在各个分支里漏写。
		c.conversations.persist(ctx, key, entry)
		return reply, err
	}
	if input.Reset {
		return newConversationReply, nil
	}
	threadID, err := c.createThread(ctx, input.UserID, input.SessionToken)
	if err != nil {
		return "", err
	}
	reply, _, _, err := c.runWithPending(ctx, threadID, input, onText)
	return reply, err
}

// fabricatedConfirmationNotice 是模型自己编了一张确认卡、却没真的发起写操作时补的纠正话术。
//
// 2026-09-22 test e2e 实测（BUG-2947 改严重程度）：同一段会话里成功确认过一次之后，模型会
// 照着上一张卡的样子再写一张**纯文本**的「待确认操作…回复「确认」我就执行」，但这一轮根本
// 没有调用写工具，于是没有确认票。用户回「确认」时后台空空如也，只会收到「没有待确认的
// 操作」，这笔写入就无声地丢了——比直接报错更糟，因为人和模型都以为它在等确认。
// 库里可证：BUG-2947 severity 始终是 major，同时段 audit_logs 里没有任何 AGENT_BUG_UPDATE。
//
// 悬浮窗没有这个问题：那里的确认卡是真的 UI 组件，模型仿造不出来；Lark 里卡片只是文本，
// 真卡假卡对用户完全一样，所以必须由服务端来拆穿。
const fabricatedConfirmationNotice = "\n\n⚠️ 说明：我这一轮并没有真正发起这笔写操作（没有拿到确认票），上面那张确认卡不作数。请把刚才那句需求原样再发一次。"

// confirmationPromptPattern 匹配「回复「确认」」这类邀请用户批准的话术，各种引号都认。
var confirmationPromptPattern = regexp.MustCompile(`回复\s*[「『"“]?\s*确认`)

// looksLikeConfirmationCard 只在 pending 为空时才问得有意义——真有确认票时这段文案本来就
// 该出现（renderPending 自己也会写），那不是问题。
func looksLikeConfirmationCard(reply string) bool {
	return confirmationPromptPattern.MatchString(reply)
}

// approvalNotExecutedNotice 是催过一次仍然没执行时给用户的交代。宁可明说失败，也不要
// 让人以为已经写好了——无声丢失是这一族缺陷里最贵的一种。
const approvalNotExecutedNotice = "\n\n⚠️ 这笔写操作仍然没有执行成功。请把刚才那句需求原样再发一次。"

// approvalsExecuted 判断这一轮到底有没有把批准过的那几张票用出去。
// 判据是 confirm_token 是否出现在某次工具调用的入参里——这是客观信号，
// 不看模型嘴上怎么说（2026-09-22 实测：它会一边说"已完成"一边什么都没做）。
func approvalsExecuted(snapshot []map[string]any, approvals []ConfirmationTicket) bool {
	for _, ticket := range approvals {
		if !confirmTokenConsumed(snapshot, ticket.ConfirmToken) {
			return false
		}
	}
	return true
}

// approvalNudgePrompt 点名催办。措辞要具体到工具名与票面，模型才没有含糊空间。
func approvalNudgePrompt(approvals []ConfirmationTicket) string {
	var b strings.Builder
	b.WriteString("[系统提醒] 你上一步没有调用任何工具，这笔写操作至今没有执行，用户还在等。")
	b.WriteString("现在立刻调用下面的工具，参数与你之前那次**完全一致**，confirm_token 原样填上。")
	b.WriteString("不要再输出确认卡，不要再问用户，直接调用：")
	for i, t := range approvals {
		if len(approvals) > 1 {
			b.WriteString(fmt.Sprintf("\n%d) ", i+1))
		} else {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("%s，confirm_token：%s", t.Tool, t.ConfirmToken))
	}
	return b.String()
}

// ensureApprovalsExecuted 是 Lark 侧确认流程的兜底：用户已经批准了，模型却没去调工具。
//
// 悬浮窗不需要这一层——那里确认是前端代码拿原参数重放，不经过模型。Lark 里没有按钮，
// 批准只能翻译成一句话请模型自己再调一次，而它会漏（2026-09-22 实测 bug 1/3、project 1/2）。
// 漏掉时库里没有变化、审计里没有记录，用户却以为写好了，这是最贵的一种失败。
//
// 这里只催**一次**：催完还不做就如实告诉用户没执行，不做无限重试（每次都是一次真实的模型调用）。
// 根治要让确认票带上原始参数、由服务端直接重放，把模型移出这一步——那是另一个需求。
func (c *ServerClient) ensureApprovalsExecuted(
	ctx context.Context, threadID string, input AskInput,
	reply string, pending *PendingInterrupt, snapshot []map[string]any, onText func(string),
) (string, *PendingInterrupt, error) {
	if len(input.Approvals) == 0 || approvalsExecuted(snapshot, input.Approvals) {
		return reply, pending, nil
	}
	retry := input
	retry.Prompt = approvalNudgePrompt(input.Approvals)
	retry.Files = nil     // 附件只属于用户那一轮，别跟着催办重传一遍
	retry.Approvals = nil // 只催一次，杜绝递归
	retryReply, retryPending, retrySnapshot, err := c.runWithPending(ctx, threadID, retry, onText)
	if err != nil {
		// A technical failure cannot prove the approved write did not happen.
		// Propagate it so an in-flight retry also clears only its old mapping.
		return "", nil, err
	}
	if strings.TrimSpace(retryReply) != "" {
		reply, pending = retryReply, retryPending
	}
	if !approvalsExecuted(retrySnapshot, input.Approvals) {
		reply += approvalNotExecutedNotice
	}
	return reply, pending, nil
}

// runWithPending 在 run 之上补一层：这一轮如果停在澄清卡 / 写前确认上，把它投影成
// Lark 能显示的纯文本，并把状态交回调用方记住，下一轮据此翻译用户的回复。
func (c *ServerClient) runWithPending(ctx context.Context, threadID string, input AskInput, onText func(string)) (string, *PendingInterrupt, []map[string]any, error) {
	reply, snapshot, err := c.run(ctx, threadID, input, onText)
	if err == nil {
		if frozen, matched, replayErr := replayPublishedDailyCard(reply, snapshot); matched {
			turn := TurnContextFrom(ctx)
			if errors.Is(replayErr, errDailyCardNeedsFreshRead) && c.config.PublishedCardReplay != nil && turn.MessageID != "" && turn.ChatID != "" && input.UserID != "" {
				ids, _, parseErr := dailyCardSelection(reply)
				if parseErr == nil {
					readCtx, stop := context.WithTimeout(ctx, 8*time.Second)
					texts, readErr := c.config.PublishedCardReplay(readCtx, input, ids)
					stop()
					if readErr == nil {
						frozen, replayErr = dailyCardSelectedTexts(ids, texts)
					}
				}
			}
			if replayErr != nil {
				return "", nil, snapshot, replayErr
			}
			if onText != nil {
				onText(frozen)
			}
			return frozen, nil, snapshot, nil
		}
	}
	pending := detectPendingInterrupt(snapshot)
	if err != nil {
		// 停在澄清卡上时模型不会再产出正文，run 会返回「没有回答」——那不是故障。
		if errors.Is(err, ErrEmptyAbeeReply) && pending != nil {
			return renderPending(pending), pending, snapshot, nil
		}
		return reply, nil, snapshot, err
	}
	if pending == nil && looksLikeConfirmationCard(reply) {
		// 模型摆了一张假卡：没有票，用户回「确认」会掉进空处。当场拆穿，别让写入无声丢掉。
		return reply + fabricatedConfirmationNotice, nil, snapshot, nil
	}
	if pending != nil {
		if rendered := renderPending(pending); rendered != "" {
			// 模型自己已经把要确认的事说清楚时，不重复贴一遍摘要，只补一句怎么继续。
			if strings.TrimSpace(reply) == "" || isLimenInterruptedReply(reply) {
				reply = rendered
			} else if pending.Kind == PendingConfirmation {
				reply += "\n\n回复「确认」我就执行；回复「取消」则不执行。"
			} else {
				reply += "\n\n" + rendered
			}
		}
	}
	return reply, pending, snapshot, nil
}

func (c *ServerClient) createThread(ctx context.Context, userID, sessionToken string) (string, error) {
	body := map[string]any{
		"metadata": map[string]any{
			"source":        "abee",
			"entry":         "lark",
			"create_source": "codrive-abee-lark",
		},
	}
	var response struct {
		ThreadID string `json:"thread_id"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/threads", body, &response, userID, sessionToken); err != nil {
		return "", fmt.Errorf("create Abee thread: %w", err)
	}
	if strings.TrimSpace(response.ThreadID) == "" {
		return "", errors.New("create Abee thread: response has no thread_id")
	}
	return response.ThreadID, nil
}

func (c *ServerClient) run(ctx context.Context, threadID string, input AskInput, onText func(string)) (reply string, snapshot []map[string]any, err error) {
	configurable := map[string]any{
		"model_name":          c.config.ModelName,
		"title_enabled":       false,
		"suggestions_enabled": false,
	}
	if c.config.DisableThinking {
		configurable["thinking_enabled"] = false
	}
	expertKey := c.config.ExpertKey
	if len(input.Files) == 0 && strings.TrimSpace(c.config.TextExpertKey) != "" {
		expertKey = c.config.TextExpertKey
	}
	if expertKey != "" {
		configurable["expert_mode"] = []string{expertKey}
	}
	prompt := input.Prompt
	if input.ConversationID != "" && TurnContextFrom(ctx).ChatID != "" {
		prompt += dailyCardReplayInstruction
		if turn := TurnContextFrom(ctx); turn.MessageID != "" && input.UserID != "" && c.config.DoneReactionConfigured != nil {
			prompt += todoCompletionCapabilitiesBlock(c.config.DoneReactionConfigured(ctx))
		}
	}
	input.Prompt = prompt
	human := map[string]any{"type": "human", "content": input.ModelPrompt()}
	if len(input.Files) > 0 {
		// 与悬浮窗一致：附件对象原样放 additional_kwargs.files，limen 按 is_current_turn_upload 消费。
		human["additional_kwargs"] = map[string]any{"files": input.Files}
	}
	body := map[string]any{
		"assistant_id": c.config.AssistantID,
		"input": map[string]any{
			"messages": []map[string]any{human},
		},
		"config":           map[string]any{"configurable": configurable},
		"stream_mode":      []string{"values"},
		"stream_resumable": true,
		"on_disconnect":    "continue",
	}
	if c.config.CancelOnDisconnect {
		body["on_disconnect"] = "cancel"
	}
	if onText != nil {
		body["stream_mode"] = []string{"messages-tuple", "values"}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", nil, fmt.Errorf("encode Abee run request: %w", err)
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/threads/"+url.PathEscape(threadID)+"/runs/stream", bytes.NewReader(payload), input.UserID, input.SessionToken)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	diagnostics := newStreamDiagnostics(req.Header.Get("X-Request-Id"), threadID, TurnContextFrom(ctx))
	defer func() { diagnostics.finish(err) }()
	resp, err := c.roundTrip(req)
	if err != nil {
		// 连接可能已把请求送达后才断，无法断定远端有没有起 run，按「在跑」从严处理。
		return "", nil, fmt.Errorf("call Abee run stream: %w: %w", errRunMayBeInFlight, &dependencyError{operation: "Limen transport", cause: err})
	}
	defer resp.Body.Close()

	diagnostics.status = resp.StatusCode
	diagnostics.emit("response_headers")
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		// 4xx 是 limen 明确拒绝，一定没起 run，线程留着；5xx 可能出自网关而上游已经在跑，从严。
		httpErr := newLimenHTTPError(resp)
		if resp.StatusCode >= http.StatusInternalServerError {
			return "", nil, fmt.Errorf("call Abee run stream: %w: %w", errRunMayBeInFlight, httpErr)
		}
		return "", nil, fmt.Errorf("call Abee run stream: %w", httpErr)
	}
	// 业务方负责回收预热 Pod；必须在 SSE 消费结束后，不能在收到响应头时关闭。
	defer limensandbox.ReleaseAndLog(ctx, c.config.SandboxBaseURL, expertKey,
		limensandbox.Session{AccountID: req.Header.Get("X-Gate-Account-Id"), UserID: req.Header.Get("X-Gate-User-Id"), ThreadID: threadID})
	// 两条路都走同一个解析器：它额外交回最后一次 values 快照，调用方据此判断这一轮
	// 是不是停在澄清卡 / 写前确认上（非流式那条路以前拿不到快照，会把澄清误判成故障）。
	var publish func(string)
	if onText != nil {
		publish = func(text string) {
			// Structured final responses are interpreted after complete tool evidence.
			// Do not flash a partial card selector into the user-facing stream.
			if strings.HasPrefix(strings.TrimSpace(text), "{") {
				return
			}
			diagnostics.answer(text)
			onText(text)
		}
	}
	reply, snapshot, err = readAssistantStreamSnapshots(resp.Body, publish, diagnostics.event, newRunBudgetGuard(c.config.RunBudget))
	if err != nil {
		if errors.Is(err, ErrRunBudgetExceeded) {
			_ = resp.Body.Close()
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return reply, snapshot, fmt.Errorf("read Abee run stream: %w: %w", errRunMayBeInFlight, &dependencyError{operation: "Limen stream", cause: err})
	}
	if strings.TrimSpace(reply) == "" {
		return "", snapshot, ErrEmptyAbeeReply
	}
	return strings.TrimSpace(reply), snapshot, nil
}

// UploadFiles 把附件传进 limen 沙箱（POST /uploads，multipart 字段名固定为 files，与悬浮窗
// uploadLimenFiles 一致），返回 limen 的附件对象供 additional_kwargs.files 原样使用。
// Limen validates at most five multipart files per request. Preserve every
// source in order across batches; a partial upload must never reach inference.
func (c *ServerClient) UploadFiles(ctx context.Context, input AskInput, files []UploadFile) ([]map[string]any, error) {
	const maxFilesPerRequest = 5
	var uploaded []map[string]any
	for start := 0; start < len(files); start += maxFilesPerRequest {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := min(start+maxFilesPerRequest, len(files))
		batch, err := c.uploadFilesBatch(ctx, input, files[start:end])
		if err != nil {
			return nil, err
		}
		if len(batch) != end-start {
			return nil, fmt.Errorf("upload to limen: incomplete file batch: expected=%d received=%d", end-start, len(batch))
		}
		uploaded = append(uploaded, batch...)
	}
	return uploaded, nil
}

func (c *ServerClient) uploadFilesBatch(ctx context.Context, input AskInput, files []UploadFile) ([]map[string]any, error) {
	if len(files) == 0 {
		return nil, nil
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, f := range files {
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = "attachment"
		}
		part, err := writer.CreateFormFile("files", name)
		if err != nil {
			return nil, fmt.Errorf("encode upload: %w", err)
		}
		if _, err := part.Write(f.Data); err != nil {
			return nil, fmt.Errorf("encode upload: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("encode upload: %w", err)
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/uploads", &buf, input.UserID, input.SessionToken)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	resp, err := c.roundTrip(req)
	if err != nil {
		return nil, &dependencyError{operation: "upload to limen", cause: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("upload to limen: %w", newLimenHTTPError(resp))
	}
	var response struct {
		FileIDs []map[string]any `json:"file_ids"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&response); err != nil {
		return nil, &dependencyError{operation: "decode upload response", cause: err}
	}
	if len(response.FileIDs) == 0 {
		return nil, errors.New("upload to limen: response has no file_ids")
	}
	return response.FileIDs, nil
}

func (c *ServerClient) doJSON(ctx context.Context, method, path string, requestBody, responseBody any, userID, sessionToken string) error {
	payload, err := json.Marshal(requestBody)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	req, err := c.newRequest(ctx, method, path, bytes.NewReader(payload), userID, sessionToken)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.roundTrip(req)
	if err != nil {
		return &dependencyError{operation: "send request", cause: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return newLimenHTTPError(resp)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(responseBody); err != nil {
		return &dependencyError{operation: "decode response", cause: err}
	}
	return nil
}

// LimenHTTPError 是 Limen / ISH 明确返回的非 2xx 响应。
// Code 只取响应体 {"error":"CODE"} 里通过 limenErrorCodePattern 校验的错误码；
// 响应体其余内容可能夹带上游文本，一律不进错误信息。Error() 保持「HTTP <status>」前缀，
// 依赖该文本的既有调用方不受影响。
// Guidance 是 ISH 附带的中文说明，只用于回复用户，不进 Error()。
type LimenHTTPError struct {
	Status   int
	Code     string
	Guidance upstreamGuidance
}

func (e *LimenHTTPError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return fmt.Sprintf("HTTP %d %s", e.Status, e.Code)
}

const limenErrorBodyLimit = 4 << 10

var limenErrorCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

// newLimenHTTPError 只读响应体前 limenErrorBodyLimit 字节；截断、非 JSON、缺字段或错误码不合规时
// 退回仅含状态码的错误，与改动前一致。
func newLimenHTTPError(resp *http.Response) *LimenHTTPError {
	httpErr := &LimenHTTPError{Status: resp.StatusCode}
	if resp.Body == nil {
		return httpErr
	}
	prefix, err := io.ReadAll(io.LimitReader(resp.Body, limenErrorBodyLimit))
	if err != nil {
		return httpErr
	}
	var payload struct {
		Error  any `json:"error"`
		Reason any `json:"reason"`
		Action any `json:"action"`
	}
	if json.Unmarshal(prefix, &payload) != nil {
		return httpErr
	}
	if code, ok := payload.Error.(string); ok && limenErrorCodePattern.MatchString(code) {
		httpErr.Code = code
		reason, _ := payload.Reason.(string)
		action, _ := payload.Action.(string)
		httpErr.Guidance = checkedGuidance(reason, action)
	}
	return httpErr
}

// roundTrip 把这一次打给 Limen 的 HTTP 记成客户端 Span，并在响应体关闭时结束。
// SSE 的正文是在 Do 返回之后才往下读的，Span 不能在拿到响应头时就结束。
func (c *ServerClient) roundTrip(req *http.Request) (*http.Response, error) {
	started := time.Now()
	operation := limenOperation(req.URL.Path)
	ctx, span := startLimenClientSpan(req)
	resp, err := c.http.Do(req.WithContext(ctx))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "limen request failed")
		span.End()
		metrics.ObserveAbeeLimenCall(operation, "error", time.Since(started))
		return nil, err
	}
	result := limenHTTPResult(resp.StatusCode)
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, resp.Status)
	}
	if resp.Body == nil {
		span.End()
		metrics.ObserveAbeeLimenCall(operation, result, time.Since(started))
		return resp, nil
	}
	resp.Body = &limenSpanBody{ReadCloser: resp.Body, span: span, started: started, operation: operation, result: result}
	return resp, nil
}

func limenOperation(path string) string {
	switch {
	case strings.HasSuffix(path, "/runs/stream"):
		return "runs_stream"
	case strings.HasSuffix(path, "/uploads"):
		return "uploads"
	case strings.HasSuffix(path, "/threads"):
		return "threads"
	default:
		return "other"
	}
}

func limenHTTPResult(status int) string {
	switch {
	case status >= http.StatusInternalServerError:
		return "5xx"
	case status >= http.StatusBadRequest:
		return "4xx"
	default:
		return "2xx"
	}
}

// startLimenClientSpan 的 trace id 用请求上已经定下的 X-Gate-Trace-Id。
// 飞书入站没有上游 Span，这里放一个不导出的远端父 Span，只为让 SDK 沿用这个 trace id。
// 记下来、并写进 traceparent 的，是新建的这一条 limen Span。
func startLimenClientSpan(req *http.Request) (context.Context, trace.Span) {
	ctx := req.Context()
	traceID := strings.TrimSpace(req.Header.Get(tracing.TraceHeader))
	if tid, err := trace.TraceIDFromHex(traceID); err == nil && tid.IsValid() {
		var parentID trace.SpanID
		if _, err := rand.Read(parentID[:]); err == nil && parentID.IsValid() {
			ctx = trace.ContextWithRemoteSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
				TraceID:    tid,
				SpanID:     parentID,
				TraceFlags: trace.FlagsSampled,
				Remote:     true,
			}))
		}
	}
	ctx, span := otel.Tracer("gateai_aicp/larkabee").Start(ctx, "limen",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.request.method", req.Method),
			attribute.String("url.path", req.URL.Path),
			attribute.String("server.address", req.URL.Host),
		),
	)
	if span.SpanContext().TraceID().String() == traceID {
		otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	}
	return ctx, span
}

type limenSpanBody struct {
	io.ReadCloser
	span      trace.Span
	once      sync.Once
	started   time.Time
	operation string
	result    string
}

func (b *limenSpanBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() {
		b.span.End()
		metrics.ObserveAbeeLimenCall(b.operation, b.result, time.Since(b.started))
	})
	return err
}

func (c *ServerClient) newRequest(ctx context.Context, method, path string, body io.Reader, userID, sessionToken string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.config.BaseURL+limenAPIPrefix+path, body)
	if err != nil {
		return nil, &dependencyError{operation: "create Limen request", cause: err}
	}
	// 优先用为 @ 者本人签发的委托会话；没有（未接 AuthCenter 的本地/验证场景）才退回固定凭证。
	codriveToken := strings.TrimSpace(sessionToken)
	if codriveToken == "" {
		if c.config.RequireUserSession {
			return nil, ErrUserSessionRequired
		}
		codriveToken = c.config.AccessToken
	}
	if codriveToken != "" {
		req.Header.Set("X-Limen-Codrive-Token", codriveToken)
	}
	if c.config.LimenToken != "" {
		req.Header.Set("X-Limen-Token", c.config.LimenToken)
	}
	if userID = strings.TrimSpace(userID); userID != "" {
		req.Header.Set("X-Gate-User-Id", userID)
	}
	req.Header.Set("X-Gate-Ai-Source", larkSourceHeaderValue)
	// 本轮锚点：同一个值既当 X-Request-Id，也当 X-Gate-Trace-Id。
	// limen 的 TraceHeaderNormalizationMiddleware 优先采纳 x-gate-trace-id 作为它的 trace_id
	// （缺失才回退 traceparent，再缺才自己 uuid4），所以这个值会原样出现在 limen 的
	// agent_action 日志里——我方日志与 limen 日志因此有了共同的 join key。
	// ctx 里没有锚点时（本地联调、单测直调）现场生成 32 位 hex。
	// 带横杠的 UUID 会被 limen 剥掉再进 Langfuse，和日志对不上，traceparent 也发不出去。
	requestID := TurnContextFrom(ctx).TurnID
	if requestID == "" {
		requestID = tracing.New()
	}
	req.Header.Set("X-Request-Id", requestID)
	req.Header.Set("X-Gate-Trace-Id", requestID)
	// traceparent 不在这里写。Span id 要等 roundTrip 建出客户端 Span 才有，
	// 提前放一个随机 id，发出去的头和云枢上的 Span 对不上。
	// 再发一份带 x-limen- 前缀的（REQ-5209 / 2.4）。
	//
	// 上面那个 X-Gate-Trace-Id 只解决"日志对得上"：limen 会采纳它当自己的 trace_id。
	// 但 limen 的 Render Context（build_render_context）**只收 x-limen- 前缀的入站头**，
	// x-gate-* 进不去，也就没法经「调用上下文·参数模板」透传到它调我方 agent-mcp 的请求上。
	// 要让这一轮的锚点跟着工具调用一路走到 audit_logs，必须用这个前缀。
	//
	// 对侧配置（limen 后台 → 系统 MCP → codrive → 调用上下文）：
	//     X-Codrive-Turn-Id: ${x-limen-codrive-turn-id}
	// 与已在生产跑的 X-Codrive-Space-Id: ${x-limen-codrive-space-id} 是同一套机制。
	// 模板没配时 limen 只是跳过该键，不影响本次请求——降级成"回复里不附链接"。
	req.Header.Set("X-Limen-Codrive-Turn-Id", requestID)
	// 把 Lark 那条消息的坐标也带过去（REQ-5209 / 2.1 收尾）。
	//
	// 为什么用 x-gate- 前缀而不是 x-limen-：LangGraph Server 会把 **x-gate-\* 请求头**
	// 注入 RunnableConfig["metadata"]，而 limen 的 LimenLangfuseHandler 在 on_chain_start
	// 里把这份 metadata（清洗后）原样交给 Langfuse。于是这两个值会成为 Langfuse trace 上
	// **可筛选的 metadata**，群里那条消息就能直接在 limen 侧搜到。
	// x-limen- 前缀只进 Render Context（给 MCP 出站用），到不了 Langfuse。
	//
	// 命名避开了 limen 的敏感键规则（白名单、x-gate-auth- 前缀、**键名含 token**），
	// 否则会被 _sanitize_langfuse_metadata 直接丢掉。
	if turn := TurnContextFrom(ctx); turn.MessageID != "" || turn.ChatID != "" {
		if turn.MessageID != "" {
			req.Header.Set("X-Gate-Codrive-Message-Id", turn.MessageID)
			// System MCP call_context can pass the current Lark message to the
			// daily-summary read tool without asking the model for a chat ID.
			req.Header.Set("X-Limen-Codrive-Message-Id", turn.MessageID)
		}
		if turn.ChatID != "" {
			req.Header.Set("X-Gate-Codrive-Chat-Id", turn.ChatID)
		}
	}
	if c.config.SpaceID != "" {
		req.Header.Set("X-Limen-Codrive-Space-Id", c.config.SpaceID)
	}
	return req, nil
}
