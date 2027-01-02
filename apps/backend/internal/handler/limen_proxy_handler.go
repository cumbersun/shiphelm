package handler

import (
	"net/http"
	"net/url"
	"strings"
	"sync"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/pkg/limenproxy"
	"gateai_aicp/apps/backend/internal/pkg/tracing"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
)

type limenReverseProxy interface {
	http.Handler
	OnResponse(fn func(*http.Response)) http.Handler
}

// effectiveLimenProxyConfig 是 /api/abee/config 与 /api/abee/limen/* 共享的生效配置视图。
// 两者共用同一份判定逻辑，避免能力状态与实际代理是否返回 LIMEN_UNAVAILABLE 随配置变更产生分歧。
type effectiveLimenProxyConfig struct {
	enabled            bool
	baseURL            string
	assistantID        string
	legacyAssistantIDs []string
	businessToken      string
	sandboxBaseURL     string
}

func resolveEffectiveLimenProxyConfig(limen config.LimenConf) effectiveLimenProxyConfig {
	if limen.Web != nil {
		assistantID := strings.TrimSpace(limen.Web.AssistantID)
		legacy := normalizeLegacyAssistantIDs(limen.Web.LegacyAssistantIDs, assistantID)
		webToken := strings.TrimSpace(limen.Web.Token)
		baseURL, validURL := normalizeLimenProxyBaseURL(limen.Web.BaseURL)
		enabled := validURL && webToken != "" && assistantID != ""
		if !enabled {
			baseURL = ""
		}
		return effectiveLimenProxyConfig{
			enabled:            enabled,
			baseURL:            baseURL,
			assistantID:        assistantID,
			legacyAssistantIDs: legacy,
			businessToken:      webToken,
			sandboxBaseURL:     "",
		}
	}
	assistantID := strings.TrimSpace(limen.AssistantID)
	legacy := normalizeLegacyAssistantIDs(limen.LegacyAssistantIDs, assistantID)
	baseURL, validURL := normalizeLimenProxyBaseURL(limen.BaseURL)
	return effectiveLimenProxyConfig{
		enabled:            validURL,
		baseURL:            baseURL,
		assistantID:        assistantID,
		legacyAssistantIDs: legacy,
		businessToken:      strings.TrimSpace(limen.Token),
		sandboxBaseURL:     limen.SandboxBaseURL,
	}
}

func normalizeLimenProxyBaseURL(raw string) (string, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(parsed.Hostname()) == "" {
		return "", false
	}
	return trimmed, true
}

