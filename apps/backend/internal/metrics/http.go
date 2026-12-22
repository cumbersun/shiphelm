package metrics

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	httpRequestTotal *prometheus.CounterVec
	httpLatency      *prometheus.HistogramVec
	httpPanicsTotal  *prometheus.CounterVec
)

func initHTTPMetrics(registerer prometheus.Registerer) error {
	httpRequestTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: metricsNamespace,
			Subsystem: httpMetricsSubsystem,
			Name:      "requests_total",
			Help:      "Total count of HTTP requests by server scope, route and HTTP status code.",
		},
		[]string{"scope", "method", "route", "http_status_code"},
	)
	httpLatency = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: metricsNamespace,
			Subsystem: httpMetricsSubsystem,
			Name:      "request_duration_milliseconds",
			Help:      "Latency distribution of HTTP requests in milliseconds by server scope and route.",
			// 毫秒桶：覆盖低延迟接口到慢查询接口（5ms ~ 60000ms）。
			Buckets: []float64{5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000, 30000, 60000},
		},
		[]string{"scope", "method", "route", "http_status_code"},
	)
	if err := registerCollector(registerer, httpRequestTotal); err != nil {
		return err
	}
	if err := registerCollector(registerer, httpLatency); err != nil {
		return err
	}
	httpPanicsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: metricsNamespace,
			Subsystem: httpMetricsSubsystem,
			Name:      "panics_total",
			Help:      "Total count of HTTP handler panics by server scope and route.",
		},
		[]string{"scope", "method", "route"},
	)
	if err := registerCollector(registerer, httpPanicsTotal); err != nil {
		return err
	}
	return nil
}

// ObserveHTTPRequest records throughput and latency for one HTTP request.
func ObserveHTTPRequest(scope, method, route string, statusCode int, duration time.Duration) {
	if httpRequestTotal == nil || httpLatency == nil {
		return
	}
	httpStatusCode := strconv.Itoa(statusCode)
	httpRequestTotal.WithLabelValues(scope, method, route, httpStatusCode).Inc()
	httpLatency.WithLabelValues(scope, method, route, httpStatusCode).Observe(float64(duration.Microseconds()) / 1000)
}

// ObserveHTTPPanic records one recovered handler panic.
// The caller still re-panics so the server recover middleware owns the response.
func ObserveHTTPPanic(scope, method, route string) {
	if httpPanicsTotal == nil {
		return
	}
	httpPanicsTotal.WithLabelValues(scope, method, route).Inc()
}
