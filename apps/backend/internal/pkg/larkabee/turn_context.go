package larkabee

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/tracing"
)

// 一轮 Lark 对话的关联锚点（REQ-5209 / 2.1）。
//
// 解决的是"两族日志拼不起来"：
//   - 流诊断行（lark_abee_stream）有 request_id / thread_id，但没有 message_id，
//     拿着群里那条消息找不到对应的轮次；
//   - 失败兜底行只有 message_id，没有 request_id，反过来也找不到。
//
// 2026-09-24 生产两次「Abee 这次处理失败了」就卡在这：我方日志与 limen 日志之间
// 没有任何共同的 join key，只能靠时间窗人工猜。
//
// 做法是在每轮消息入口生成一个 TurnID，随 ctx 一路带到出站请求与各处日志：
//   - 出站同时设 X-Request-Id 与 X-Gate-Trace-Id；
//   - limen 的 TraceHeaderNormalizationMiddleware 优先采纳 x-gate-trace-id 作为它的
//     trace_id（缺失才回退 traceparent、再缺才自己生成 uuid4），
//     所以我方的 TurnID 会原样出现在 limen 的 agent_action 日志里。
//     一个 id 贯穿两边，不用维护两套编号。
//
// 走 context 而不是改函数签名：newRequest 有三个调用点（run / UploadFiles / doJSON），
// 它们都已经在传 ctx，挂在 ctx 上改动面最小，也不会有人漏传一个参数就静默退化。

type turnContextKey struct{}

// TurnContext 是一轮对话的身份。零值可用：各字段为空时调用方按"没有锚点"处理。
type TurnContext struct {
	// TurnID 本轮的唯一锚点，同时作为 X-Request-Id 与 X-Gate-Trace-Id 发给 limen。
	TurnID string
	// MessageID / ChatID 是 Lark 侧的坐标，用来从群里那条消息反查本轮。
	MessageID string
	ChatID    string
}

// NewTurnContext 为一条 Lark 消息生成锚点。
//
// TurnID 刻意**不**复用 message_id：同一条消息可能因为用户确认、重试而发起多轮 run，
// 复用会让多轮挤在同一个 id 下，正是我们要避免的"分不清哪一轮"。
func NewTurnContext(messageID, chatID string) TurnContext {
	return TurnContext{
		TurnID:    tracing.New(),
		MessageID: strings.TrimSpace(messageID),
		ChatID:    strings.TrimSpace(chatID),
	}
}

// WithTurnContext 把锚点挂到 ctx 上。
func WithTurnContext(ctx context.Context, turn TurnContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, turnContextKey{}, turn)
}

// TurnContextFrom 取出锚点；没有时返回零值，调用方自行兜底。
func TurnContextFrom(ctx context.Context) TurnContext {
	if ctx == nil {
		return TurnContext{}
	}
	turn, _ := ctx.Value(turnContextKey{}).(TurnContext)
	return turn
}

// logFields 返回结构化日志用的键值。只放坐标，不放消息正文/凭证——
// 与 stream_diagnostics 的 allowlist 纪律一致。
func (t TurnContext) logFields() map[string]any {
	fields := map[string]any{}
	if t.TurnID != "" {
		fields["request_id"] = t.TurnID
		// 与 limen 日志里的字段同名，方便两边对着搜。
		fields["trace_id"] = t.TurnID
	}
	if t.MessageID != "" {
		fields["message_id"] = t.MessageID
	}
	if t.ChatID != "" {
		fields["chat_id"] = t.ChatID
	}
	return fields
}

// logTurnEvent 打一条带本轮坐标的结构化日志。
//
// 与 stream_diagnostics.emit 输出同一组坐标键（request_id / trace_id / message_id / chat_id），
// 这样"从群里那条消息出发"和"从 limen 那一轮出发"两个方向都能查到对方。
//
// extra 里只放能公开的判据（错误信息、计数之类），不放消息正文与凭证——
// 与 stream_diagnostics 头部的 allowlist 纪律一致。
func logTurnEvent(ctx context.Context, event string, extra map[string]any) {
	payload := TurnContextFrom(ctx).logFields()
	payload["event"] = event
	// Only the error category is accepted from callers. Additional arbitrary
	// values must not override correlation keys or reach fallback formatting.
	if value, present := extra["error"]; present {
		if cause, ok := value.(error); ok {
			payload["error"] = dependencyErrorClass(cause)
		} else {
			payload["error"] = "dependency_failed"
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		// Never fall back to dumping caller-controlled values.
		log.Printf("%s: log serialization failed", event)
		return
	}
	log.Print(string(data))
}
