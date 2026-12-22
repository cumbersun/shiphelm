// Package tracing 统一本仓库对外发出的 trace id 形态。
//
// 存在的理由只有一句：**让排查的人只记一个值**。
//
// Abee 有三个入口，都会把请求送到 limen：
//   - Lark @Abee        → internal/pkg/larkabee（长连接 worker）
//   - 网页悬浮窗         ┐
//   - 动态区 @Abee       ┘ → /api/abee/limen/*（internal/handler 的 limen 代理）
//
// limen 侧的规则是固定的：优先采纳入站的 x-gate-trace-id 当自己的 trace_id，
// 缺了才回退 traceparent，再缺才自己生成 uuid4；上报 Langfuse 前还会把它
// 规范化成 32 位小写 hex（W3C traceparent 对 trace-id 的格式要求）。
//
// 由此推出两条硬约束，三个入口必须一致遵守，否则链路就是断的：
//
//  1. **必须发 X-Gate-Trace-Id**。不发，limen 会自己生成一个，我方日志里的
//     X-Request-Id 与 Langfuse 上的 trace id 从此是两个不相干的值。
//  2. **必须是裸 32 位 hex**。发带横杠的 UUID，limen 会把横杠抹掉，
//     同一个值就有了两种写法，查的人得手动转换（还容易抄错）。
package tracing

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"

	"go.opentelemetry.io/otel/trace"
)

// 三个头的名字集中放这里，避免各处手写字符串写岔。
//
// RequestIDHeader 是我方自己的老字段（响应信封 rid 之外，代理也会回设一份）；
// TraceHeader 是 limen 唯一认的那个入站头——发它才有链路，见包注释。
const (
	RequestIDHeader = "X-Request-Id"
	TraceHeader     = "X-Gate-Trace-Id"
)

// traceIDPattern 是 limen 规范化之后能接受的形态：32 位小写 hex。
var traceIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// New 生成一个 32 位小写 hex 的 trace id。
//
// 随机性与 uuid v4 等价（同样 16 字节密码学随机数），只是不套 UUID 的排版——
// 那层横杠到了 limen 一侧注定被抹掉，留着只会制造第二种写法。
func New() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// Normalize 把外部传进来的 trace id 收敛成同一种形态。
//
// 代理层会收到客户端自带的 X-Request-Id，可能是 UUID、可能大小写混杂、
// 也可能是垃圾串。这里按 limen 的规则做同样的规范化：去掉横杠、转小写；
// 结果不是 32 位 hex 就判定为不可用，交给调用方换一个新的。
//
// 与 limen 的 _make_trace_context 保持同一套判定，避免我方认为合法、
// limen 却丢弃（丢弃后它会自己生成，链路照样断）。
func Normalize(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}
	// limen 会剥掉形如 app-<hex> 的非 hex 首段，这里跟着剥一次，口径一致。
	if i := strings.Index(s, "-"); i >= 0 {
		if prefix := s[:i]; !isHex(prefix) {
			s = s[i+1:]
		}
	}
	s = strings.ReplaceAll(s, "-", "")
	if !traceIDPattern.MatchString(s) {
		return "", false
	}
	return s, true
}

// NormalizeOrNew 规范化不成就现生成一个，保证调用方总能拿到可用的值。
func NormalizeOrNew(raw string) string {
	if id, ok := Normalize(raw); ok {
		return id
	}
	return New()
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

// FromRequest 取"这次 HTTP 请求的 trace id"，让所有能看到这条请求的地方共用一个值。
//
// 为什么不是直接 NormalizeOrNew(X-Request-Id)：那样会**凭空造出第二个值**。
// 本进程里早就有一个"这次请求的 id"在对外露面了：
//
//   - 响应信封的 rid 字段（internal/lifecyclehttp.ridFromRequest）
//   - [audit_access] 日志的 rid 字段（internal/middleware.traceIDFromRequest）
//
// 这两处取的都是 OTel span 的 trace id。如果代理层另生成一个发给 limen，
// 那么日志里的 rid、响应体里的 rid、Langfuse 上的 trace id 就是两套值——
// 而且它们形态一模一样（都是 32 位小写 hex），肉眼分不出来，只有真去搜才
// 发现对不上。这比形态不统一更难排查。
//
// 所以口径是：**以已经露面的那个值为准**，而不是新造一个。OTel 的 trace id
// 本身就是 W3C traceparent 的 trace-id，天生 32 位小写 hex，limen 直接能收。
//
// 优先级（先命中先用）：
//  1. OTel span 的 trace id —— 与 rid 同源，这是让四处对齐的唯一办法。
//  2. 客户端自带的 X-Request-Id —— OTel 未启用/未注入时的退路，仍要规范化。
//  3. 现生成一个 —— 兜底，保证调用方总有可用值。
func FromRequest(r *http.Request) string {
	if r == nil {
		return New()
	}
	if spanCtx := trace.SpanContextFromContext(r.Context()); spanCtx.IsValid() {
		// TraceID().String() 就是 32 位小写 hex，这里仍走一次 Normalize，
		// 让"合法形态"只有 traceIDPattern 一处判据，不留第二套标准。
		if id, ok := Normalize(spanCtx.TraceID().String()); ok {
			return id
		}
	}
	return NormalizeOrNew(r.Header.Get(RequestIDHeader))
}
