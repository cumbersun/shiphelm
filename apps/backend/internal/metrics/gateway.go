package metrics

import (
	"context"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/packages/safego"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/zeromicro/go-zero/core/logx"
)

const gatewayMetricsSubsystem = "gateway"

// gatewayDurationBuckets 覆盖网关来拉任务，以及 Agent 跑完再回传（100ms ~ 1h）。
var gatewayDurationBuckets = []float64{100, 500, 1000, 2500, 5000, 10000, 30000, 60000, 120000, 300000, 600000, 1800000, 3600000}

var gatewayPlatformLabels = map[string]struct{}{
	"cursor":     {},
	"codex":      {},
	"claude":     {},
	"codex-cli":  {},
	"codex-gui":  {},
	"claude-cli": {},
	"claude-gui": {},
}

var (
	gatewayLaunches         *prometheus.CounterVec
	gatewayPulls            *prometheus.CounterVec
	gatewayPullRoles        *prometheus.CounterVec
	gatewayPullLatency      prometheus.Histogram
	gatewayVersions         *prometheus.CounterVec
	gatewayCallbacks        *prometheus.CounterVec
	gatewayCallbackDuration *prometheus.HistogramVec
)

type gatewayComponentsPullKey struct{}

func initGatewayMetrics(registerer prometheus.Registerer) error {
	gatewayLaunches = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "launches_total",
		Help:      "页面创建任务的次数。platform 为 launchPlatform，空值记 unknown，不认识的值记 other。",
	}, []string{"platform"})
	gatewayPulls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "pulls_total",
		Help:      "网关拉任务的次数。route 为 components 或 prompt，result 为 2xx、4xx、5xx。",
	}, []string{"route", "platform", "result"})
	gatewayPullRoles = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "pull_roles_total",
		Help:      "网关拉起时的人员角色。role_key 来自用户当前有效角色；查不到或查询失败记 unknown。一次拉起按每个角色计一次。",
	}, []string{"role_key"})
	gatewayPullLatency = prometheus.NewHistogram(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "pull_latency_milliseconds",
		Help:      "任务创建到网关第一次来拉组件的耗时，单位毫秒。只在任务仍是 pending 时计入。",
		Buckets:   gatewayDurationBuckets,
	})
	gatewayVersions = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "versions_total",
		Help:      "网关拉任务时带上的版本。source 为 components 或 prompt，parse 为 ok、empty、unparsed。无法解析的原文不进标签。",
	}, []string{"source", "version", "parse"})
	gatewayCallbacks = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "callbacks_total",
		Help:      "Agent 回传次数。kind 为 status 或 result。result 为状态、success、duplicate、4xx、5xx。",
	}, []string{"kind", "result"})
	gatewayCallbackDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: gatewayMetricsSubsystem,
		Name:      "callback_duration_milliseconds",
		Help:      "任务创建到结果回传的耗时，单位毫秒。含重复提交。",
		Buckets:   gatewayDurationBuckets,
	}, []string{"result"})

	for _, collector := range []prometheus.Collector{
		gatewayLaunches,
		gatewayPulls,
		gatewayPullRoles,
		gatewayPullLatency,
		gatewayVersions,
		gatewayCallbacks,
		gatewayCallbackDuration,
	} {
		if err := registerCollector(registerer, collector); err != nil {
			return err
		}
	}
	return nil
}

// WithGatewayComponentsPull 标记这次请求是 GET components，用于只给第一次拉组件记耗时。
func WithGatewayComponentsPull(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, gatewayComponentsPullKey{}, true)
}

func GatewayComponentsPull(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	marked, _ := ctx.Value(gatewayComponentsPullKey{}).(bool)
	return marked
}

// IncGatewayLaunch 记录一次页面创建任务。
func IncGatewayLaunch(platform string) {
	if gatewayLaunches == nil {
		return
	}
	gatewayLaunches.WithLabelValues(GatewayPlatformLabel(platform)).Inc()
}

// ObserveGatewayPullRole 异步查询拉起用户的角色并上报。查询失败只记 unknown，不回传给调用方。
func ObserveGatewayPullRole(userID string, lookup func(context.Context, string) ([]string, error)) {
	userID = strings.TrimSpace(userID)
	if userID == "" || lookup == nil {
		return
	}
	safego.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		keys, err := lookup(ctx, userID)
		if err != nil {
			logx.Errorf("gateway pull role lookup: %v", err)
			IncGatewayPullRole("unknown")
			return
		}
		seen := make(map[string]struct{}, len(keys))
		recorded := false
		for _, key := range keys {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			IncGatewayPullRole(key)
			recorded = true
		}
		if !recorded {
			IncGatewayPullRole("unknown")
		}
	})
}