// LimenProxyHandler 把 /api/abee/limen/* 转发给 limen 助手 API：登录校验后取 codrive
// userId，每请求注入 x-limen-codrive-token / x-gate-user-id / x-gate-ai-source /
// x-request-id 四个头（并剥掉客户端可伪造的 LLM 身份头 source/app-id/gate-uid），
// 协议原样透传（不改写 body）。路由白名单在 routes.go 里用显式的
// method+path 逐条登记，本 handler 不做通配转发。
func LimenProxyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	var (
		proxyMu       sync.RWMutex
		cachedBaseURL string
		cachedProxy   limenReverseProxy
	)
	resolveProxy := func(baseURL string) (limenReverseProxy, error) {
		if baseURL == "" {
			return nil, nil
		}
		proxyMu.RLock()
		if cachedProxy != nil && cachedBaseURL == baseURL {
			proxy := cachedProxy
			proxyMu.RUnlock()
			return proxy, nil
		}
		proxyMu.RUnlock()

		proxyMu.Lock()
		defer proxyMu.Unlock()
		if cachedProxy != nil && cachedBaseURL == baseURL {
			return cachedProxy, nil
		}
		proxy, err := limenproxy.New(baseURL)
		if err != nil {
			return nil, err
		}
		cachedBaseURL = baseURL
		cachedProxy = proxy
		return proxy, nil
	}

	return func(w http.ResponseWriter, r *http.Request) {
		conf := svcCtx.Conf()
		effective := resolveEffectiveLimenProxyConfig(conf.Limen)
		var (
			proxy    limenReverseProxy
			proxyErr error
		)
		if effective.enabled {
			proxy, proxyErr = resolveProxy(effective.baseURL)
		}
		if !effective.enabled || proxyErr != nil || proxy == nil {
			metrics.IncAbeeProxyReject(limenproxy.RouteLabel(r.URL.Path), "unconfigured")
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "LIMEN_UNAVAILABLE", "limen proxy is not configured")
			return
		}
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		userID = strings.TrimSpace(userID)
		if userID == "" {
			metrics.IncAbeeProxyReject(limenproxy.RouteLabel(r.URL.Path), "unauthorized")
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "login required")
			return
		}
		token := limenproxy.ResolveCodriveToken(r, conf.Limen.DebugToken, conf.Auth.CookieName)
		if token == "" {
			metrics.IncAbeeProxyReject(limenproxy.RouteLabel(r.URL.Path), "unauthorized")
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "no session token")
			return
		}
		// 本轮锚点。收敛成裸 32 位 hex，并且**一定要同时发 X-Gate-Trace-Id**。
		//
		// 这两件事缺一条，这个入口的链路就是断的：
		//   - 不发 X-Gate-Trace-Id：limen 的 TraceHeaderNormalizationMiddleware 会
		//     回退 traceparent、再缺就自己生成 uuid4，于是我方日志里的 X-Request-Id
		//     与 Langfuse 上的 trace id 是两个不相干的值，对不上。
		//   - 发带横杠的 UUID：limen 上报 Langfuse 前会把横杠抹掉（W3C traceparent
		//     的格式要求），同一个值于是有两种写法，查的人得手动转换还容易抄错。
		//
		// 值取自 tracing.FromRequest：优先用 OTel span 的 trace id，而不是另生成
		// 一个。原因见该函数注释——响应信封的 rid 和 [audit_access] 日志的 rid
		// 取的都是 OTel 那个值，代理层再造一个，四处的值就是两套（而且形态一样，
		// 肉眼分不出，只有真去搜才发现对不上）。
		//
		// Lark 入口走 internal/pkg/larkabee 的 TurnContext，用的是同一个 tracing 包，
		// 三个入口（Lark / 悬浮窗 / 动态区 @Abee）因此发出同一种形态的 trace id。
		requestID := tracing.FromRequest(r)
		// Set（非 Add）确保客户端自带的同名头被覆盖，身份头不可伪造。
		r.Header.Set("X-Limen-Codrive-Token", token)
		r.Header.Set("X-Gate-User-Id", userID)
		// 来源标识改走 X-Gate-Ai-Source（原因见 limenproxy.SourceHeaderValue 注释：
		// Source/App-Id/Gate-Uid 会被 limen 透传进 LLM 网关出站身份头，source 未在
		// vision 路由注册会让图片理解稳定 502）。三个 LLM 身份头一律剥掉，既不背锅
		// 也防客户端伪造身份归因。
		r.Header.Set("X-Gate-Ai-Source", limenproxy.SourceHeaderValue)
		r.Header.Del("Source")
		r.Header.Del("App-Id")
		r.Header.Del("Gate-Uid")
		r.Header.Set(tracing.RequestIDHeader, requestID)
		r.Header.Set(tracing.TraceHeader, requestID)
		// 回吐给调用方的那一份**不在这里设**。ReverseProxy 复制上游响应头用的是
		// Add：这里先 Set 一个，复制时再 Add 一个，客户端会收到同名两值。
		// 统一放在 limenproxy 的 ModifyResponse 里覆盖，保证只有一个值。
		// GA-1887：业务接入令牌。先无条件剥掉客户端自带的，再按配置决定发不发——
		// 令牌只能来自配置，浏览器端不许自带一把冒充别的业务。
		r.Header.Del("X-Limen-Token")
		if effective.businessToken != "" {
			r.Header.Set("X-Limen-Token", effective.businessToken)
		}
		// P1a：当前空间头做一次规范化后放行——它是**上下文提示**，不是身份/权限凭据。
		//
		// 为什么可以让客户端提供：后端在真正用它之前仍会与 authorized_space_ids 比对
		// （见 resolveRequirementBatchSpaceID / errSpaceOutOfScope），伪造一个别人的
		// 空间 ID 只会换来一条"不在你可访问范围内"的报错，拿不到任何数据。
		//
		// 为什么仍要规范化：代理默认原样透传请求头，不加约束的话畸形值（换行、超长串）
		// 会一路带到 limen 再带到 agent-mcp。这里只放行合法 UUID 形态，其余一律剥掉，
		// 让下游只需处理"有合法值"或"没有值"两种情况。
		if spaceID := strings.TrimSpace(r.Header.Get("X-Limen-Codrive-Space-Id")); spaceID != "" {
			if _, err := uuid.Parse(spaceID); err == nil {
				r.Header.Set("X-Limen-Codrive-Space-Id", spaceID)
			} else {
				r.Header.Del("X-Limen-Codrive-Space-Id")
			}
		}
		// 回收由业务代理发起，不能依赖专家提示词主动调用，否则容易漏掉预热 Pod。
		cleanup := sandboxRunCleanup(r, effective.sandboxBaseURL)
		// 只有 Limen 接受本轮 run 才能回收；403/404 不能据客户端提供的线程 ID
		// 发起删除，否则可能绕过 Limen 的线程归属校验。
		accepted := false
		runProxy := proxy.OnResponse(func(response *http.Response) {
			accepted = response.StatusCode >= 200 && response.StatusCode < 300
		})
		defer func() {
			if accepted {
				cleanup()
			}
		}()
		runProxy.ServeHTTP(w, r)
	}
}
