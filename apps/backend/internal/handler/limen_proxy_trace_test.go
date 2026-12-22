package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"go.opentelemetry.io/otel/trace"
)

var bareHex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

// 起一个假 limen，把收到的请求头交出来，同时故意回一个自己的 X-Request-Id
// ——真实 limen 也会回，用来验证我方是覆盖（Set）而不是追加（Add）。
func newProxyProbe(t *testing.T) (*svc.ServiceContext, *http.Header) {
	t.Helper()
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("X-Request-Id", "limen-side-own-value")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	cfg := config.Config{}
	cfg.Limen.BaseURL = upstream.URL
	cfg.Limen.DebugToken = "test-token"
	return &svc.ServiceContext{Config: cfg}, &got
}

func runProxy(t *testing.T, svcCtx *svc.ServiceContext, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads/t1/runs/stream", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	LimenProxyHandler(svcCtx)(rec, req)
	return rec
}

// 本次需求的核心验收：一次请求只能产生**一个** trace id，
// 而且它必须等于 OTel 的 trace id——因为响应信封的 rid 和 [audit_access]
// 日志的 rid 取的都是 OTel 那个值。代理层另生成一个，四处就是两套值，
// 且形态一模一样（都是 32 位 hex）肉眼分不出，只有真去搜才发现对不上。
func TestProxyTraceIDEqualsOTelTraceID(t *testing.T) {
	svcCtx, got := newProxyProbe(t)

	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("构造 trace id: %v", err)
	}
	spanCtx := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
	})

	rec := runProxy(t, svcCtx, func(r *http.Request) {
		*r = *r.WithContext(trace.ContextWithSpanContext(r.Context(), spanCtx))
	})

	want := "4bf92f3577b34da6a3ce929d0e0e4736"
	if v := got.Get("X-Gate-Trace-Id"); v != want {
		t.Errorf("发给 limen 的 X-Gate-Trace-Id = %q，应与 OTel trace id %q 相同；"+
			"不一致的话 Langfuse 上的 trace id 与日志里的 rid 就是两个值", v, want)
	}
	if v := got.Get("X-Request-Id"); v != want {
		t.Errorf("X-Request-Id = %q，必须与 X-Gate-Trace-Id 同值 %q", v, want)
	}
	if v := rec.Header().Get("X-Request-Id"); v != want {
		t.Errorf("响应头 X-Request-Id = %q，应回吐 %q。SSE 路径没有 contractResponse "+
			"信封、拿不到 rid 字段，响应头是浏览器侧取本轮 trace id 的唯一途径", v, want)
	}
	// limen 也会回一个自己的 X-Request-Id；必须被覆盖成一个值，不能并存两个。
	if vs := rec.Header().Values("X-Request-Id"); len(vs) != 1 {
		t.Errorf("响应头 X-Request-Id 有 %d 个值 %v，必须恰好一个——"+
			"并存两个值等于让读的人猜该用哪个", len(vs), vs)
	}
}

// OTel 没注入时的退路：用客户端自带的 X-Request-Id，并收敛成裸 hex。
// 带横杠的 UUID 到了 limen 会被抹掉横杠，同一个值就有了两种写法。
func TestProxyTraceIDFallsBackToClientHeaderAsBareHex(t *testing.T) {
	svcCtx, got := newProxyProbe(t)
	runProxy(t, svcCtx, func(r *http.Request) {
		r.Header.Set("X-Request-Id", "70230CB5-93E4-4142-B39B-DFA78E0184B8")
	})

	want := "70230cb593e44142b39bdfa78e0184b8"
	if v := got.Get("X-Gate-Trace-Id"); v != want {
		t.Errorf("X-Gate-Trace-Id = %q，应收敛成裸小写 hex %q", v, want)
	}
	if v := got.Get("X-Request-Id"); v != want {
		t.Errorf("X-Request-Id = %q，应与 X-Gate-Trace-Id 同值 %q", v, want)
	}
}

// 两者都没有时仍必须发出一个合法的裸 hex——缺这个头 limen 会自己生成 uuid4，
// 链路照样断，且两边都不报错。
func TestProxyAlwaysSendsBareHexTraceHeader(t *testing.T) {
	svcCtx, got := newProxyProbe(t)
	runProxy(t, svcCtx, func(r *http.Request) {
		r.Header.Set("X-Request-Id", "   not-a-trace-id!!  ")
	})

	v := got.Get("X-Gate-Trace-Id")
	if !bareHex32.MatchString(v) {
		t.Fatalf("X-Gate-Trace-Id = %q，必须是 32 位小写 hex", v)
	}
	if got.Get("X-Request-Id") != v {
		t.Errorf("两个头必须同值，实际 X-Request-Id=%q X-Gate-Trace-Id=%q",
			got.Get("X-Request-Id"), v)
	}
}
