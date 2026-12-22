// Package limenproxy 是 Abee→limen 薄代理的传输层：只做前缀转发（/api/abee/limen/* →
// {baseURL}/limen/api/v1/*）与 SSE 逐块透传，不改写协议内容。身份头注入在
// internal/handler/limen_proxy_handler.go 里完成，不在这里。
// 前缀挂在 /api 下是为了借道边缘网关既有的 /api 转发规则（独立前缀在网关层无路由）。
package limenproxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/pkg/tracing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// PathPrefix 是 Codriver 侧对外暴露的前缀，SourceHeaderValue 是四头注入里固定的来源标识值。
//
// 注意：来源标识走 X-Gate-Ai-Source 头，不是 Source 头。limen 会把 Source/App-Id/Gate-Uid
// 原样带进 LLM 网关出站身份头（build_gateway_llm_identity_headers），而 LLM 路由网关按
// source 鉴权路由——`source: codriver-abee` 未在 vision 模型路由上注册，view_media 的
// 图片理解兜底会稳定 502（错误码 7022002019，2026-08-14 在 limen dev 用 A/B/C/D 四组
// 对照实验钉死：仅 source 变量致 502，app-id 救不回，ai_source 承载归因则全链路正常）。
// X-Gate-Ai-Source 被 limen 解析进 GatewayHeaders.ai_source（归因/追踪可见），
// 但不参与 LLM 出站身份头，LLM 调用回落网关默认 source（与 limen webui 行为一致）。
const (
	PathPrefix        = "/api/abee/limen"
	apiPrefix         = "/limen/api/v1"
	SourceHeaderValue = "codriver-abee"
)

// New 构建转发到 {baseURL}/limen/api/v1 的反向代理。baseURL 为空时返回错误，调用方应
// 在配置缺失时直接 503，不应该用空 target 起一个会 panic 的代理。
//
// 返回的 Handler 在 ServeHTTP 期间记一个名为 limen 的客户端 Span。Span 包住整次
// 反向代理，而不是只包 RoundTrip：SSE 的响应体是在 RoundTrip 返回响应头之后才往
// 下游抄的，流没结束 Span 就不能结束。
func New(baseURL string) (*tracedProxy, error) {
	trimmed := strings.TrimSpace(strings.TrimRight(baseURL, "/"))
	if trimmed == "" {
		return nil, errEmptyBaseURL
	}
	target, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	proxy := &httputil.ReverseProxy{
		// -1 = 每次 Write 后立即 flush，SSE 逐块透传给客户端，不缓冲整包。
		FlushInterval: -1,
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host
			req.URL.Path = apiPrefix + strings.TrimPrefix(req.URL.Path, PathPrefix)
		},
		// 把本轮 trace id 回吐到响应头，让调用方不用翻日志就能拿到它。
		//
		// 为什么非得在这里做：stream 那条是 SSE，响应体是事件流、没有
		// lifecyclehttp 的 contractResponse 信封，rid 字段在这条路径上根本不会
		// 出现——响应头是浏览器侧拿到本轮 trace id 的唯一途径。
		//
		// 为什么是 Set 不是 Add：limen 自己也会回一个 X-Request-Id，ReverseProxy
		// 复制上游响应头用的是 Add，不覆盖就会变成同名两值，读的人得猜用哪个。
		// 这里统一覆盖成我方发出去的那个（= limen 采纳的 trace_id = Langfuse 上
		// 的 trace id），保证"只有一个值"。
		ModifyResponse: func(res *http.Response) error {
			if res == nil || res.Request == nil {
				return nil
			}
			span := trace.SpanFromContext(res.Request.Context())
			span.SetAttributes(attribute.Int("http.response.status_code", res.StatusCode))
			setProxyResult(res.Request, proxyResultFromStatus(res.StatusCode))
			if res.StatusCode >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, res.Status)
			}
			if id := strings.TrimSpace(res.Request.Header.Get(tracing.TraceHeader)); id != "" {
				res.Header.Set(tracing.RequestIDHeader, id)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			span := trace.SpanFromContext(r.Context())
			span.RecordError(err)
			span.SetStatus(codes.Error, "limen request failed")
			setProxyResult(r, "unreachable")
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	return &tracedProxy{target: target, proxy: proxy}, nil
}