// IncGatewayPullRole 记录一次拉起对应的角色。空角色记 unknown。
func IncGatewayPullRole(roleKey string) {
	if gatewayPullRoles == nil {
		return
	}
	roleKey = strings.TrimSpace(roleKey)
	if roleKey == "" {
		roleKey = "unknown"
	}
	gatewayPullRoles.WithLabelValues(roleKey).Inc()
}

// IncGatewayPull 记录一次网关拉组件或渲染 prompt。
func IncGatewayPull(route, platform string, status int) {
	if gatewayPulls == nil {
		return
	}
	gatewayPulls.WithLabelValues(route, GatewayPlatformLabel(platform), HTTPResultClass(status)).Inc()
}

// ObserveGatewayFirstPull 在任务仍是 pending 时记录创建到本次拉组件的耗时。
func ObserveGatewayFirstPull(status string, createdAt, now time.Time) {
	if gatewayPullLatency == nil || strings.TrimSpace(status) != "pending" || createdAt.IsZero() || !now.After(createdAt) {
		return
	}
	gatewayPullLatency.Observe(float64(now.Sub(createdAt).Microseconds()) / 1000)
}

// IncGatewayVersion 记录网关带来的版本号。无法解析时标签固定为 unparsed。
func IncGatewayVersion(source, raw string) {
	if gatewayVersions == nil {
		return
	}
	version, parse := gatewayVersionLabel(raw)
	gatewayVersions.WithLabelValues(source, version, parse).Inc()
}

// IncGatewayCallback 记录一次状态或结果回传。
func IncGatewayCallback(kind, result string) {
	if gatewayCallbacks == nil {
		return
	}
	gatewayCallbacks.WithLabelValues(kind, result).Inc()
}

// ObserveGatewayResultDuration 记录创建到结果回传的耗时。createdAtUnix 为空时不记。
func ObserveGatewayResultDuration(createdAtUnix int64, now time.Time, result string) {
	if gatewayCallbackDuration == nil || createdAtUnix <= 0 {
		return
	}
	createdAt := time.Unix(createdAtUnix, 0)
	if !now.After(createdAt) {
		return
	}
	gatewayCallbackDuration.WithLabelValues(result).Observe(float64(now.Sub(createdAt).Microseconds()) / 1000)
}

// GatewayPlatformLabel 把 launchPlatform 和 query platform 收成有限标签。
func GatewayPlatformLabel(raw string) string {
	platform := strings.ToLower(strings.TrimSpace(raw))
	if platform == "" {
		return "unknown"
	}
	if _, ok := gatewayPlatformLabels[platform]; ok {
		return platform
	}
	return "other"
}

// HTTPResultClass 把 HTTP 状态收成 2xx、4xx、5xx。
func HTTPResultClass(status int) string {
	switch {
	case status >= http.StatusInternalServerError:
		return "5xx"
	case status >= http.StatusBadRequest:
		return "4xx"
	default:
		return "2xx"
	}
}

// GatewayStatusCallbackResult 用回传前的库内状态判断是不是重复提交。
func GatewayStatusCallbackResult(previousStored, requested string) string {
	normalized, ok := normalizeGatewayStatus(requested)
	if !ok {
		return "4xx"
	}
	if previousStored != "" && previousStored == storedGatewayStatus(normalized) {
		return "duplicate"
	}
	return normalized
}

// GatewayResultCallbackResult 在任务已经是 success 时把再次提交记成 duplicate。
func GatewayResultCallbackResult(previousStored string) string {
	if previousStored == "success" {
		return "duplicate"
	}
	return "success"
}

func normalizeGatewayStatus(status string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "created", "pending", "todo":
		return "created", true
	case "opened", "open", "ready":
		return "opened", true
	case "running", "doing", "in_progress", "in-progress", "active":
		return "running", true
	case "failed", "failure", "error":
		return "failed", true
	case "stopped", "stop", "cancelled", "canceled", "cancel", "aborted":
		return "stopped", true
	case "completed", "complete", "success", "succeeded", "done", "finished":
		return "completed", true
	default:
		return "", false
	}
}

func storedGatewayStatus(normalized string) string {
	switch normalized {
	case "created", "opened":
		return "pending"
	case "stopped":
		return "cancelled"
	case "completed":
		return "success"
	default:
		return normalized
	}
}

func gatewayVersionLabel(raw string) (string, string) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "empty", "empty"
	}
	value = strings.TrimPrefix(value, "v")
	value = strings.TrimPrefix(value, "V")
	if idx := strings.IndexAny(value, "-+"); idx >= 0 {
		value = value[:idx]
	}
	if value == "" {
		return "unparsed", "unparsed"
	}
	for _, piece := range strings.Split(value, ".") {
		if piece == "" {
			return "unparsed", "unparsed"
		}
		for _, r := range piece {
			if r < '0' || r > '9' {
				return "unparsed", "unparsed"
			}
		}
	}
	return value, "ok"
}
