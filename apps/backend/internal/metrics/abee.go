package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const abeeMetricsSubsystem = "abee"

// abeeDurationBuckets 覆盖页面代理和 Lark 一轮：短拒绝到长 SSE（100ms ~ 10min）。
var abeeDurationBuckets = []float64{100, 250, 500, 1000, 2500, 5000, 10000, 30000, 60000, 120000, 300000, 600000}

var (
	abeeProxyRequests     *prometheus.CounterVec
	abeeProxyDuration     *prometheus.HistogramVec
	abeeLarkMessages      prometheus.Counter
	abeeLarkTurns         *prometheus.CounterVec
	abeeLarkTurnDuration  *prometheus.HistogramVec
	abeeLarkFirstReply    prometheus.Histogram
	abeeLarkStreamEvents  *prometheus.CounterVec
	abeeLarkContinuations *prometheus.CounterVec
	abeeLimenCalls        *prometheus.CounterVec
	abeeLimenCallDuration *prometheus.HistogramVec
)

func initAbeeMetrics(registerer prometheus.Registerer) error {
	abeeProxyRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "proxy_requests_total",
		Help:      "页面代理请求次数。route 是路由模板，result 为 unauthorized、unconfigured、unreachable、2xx、4xx、5xx。",
	}, []string{"route", "result"})
	abeeProxyDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "proxy_duration_milliseconds",
		Help:      "页面代理打到 Limen 的耗时，单位毫秒，含 SSE，按路由模板分开。未登录和未配置不计入。",
		Buckets:   abeeDurationBuckets,
	}, []string{"route", "result"})
	abeeLarkMessages = prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "lark_messages_total",
		Help:      "飞书里 @ 了 Abee、并被 Worker 收下开始处理的消息数。",
	})
	abeeLarkTurns = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "lark_turns_total",
		Help:      "飞书一轮处理结束的次数，按 result 区分结果。",
	}, []string{"result"})
	abeeLarkTurnDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "lark_turn_duration_milliseconds",
		Help:      "飞书一轮从开始处理到回复卡片发出的耗时，单位毫秒。含排队、查身份和等 Limen。",
		Buckets:   abeeDurationBuckets,
	}, []string{"result"})
	abeeLarkFirstReply = prometheus.NewHistogram(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "lark_first_reply_milliseconds",
		Help:      "从 Limen 流开始到 Worker 读到第一段正文的耗时，单位毫秒。",
		Buckets:   abeeDurationBuckets,
	})
	abeeLarkStreamEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "lark_stream_events_total",
		Help:      "Lark Worker 看到的 LangGraph 流事件次数，按 kind 区分种类。",
	}, []string{"kind"})
	abeeLarkContinuations = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "lark_continuations_total",
		Help:      "接着上一轮往下做的飞书回复次数。kind 为 clarification、confirmation、dismiss。",
	}, []string{"kind"})
	abeeLimenCalls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "limen_calls_total",
		Help:      "Lark Worker 打给 Limen 的 HTTP 次数。operation 为 threads、runs_stream、uploads、other。",
	}, []string{"operation", "result"})
	abeeLimenCallDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: abeeMetricsSubsystem,
		Name:      "limen_call_duration_milliseconds",
		Help:      "Lark Worker 打给 Limen 的 HTTP 耗时，单位毫秒，含 SSE，算到响应体关闭。",
		Buckets:   abeeDurationBuckets,
	}, []string{"operation"})

	for _, collector := range []prometheus.Collector{
		abeeProxyRequests,
		abeeProxyDuration,
		abeeLarkMessages,
		abeeLarkTurns,
		abeeLarkTurnDuration,
		abeeLarkFirstReply,
		abeeLarkStreamEvents,
		abeeLarkContinuations,
		abeeLimenCalls,
		abeeLimenCallDuration,
	} {
		if err := registerCollector(registerer, collector); err != nil {
			return err
		}
	}
	return nil
}

// IncAbeeProxyReject 记录还没打到 Limen 就被挡住的页面请求。route 用路由模板，不带线程 id。
func IncAbeeProxyReject(route, result string) {
	if abeeProxyRequests == nil {
		return
	}
	abeeProxyRequests.WithLabelValues(route, result).Inc()
}

// ObserveAbeeProxyCall 记录一次已经进入 Limen 这一跳的页面代理。耗时含 SSE，未登录和未配置不进耗时。
func ObserveAbeeProxyCall(route, result string, duration time.Duration) {
	if abeeProxyRequests == nil || abeeProxyDuration == nil {
		return
	}
	abeeProxyRequests.WithLabelValues(route, result).Inc()
	abeeProxyDuration.WithLabelValues(route, result).Observe(float64(duration.Microseconds()) / 1000)
}

// IncAbeeLarkMessage 记录一条被收下、开始处理的飞书 @ 消息。
func IncAbeeLarkMessage() {
	if abeeLarkMessages == nil {
		return
	}
	abeeLarkMessages.Inc()
}

// ObserveAbeeLarkTurn 记录一轮飞书处理的结果和用户等待时间。
func ObserveAbeeLarkTurn(result string, duration time.Duration) {
	if abeeLarkTurns == nil || abeeLarkTurnDuration == nil {
		return
	}
	abeeLarkTurns.WithLabelValues(result).Inc()
	abeeLarkTurnDuration.WithLabelValues(result).Observe(float64(duration.Microseconds()) / 1000)
}

// ObserveAbeeLarkFirstReply 记录 Worker 读到第一段正文的时间。
func ObserveAbeeLarkFirstReply(duration time.Duration) {
	if abeeLarkFirstReply == nil {
		return
	}
	abeeLarkFirstReply.Observe(float64(duration.Microseconds()) / 1000)
}

// IncAbeeLarkStreamEvent 按 LangGraph 事件种类计数。
func IncAbeeLarkStreamEvent(kind string) {
	if abeeLarkStreamEvents == nil || kind == "" {
		return
	}
	abeeLarkStreamEvents.WithLabelValues(kind).Inc()
}

// IncAbeeLarkContinuation 记录一次接着上一轮往下做的飞书回复。
func IncAbeeLarkContinuation(kind string) {
	if abeeLarkContinuations == nil || kind == "" {
		return
	}
	abeeLarkContinuations.WithLabelValues(kind).Inc()
}

// ObserveAbeeLimenCall 记录 Lark Worker 打给 Limen 的一次 HTTP。耗时含 SSE，到响应体关闭为止。
func ObserveAbeeLimenCall(operation, result string, duration time.Duration) {
	if abeeLimenCalls == nil || abeeLimenCallDuration == nil {
		return
	}
	abeeLimenCalls.WithLabelValues(operation, result).Inc()
	abeeLimenCallDuration.WithLabelValues(operation).Observe(float64(duration.Microseconds()) / 1000)
}