// tracedProxy 把一次出站调用记成客户端 Span，并带上 W3C traceparent。
// traceparent 的父 Span 是这一格，下游若上报到同一个 trace 后端，就能挂在它下面。
type tracedProxy struct {
	target *url.URL
	proxy  *httputil.ReverseProxy
}

// OnResponse 返回只服务这一次请求的 Handler。fn 在内置 ModifyResponse 成功之后执行，
// 用来看 Limen 是否接受了这次 run。共享的代理不被改写，并发请求各自一份。
// 返回值仍走 tracedProxy.ServeHTTP，Span 包住整次转发。
func (p *tracedProxy) OnResponse(fn func(*http.Response)) http.Handler {
	if p == nil || fn == nil {
		return p
	}
	copied := *p.proxy
	original := p.proxy.ModifyResponse
	copied.ModifyResponse = func(res *http.Response) error {
		if original != nil {
			if err := original(res); err != nil {
				return err
			}
		}
		fn(res)
		return nil
	}
	return &tracedProxy{target: p.target, proxy: &copied}
}

func (p *tracedProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	outboundPath := apiPrefix + strings.TrimPrefix(r.URL.Path, PathPrefix)
	started := time.Now()
	result := "unreachable"
	ctx := context.WithValue(r.Context(), proxyResultKey{}, &result)
	ctx, span := otel.Tracer("gateai_aicp/limenproxy").Start(ctx, "limen",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.request.method", r.Method),
			attribute.String("url.path", outboundPath),
			attribute.String("server.address", p.target.Host),
		),
	)
	defer func() {
		span.End()
		metrics.ObserveAbeeProxyCall(RouteLabel(r.URL.Path), result, time.Since(started))
	}()
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(r.Header))
	p.proxy.ServeHTTP(w, r.WithContext(ctx))
}

type proxyResultKey struct{}

func setProxyResult(r *http.Request, result string) {
	if r == nil {
		return
	}
	slot, _ := r.Context().Value(proxyResultKey{}).(*string)
	if slot == nil || result == "" {
		return
	}
	*slot = result
}

// RouteLabel 把页面代理的实际路径收成路由模板。线程 id、run id 不进指标标签。
func RouteLabel(requestPath string) string {
	path := strings.Trim(strings.TrimPrefix(requestPath, PathPrefix), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		return PathPrefix
	}
	switch parts[0] {
	case "uploads":
		if len(parts) >= 2 && parts[1] == "config" {
			return PathPrefix + "/uploads/config"
		}
		return PathPrefix + "/uploads"
	case "threads":
		if len(parts) == 1 {
			return PathPrefix + "/threads"
		}
		if parts[1] == "search" {
			return PathPrefix + "/threads/search"
		}
		switch {
		case len(parts) == 2:
			return PathPrefix + "/threads/:id"
		case len(parts) == 3 && parts[2] == "state":
			return PathPrefix + "/threads/:id/state"
		case len(parts) == 3 && parts[2] == "runs":
			return PathPrefix + "/threads/:id/runs"
		case len(parts) == 4 && parts[2] == "runs" && parts[3] == "stream":
			return PathPrefix + "/threads/:id/runs/stream"
		case len(parts) == 5 && parts[2] == "runs" && parts[4] == "stream":
			return PathPrefix + "/threads/:id/runs/:runId/stream"
		case len(parts) == 4 && parts[2] == "files" && parts[3] == "content":
			return PathPrefix + "/threads/:id/files/content"
		default:
			return PathPrefix + "/threads/:id"
		}
	default:
		return PathPrefix
	}
}

func proxyResultFromStatus(code int) string {
	switch {
	case code >= http.StatusInternalServerError:
		return "5xx"
	case code >= http.StatusBadRequest:
		return "4xx"
	default:
		return "2xx"
	}
}

var errEmptyBaseURL = errors.New("limen base url is empty")
